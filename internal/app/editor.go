package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/editor"
	"github.com/babarot/teletext/internal/run"
	"github.com/babarot/teletext/internal/tui"
	"github.com/babarot/teletext/internal/xdg"
)

// opened is how long a browser, or an editor with a window of its own, gets to
// fail before it counts as open.
const opened = 500 * time.Millisecond

// ownOpen are the commands of the user's own config file, also when --config
// names another: whoever wrote that must not choose what runs.
func ownOpen(env xdg.Env) config.Open {
	dir, err := xdg.ConfigDir(env)
	if err != nil {
		return config.Open{}
	}
	return config.Load(filepath.Join(dir, config.FileName)).Settings.Open
}

// editorFor is the command that opens the file at a full path, if its program is
// there. What the shell has still to fill in is left to it.
func editorFor(env xdg.Env, s editor.Sources, path string, line int) (editor.Command, error) {
	c, err := editor.For(s, path, line)
	if err != nil {
		return editor.Command{}, err
	}
	if _, err := run.LookPath(env, c.Program); err != nil && !strings.ContainsAny(c.Program, "$`~") {
		return editor.Command{}, fmt.Errorf("%s is not installed", c.Program)
	}
	return c, nil
}

// shell is what runs the command in dir, or where this process is when that is
// empty.
func shell(env xdg.Env, c editor.Command, dir string) run.Cmd {
	return run.Cmd{Name: "/bin/sh", Args: c.Args(), Dir: dir, Env: append(append(xdg.Env{}, env...), c.Vars[:]...), What: c.Program}
}

// editors open files from the screen.
type editors struct {
	ctx  context.Context // of the program: an editor goes on after Open
	env  xdg.Env
	lent *lease
	// opened is the time of the constant, but for tests.
	opened time.Duration
}

// Open makes ready to open a file. The settings are read each time, so that a
// change of them counts at once.
func (e editors) Open(_ context.Context, path string, line int) (tui.Opening, error) {
	c, err := editorFor(e.env, editor.Sources{Setting: ownOpen(e.env).Editor, Visual: e.env.Get("VISUAL"), Editor: e.env.Get("EDITOR")}, path, line)
	if err != nil {
		return tui.Opening{}, err
	}
	cmd := shell(e.env, c, "")
	if c.Window {
		return tui.Opening{Window: func(ctx context.Context) error { return run.Start(ctx, cmd, e.opened) }}, nil
	}
	return tui.Opening{Terminal: &lentTerminal{Terminal: run.InTerminal(e.ctx, cmd), lent: e.lent}}, nil
}

// lentTerminal is an editor in the terminal that the screen is on.
type lentTerminal struct {
	*run.Terminal
	lent *lease
	in   *os.File
}

func (l *lentTerminal) SetStdin(r io.Reader) {
	l.in, _ = r.(*os.File)
	l.Terminal.SetStdin(r)
}

func (l *lentTerminal) Run() error {
	l.lent.begin()
	defer l.lent.end()
	// An editor that is killed leaves the terminal as it had it, and that would
	// be taken for how it was before the program
	if l.in != nil {
		if was, err := term.GetState(l.in.Fd()); err == nil {
			defer func() { _ = term.Restore(l.in.Fd(), was) }()
		}
	}
	err := l.Terminal.Run()
	if run.Interrupted(err) {
		return nil
	}
	if code, ok := run.Status(err); ok {
		return tui.Exited(code)
	}
	return err
}
