package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/babarot/teletext/internal/tui"
	"github.com/babarot/teletext/internal/xdg"
)

// TestEditors finds the editor, and has it end in every way.
func TestEditors(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	fakeEditor(t, bin, "vi", "exit ${CODE:-0}")
	fakeEditor(t, bin, "mine", "")
	fakeEditor(t, bin, "stopped", "kill -TERM $$")
	fakeEditor(t, bin, "interrupted", "kill -INT $$")
	fakeEditor(t, bin, "code", "")
	for _, tt := range []struct {
		name, file, wrong string
		env               []string
		ran, args         string
		ends              error
	}{
		{name: "none", wrong: "no editor: set open.editor in config.toml, or $EDITOR"},
		{name: "one that is not there", env: []string{"EDITOR=gone"}, wrong: "gone is not installed"},
		{name: "one that names no program", file: "open.editor = '{file}'\n", wrong: "{file}"},
		{name: "the setting first", file: "open.editor = 'mine -x {file} {line}'\n", env: []string{"VISUAL=vi"}, ran: "mine", args: "[-x][/k/a b.md][7]"},
		{name: "then VISUAL", env: []string{"VISUAL=vi", "EDITOR=mine"}, ran: "vi", args: "[+7][/k/a b.md]"},
		{name: "then EDITOR", env: []string{"EDITOR=vi"}, ran: "vi", args: "[+7][/k/a b.md]"},
		{name: "one that fails", env: []string{"EDITOR=vi", "CODE=3"}, ran: "vi", args: "[+7][/k/a b.md]", ends: tui.Exited(3)},
		{name: "one that is stopped", env: []string{"EDITOR=stopped"}, ran: "stopped", args: "[/k/a b.md]", ends: tui.Exited(143)},
		{name: "one that ends by ctrl+c", env: []string{"EDITOR=interrupted"}, ran: "interrupted", args: "[/k/a b.md]"},
		{name: "one with a window", env: []string{"EDITOR=code"}, ran: "code", args: "[-g][/k/a b.md:7]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			if tt.file != "" {
				write(t, filepath.Join(home, "teletext", "config.toml"), tt.file, 0o600)
			}
			env := append(xdg.Env{"PATH=" + bin + ":/usr/bin:/bin", "XDG_CONFIG_HOME=" + home, "TMPDIR=" + home}, tt.env...)
			lent := &lease{}
			o, err := editors{t.Context(), env, lent, stuckAfter}.Open(t.Context(), "/k/a b.md", 7)
			if tt.wrong != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wrong) {
					t.Errorf("the error is %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if o.Window != nil {
				err = o.Window(t.Context())
			} else {
				if lent.covers(time.Now()) {
					t.Error("it is said to have the terminal before it does")
				}
				err = o.Terminal.Run()
				if !lent.covers(time.Now()) || lent.covers(time.Now().Add(late)) {
					t.Error("it is not known when it ended")
				}
			}
			if err != tt.ends { //nolint:errorlint // it is that very one
				t.Errorf("it ended with %v, want %v", err, tt.ends)
			}
			if args, _ := os.ReadFile(filepath.Join(bin, tt.ran+".args")); string(args) != tt.args {
				t.Errorf("it got %s, want %s", args, tt.args)
			}
		})
	}
}

// TestEditorOfAnotherConfig has a file that --config names not choose what runs.
func TestEditorOfAnotherConfig(t *testing.T) {
	t.Parallel()
	p := open(t, opening{args: []string{"--config", "their.toml", "letter.md"}, editor: "echo mine > ran\n", files: map[string]string{
		"letter.md": letter, "their.toml": "open.editor = 'echo theirs > ran; true {file}'\n",
	}})
	p.wants("Good morning.")
	p.types("e")
	p.wants("No changes")
	p.hears("No changes")
	if b, _ := os.ReadFile(filepath.Join(p.home, "ran")); string(b) != "mine\n" {
		t.Errorf("%q ran", b)
	}
	p.types("q")
	p.ends(0)
}

// TestUntilSignal ends by an interrupt, but not by one that is for an editor.
func TestUntilSignal(t *testing.T) { // not beside others, whom it would interrupt
	lent := &lease{}
	ctx, stop := untilSignal(context.Background(), lent)
	defer stop()
	interrupt := func() {
		if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
	}
	lent.begin()
	interrupt()
	time.Sleep(50 * time.Millisecond)
	lent.end()
	interrupt()
	time.Sleep(50 * time.Millisecond)
	if ctx.Err() != nil {
		t.Fatal("it ended by what was for the editor")
	}
	time.Sleep(late)
	interrupt()
	select {
	case <-ctx.Done():
	case <-time.After(stuckAfter):
		t.Error("it does not end")
	}
}

// TestFileOfALink opens the very file that is read: with a link before it, ".."
// does not lead to where it seems.
func TestFileOfALink(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "far/a.md", "The far one.\n")
	put(t, dir, "a.md", "The near one.\n")
	put(t, dir, "far/a.png", "far")
	put(t, dir, "a.png", "near")
	if err := os.Mkdir(filepath.Join(dir, "far", "in"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("far/in", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	for _, path := range []string{"link/../a.md", dir + "/link/../a.md"} {
		shown, err := sources(t.Context(), []document{{path: path}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(shown[0].File)
		if !filepath.IsAbs(shown[0].File) || string(b) != "The far one.\n" {
			t.Errorf("%s is %s: %q, %v", path, shown[0].File, b, err)
		}
		// So do its images. Whoever opens them puts their path after Dir
		if b, err := os.ReadFile(filepath.Join(shown[0].Dir, "a.png")); !filepath.IsAbs(shown[0].Dir) || string(b) != "far" {
			t.Errorf("the images of %s are in %s: %q, %v", path, shown[0].Dir, b, err)
		}
	}
}

// hears waits until keys count again after an editor, which takes a moment: one
// has a message go away.
func (p *program) hears(message string) {
	p.t.Helper()
	p.until("a key counts", func() bool {
		p.types("j")
		time.Sleep(20 * time.Millisecond)
		return !strings.Contains(p.screen(), message)
	})
}

// TestDirOfALink has the directory be called what the user calls it, where that
// leads to the same place.
func TestDirOfALink(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "far/a.md", "Words.\n")
	if err := os.Symlink("far", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	shown, err := sources(t.Context(), []document{{path: dir + "/link/a.md"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "link"); shown[0].Dir != want {
		t.Errorf("it is %s, want %s", shown[0].Dir, want)
	}
}

// begun is what an editor of these tests writes first.
const begun = "EDITOR-IS-HERE"

// TestProgramEdit has an editor that is a program of its own. It gets the
// terminal as a shell leaves it, and only what is typed for it.
func TestProgramEdit(t *testing.T) {
	t.Parallel()
	p := open(t, opening{
		images: true, args: []string{"letter.md"}, files: map[string]string{"letter.md": letter + "\n" + flow},
		editor: "echo \"$1\" > line; stty -a | grep -c ' icanon' > cooked\n" +
			"trap 'echo got > interrupt' INT; echo " + begun + "; read a; [ -n \"$a\" ] || read a; echo \"$a\" > typed\n" +
			"{ echo New.; echo; cat \"$2\"; } > new; cat new > \"$2\"; exit 1\n",
	})
	p.until("the diagram is there", func() bool { return p.sent() == 1 })
	p.types("O")
	p.wants("Good evening.")
	// The terminal says so before it hears that it is to be quiet
	p.types("e\x1b[?997;2n\x1b[I")
	p.wants(begun)
	p.types("\x03")
	p.until("the editor was interrupted", func() bool {
		_, err := os.Stat(filepath.Join(p.home, "interrupt"))
		return err == nil
	})
	if err := pty.Setsize(p.pty, &pty.Winsize{Cols: 60, Rows: 30}); err != nil {
		t.Fatal(err)
	}
	p.types("typed\n")
	p.wants("Editor exited with 1. Changes loaded (lines 1-2)", "New.", "Good evening.")
	p.until("the diagram is there again", func() bool { return p.sent() == 2 })
	for name, want := range map[string]string{"line": "+1\n", "cooked": "1\n", "typed": "typed\n"} {
		if b, _ := os.ReadFile(filepath.Join(p.home, name)); string(b) != want {
			t.Errorf("%s is %q, want %q", name, b, want)
		}
	}

	before, after, _ := strings.Cut(p.written(), begun)
	left := map[string]bool{}
	for _, m := range modes.FindAllStringSubmatch(before, -1) {
		for mode := range strings.SplitSeq(m[1], ";") {
			left[mode] = m[2] == "h"
		}
	}
	for _, mode := range []string{"1049", "1002", "1006", "1004", "2031", "2004"} {
		if left[mode] {
			t.Errorf("the editor has mode %s on", mode)
		}
		if mode != "2004" && !strings.Contains(after, "\x1b[?"+mode+"h") {
			t.Errorf("mode %s is not on again", mode)
		}
	}
	if strings.LastIndex(before, "a=d") < strings.LastIndex(before, "a=T") {
		t.Error("the image is left on the screen of the editor")
	}
	p.hears("Editor exited")
	p.types("q")
	p.ends(0)
	p.dropped()
	if s := p.log(); strings.Contains(s, "Good") || strings.Contains(s, "New.") {
		t.Errorf("the text is in the log:\n%s", s)
	}
}

// TestProgramEditorKilled has an editor be killed while it has the terminal send
// every key as it is.
func TestProgramEditorKilled(t *testing.T) {
	t.Parallel()
	p := open(t, opening{args: []string{"letter.md"}, files: map[string]string{"letter.md": letter}, editor: "stty raw -echo; kill -KILL $$\n"})
	p.wants("Good morning.")
	p.types("e")
	p.wants("Editor exited with 137. No changes")
	p.hears("Editor exited")
	p.types("q")
	p.ends(0)
}

// TestProgramEndsWhileEditing ends it from outside at each moment of an editor,
// and with ctrl+c while it is not there yet.
func TestProgramEndsWhileEditing(t *testing.T) {
	t.Parallel()
	const asked = "\x1b[?2031$p"
	for _, tt := range []struct {
		name  string
		late  time.Duration
		until func(p *program) // the moment
	}{
		{"it waits for the terminal", time.Hour, func(p *program) {}},
		{"it gives the terminal a rest", 400 * time.Millisecond, func(p *program) { time.Sleep(800 * time.Millisecond) }},
		{"it gave up", time.Hour, func(p *program) { p.wants("Cannot open the editor: the terminal does not answer") }},
		{"it is as before again", time.Hour, func(p *program) {
			p.until("the mouse counts", func() bool {
				_, after, _ := strings.Cut(p.written(), asked)
				return strings.Contains(after, "\x1b[?1002h") && strings.Contains(after, "\x1b[?2031h")
			})
		}},
		{"the editor is open", 0, func(p *program) { p.wants(begun) }},
	} {
		for _, how := range []string{"ctrl+c", "terminate", "hangup"} {
			if tt.late == 0 && how == "ctrl+c" {
				continue // that is for the editor
			}
			t.Run(fmt.Sprint(tt.name, ", ", how), func(t *testing.T) {
				t.Parallel()
				p := open(t, opening{args: []string{"letter.md"}, files: map[string]string{"letter.md": letter}, late: tt.late,
					editor: "trap 'echo kept > kept; exit 1' HUP; echo " + begun + "; while :; do sleep 0.05; done\n"})
				p.wants("Good morning.")
				p.types("e")
				p.until("the terminal is asked", func() bool { return strings.Contains(p.written(), asked) })
				tt.until(p)
				if tt.late > 0 && strings.Contains(p.written(), begun) {
					t.Fatal("the editor is open already")
				}
				switch how {
				case "ctrl+c":
					p.types("\x03")
				case "terminate":
					_ = p.cmd.Process.Signal(syscall.SIGTERM)
				case "hangup":
					_ = p.cmd.Process.Signal(syscall.SIGHUP)
				}
				p.ends(0)
				_, err := os.Stat(filepath.Join(p.home, "kept"))
				if (err == nil) != (tt.late == 0) {
					t.Errorf("whether the editor kept its text: %v", err)
				}
			})
		}
	}
}
