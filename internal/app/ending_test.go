package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/term"
)

// imageCheck ends what is asked about images at the start.
const imageCheck = "\x1b[14t"

// unread is what the terminal still has for whoever reads next.
func (p *program) unread() string {
	p.t.Helper()
	if _, err := term.MakeRaw(p.fd); err != nil {
		p.t.Fatal(err)
	}
	if err := syscall.SetNonblock(int(p.fd), true); err != nil { //nolint:gosec // it is small
		p.t.Fatal(err)
	}
	b := make([]byte, 4096)
	n, err := syscall.Read(int(p.fd), b) //nolint:gosec // it is small
	if err != nil && err != syscall.EAGAIN {
		p.t.Fatal(err)
	}
	return string(b[:max(n, 0)])
}

func (p *program) has(file string) bool {
	_, err := os.Stat(filepath.Join(p.home, file))
	return err == nil
}

// TestEndsEarly ends teletext while the terminal is still to answer what it was
// asked at the start. The shell would get the answer as if it was typed.
func TestEndsEarly(t *testing.T) {
	const slow = 40 * time.Millisecond
	for _, tt := range []struct {
		name string
		ends func(p *program, pid int)
	}{
		{"q", func(p *program, _ int) { p.types("q") }},
		{"q and more", func(p *program, _ int) { p.types("qej\x03") }},
		{"SIGTERM", func(_ *program, pid int) { _ = syscall.Kill(pid, syscall.SIGTERM) }},
		{"SIGINT", func(_ *program, pid int) { _ = syscall.Kill(pid, syscall.SIGINT) }},
		{"q and SIGTERM", func(p *program, pid int) {
			p.types("q")
			time.Sleep(slow / 4)
			_ = syscall.Kill(pid, syscall.SIGTERM)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for range 3 {
				p := open(t, opening{args: []string{"a.md"}, files: map[string]string{"a.md": "# A\n"}, slow: slow, shell: true, editor: "echo >\"$HOME/edited\"\n"})
				p.until("it asks about images", func() bool { return strings.Contains(p.written(), imageCheck) })
				b, err := os.ReadFile(filepath.Join(p.home, "pid"))
				if err != nil {
					t.Fatal(err)
				}
				pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
				if err != nil {
					t.Fatal(err)
				}
				tt.ends(p, pid)
				p.until("it ended", func() bool { return p.has("over") })
				time.Sleep(3 * slow) // what comes late
				if s := p.unread(); s != "" {
					t.Errorf("the shell gets %q", s)
				}
				if p.has("edited") {
					t.Error("the editor was opened")
				}
				// To see that there is anything to be seen
				p.types("left")
				p.until("what is left is seen", func() bool { return p.unread() == "left" })
			}
		})
	}
}

// TestEditsEarly opens the editor then, which would take the answer for keys.
func TestEditsEarly(t *testing.T) {
	for range 3 {
		p := open(t, opening{args: []string{"a.md"}, files: map[string]string{"a.md": "Greetings\n"}, slow: 40 * time.Millisecond,
			editor: "stty raw -echo min 0 time 3\ndd bs=1000 count=1 of=\"$HOME/got\" 2>/dev/null\necho >\"$HOME/edited\"\n"})
		p.wants("Greetings")
		p.types("e")
		p.until("the editor ended", func() bool { return p.has("edited") })
		if b, err := os.ReadFile(filepath.Join(p.home, "got")); err != nil || len(b) > 0 {
			t.Errorf("the editor gets %q, %v", b, err)
		}
		time.Sleep(300 * time.Millisecond) // keys are for the editor a while longer
		p.types("q")
		if code := p.code(); code != 0 {
			t.Errorf("ended with %d", code)
		}
	}
}
