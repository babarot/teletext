package run

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/xdg"
)

var sh = xdg.Env{"PATH=/usr/bin:/bin"}

func script(s string) Cmd { return Cmd{Name: "sh", Args: []string{"-c", s}, Env: sh} }

func TestOutput(t *testing.T) {
	t.Parallel()
	c := script(`cat; echo "$A $PWD"`)
	c.Env = xdg.Env{"PATH=/usr/bin:/bin", "A=1", "A=2"}
	c.Stdin = strings.NewReader("in\n")
	c.Dir = "/usr"
	out, err := Output(t.Context(), c)
	if want := "in\n2 /usr\n"; string(out) != want || err != nil {
		t.Errorf("got %q, %v; want %q", out, err, want)
	}
}

// The environment of this process must not reach the program, not even when
// the one given is empty.
func TestOutputEnvIsOnlyTheOneGiven(t *testing.T) {
	t.Setenv("TELETEXT_TEST_LEAK", "1")
	out, err := Output(t.Context(), Cmd{Name: "/usr/bin/env"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "TELETEXT_TEST_LEAK") {
		t.Errorf("the program got the environment of this process: %q", out)
	}
}

func TestErrorIsOneLine(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, stderr, want string }{
		{"fatal after a warning", "warning: w\nfatal: bad thing\nhint: h\n", "work: bad thing"},
		{"fatal after an error", "error: e\nfatal: f\n", "work: f"},
		{"an error and a hint", "error: e\nhint: h\n", "work: e"},
		{"no mark", "\n one\ntwo \n\n", "work: two"},
		{"progress", "10%\r20%\rfatal: f\r\n", "work: f"},
		{"nothing", " \n", "work: exit status 3"},
		{"long", "fatal: " + strings.Repeat("é", 400) + "\n", "work: " + strings.Repeat("é", 150) + "…"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := script(`cat >&2; exit 3`)
			c.What = "work"
			c.Stdin = strings.NewReader(tt.stderr)
			_, err := Output(t.Context(), c)
			if err == nil || err.Error() != tt.want {
				t.Errorf("got %v, want %q", err, tt.want)
			}
			if got := Stderr(err); got != tt.stderr {
				t.Errorf("Stderr = %q, want all of %q", got, tt.stderr)
			}
		})
	}
}

// What a program says last is why it ended, so a flood keeps its end.
func TestStderrIsLimited(t *testing.T) {
	t.Parallel()
	c := script(`cat >&2; echo "fatal: the end" >&2; exit 1`)
	c.Stdin = strings.NewReader(strings.Repeat("noise\n", 100_000))
	_, err := Output(t.Context(), c)
	if got := Stderr(err); len(got) > maxStderr+10 || !strings.HasPrefix(got, "[cut] ") {
		t.Errorf("Stderr has %d bytes and starts with %.10q, want at most %d and the mark of a cut", len(got), got, maxStderr)
	}
	if err == nil || err.Error() != "sh: the end" {
		t.Errorf("got %v, want the last line", err)
	}
}

func TestErrorTellsWhyItStopped(t *testing.T) {
	t.Parallel()
	errScope := errors.New("the scope changed")
	for _, tt := range []struct {
		name  string
		limit time.Duration
		ctx   func(context.Context) context.Context
		want  string
		is    []error
	}{
		{"its own limit", 100 * time.Millisecond, func(ctx context.Context) context.Context { return ctx },
			"work: timed out after 100ms", []error{context.DeadlineExceeded}},
		{"canceled", 0, func(ctx context.Context) context.Context {
			ctx, cancel := context.WithCancel(ctx)
			time.AfterFunc(50*time.Millisecond, cancel)
			return ctx
		}, "work: canceled", []error{context.Canceled}},
		{"canceled with a cause", 0, func(ctx context.Context) context.Context {
			ctx, cancel := context.WithCancelCause(ctx)
			time.AfterFunc(50*time.Millisecond, func() { cancel(errScope) })
			return ctx
		}, "work: stopped: the scope changed", []error{errScope, context.Canceled}},
		{"canceled before the start", 0, func(ctx context.Context) context.Context {
			ctx, cancel := context.WithCancelCause(ctx)
			cancel(errScope)
			return ctx
		}, "work: stopped: the scope changed", []error{errScope, context.Canceled}},
	} {
		c := script(`trap 'exit 1' TERM; while :; do sleep 0.01; done`)
		c.What, c.Timeout = "work", tt.limit
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Output(tt.ctx(t.Context()), c)
			if err == nil || err.Error() != tt.want {
				t.Errorf("got %v, want %q", err, tt.want)
			}
			for _, is := range tt.is {
				if !errors.Is(err, is) {
					t.Errorf("%v does not wrap %v", err, is)
				}
			}
		})
	}
}

// patience is how long a stop gets, which takes a second or two when the computer
// is not busy. What is to be stopped goes on for longer by itself.
const patience = 15 * time.Second

// A program gets the chance to clean up, and one that does not take it is
// killed.
func TestStop(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, onTerm string }{
		{"cleans up", `echo cleaned > done; exit 0`},
		{"does not stop", ``},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(t.Context())
			c := script(`trap '` + tt.onTerm + `' TERM; : > ready; while :; do sleep 0.01; done`)
			c.Dir = dir
			var start time.Time
			go func() {
				for t.Context().Err() == nil {
					if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
				start = time.Now()
				cancel()
			}()
			_, err := Output(ctx, c)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("got %v, want a cancel", err)
			}
			if d := time.Since(start); d > patience {
				t.Errorf("took %v to stop", d)
			}
			if tt.onTerm != "" {
				if _, err := os.Stat(filepath.Join(dir, "done")); err != nil {
					t.Errorf("the program could not clean up: %v", err)
				}
			}
		})
	}
}

// A program can leave another behind that keeps its output open. That must
// neither hang the read nor turn a success into a failure.
func TestLeftBehind(t *testing.T) {
	t.Parallel()
	out, err := Output(t.Context(), script(`sleep 20 & echo hi`))
	if string(out) != "hi\n" || err != nil {
		t.Errorf("got %q, %v; want hi", out, err)
	}
}

func TestNoProgram(t *testing.T) {
	t.Parallel()
	_, err := Output(t.Context(), Cmd{Name: "no-such-program", Env: sh})
	if !errors.Is(err, ErrNotFound) || err.Error() != "no-such-program: no-such-program is not installed" {
		t.Errorf("got %v, want a not found error", err)
	}
}

// The first program in PATH that can run is taken, and a name with a slash is
// not looked for.
func TestLookPath(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for name, mode := range map[string]os.FileMode{
		"a/tool": 0o755, "b/tool": 0o755, "a/notes": 0o644, "b/notes": 0o755, "a/folder/x": 0o644,
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	env := xdg.Env{"PATH=" + root + "/missing:" + root + "/a:" + root + "/b"}

	for name, want := range map[string]string{
		"tool": "/a/tool", "notes": "/b/notes", root + "/b/tool": "/b/tool",
	} {
		if got, err := LookPath(env, name); got != root+want || err != nil {
			t.Errorf("LookPath(%q) = %q, %v; want %q", name, got, err, root+want)
		}
	}
	for _, name := range []string{"folder", "absent", "", root + "/a/notes", "a/tool", "./tool"} {
		if got, err := LookPath(env, name); !errors.Is(err, ErrNotFound) {
			t.Errorf("LookPath(%q) = %q, %v; want not found", name, got, err)
		}
	}
}

// Nor may a relative entry reach what the program runs in turn.
func TestRelativePathEntryIsNotPassedOn(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		".:/usr/bin::/bin:bin": "/usr/bin:/bin",
		"/usr/bin":             "/usr/bin",
		".":                    os.DevNull,
	} {
		out, err := Output(t.Context(), Cmd{
			Name: "/bin/sh", Args: []string{"-c", `echo "$PATH"`}, Env: xdg.Env{"PATH=" + path},
		})
		if string(out) != want+"\n" || err != nil {
			t.Errorf("PATH=%q: the program has %q, %v; want %q", path, out, err, want)
		}
	}
}

// A program planted beside a document must not run because PATH
// has a relative entry.
func TestRelativePathEntryRunsNothing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tool"), []byte("#!/bin/sh\necho planted\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	for _, path := range []string{".", "", "./", ":", "bin:."} {
		out, err := Output(t.Context(), Cmd{Name: "tool", Dir: dir, Env: xdg.Env{"PATH=" + path}})
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("PATH=%q: got %q, %v; want not found", path, out, err)
		}
	}
}

// TestStartOutlives runs a process that starts a program for the user and then
// ends with all that is in its group, as when a terminal closes. The program goes
// on, and can still write.
func TestStartOutlives(t *testing.T) {
	t.Parallel()
	if os.Getenv("TELETEXT_TEST_START") != "" { // the process that ends
		c := script(`n=0; while [ ! -e go ] && [ $n -lt 1000 ]; do sleep 0.02; n=$((n+1)); done; echo words >&2; echo words; touch over`)
		c.Dir = os.Getenv("TELETEXT_TEST_START")
		if err := Start(t.Context(), c, 50*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		_ = syscall.Kill(0, syscall.SIGKILL)
		// The signal can take a moment. The test must not go on meanwhile: it
		// would start a program that nobody ends.
		select {}
	}
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := exec.CommandContext(t.Context(), self, "-test.run=^TestStartOutlives$")
	c.Env = []string{"PATH=/usr/bin:/bin", "TELETEXT_TEST_START=" + dir}
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if out, err := c.CombinedOutput(); err == nil || !strings.Contains(err.Error(), "killed") {
		t.Fatalf("the process did not end as it should: %v, %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "over")); err == nil {
			break
		}
		if time.Now().After(until) {
			t.Fatal("the program ended with the process that started it")
		}
	}
}
