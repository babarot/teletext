package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/babarot/teletext/internal/picture/render"
)

const (
	flow = "```mermaid\nflowchart LR\n secretly --> b\n```\n"
)

// sent is how many images the terminal got.
func (p *program) sent() int {
	return strings.Count(p.written(), "a=T") + strings.Count(p.written(), "a=t")
}

func TestProgramPictures(t *testing.T) {
	t.Parallel()
	p := open(t, opening{images: true, args: []string{"a.md"}, files: map[string]string{"a.md": "Words.\n\n" + flow}})
	p.until("the diagram is there", func() bool { return p.sent() == 1 })
	if strings.Contains(p.written(), "secretly") {
		t.Error("the diagram is written as text")
	}
	p.types("q")
	p.ends(0)
	p.dropped()
}

// dropped looks whether the images were taken from the terminal.
func (p *program) dropped() {
	p.t.Helper()
	out := p.written()
	last := strings.LastIndex(out, "a=d")
	if last < 0 || last < strings.LastIndex(out, "a=T") {
		p.t.Error("the images are left on the terminal")
	}
}

func TestProgramPicturesWhenEnded(t *testing.T) {
	t.Parallel()
	p := open(t, opening{images: true, args: []string{"a.md"}, files: map[string]string{"a.md": flow}})
	p.until("the diagram is there", func() bool { return p.sent() == 1 })
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	p.ends(0)
	p.dropped()
}

// TestProgramPicturesAfterAKill ends the process that draws while it has
// nothing to do. The next picture is drawn by another.
func TestProgramPicturesAfterAKill(t *testing.T) {
	t.Parallel()
	p := open(t, opening{images: true, args: []string{"a.md"}, files: map[string]string{"a.md": flow}})
	p.until("the diagram is there", func() bool { return p.sent() == 1 })
	out, err := exec.Command("pgrep", "-P", strconv.Itoa(p.cmd.Process.Pid)).Output() //nolint:gosec // a number
	if err != nil {
		t.Fatalf("no process draws: %v", err)
	}
	for pid := range strings.FieldsSeq(string(out)) {
		n, err := strconv.Atoi(pid)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Kill(n, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
	}
	put(t, p.home, "a.md", strings.Replace(flow, "b", "another", 1))
	p.until("the next one is there", func() bool { return p.sent() == 2 })
	p.types("q")
	p.ends(0)
}

// TestProgramPicturesWhileOneIsDrawn has a diagram that takes many seconds, or as
// long as it may. The screen goes on all the while, and when the process that
// draws it is killed, the next one is drawn.
func TestProgramPicturesWhileOneIsDrawn(t *testing.T) {
	t.Parallel()
	var slow strings.Builder
	slow.WriteString("```mermaid\nflowchart TD\n")
	for i := range 400 {
		for _, by := range []int{1, 7, 31} {
			fmt.Fprintf(&slow, " n%d --> n%d\n", i, (i*by+by)%400)
		}
	}
	slow.WriteString("```\n")
	p := open(t, opening{images: true, args: []string{"a.md"}, files: map[string]string{
		"a.md": "<details><summary>More</summary>\n\nWords.\n\n</details>\n\n" + slow.String() + "\n" + flow,
	}})
	p.wants("▸ More")
	var draws string
	p.until("a process draws", func() bool {
		out, err := exec.Command("pgrep", "-P", strconv.Itoa(p.cmd.Process.Pid)).Output() //nolint:gosec // a number
		draws = strings.TrimSpace(string(out))
		return err == nil
	})
	p.types("O")
	p.wants("Words.")
	p.types("C")
	p.until("it is folded", func() bool { return !strings.Contains(p.screen(), "Words.") })
	if p.sent() > 0 {
		t.Fatal("it was drawn too soon to tell anything")
	}
	pid, err := strconv.Atoi(draws)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	p.until("the reader is told", func() bool { return strings.Contains(p.screen(), "Showing its source") })
	p.types("G")
	p.until("the next one is there", func() bool { return p.sent() == 1 })
	p.types("q")
	p.ends(0)
}

// TestProgramPicturesOfNoImage names files that never end, or that are too
// large, as images.
func TestProgramPicturesOfNoImage(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(home, "pipe.png"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(home, "large.png")) //nolint:gosec // in a directory of its own
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(20 << 30); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	p := open(t, opening{images: true, home: home, args: []string{"a.md"}, files: map[string]string{
		"a.md": "![](pipe.png)\n\n![](/dev/zero)\n\n![](large.png)\n\n<details><summary>More</summary>\n\nWords.\n\n</details>\n\n" + flow,
	}})
	p.wants("▸ More")
	p.types("O") // it takes keys all the while
	p.wants("Words.")
	p.until("the diagram is there", func() bool { return p.sent() == 1 })
	p.until("each of the others has failed", func() bool { return strings.Count(p.screen(), "Showing its source") == 3 })
	p.types("q")
	p.ends(0)
}

// TestProgramPicturesOfAnotherFile opens a file from the tree whose image is
// beside it, and not beside the one that was given.
func TestProgramPicturesOfAnotherFile(t *testing.T) {
	t.Parallel()
	p := open(t, opening{images: true, args: []string{"a.md"}, files: map[string]string{
		"a.md": "Words.\n", "sub/b.md": "Below.\n\n![](img/x.svg)\n",
		"sub/img/x.svg": `<svg xmlns="http://www.w3.org/2000/svg" width="90" height="60"><rect width="90" height="60" fill="red"/></svg>`,
	}})
	p.wants("Words.")
	p.types("f")
	p.wants("sub/")
	p.types("kl")
	p.wants("b.md")
	p.types("jj\r")
	p.wants("Below.")
	p.until("the image is there", func() bool { return p.sent() == 1 })
	p.types("q")
	p.ends(0)
}

// lookupsEnv has the test binary be a teletext that writes the names of the
// servers that it looks for into a file, and finds none.
const lookupsEnv = "TELETEXT_TEST_LOOKUPS"

// asOffline does not return when the test binary is to be that.
func asOffline() {
	path, ok := os.LookupEnv(lookupsEnv)
	if !ok {
		return
	}
	if viewer := os.Getenv(render.Env); viewer != "" {
		os.Exit(render.Main(viewer))
	}
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // of the test
		if err == nil {
			_, err = f.WriteString("looked for a server\n")
			_ = f.Close()
		}
		return nil, errors.Join(errors.New("offline"), err)
	}}
	os.Exit(Build{}.Run(os.Args[1:], os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}

// TestProgramNoRemoteImages has a flag keep the program from the network, though
// the config file allows it. The same without the flag shows that a try to get
// an image is noticed, whether or not the screen tells of it.
func TestProgramNoRemoteImages(t *testing.T) {
	t.Parallel()
	const config = ".config/teletext/config.toml"
	const off, tried = "Images from the web are turned off (images.remote)", "Could not reach the server"
	start := func(args ...string) (p *program, looked func() bool) {
		home := t.TempDir()
		path := filepath.Join(home, "lookups")
		p = open(t, opening{home: home, images: true, lookups: path, args: append(args, "a.md"), files: map[string]string{
			config: "[images]\nremote = true\n",
			"a.md": "![](http://a.invalid/a.png)\n\n<img src=\"https://b.invalid/b.png\">\n\n" +
				"<picture><source media=\"(prefers-color-scheme: dark)\" srcset=\"https://c.invalid/c.png\"><img src=\"https://d.invalid/d.png\"></picture>\n",
		}})
		return p, func() bool { _, err := os.Stat(path); return err == nil }
	}
	says := func(p *program, what string) {
		t.Helper()
		p.until(fmt.Sprintf("%q is there for each image", what), func() bool { return strings.Count(p.screen(), what) == 3 })
	}

	p, looked := start()
	says(p, tried)
	p.types("q")
	p.ends(0)
	if !looked() {
		t.Fatal("it is not noticed that a server is looked for")
	}

	p, looked = start("--no-remote-images")
	says(p, off)
	p.types(",")
	p.wants("1 setting not saved")
	p.types("s")
	p.wants("Saved 1 setting")
	if src, err := os.ReadFile(filepath.Join(p.home, config)); err != nil || string(src) != "[images]\nremote = false\n" {
		t.Errorf("saved is %q, %v", src, err)
	}
	p.types("\x1b")
	says(p, off)
	p.types("q")
	p.ends(0)
	if looked() {
		t.Error("a server was looked for")
	}
}
