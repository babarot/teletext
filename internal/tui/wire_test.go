package tui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"io"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// onWire is what comes to an image of a wire that is sent one, w by h pixels of noise, while
// each says what Bubble Tea writes then.
func onWire(t *testing.T, w, h int, each ...func(*wire)) (*wall, arrival) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // not a secret
	for i := range img.Pix {
		img.Pix[i] = uint8(r.IntN(256)) | 3*uint8(i%4/3*85) //nolint:gosec // it fits
	}
	is := newWall(t)
	out := newWire(is, strings.Clone)
	done := make(chan arrival)
	c := canvas{img, w / 10, h / 20, image.Pt(10, 20), image.Pt(w, h)}
	go func() {
		done <- out.supplies(t.Context(), []parcel{{&sent{id: 5<<24 | 16}, c}, {&sent{id: 5<<24 | 17}, c}}, nil)
	}()
	for _, do := range each {
		synctest.Wait()
		time.Sleep(2 * time.Millisecond)
		do(out)
	}
	return is, <-done
}

func says(s string) func(*wire) {
	return func(w *wire) {
		if n, err := io.WriteString(w, s); n != len(s) || err != nil {
			panic("it does not tell how much was written")
		}
	}
}

// TestWire has the images come only to the alternate screen, whenever that begins and
// ends. The wall tells of those that do not, and of those that are left.
func TestWire(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		each []func(*wire)
		came int
		left int // on the terminal
	}{
		"whole":                {[]func(*wire){says("no screen yet"), says(enter + ansi.EraseEntireScreen)}, 2, 2},
		"left in the middle":   {[]func(*wire){says(enter), says("a screen"), says("the last" + leave)}, 0, 0},
		"left and back":        {[]func(*wire){says(enter), says("a screen"), says(leave), says(enter)}, 0, 0},
		"both in one, left":    {[]func(*wire){says(enter + "a" + leave), says("words"), says(enter)}, 2, 2},
		"both in one, back":    {[]func(*wire){says(enter), says(leave + "a" + enter)}, 0, 0},
		"erased in the middle": {[]func(*wire){says(enter), says("a screen"), says(ansi.EraseEntireScreen + "a screen")}, 0, 0},
	} {
		synctest.Test(t, func(t *testing.T) {
			is, came := onWire(t, 200, 200, c.each...)
			if _, _, n := is.counts(); came.came != c.came || n != c.left {
				t.Errorf("%s: %d came, and %d are left, want %d and %d", name, came.came, n, c.came, c.left)
			}
			for _, n := range is.writes {
				if n > partSize+kittyLine {
					t.Errorf("%s: %d bytes at once", name, n)
				}
			}
		})
	}
}

// fails is a terminal of which one write fails, as when it is gone for a moment.
type fails struct {
	*wall
	left int
}

func (f *fails) Write(b []byte) (int, error) {
	if f.left--; f.left == 0 {
		return 0, io.ErrClosedPipe
	}
	return f.wall.Write(b)
}

// TestWireThatBreaks has each of the writes fail. Nothing of an image may come after it.
func TestWireThatBreaks(t *testing.T) {
	t.Parallel()
	for n := 1; n < 5; n++ {
		is := &fails{newWall(t), n}
		w := newWire(is, strings.Clone)
		_, _ = io.WriteString(w, enter)
		s := w.stage()
		w.send(s, part{[]byte("\x1b_Ga=T,U=1,q=2,f=100,i=20,m=1;AAAA\x1b\\"), []int{20}, 20})
		w.drop([]int{20})
		_, _ = io.WriteString(w, "words")
		before := len(is.writes)
		if w.send(w.stage(), part{[]byte("\x1b_Ga=T,U=1,q=2,f=100,i=21,m=1;AAAA\x1b\\"), []int{21}, 21}) || len(is.writes) != before {
			t.Errorf("an image is sent after write %d failed", n)
		}
	}
}

// TestWireThatDeletesLater has it fail to delete an image, which is there at the end then.
func TestWireThatDeletesLater(t *testing.T) {
	t.Parallel()
	is := &fails{newWall(t), 3}
	w := newWire(is, strings.Clone)
	_, _ = io.WriteString(w, enter)
	c := canvas{image.NewRGBA(image.Rect(0, 0, 10, 20)), 1, 1, image.Pt(10, 20), image.Pt(10, 20)}
	if !w.send(w.stage(), part{[]byte(strings.Join(c.upload(20, strings.Clone), "")), []int{20}, 0}) {
		t.Fatal("it is not sent")
	}
	w.drop([]int{20})
	if _, _, n := is.counts(); n != 1 {
		t.Fatal("it was deleted at once")
	}
	_, _ = io.WriteString(w, leave)
	if _, _, n := is.counts(); n != 0 {
		t.Error("it is left")
	}
}

// TestWireThatEndsLater has an image be half sent when the screen is erased, and what ends
// it not be written then. It is when the screen is left.
func TestWireThatEndsLater(t *testing.T) {
	t.Parallel()
	for _, erases := range []bool{true, false} {
		var all bytes.Buffer
		is := &fails{newWall(t), 3}
		w := newWire(io.MultiWriter(is, &all), strings.Clone)
		_, _ = io.WriteString(w, enter)
		first := part{[]byte("\x1b_Ga=T,U=1,q=2,f=100,i=20,m=1;AAAA\x1b\\"), []int{20}, 20}
		w.send(w.stage(), first)
		if erases {
			_, _ = io.WriteString(w, ansi.EraseEntireScreen)
		} else if w.send(w.stage(), part{[]byte("\x1b_Gm=0;AAAA\x1b\\"), nil, 0}) {
			t.Error("it says that the last part came")
		}
		all.Reset()
		_, _ = io.WriteString(w, leave)
		if want := "\x1b_Gm=0,q=2\x1b\\\x1b_G"; !strings.HasPrefix(all.String(), want) || !strings.Contains(all.String(), "i=20") {
			t.Errorf("at the end comes %q", all.String())
		}
	}
}

// TestWireDropsInParts has thousands of images go for a large one.
func TestWireDropsInParts(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		is := newWall(t)
		w := newWire(is, ansi.TmuxPassthrough)
		_, _ = io.WriteString(w, enter)
		var ids []int
		for i := range 4000 {
			ids = append(ids, 0xfe<<24|i)
			w.kept[ids[i]] = true
		}
		w.supplies(t.Context(), nil, ids)
		for _, n := range is.writes {
			if n > partSize {
				t.Errorf("%d bytes at once", n)
			}
		}
		if len(w.kept) > 0 || len(is.writes) < 10 {
			t.Errorf("%d are left after %d writes", len(w.kept), len(is.writes))
		}
	})
}

const kittyLine = 4200 // about a command with its data

// TestWireEnds has a wire that never sees the alternate screen not be waited for.
func TestWireEnds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, end := context.WithCancel(t.Context())
		go func() { time.Sleep(time.Second); end() }()
		is := newWall(t)
		if came := newWire(is, strings.Clone).supplies(ctx, []parcel{{}}, nil); came.came != 0 || len(is.writes) > 0 {
			t.Error("something was sent")
		}
	})
}

// TestWireOfAFile has Bubble Tea find the terminal behind it, and an editor get that itself.
func TestWireOfAFile(t *testing.T) {
	t.Parallel()
	f, err := os.Create(t.TempDir() + "/a")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	out := newWire(f, strings.Clone).output()
	if is, ok := out.(file); !ok || is.Fd() != f.Fd() {
		t.Error("the file is not found")
	}
	if unwired(out) != io.Writer(f) {
		t.Error("an editor gets the wire")
	}
	if _, ok := newWire(io.Discard, strings.Clone).output().(file); ok {
		t.Error("it says that it is a file, and is none")
	}
}

func TestWireInTmux(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	w := newWire(&out, ansi.TmuxPassthrough)
	says(enter)(w)
	s := w.stage()
	c := canvas{image.NewRGBA(image.Rect(0, 0, 10, 20)), 1, 1, image.Pt(10, 20), image.Pt(10, 20)}
	w.send(s, part{[]byte(strings.Join(c.upload(3<<24|16, w.wrap), "")), []int{3<<24 | 16}, 0})
	says(leave)(w)
	if n := strings.Count(out.String(), "\x1bPtmux;\x1b\x1b_G"); n != 2 || strings.Count(out.String(), "\x1b_G") != 2 {
		t.Errorf("of the commands %d are wrapped: %q", n, out.String())
	}
}

// framed is a program of nothing but images, in boxes of their own.
type framed struct {
	images []tea.Image
	is     *wall
}

func (f framed) Init() tea.Cmd {
	return tea.Batch(tea.RequestImageSupport, func() tea.Msg {
		for range 1000 {
			if n, _, _ := f.is.counts(); n == len(f.images) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		return tea.QuitMsg{}
	})
}

func (f framed) Update(tea.Msg) (tea.Model, tea.Cmd) { return f, nil }

func (f framed) View() tea.View {
	v := tea.NewView(strings.Repeat(" \n", 30)) // on an empty screen it draws none
	v.AltScreen, v.Images = true, f.images
	return v
}

// TestCanvas compares the pixels with those that Bubble Tea sends itself: made larger,
// smaller by less than two, by less than three and by more, and half clear.
func TestCanvas(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // not a secret
	var images []tea.Image
	at := 0
	for _, size := range []image.Point{{20, 11}, {70, 45}, {150, 80}, {110, 131}, {290, 170}, {333, 100}, {61, 700}, {1, 1}} {
		img := image.NewRGBA(image.Rectangle{Max: size})
		for y := range size.Y {
			for x := range size.X {
				img.Set(x, y, color.NRGBA{uint8(r.IntN(256)), uint8(r.IntN(256)), uint8(r.IntN(256)), []uint8{0, 0x40, 0xff, 0xff}[r.IntN(4)]}) //nolint:gosec // it fits
			}
		}
		for _, box := range []image.Point{{10, 3}, {5, 5}, {1, 1}} {
			images = append(images, tea.Image{Image: img, X: at % 90, Y: at / 90 * 5, Width: box.X, Height: box.Y})
			at += 10
		}
	}
	is := newWall(t)
	_, err := tea.NewProgram(framed{images, is}, tea.WithImageProtocol(tea.ImageProtocolKitty), tea.WithWindowSize(100, 40),
		tea.WithInput(nil), tea.WithOutput(is), tea.WithoutSignals(), tea.WithEnvironment([]string{"TERM=xterm-256color", "COLORTERM=truecolor", "TTY_FORCE=1"})).Run()
	if err != nil {
		t.Fatal(err)
	}
	if len(is.log) != len(images) {
		t.Fatalf("%d of %d came", len(is.log), len(images))
	}
	for i, want := range is.log {
		from := images[i]
		size := want.size
		cell := image.Pt(size.X/want.cols, size.Y/want.rows)
		if want.cols != from.Width || want.rows != from.Height {
			t.Fatalf("they come in another order")
		}
		src := from.Image.(*image.RGBA) //nolint:errcheck,forcetypeassert // it is one of those above
		got := canvas{src, want.cols, want.rows, cell, size}
		other := newWall(t)
		other.alternate = true
		if _, err := io.WriteString(other, strings.Join(got.upload(1<<24|20, strings.Clone), "")); err != nil {
			t.Fatal(err)
		}
		if is := other.image(1<<24 | 20); !bytes.Equal(is.pixels(t), want.pixels(t)) {
			t.Errorf("%v in a box of %d by %d cells is not the same", src.Rect.Max, want.cols, want.rows)
		}
		got.size = image.Pt(want.cols*4, want.rows*9)
		if small := got.draw(); small.Rect.Max != got.size {
			t.Errorf("%v is made of %v, not %v", src.Rect.Max, small.Rect.Max, got.size)
		}
	}
}
