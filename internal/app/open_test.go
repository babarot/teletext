package app

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// folder is a directory for sockets: that of a test can be too long for one.
func folder(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "tt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// asks runs teletext open in a process of its own, in dir.
func asks(t *testing.T, dir, socket, file string) (code int, says string) {
	t.Helper()
	path, err := build()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path, "open", "--socket", socket, file) //nolint:gosec // it was just built
	cmd.Dir = dir
	cmd.Env = []string{"HOME=/nonexistent"}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	stuck := time.AfterFunc(stuckAfter, func() { _ = cmd.Process.Kill() })
	defer stuck.Stop()
	if err := cmd.Run(); err != nil && cmd.ProcessState == nil {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), out.String()
}

// opens is asks for what is to be taken.
func opens(t *testing.T, dir, socket, file string) {
	t.Helper()
	if code, says := asks(t, dir, socket, file); code != 0 || says != "" {
		t.Errorf("open %s ends with %d and says %q", file, code, says)
	}
}

func lines(name string, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", name)
	for i := range n {
		fmt.Fprintf(&b, "%s line %03d\n\n", name, i+1)
	}
	return b.String()
}

// rows are those of the text, without the tabs and what there is to say.
func (p *program) rows() string {
	all := strings.Split(p.screen(), "\n")
	return strings.Join(all[1:len(all)-3], "\n")
}

// down goes some rows down from the start of what lines wrote, past its title. It
// gives the rows of the text once each is the one that is there after the last
// key: until then the screen can be that of a key before, or half drawn.
func (p *program) down(name string, by int) string {
	p.t.Helper()
	const title = 5 // rows, with the line below it, and the blank ones before and after
	p.types(strings.Repeat("j", by))
	p.until(fmt.Sprintf("%s has moved by %d", name, by), func() bool {
		for i, row := range strings.Split(p.rows(), "\n")[1:] { // the first is above the text
			want := ""
			if n := by + i - title; n%2 == 0 {
				want = fmt.Sprintf("%s line %03d", name, n/2+1)
			}
			if strings.TrimSpace(row) != want {
				return false
			}
		}
		return true
	})
	return p.rows()
}

// TestProgramAsked has a file come to the front, and what was read of each stay.
func TestProgramAsked(t *testing.T) {
	t.Parallel()
	at := filepath.Join(folder(t), "s")
	p := open(t, opening{args: []string{"--socket", at, "one.md", "two.md"}, files: map[string]string{
		"one.md": lines("One", 200) + "## Far\n\n" + lines("More", 60), "two.md": lines("Two", 200), "in/new.md": lines("New", 3),
		".config/teletext/config.toml": "scrollbar = \"never\"\n[files]\nopen_in = \"same_tab\"\n",
	}})
	p.wants("One line 001")
	one := p.down("One", 7)
	p.types("\t")
	p.wants("Two line 001")
	two := p.down("Two", 9)

	is := func(what, rows string) {
		t.Helper()
		p.until(what+" is as it was", func() bool { return p.rows() == rows })
	}
	opens(t, p.home, at, "one.md")
	is("the first", one)
	opens(t, p.home, at, "./in/../two.md")
	is("the second", two)
	opens(t, filepath.Join(p.home, "in"), at, "new.md") // from where it is asked for
	p.wants("New line 003", "one.md", "two.md", "new.md")
	opens(t, p.home, at, "one.md#far")
	p.wants("Far", "More line 001")
	p.types("\t")
	is("the second", two)

	// A link leads elsewhere, and .. after it is beside that and not beside the link
	put(t, p.home, "away/deep/x.md", "")
	put(t, p.home, "away/beside.md", "The one that is meant\n")
	put(t, p.home, "beside.md", "Another one\n")
	if err := os.Symlink("away/deep", filepath.Join(p.home, "link")); err != nil {
		t.Fatal(err)
	}
	opens(t, p.home, at, "link/../beside.md")
	p.wants("The one that is meant")
	if code, says := asks(t, p.home, at, "missing/../beside.md"); code != 1 || says != "teletext: File not found: missing/../beside.md\n" {
		t.Errorf("got %d, %q", code, says)
	}

	if code, says := asks(t, p.home, at, "none.md"); code != 1 || says != "teletext: File not found: none.md\n" {
		t.Errorf("got %d, %q", code, says)
	}
	second := open(t, opening{args: []string{"--socket", at, "one.md"}, home: p.home})
	if code := second.code(); code != 1 {
		t.Errorf("a second viewer there ends with %d:\n%s", code, second.screen())
	}
	second.wants("teletext: --socket: a viewer listens at") // which can arrive after the end
	opens(t, p.home, at, "in/new.md")
	p.wants("New line 003")
	p.types("q")
	p.ends(0)
	if log := p.log(); strings.Contains(log, "line 0") {
		t.Errorf("the text is in the log:\n%s", log)
	} else if n := strings.Count(log, "new.md"); n != 1 {
		t.Errorf("that a file was opened is in the log %d times:\n%s", n, log)
	}
}

// TestProgramAskedAfterItsEnd ends a viewer in each way.
func TestProgramAskedAfterItsEnd(t *testing.T) {
	t.Parallel()
	dir := folder(t)
	at := filepath.Join(dir, "s")
	home := t.TempDir()
	start := func() *program {
		p := open(t, opening{args: []string{"--socket", at, "a.md"}, home: home, files: map[string]string{"a.md": "First\n", "b.md": "Second\n"}})
		p.wants("First")
		opens(t, home, at, "b.md")
		p.wants("Second")
		return p
	}
	none := func(how string) {
		t.Helper()
		if code, says := asks(t, home, at, "b.md"); code != 3 || says != "teletext: no viewer listens at "+at+"\n" {
			t.Errorf("after %s: %d, %q", how, code, says)
		}
	}
	put(t, home, "b.md", "Second\n")
	none("nothing")
	for _, how := range []string{"q", "SIGTERM", "SIGKILL", "SIGINT", "SIGHUP", "q"} {
		p := start() // also where the one before left its socket
		switch how {
		case "q":
			p.types("q")
			p.ends(0)
		case "SIGTERM", "SIGINT", "SIGHUP":
			sig := map[string]syscall.Signal{"SIGTERM": syscall.SIGTERM, "SIGINT": syscall.SIGINT, "SIGHUP": syscall.SIGHUP}[how]
			_ = p.cmd.Process.Signal(sig)
			p.ends(0)
		case "SIGKILL":
			_ = p.cmd.Process.Kill()
			p.code()
		}
		none(how)
		if left, err := os.ReadDir(dir); err != nil || len(left) > 0 != (how == "SIGKILL") {
			t.Errorf("after %s there is %v, %v", how, left, err)
		}
	}
}

// TestProgramAskedMeanwhile asks while the user is in the middle of something.
func TestProgramAskedMeanwhile(t *testing.T) {
	t.Parallel()
	at := filepath.Join(folder(t), "s")
	home := t.TempDir()
	for _, name := range []string{"b.md", "c.md", "d.md"} {
		put(t, home, name, "Text of "+name+"\n")
	}
	p := open(t, opening{args: []string{"--socket", at, "a.md"}, home: home, files: map[string]string{"a.md": lines("One", 100)},
		editor: "echo in the editor\nread line\necho done\n"})
	p.wants("One line 001")
	steady := func(what, file string, telling ...string) {
		t.Helper()
		rows := p.rows()
		opens(t, home, at, file)
		p.wants(telling...)
		time.Sleep(300 * time.Millisecond)
		if now := p.rows(); now != rows {
			t.Errorf("%s: the screen is\n%s\nand was\n%s", what, now, rows)
		}
	}
	p.types("/line")
	p.wants("/ line")
	steady("a search", "b.md", "Waiting to open b.md")
	p.types("\x1b")
	p.wants("Text of b.md")

	p.types("\x1b[Z") // to the first
	p.wants("One line 001")
	p.types("o")
	p.wants("Outline")
	steady("a list", "c.md", "Waiting to open c.md")
	steady("a list", "d.md", "Waiting to open 2 files")
	p.types("\x1b")
	p.wants("Text of d.md", "c.md")

	p.types("e")
	p.wants("in the editor")
	screen := p.screen()
	opens(t, home, at, "b.md")
	time.Sleep(300 * time.Millisecond)
	if now := p.screen(); now != screen {
		t.Errorf("the editor has lost the screen:\n%s", now)
	}
	p.types("\r")
	p.wants("Text of b.md")
	p.until("a key counts", func() bool { // the first after an editor were for that
		p.types("<")
		time.Sleep(20 * time.Millisecond)
		return strings.Contains(p.screen(), "Text width")
	})
	p.types("q")
	p.ends(0)
}

// TestProgramAskedOfTwo has two viewers be told apart.
func TestProgramAskedOfTwo(t *testing.T) {
	t.Parallel()
	dir, home := folder(t), t.TempDir()
	texts := map[string]string{"a.md": "Text A\n", "b.md": "Text B\n", "c.md": "Text C\n"}
	one := open(t, opening{args: []string{"--socket", filepath.Join(dir, "1"), "a.md"}, home: home, files: texts})
	two := open(t, opening{args: []string{"--socket", filepath.Join(dir, "2"), "a.md"}, home: home})
	alone := open(t, opening{args: []string{"a.md"}, home: home})
	for _, p := range []*program{one, two, alone} {
		p.wants("Text A")
	}
	opens(t, dir, filepath.Join(dir, "1"), filepath.Join(home, "b.md"))
	one.wants("Text B")
	opens(t, dir, filepath.Join(dir, "2"), filepath.Join(home, "c.md"))
	two.wants("Text C")
	if s := one.screen(); !strings.Contains(s, "Text B") || strings.Contains(s, "c.md") {
		t.Errorf("the first has\n%s", s)
	}
	if s := two.screen(); strings.Contains(s, "b.md") {
		t.Errorf("the second has\n%s", s)
	}
	if s := alone.screen(); !strings.Contains(s, "Text A") || strings.Contains(s, "b.md") {
		t.Errorf("the one that does not listen has\n%s", s)
	}
	if all, err := os.ReadDir(dir); err != nil || len(all) != 4 { // each with its lock
		t.Errorf("there are %v, %v", all, err)
	}
	for _, p := range []*program{one, two, alone} {
		p.types("q")
		p.ends(0)
	}
}

// TestOpenAnswers prints what a viewer says, without what a terminal would do.
func TestOpenAnswers(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	l, err := net.Listen("unix", at)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	answer := make(chan string, 1)
	go func() {
		for {
			c, err := l.Accept()
			if errors.Is(err, net.ErrClosed) {
				return
			}
			_, _ = bufio.NewReader(c).ReadString('\n')
			_, _ = io.WriteString(c, <-answer)
			_ = c.Close()
		}
	}()
	for _, tt := range []struct {
		answer string
		code   int
		says   string
	}{
		{`{"version":1}` + "\n", 0, ""},
		{`{"version":1,"refused":"it is \u001b[31mbusy\n"}` + "\n", 1, "teletext: the viewer did not open it: it is \u241b[31mbusy \n"},
		{"", 3, "teletext: the viewer at " + at + " does not answer\n"},
	} {
		answer <- tt.answer
		code, out, says := call("open", "--socket", at, "app.go")
		if code != tt.code || out != "" || strings.Contains(says, "\x1b") || tt.code != 1 && says != tt.says || tt.code == 1 && !strings.HasPrefix(says, "teletext: the viewer did not open it: it is ") {
			t.Errorf("%q: got %d, %q, %q", tt.answer, code, out, says)
		}
	}
}

func TestListenErrors(t *testing.T) {
	t.Parallel()
	dir := folder(t)
	put(t, dir, "file", "")
	for _, tt := range []struct {
		socket string
		code   int
		says   string
	}{
		{"", 2, "teletext: --socket: no path is given"},
		{"file", 1, "teletext: --socket: file is there, and is not a socket"},
		{"no/s", 1, "teletext: --socket: cannot listen at no/s: no such file or directory"},
	} {
		p := open(t, opening{args: []string{"--socket", tt.socket, "a.md"}, home: dir, files: map[string]string{"a.md": "a\n"}})
		if code := p.code(); code != tt.code {
			t.Errorf("%q ends with %d", tt.socket, code)
		}
		p.wants(tt.says)
	}
}

// TestOpenHungDisk gives up a file whose disk does not answer, and asks nobody to
// open it.
func TestOpenHungDisk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		err := askToOpen(t.Context(), "/nowhere", "a.md", func(string) found {
			time.Sleep(time.Hour)
			return found{}
		})
		if _, ok := errors.AsType[failure](err); !ok || err.Error() != "the disk does not answer" {
			t.Errorf("got %T, %v", err, err)
		}
		if took := time.Since(began); took != askTime {
			t.Errorf("it took %v", took)
		}
		time.Sleep(time.Hour)
	})
}
