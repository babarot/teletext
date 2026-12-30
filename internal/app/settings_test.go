package app

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/flock"
)

// TestProgramSettings changes a setting on the screen, saves it, and starts
// again with it.
func TestProgramSettings(t *testing.T) {
	t.Parallel()
	const mine = "# mine\nodd = 1\n\n[text]\nheadings = \"hashes\" # so\n"
	p := open(t, opening{args: []string{"letter.md"}, files: map[string]string{"letter.md": letter, ".config/teletext/config.toml": mine}})
	p.wants("# Greetings")
	p.types(",")
	p.wants("─ Settings ─", "config.toml has 1 mistake", "• line 2: odd: not a setting")
	p.types("\x1b[<0;60;13M\x1b[<0;60;13m") // a row, which is chosen
	p.wants("tabs.underline", "default row")
	p.types("g" + strings.Repeat("j", 13))
	p.types("l")
	p.wants("1 setting not saved", "‹ plain     ›", "text.headings", "default underline")
	p.types("s")
	p.wants("Saved 1 setting")
	path := filepath.Join(p.home, ".config", "teletext", "config.toml")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(mine, "hashes", "plain", 1); string(src) != want {
		t.Errorf("the file is\n%s\nand not\n%s", src, want)
	}
	p.types("\x1b")
	p.until("the panel is closed", func() bool { return !strings.Contains(p.screen(), "─ Settings ─") })
	p.types("q")
	p.ends(0)

	p = open(t, opening{args: []string{"letter.md"}, home: p.home})
	p.wants("Greetings")
	if strings.Contains(p.screen(), "# Greetings") {
		t.Errorf("it is not as it was saved:\n%s", p.screen())
	}
	p.types("q")
	p.ends(0)
}

// TestProgramEndsWhileSaving ends the program while another one keeps it from
// saving. The terminal is as before at once, and the save gets a while.
func TestProgramEndsWhileSaving(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(p *program){
		"ctrl+c":  func(p *program) { p.types("\x03") },
		"SIGTERM": func(p *program) { _ = p.cmd.Process.Signal(syscall.SIGTERM) },
		"SIGHUP":  func(p *program) { _ = p.cmd.Process.Signal(syscall.SIGHUP) },
	} {
		for _, frees := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				p := open(t, opening{args: []string{"letter.md"}, files: map[string]string{"letter.md": letter, ".local/state/teletext/x": ""}})
				p.wants("Greetings")
				free, err := flock.Lock(t.Context(), filepath.Join(p.home, ".local", "state", "teletext", "config.lock"), time.Minute)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { free() }()
				p.types("<,s")
				p.wants("Saving…")
				end(p)
				p.until("the terminal has its modes back", func() bool { return len(p.modesLeft()) == 0 })
				path := filepath.Join(p.home, ".config", "teletext", "config.toml")
				if _, err := os.Stat(path); err == nil {
					t.Error("it is saved already")
				}
				if !frees {
					p.ends(1)
					if s := p.written(); !strings.Contains(s, "the settings may not be saved") {
						t.Errorf("it is not told: %q", last(s, 300))
					}
					return
				}
				free()
				free = func() {}
				p.ends(0)
				if src, err := os.ReadFile(path); err != nil || !strings.Contains(string(src), "width = 80") {
					t.Errorf("it is not saved: %q, %v", src, err)
				}
			})
		}
	}
}

// TestProgramEditsSettings makes the config file for an editor, and has what is
// written there be on the screen at once.
func TestProgramEditsSettings(t *testing.T) {
	t.Parallel()
	p := open(t, opening{
		args: []string{"letter.md"}, files: map[string]string{"letter.md": letter},
		editor: "echo \"$1 $2\" >> opened\ncat \"$2\" > found\necho " + begun + "; read a\n" +
			"printf 'text.headings = \"hashes\"\\ntext.widht = 1\\n' > \"$2\"\n",
	})
	path := filepath.Join(p.home, ".config", "teletext", "config.toml")
	p.wants("Greetings")
	p.types(",")
	p.wants("e edit file")
	p.types("e")
	p.wants(begun)
	p.types("\n")
	p.wants("─ Settings ─", "# Greetings", "• line 2: text.widht")
	p.until("keys count again", func() bool {
		p.types("e")
		time.Sleep(100 * time.Millisecond)
		return strings.Count(p.written(), begun) == 2
	})
	p.types("\n")
	p.until("the panel is closed", func() bool { // what is typed too soon is for the editor
		p.types("\x1b")
		time.Sleep(100 * time.Millisecond)
		return strings.Contains(p.screen(), "Greetings") && !strings.Contains(p.screen(), "─ Settings ─")
	})
	p.types("q")
	p.ends(0)
	b, err := os.ReadFile(filepath.Join(p.home, "opened"))
	if want := "+1 " + path + "\n+2 " + path + "\n"; err != nil || string(b) != want {
		t.Errorf("opened are\n%s, %v, and not\n%s", b, err, want)
	}
}

// TestProgramCannotEditSettings tells why, and makes nothing.
func TestProgramCannotEditSettings(t *testing.T) {
	t.Parallel()
	p := open(t, opening{args: []string{"letter.md"}, files: map[string]string{"letter.md": letter, ".config": "a file"}, editor: "echo " + begun + "\n"})
	p.wants("Greetings")
	p.types(",e")
	p.wants("Cannot edit config.toml: not a directory")
	if strings.Contains(p.written(), begun) {
		t.Error("the editor is open")
	}
	p.types("q")
	p.types("q")
	p.ends(0)
}
