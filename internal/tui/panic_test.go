package tui

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/text"
)

const panicEnv = "TELETEXT_TEST_PANIC"

// TestPanicGivesTheTerminalBack runs this test once more in a terminal of its
// own, where the program panics once its screen is there.
func TestPanicGivesTheTerminalBack(t *testing.T) {
	t.Parallel()
	const secret = "the words of a document"
	if path := os.Getenv(panicEnv); path != "" {
		log, err := os.Create(path) //nolint:gosec // the test names it
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = log.Close() }()
		read := func(context.Context) (string, files.Stamp, error) {
			time.Sleep(2 * patience) // until something is on the screen
			panic(secret)
		}
		pictures := newEasel()
		err = Run(t.Context(), Options{
			Sources: []Source{{Name: text.Const("a.md"), Read: read}}, Live: config.NewLive(config.Default()), Colors: &finder{wait: at0},
			Pictures: func(func(render.Request)) Pictures { return pictures },
			Log:      slog.New(slog.NewTextHandler(log, nil)), Env: os.Environ(), Out: os.Stdout,
		})
		if err == nil {
			t.Fatal("Run returned no error")
		}
		if !pictures.closed {
			t.Fatal("the drawing goes on")
		}
		_, _ = io.WriteString(os.Stdout, "RETURNED")
		return
	}
	path := filepath.Join(t.TempDir(), "log")
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPanicGivesTheTerminalBack$") //nolint:gosec // this binary
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", panicEnv+"="+path)
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 100, Rows: 20})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out bytes.Buffer
	_, _ = io.Copy(&out, f) // it ends with an error on Linux
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v:\n%q", err, out.String())
	}
	s := out.String()
	if !strings.Contains(s, "RETURNED") || strings.Contains(s, secret) {
		t.Errorf("it wrote %q", s)
	}
	log, err := os.ReadFile(path) //nolint:gosec // the test names it
	if err != nil {
		t.Fatal(err)
	}
	if l := string(log); !strings.Contains(l, "msg=panic what=string") || strings.Contains(l, secret) {
		t.Errorf("the log is %q", l)
	}
	for _, mode := range []string{"1049", "1002", "1004", "2031"} {
		on, off := strings.LastIndex(s, "\x1b[?"+mode+"h"), strings.LastIndex(s, "\x1b[?"+mode+"l")
		if on < 0 || off < on {
			t.Errorf("mode %s is set at %d and reset at %d", mode, on, off)
		}
	}
}
