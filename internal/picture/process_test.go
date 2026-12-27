package picture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/picture/render"
)

// TestMain makes the test program the drawing process when it starts itself,
// with kinds of pictures that go wrong besides the real ones.
func TestMain(m *testing.M) {
	if viewer := os.Getenv(render.Env); viewer != "" {
		kinds := render.Kinds()
		kinds["endless"] = func(render.Request, []byte) (render.Picture, error) {
			if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), endlessBegan), nil, 0o600); err != nil {
				return render.Picture{}, err
			}
			for { //nolint:staticcheck // it is to use all it can
			}
		}
		kinds["hungry"] = func(render.Request, []byte) (render.Picture, error) {
			// Nothing is written into it. The race detector keeps several
			// bytes for each one that is, which the process does not count as
			// its own: a small machine would run out of memory first.
			var all [][]byte
			for {
				all = append(all, make([]byte, 16<<20))
				runtime.KeepAlive(all)
				time.Sleep(time.Millisecond)
			}
		}
		kinds["crash"] = func(render.Request, []byte) (render.Picture, error) { os.Exit(1); panic("") }
		kinds["deep"] = func(render.Request, []byte) (render.Picture, error) {
			var deeper func(int) int
			deeper = func(n int) int { return deeper(n+1) + 1 }
			deeper(0)
			return render.Picture{}, nil
		}
		kinds["pid"] = func(render.Request, []byte) (render.Picture, error) {
			return render.Picture{Image: image.NewRGBA(image.Rect(0, 0, 1, 1)), Size: image.Pt(os.Getpid(), 1)}, nil
		}
		os.Exit(render.Serve(os.Stdin, os.Stdout, viewer, kinds))
	}
	os.Exit(m.Run())
}

const (
	// patience is more than anything here takes, even on a busy machine and
	// with the race detector. What is to take too long gets a limit of its own.
	patience = 2 * time.Minute
	// endlessBegan is the file that an endless drawing makes in its home.
	endlessBegan = "endless-began"
)

func newDrawer(t *testing.T) *drawer {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir() // made now, since a process can start after the test
	d := &drawer{
		command: func() *exec.Cmd { return newCommand(program, home) },
		limit:   patience,
		grace:   5 * time.Second,
		wait:    (*exec.Cmd).Wait,
		log:     slog.New(slog.DiscardHandler),
	}
	t.Cleanup(d.close)
	return d
}

func ask(kind string) render.Request {
	return render.Request{Kind: kind, Scale: 1, Max: image.Pt(1<<30, 100)}
}

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// draws checks that a picture can be drawn, after whatever happened before.
func draws(t *testing.T, d *drawer) {
	t.Helper()
	pic, err := d.draw(t.Context(), ask(render.KindImage), pngOf(t, 8, 4))
	if err != nil || pic.Size != image.Pt(8, 4) {
		t.Errorf("the next picture: got %v, %v", pic.Size, err)
	}
}

// drawsEndlessly waits until an endless drawing goes on.
func drawsEndlessly(t *testing.T, d *drawer) {
	t.Helper()
	home, _ := strings.CutPrefix(d.command().Env[1], "HOME=")
	waitFor(t, "the endless drawing begins", func() bool {
		_, err := os.Stat(filepath.Join(home, endlessBegan))
		return err == nil
	})
}

// pid is the process that draws.
func pid(t *testing.T, d *drawer) int {
	t.Helper()
	pic, err := d.draw(t.Context(), ask("pid"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return pic.Size.X
}

func gone(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(patience); !f(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("still not: %s", what)
		}
	}
}

func TestOneProcessForAll(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	first := pid(t, d)
	draws(t, d)
	if _, err := d.draw(t.Context(), ask(render.KindImage), []byte("no image")); !errors.Is(err, render.Failure("Not a PNG, JPEG, GIF, WebP or SVG image")) {
		t.Errorf("got %v", err)
	}
	if again := pid(t, d); again != first {
		t.Errorf("process %d after %d", again, first)
	}
}

func TestDrawsAfterEndless(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	first := pid(t, d)
	d.limit = 100 * time.Millisecond
	if _, err := d.draw(t.Context(), ask("endless"), nil); !errors.Is(err, failTime) {
		t.Errorf("got %v", err)
	}
	if !gone(first) {
		t.Error("the process goes on")
	}
	d.limit = patience
	draws(t, d)
}

// A diagram of many boxes takes longer than one with a few. This has it given
// up, and the next one drawn by another process.
func TestDrawsAfterLongDiagram(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	diagram := func(source string) error {
		pic, err := d.draw(t.Context(), ask(render.KindMermaid), []byte(source))
		if err == nil && (pic.Size.X < 10 || pic.Size.Y < 10) {
			t.Errorf("the picture is %v", pic.Size)
		}
		return err
	}
	if err := diagram("flowchart LR\n a[漢字] --> b\n"); err != nil {
		t.Fatal(err)
	}
	before := pid(t, d)
	limit := d.limit
	d.limit = 10 * time.Millisecond
	long := strings.Builder{}
	long.WriteString("flowchart LR\n")
	for i := range 4000 {
		fmt.Fprintf(&long, "%d-->%d\n", i%900, i*7%901)
	}
	if err := diagram(long.String()); !errors.Is(err, failTime) {
		t.Errorf("got %v", err)
	}
	d.limit = limit
	if err := diagram("flowchart LR\n a[漢字] --> b\n"); err != nil {
		t.Errorf("the next diagram: %v", err)
	}
	if pid(t, d) == before {
		t.Error("it is still the same process")
	}
}

func TestDrawsAfterCrash(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	var log bytes.Buffer
	d.log = slog.New(slog.NewTextHandler(&log, nil))
	for kind, want := range map[string]error{"hungry": failMemory, "crash": render.Halfway, "deep": render.Halfway} {
		if _, err := d.draw(t.Context(), ask(kind), nil); !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", kind, err, want)
		}
		draws(t, d)
	}
	if !strings.Contains(log.String(), "fatal error: stack overflow") {
		t.Errorf("the log does not tell of the stack: %s", &log)
	}
}

func TestDrawsAfterTooLarge(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	// 20,000 x 20,000 pixels, of which none is there
	data := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\x4e\x20\x00\x00\x4e\x20\x08\x06\x00\x00\x00\x34\x5b\xb8\x6c")
	_, err := d.draw(t.Context(), ask(render.KindImage), data)
	if _, ok := errors.AsType[render.Failure](err); !ok {
		t.Errorf("got %v", err)
	}
	draws(t, d)
}

func TestKilledFromOutside(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	first := pid(t, d)

	// While it draws
	result := make(chan error, 1)
	go func() {
		_, err := d.draw(t.Context(), ask("endless"), nil)
		result <- err
	}()
	drawsEndlessly(t, d) // before, it would be a process with nothing to do
	if err := syscall.Kill(first, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, render.Halfway) {
		t.Errorf("got %v", err)
	}

	// While it has nothing to do: the next picture is not to blame
	for range 5 {
		if err := syscall.Kill(pid(t, d), syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		draws(t, d)
	}
}

func TestRest(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	d.rest() // with no process
	first := pid(t, d)
	d.rest()
	if !gone(first) {
		t.Error("the process is still there")
	}
	draws(t, d)
}

func TestClose(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	first := pid(t, d)
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() {
		_, err := d.draw(ctx, ask("endless"), nil)
		result <- err
	}()
	drawsEndlessly(t, d)
	cancel()
	d.close()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if !gone(first) {
		t.Error("the process is still there")
	}
	if _, err := d.draw(t.Context(), ask("pid"), nil); !errors.Is(err, context.Canceled) {
		t.Errorf("after the end: got %v", err)
	}
}

// The viewer can be killed while a drawing goes on that never ends.
func TestEndsWithTheViewer(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	first := pid(t, d)
	p := d.current
	if err := render.WriteRequest(p.in, ask("endless"), nil); err != nil {
		t.Fatal(err)
	}
	drawsEndlessly(t, d)
	_ = p.in.Close()
	waitFor(t, "the process ends", func() bool { return gone(first) })
}

// A process that waits for a disk cannot be killed.
func TestProcessThatCannotEnd(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	d.grace = 10 * time.Millisecond
	release := make(chan struct{})
	d.wait = func(cmd *exec.Cmd) error {
		<-release
		return cmd.Wait()
	}
	limit := d.limit
	for i := range maxProcesses {
		d.limit = 100 * time.Millisecond
		if _, err := d.draw(t.Context(), ask("endless"), nil); !errors.Is(err, failTime) {
			t.Fatalf("got %v", err)
		}
		d.limit = limit
		if i < maxProcesses-1 {
			draws(t, d)
		}
	}
	start := time.Now()
	if _, err := d.draw(t.Context(), ask(render.KindImage), pngOf(t, 1, 1)); !errors.Is(err, failStuck) {
		t.Errorf("got %v", err)
	}
	d.close()
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %v", took)
	}
	close(release)
}

// The program can be on a disk that does not answer.
func TestStartThatHangs(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	command, release := d.command, make(chan struct{})
	d.command = func() *exec.Cmd { <-release; return command() }
	d.limit = 50 * time.Millisecond
	for range maxProcesses {
		if _, err := d.draw(t.Context(), ask("pid"), nil); !errors.Is(err, failTime) {
			t.Errorf("got %v", err)
		}
	}
	if _, err := d.draw(t.Context(), ask("pid"), nil); !errors.Is(err, failStuck) {
		t.Errorf("got %v", err)
	}
	close(release)
	waitFor(t, "those that started late end", func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.running == 0 })
	d.limit = patience
	draws(t, d)

	// Closing does not wait for a start either
	d.rest()
	again := make(chan struct{})
	defer close(again)
	d.command = func() *exec.Cmd { <-again; return command() }
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() {
		_, err := d.draw(ctx, ask("pid"), nil)
		result <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	d.close()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

func TestProgramThatChanged(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	command := d.command
	d.command = func() *exec.Cmd {
		cmd := command()
		cmd.Env[0] = render.Env + "=another version"
		return cmd
	}
	if _, err := d.draw(t.Context(), ask(render.KindImage), nil); !errors.Is(err, failVersion) {
		t.Errorf("got %v", err)
	}
	d.command = func() *exec.Cmd { return newCommand(filepath.Join(t.TempDir(), "gone"), "") }
	if _, err := d.draw(t.Context(), ask(render.KindImage), nil); !errors.Is(err, failStart) {
		t.Errorf("got %v", err)
	}
	d.command = command
	draws(t, d)
}

// What the process writes is not to be trusted either.
func TestNonsense(t *testing.T) {
	t.Parallel()
	d := newDrawer(t)
	d.grace = 50 * time.Millisecond
	command := d.command
	for _, script := range []string{"printf '\\377\\377\\377\\377'; sleep 100", "head -c 100000 /dev/urandom", "exit 0"} {
		d.rest()
		d.command = func() *exec.Cmd { return exec.Command("/bin/sh", "-c", script) }
		if _, err := d.draw(t.Context(), ask(render.KindImage), nil); !errors.Is(err, render.Halfway) {
			t.Errorf("%s: got %v", script, err)
		}
		d.command = command
		draws(t, d)
	}
}

// The environment of the user may have secrets, and a file of an image is no
// place to have them near.
func TestEnvironment(t *testing.T) {
	t.Setenv("SECRET", "x")
	cmd := newCommand("/usr/bin/env", "/home/me")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(out), "\n"); n != 2 || !strings.Contains(string(out), "HOME=/home/me\n") {
		t.Errorf("got %q", out)
	}
}

func TestFatalLine(t *testing.T) {
	t.Parallel()
	var f fatalLine
	for _, s := range []string{"panic: the text", " of a document\n", "fatal err", "or: out of memory\nfatal error: second\n", strings.Repeat("x", 1000)} {
		if n, err := io.WriteString(&f, s); n != len(s) || err != nil {
			t.Fatal(n, err)
		}
	}
	if f.String() != "fatal error: out of memory" {
		t.Errorf("got %q", f.String())
	}
}
