package app

import (
	"bytes"
	"fmt"
	"image/color"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	vt "charm.land/cvt"
	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
)

// stuckAfter is how long the program gets for a thing before it counts as stuck.
// A machine that runs many tests at once can be slow.
const stuckAfter = time.Minute

// build builds teletext once for all tests.
var build = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "teletext-test-*")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "teletext")
	if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", path, "../..").CombinedOutput(); err != nil { //nolint:gosec // a path of its own
		return "", fmt.Errorf("go build: %w\n%s", err, out)
	}
	return path, nil
})

func TestMain(m *testing.M) {
	asRelease()
	asOffline()
	code := m.Run()
	if path, err := build(); err == nil {
		_ = os.RemoveAll(filepath.Dir(path))
	}
	os.Exit(code)
}

// program is teletext, running in a terminal of its own.
type program struct {
	t      testing.TB
	cmd    *exec.Cmd
	pty    *os.File
	tty    *os.File      // the side of the program
	fd     uintptr       // of tty: to ask for it again would have a read of it wait
	before *term.State   // of the terminal
	after  *term.State   // the same, once the program has ended
	read   chan struct{} // closed when there is nothing more to come from tty
	home   string

	mu  sync.Mutex
	emu *vt.Emulator
	out bytes.Buffer // all it wrote
}

// opening is how teletext is started.
type opening struct {
	args  []string
	stdin io.Reader // the terminal, when nil
	files map[string]string
	home  string // that of another run, or a new one
	// images has the terminal say that it is kitty, which shows images.
	images bool
	// sixel has it say that it shows them as Sixel does.
	sixel bool
	// editor is a script that vi runs, or empty.
	editor string
	// late is how long the terminal takes to tell that it is quiet.
	late time.Duration
	// slow is how long all other answers of the terminal take.
	slow time.Duration
	// shell has it run below a shell that goes on after it.
	shell bool
	// colors answers what is asked about them, instead of the emulator.
	colors *colors
	// hub has it be a release of this version, with a site for GitHub.
	hub     *hub
	version string
	// lookups has it be offline, and is the file that tells of what it looks for.
	lookups string
	env     []string // more of it
	w, h    int      // of the terminal, or that of most
}

func open(t testing.TB, o opening) *program {
	t.Helper()
	path, err := build()
	if err != nil {
		t.Fatal(err)
	}
	if o.w == 0 {
		o.w, o.h = 100, 30
	}
	if o.home == "" {
		o.home = t.TempDir()
	}
	for name, content := range o.files {
		put(t, o.home, name, content)
	}
	p := &program{t: t, home: o.home, read: make(chan struct{}), emu: vt.NewEmulator(o.w, o.h)}
	p.emu.SetDefaultBackgroundColor(color.RGBA{0x10, 0x10, 0x10, 0xff})
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	p.pty, p.tty, p.fd = master, slave, slave.Fd()
	if err := pty.Setsize(master, &pty.Winsize{Cols: uint16(o.w), Rows: uint16(o.h)}); err != nil {
		t.Fatal(err)
	}
	if p.before, err = term.GetState(p.fd); err != nil {
		t.Fatal(err)
	}
	p.cmd = exec.Command(path, o.args...) //nolint:gosec // it was just built
	p.cmd.Dir = o.home
	p.cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + o.home, "TERM=xterm-256color", "COLORTERM=truecolor", "LANG=C.UTF-8", "TEA_TRACE=" + filepath.Join(o.home, "trace")}
	p.cmd.Env = append(p.cmd.Env, o.env...)
	if o.hub != nil {
		p.cmd.Path = o.hub.self
		p.cmd.Env = append(p.cmd.Env, releaseEnv+"="+o.version+" "+o.hub.URL, "HTTP_PROXY="+o.hub.proxy, "HTTPS_PROXY="+o.hub.proxy)
	}
	if o.lookups != "" {
		if p.cmd.Path, err = os.Executable(); err != nil {
			t.Fatal(err)
		}
		p.cmd.Env = append(p.cmd.Env, lookupsEnv+"="+o.lookups)
	}
	if o.editor != "" {
		bin := filepath.Join(o.home, "bin")
		put(t, bin, "vi", "#!/bin/sh\n"+o.editor)
		if err := os.Chmod(filepath.Join(bin, "vi"), 0o700); err != nil { //nolint:gosec // it is a program
			t.Fatal(err)
		}
		p.cmd.Env = append(p.cmd.Env, "EDITOR="+filepath.Join(bin, "vi"))
	}
	p.cmd.Stdin, p.cmd.Stdout, p.cmd.Stderr = slave, slave, slave
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 1}
	if o.stdin != nil {
		p.cmd.Stdin = o.stdin
	}
	if o.shell {
		p.cmd.Args = append([]string{"sh", "-c", `sh -c 'echo $$ >"$HOME/pid"; exec "$0" "$@"' "$0" "$@"; echo >"$HOME/over"; exec sleep 60`, p.cmd.Path}, o.args...)
		p.cmd.Path = "/bin/sh"
	}
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var pipes sync.WaitGroup
	pipes.Go(func() { relay(master, p.emu, o.slow) }) // what the terminal answers
	pipes.Go(func() {
		defer close(p.read)
		b := make([]byte, 32<<10)
		for {
			n, err := master.Read(b)
			if o.images && bytes.Contains(b[:n], []byte("a=q")) { // before the answers of the emulator
				id := queryID.FindSubmatch(b[:n])
				_, _ = fmt.Fprintf(master, "\x1b_Gi=%s;OK\x1b\\\x1bP>|kitty(0.40.0)\x1b\\\x1b[6;20;10t", id[1])
			}
			seen := b[:n]
			if quiet := []byte("\x1b[?2031$p"); o.late > 0 && bytes.Contains(seen, quiet) { // the emulator would answer at once
				seen = bytes.ReplaceAll(seen, quiet, nil)
				time.AfterFunc(o.late, func() { _, _ = io.WriteString(master, "\x1b[?2031;2$y") })
			}
			if da1 := []byte("\x1b[c"); o.sixel && bytes.Contains(seen, da1) {
				seen = bytes.ReplaceAll(seen, da1, nil)
				_, _ = io.WriteString(master, strings.Repeat("\x1b[6;20;10t\x1b[?62;4c", bytes.Count(b[:n], da1)))
			}
			if o.colors != nil {
				rest, answer := o.colors.takes(seen)
				seen = []byte(rest)
				_, _ = io.WriteString(master, answer)
			}
			p.mu.Lock()
			_, _ = p.emu.Write(seen)
			p.out.Write(b[:n])
			p.mu.Unlock()
			if err != nil {
				return
			}
		}
	})
	t.Cleanup(func() {
		if p.cmd.ProcessState == nil {
			_ = p.cmd.Process.Kill()
			_ = p.cmd.Wait()
		}
		_ = slave.Close()
		_ = master.Close()
		if in, ok := p.emu.InputPipe().(io.Closer); ok {
			_ = in.Close() // ends the copy of its answers
		}
		pipes.Wait()
	})
	return p
}

// relay writes to a terminal what it reads, each a while after it came.
func relay(to io.Writer, from io.Reader, slow time.Duration) {
	type part struct {
		due time.Time
		b   []byte
	}
	parts := make(chan part, 1000)
	go func() {
		defer close(parts)
		for {
			b := make([]byte, 4096)
			n, err := from.Read(b)
			if err != nil {
				return
			}
			parts <- part{time.Now().Add(slow), b[:n]}
		}
	}()
	for p := range parts {
		time.Sleep(time.Until(p.due))
		_, _ = to.Write(p.b)
	}
}

func (p *program) screen() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.emu.String()
}

func (p *program) written() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.String()
}

// until waits for something to be so.
func (p *program) until(what string, is func() bool) {
	p.t.Helper()
	for end := time.Now().Add(stuckAfter); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			p.t.Fatalf("not so: %s\n%s", what, p.screen())
		}
	}
}

func (p *program) wants(texts ...string) {
	p.t.Helper()
	for _, s := range texts {
		p.until(fmt.Sprintf("%q is on the screen", s), func() bool { return strings.Contains(p.screen(), s) })
	}
}

func (p *program) types(s string) {
	p.t.Helper()
	if _, err := io.WriteString(p.pty, s); err != nil {
		p.t.Fatal(err)
	}
}

// code waits for the program to end by itself, and is how it did. All that it wrote
// is there then: that it has ended does not mean that it was read. Nothing can be
// typed any more.
func (p *program) code() int {
	p.t.Helper()
	stuck := time.AfterFunc(stuckAfter, func() { _ = p.cmd.Process.Kill() })
	defer stuck.Stop()
	_ = p.cmd.Wait()
	var err error
	if p.after, err = term.GetState(p.pty.Fd()); err != nil { // before nobody has it open
		p.t.Fatal(err)
	}
	_ = p.tty.Close()
	select {
	case <-p.read:
	case <-time.After(stuckAfter):
		p.t.Fatalf("something still has the terminal open:\n%s", p.screen())
	}
	return p.cmd.ProcessState.ExitCode()
}

var queryID = regexp.MustCompile(`\x1b_G[^;]*\bi=(\d+)`)

var modes = regexp.MustCompile(`\x1b\[\?([0-9;]+)([hl])`)

// modesLeft tells which modes of the terminal are not as they were before.
func (p *program) modesLeft() []string {
	on := map[string]bool{}
	for _, m := range modes.FindAllStringSubmatch(p.written(), -1) {
		for mode := range strings.SplitSeq(m[1], ";") {
			on[mode] = m[2] == "h"
		}
	}
	const cursor, wrap, altScreen, mouse, focus, lightDark = "25", "7", "1049", "1002", "1004", "2031"
	var wrong []string
	for mode, is := range on {
		if is != (mode == cursor || mode == wrap) { // the two a shell has on
			wrong = append(wrong, fmt.Sprintf("mode %s was left %v", mode, is))
		}
	}
	for _, mode := range []string{cursor, altScreen, mouse, focus, lightDark} {
		if _, ok := on[mode]; !ok {
			wrong = append(wrong, fmt.Sprintf("mode %s was never set", mode))
		}
	}
	return wrong
}

// ends waits for the program to end with a code, and looks at how it left the
// terminal.
func (p *program) ends(code int) {
	p.t.Helper()
	if got := p.code(); got != code {
		p.t.Errorf("it ended with %d, want %d:\n%s", got, code, p.screen())
	}
	if left := p.modesLeft(); len(left) > 0 {
		p.t.Errorf("%q, all that it wrote last: %q", left, last(p.written(), 1500))
	}
	if !reflect.DeepEqual(p.after, p.before) {
		p.t.Errorf("the terminal was %+v and is %+v", p.before, p.after)
	}
}

func last(s string, n int) string { return s[max(0, len(s)-n):] }

func (p *program) log() string {
	p.t.Helper()
	b, err := os.ReadFile(filepath.Join(p.home, ".local", "state", "teletext", "logs", "teletext.log"))
	if err != nil {
		p.t.Fatal(err)
	}
	return string(b)
}

const letter = "# Greetings\n\nGood morning.\n\n## Later\n\n<details><summary>More</summary>\n\nGood evening.\n\n</details>\n"

// TestProgram opens a file, reads in it, changes the settings meanwhile, and
// starts again after the end.
func TestProgram(t *testing.T) {
	t.Parallel()
	p := open(t, opening{args: []string{"letter.md"}, files: map[string]string{"letter.md": letter}})
	p.wants("Greetings", "Good morning.", "▸ More")
	p.types("O")
	p.wants("▾ More", "Good evening.")
	p.types("<")
	p.wants("Text width: 80")
	if err := pty.Setsize(p.pty, &pty.Winsize{Cols: 40, Rows: 20}); err != nil {
		t.Fatal(err)
	}
	p.until("the line is shorter", func() bool { return !strings.Contains(p.screen(), strings.Repeat("━", 40)) })
	put(t, p.home, ".config/teletext/config.toml", "[text]\nheadings = \"hashes\"\n")
	p.wants("# Greetings", "## Later", "Good evening.")
	put(t, p.home, ".config/teletext/config.toml", "[text]\nheadings = 1\n")
	p.wants("config.toml has 1 mistake")
	p.types("q")
	p.ends(0)

	if _, err := os.Stat(filepath.Join(p.home, "trace")); err == nil {
		t.Error("what was drawn is in a file")
	}
	log := p.log()
	for _, s := range []string{`"msg":"start"`, `"msg":"end"`} {
		if !strings.Contains(log, s) {
			t.Errorf("no %s in the log:\n%s", s, log)
		}
	}
	for _, s := range []string{"Greetings", "Good", "More"} {
		if strings.Contains(log, s) {
			t.Errorf("%q is in the log:\n%s", s, log)
		}
	}

	p = open(t, opening{args: []string{"letter.md#later"}, home: p.home})
	p.wants("Later", "▾ More", "config.toml has 1 mistake") // it starts all the same, and what was unfolded is
	p.types("q")
	p.ends(0)
}

func TestProgramFlags(t *testing.T) {
	t.Parallel()
	p := open(t, opening{args: []string{"-t", "github-light", "-w", "30", "letter.md", "other.md"}, files: map[string]string{
		"letter.md": strings.Repeat("word ", 20), ".config/teletext/config.toml": "[theme]\nmode = \"dark\"\n",
	}})
	p.wants("word", "other.md")
	if s := p.screen(); strings.Contains(s, strings.Repeat("word ", 7)) {
		t.Errorf("the text is wider than 30 columns:\n%s", s)
	}
	if !strings.Contains(p.written(), "48;2;255;255;255") {
		t.Error("the screen is not white")
	}
	p.types("\x03")
	p.ends(0)
}

// TestProgramStdin reads what is piped in, and the keys from the terminal.
func TestProgramStdin(t *testing.T) {
	t.Parallel()
	r, w := io.Pipe()
	p := open(t, opening{stdin: r})
	if _, err := io.WriteString(w, letter); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if p.written() != "" {
		t.Errorf("it drew before all was read: %q", p.written())
	}
	_ = w.Close()
	p.wants("Greetings", "▸ More")
	p.types("O")
	p.wants("Good evening.")
	p.types("q")
	p.ends(0)

	p = open(t, opening{stdin: strings.NewReader("piped\n"), args: []string{"-"}})
	p.wants("piped")
	p.types("q")
	p.ends(0)
}

// TestProgramPipe opens a pipe that has a name, as <(command) gives one.
func TestProgramPipe(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	path := filepath.Join(home, "pipe")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	p := open(t, opening{args: []string{"pipe"}, home: home})
	p.wants("Loading…")
	if err := os.WriteFile(path, []byte(letter), 0o600); err != nil {
		t.Fatal(err)
	}
	p.wants("Greetings")
	p.types("q")
	p.ends(0)

	// Nobody writes to this one, and it ends all the same
	p = open(t, opening{args: []string{"pipe"}, home: home})
	p.wants("Loading…")
	p.types("q")
	p.ends(0)
}

// TestProgramReload has the file be written, replaced and taken away by others.
func TestProgramReload(t *testing.T) {
	t.Parallel()
	p := open(t, opening{args: []string{"letter.md"}, files: map[string]string{"letter.md": letter}})
	p.wants("Good morning.")
	p.types("O")
	p.wants("Good evening.")
	put(t, p.home, "letter.md", "A line.\n\n"+letter)
	p.wants("A line.", "Good evening.", "File changed, reloaded (lines 1-2)")
	// As an editor saves it
	path := filepath.Join(p.home, "letter.md")
	if err := os.Rename(put(t, p.home, "new", strings.Replace(letter, "morning", "day", 1)), path); err != nil {
		t.Fatal(err)
	}
	p.wants("Good day.", "Good evening.")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	p.until("it is known to be gone", func() bool { return strings.Contains(p.log(), "no such file") })
	p.wants("File deleted", "Good day.", "Good evening.")
	// Nobody writes to it, and what is there now is not waited for
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	p.until("it is known to be a pipe", func() bool { return strings.Contains(p.log(), "not a regular file") })
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	put(t, p.home, "letter.md", letter)
	p.wants("Good morning.", "Good evening.")
	p.types("q")
	p.ends(0)
	if log := p.log(); strings.Contains(log, "Good") {
		t.Errorf("the text is in the log:\n%s", log)
	}
}

// TestProgramTabs has three files open, goes from one to another, and has one of
// them written meanwhile. The next start has all of them again.
func TestProgramTabs(t *testing.T) {
	t.Parallel()
	o := opening{args: []string{"letter.md", "two.md", "d/letter.md"}, files: map[string]string{
		"letter.md": letter, "two.md": "The second.\n", "d/letter.md": "The third.\n",
	}}
	p := open(t, o)
	home := filepath.Base(p.home)
	row := func() string { return strings.SplitN(p.screen(), "\n", 2)[0] }
	p.wants("Good morning.", "  two.md  ", "  d/letter.md", home+"/letter.md")
	p.types("O\t")
	p.wants("The second.")
	p.types(fmt.Sprintf("\x1b[<0;%d;1M\x1b[<0;%[1]d;1m", strings.Index(row(), "d/letter.md")+3))
	p.wants("The third.")
	put(t, p.home, "letter.md", "A line.\n\n"+letter)
	p.types("\t") // before it can have been noticed
	p.wants("A line.", "Good evening.", "File changed, reloaded (lines 1-2)")
	p.types("s")
	p.wants("Tabs sorted by name")
	p.types("x")
	p.until("it is closed", func() bool { return !strings.Contains(row(), home+"/letter.md") })
	p.types("q")
	p.ends(0)

	p = open(t, opening{args: o.args, home: p.home})
	p.wants("A line.", "  two.md  ", "  d/letter.md", home+"/letter.md")
	p.types("q")
	p.ends(0)
}

// TestProgramFiles opens files that were not given, from the list and the tree.
func TestProgramFiles(t *testing.T) {
	home := t.TempDir()
	pipe := filepath.Join(home, "pipe.md")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	p := open(t, opening{args: []string{"a.md"}, home: home, files: map[string]string{
		"a.md": "# The start\n", "b.md": "# Beside\n", "swap.md": "# Swapped\n", "sub/c.md": "# Below\n", "a.txt": "",
	}})
	p.wants("The start")
	p.types("P")
	p.wants("Not open", "Beside", "Swapped")
	if s := p.screen(); strings.Contains(s, "pipe.md") || strings.Contains(s, "a.txt") {
		t.Errorf("these are no files to read:\n%s", s)
	}
	p.types("\x1b[200~be\nsi\x1b[201~")
	p.wants("be si", "No matches")
	p.types("\x7f\x7f\x7f")
	p.wants("1/3", "/ be ")
	p.until("the cursor is where one writes", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		at := p.emu.CursorPosition()
		return at.X == 12 && strings.Contains(strings.Split(p.emu.String(), "\n")[at.Y], "│  / be ")
	})
	p.types("s\r")
	p.wants("b.md", "≡   Files 2")
	p.until("the list is gone", func() bool { return !strings.Contains(p.screen(), "Not open") })
	p.wants("Beside")

	// A pipe has come to where a file was. To open it would take what is in it
	p.types("P")
	p.wants("swap.md")
	swap := filepath.Join(home, "swap.md")
	if err := os.Remove(swap); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(swap, 0o600); err != nil {
		t.Fatal(err)
	}
	wrote := make(chan error, 1)
	go func() {
		f, err := os.OpenFile(swap, os.O_WRONLY, 0)
		if err == nil {
			err = f.Close()
		}
		wrote <- err
	}()
	p.types("/swap\r")
	p.wants("it is not a regular file")
	select {
	case err := <-wrote:
		t.Errorf("the pipe was opened: %v", err)
	default:
	}
	f, err := os.OpenFile(swap, os.O_RDONLY|syscall.O_NONBLOCK, 0) // lets the writer go
	if err != nil {
		t.Fatal(err)
	}
	if err := <-wrote; err != nil {
		t.Error(err)
	}
	_ = f.Close()

	p.types("f")
	p.wants("sub/")
	p.types("kkkkkkl")
	p.wants("c.md")
	p.types("j\r")
	p.wants("Below", "≡   Files 4")
	p.types("q")
	p.ends(0)
	if s := p.log(); strings.Contains(s, "Beside") || strings.Contains(s, "be si") {
		t.Errorf("the log has what was read or looked for:\n%s", s)
	}
}

// TestProgramTurns has the terminal turn light and dark again, and looks at every
// cell below the tabs.
func TestProgramTurns(t *testing.T) {
	t.Parallel()
	p := open(t, opening{args: []string{"letter.md"}, files: map[string]string{
		"letter.md": letter, ".config/teletext/config.toml": "[theme]\ndark = \"github-dark\"\nlight = \"github-light\"\n",
	}})
	filled := func(want color.RGBA) func() bool {
		return func() bool {
			p.mu.Lock()
			defer p.mu.Unlock()
			for y := 1; y < p.emu.Height(); y++ { // the first row has the chosen tab
				for x := range p.emu.Width() {
					c := p.emu.CellAt(x, y)
					if c == nil || c.Style.Bg == nil {
						return false
					}
					r, g, b, _ := c.Style.Bg.RGBA()
					if (color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 0xff}) != want { //nolint:gosec // it is 8 bits then
						return false
					}
				}
			}
			return true
		}
	}
	dark, light := color.RGBA{0x0d, 0x11, 0x17, 0xff}, color.RGBA{0xff, 0xff, 0xff, 0xff}
	turn := func(back color.RGBA, tells string) {
		p.mu.Lock()
		p.emu.SetDefaultBackgroundColor(back)
		p.mu.Unlock()
		p.types(tells)
	}
	p.wants("Good morning.")
	p.until("all is dark", filled(dark))
	turn(light, "\x1b[?997;2n")
	p.until("all is light", filled(light))
	turn(color.RGBA{0x10, 0x10, 0x10, 0xff}, "\x1b[I") // only the focus is back
	p.until("all is dark again", filled(dark))
	p.types("q")
	p.ends(0)
}

// TestProgramBar pulls the scrollbar with the mouse, from where nothing of it is
// seen.
func TestProgramBar(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for i := range 200 {
		fmt.Fprintf(&b, "Paragraph %d.\n\n", i)
	}
	p := open(t, opening{args: []string{"long.md"}, files: map[string]string{"long.md": b.String()}})
	p.wants("Paragraph 0.")
	if strings.Contains(p.screen(), "┃") {
		t.Errorf("the scrollbar is there:\n%s", p.screen())
	}
	p.types("\x1b[<0;100;15M")
	p.wants("┃", "Paragraph 94.")
	p.types("\x1b[<32;60;30M")
	p.wants("Paragraph 199.")
	p.types("\x1b[<0;60;30m")
	p.until("it is gone", func() bool { return !strings.Contains(p.screen(), "┃") })
	p.types("q")
	p.ends(0)
}

// TestProgramEnds ends it in every way there is from outside.
func TestProgramEnds(t *testing.T) {
	t.Parallel()
	for name, s := range map[string]os.Signal{"interrupt": os.Interrupt, "terminate": syscall.SIGTERM, "hangup": syscall.SIGHUP} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := open(t, opening{args: []string{"letter.md"}, files: map[string]string{"letter.md": letter}})
			p.wants("Good morning.")
			if err := p.cmd.Process.Signal(s); err != nil {
				t.Fatal(err)
			}
			p.ends(0)
		})
	}
}

// TestProgramDoesNotStart has what is wrong printed where it can be read, and
// not on a screen that closes again.
func TestProgramDoesNotStart(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "Usage:"},
		{[]string{"-"}, 2, "teletext: - stands for the standard input, and that is the terminal"},
		{[]string{"nope.md"}, 1, "teletext: File not found: nope.md"},
		{[]string{"-t", "nope", "nope.md"}, 2, `teletext: --theme: no theme is called "nope"`},
	} {
		p := open(t, opening{args: tt.args, w: 100, h: 50}) // the help is longer than most
		if got := p.code(); got != tt.code {
			t.Errorf("%q ended with %d, want %d", tt.args, got, tt.code)
		}
		p.wants(tt.want)
		if strings.Contains(p.written(), "\x1b") {
			t.Errorf("%q opened the screen: %q", tt.args, p.written())
		}
	}
}
