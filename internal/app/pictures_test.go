package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/charmbracelet/x/ansi/sixel"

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
	p.apart()
}

// apart looks whether all commands for images came to the screen of teletext. Those at the
// one of the shell would be left there.
func (p *program) apart() {
	p.t.Helper()
	for i, s := range strings.Split(p.written(), "\x1b[?1049l") {
		if shell, _, _ := strings.Cut(s, "\x1b[?1049h"); i > 0 && strings.Contains(shell, "\x1b_G") {
			p.t.Error("there is an image on the screen of the shell")
		}
	}
}

// noisy is an image that takes a while to be sent.
func noisy(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 900, 700))
	r := rand.New(rand.NewPCG(1, 1)) //nolint:gosec // not a secret
	for i := range img.Pix {
		if img.Pix[i] = 0xff; i%4 < 3 {
			img.Pix[i] = uint8(r.IntN(256)) //nolint:gosec // it fits
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestProgramEndsWhileItSends has the program be ended, or the terminal be given to an
// editor, when only the first part of an image was sent.
func TestProgramEndsWhileItSends(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"key", "signal", "editor"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			p := open(t, opening{
				images: true, w: 100, h: 60, args: []string{"a.md"}, editor: "test -t 1 && echo >\"$HOME/edited\"\nexit 3\n",
				files: map[string]string{"a.md": "Words.\n\n![](n.png)\n", "n.png": noisy(t)},
			})
			p.until("an image is on its way", func() bool { return p.sent() == 1 })
			switch how {
			case "key":
				p.types("q")
			case "signal":
				if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
			case "editor":
				p.types("e")
				p.until("the editor had the terminal", func() bool {
					_, err := os.Stat(filepath.Join(p.home, "edited"))
					return err == nil
				})
				p.until("the image is sent again", func() bool { return p.sent() == 2 })
				p.apart()
				p.wants("Editor exited with 3")
				p.hears("Editor exited")
				p.types("q")
			}
			p.ends(0)
			p.dropped()
		})
	}
}

// TestProgramPicturesOfWideCells has the computer say that characters are two cells wide
// of which nobody knows, as the one is that stands for an image.
func TestProgramPicturesOfWideCells(t *testing.T) {
	t.Parallel()
	p := open(t, opening{images: true, env: []string{"RUNEWIDTH_EASTASIAN=1"}, args: []string{"a.md"}, files: map[string]string{"a.md": "Words.\n\n" + flow}})
	p.until("the diagram is there", func() bool { return p.sent() == 1 })
	p.wants("Words.")
	p.types("q")
	p.ends(0)
	p.dropped()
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

// draws waits for the process that draws, and returns its number. It is the child
// that was started without arguments. On Linux, Go has another for a moment before
// it starts the first, to see what the system can do: that one is a copy of the
// viewer, with the viewer's arguments.
func (p *program) draws() int {
	p.t.Helper()
	var out []byte
	p.until("a process draws", func() bool {
		var err error
		out, err = exec.Command("pgrep", "-P", strconv.Itoa(p.cmd.Process.Pid), "-f", "-x", regexp.QuoteMeta(p.cmd.Path)).Output() //nolint:gosec // a number and a path of its own
		return err == nil
	})
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		p.t.Fatal(err)
	}
	return pid
}

// TestProgramPicturesAfterAKill ends the process that draws while it has
// nothing to do. The next picture is drawn by another.
func TestProgramPicturesAfterAKill(t *testing.T) {
	t.Parallel()
	p := open(t, opening{images: true, args: []string{"a.md"}, files: map[string]string{"a.md": flow}})
	p.until("the diagram is there", func() bool { return p.sent() == 1 })
	if err := syscall.Kill(p.draws(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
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
	pid := p.draws()
	p.types("O")
	p.wants("Words.")
	p.types("C")
	p.until("it is folded", func() bool { return !strings.Contains(p.screen(), "Words.") })
	if p.sent() > 0 {
		t.Fatal("it was drawn too soon to tell anything")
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

var sixels = regexp.MustCompile(`\x1bP[0-9;]*q[^\x1b]*\x1b\\`)

// TestProgramSixelEdges looks at the pixels that a terminal gets which has none
// that are half clear. The edges of a red circle are to be between red and the
// light ground of that terminal, and none darker than both. In a line of text it
// is made smaller than it is.
func TestProgramSixelEdges(t *testing.T) {
	t.Parallel()
	const circle = `<svg xmlns="http://www.w3.org/2000/svg" width="28" height="28"><circle cx="14" cy="14" r="12" fill="#ff0000"/></svg>`
	sixteen, fore, back := answers()
	p := open(t, opening{
		sixel: true, colors: &colors{say: append(sixteen, fore, back)}, args: []string{"a.md"},
		files: map[string]string{
			"a.md": "![](c.svg)\n\nA ![](d.svg) in a line.\n", "c.svg": circle, "d.svg": circle,
		},
	})
	p.wants("in a line.")
	var got []string
	p.until("both are there", func() bool {
		got = sixels.FindAllString(p.written(), -1)
		return len(got) >= 2
	})
	p.types("q")
	p.ends(0)
	for _, s := range got {
		s = strings.TrimSuffix(s[strings.IndexByte(s, 'q')+1:], "\x1b\\")
		img, err := new(sixel.Decoder).Decode(strings.NewReader(s))
		if err != nil {
			t.Fatal(err)
		}
		clear, edges := 0, 0
		b := img.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				switch c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA); { //nolint:errcheck,forcetypeassert // it is of that model
				case c.A == 0:
					clear++
				case c.R < 0xf0:
					t.Fatalf("%v: %v at %d, %d is darker than the circle and the ground", b, c, x, y)
				case c.G > 0x10:
					edges++
				}
			}
		}
		if clear == 0 || edges == 0 {
			t.Errorf("%v: %d pixels are clear and %d at an edge", b, clear, edges)
		}
	}
}
