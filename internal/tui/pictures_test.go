package tui

import (
	"fmt"
	"image"
	"image/color"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/picture"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/text"
)

const diagram = "```mermaid\nflowchart LR\n a --> b\n```\n"

// numbered are n paragraphs that can be told apart.
func numbered(from, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "Paragraph %d.\n\n", from+i)
	}
	return b.String()
}

// covered are the parts of the screen that images are on.
func (x *world) covered() []image.Rectangle {
	out := x.tiles()
	for _, i := range x.view.Images {
		if box := image.Rect(i.X, i.Y, i.X+i.Width, i.Y+i.Height).Intersect(*i.Clip); !box.Empty() {
			out = append(out, box)
		}
	}
	return out
}

// tiles are the parts of the screen where the terminal puts images in the place of
// characters. Each has to be one that it has.
func (x *world) tiles() []image.Rectangle {
	type run struct {
		at       image.Rectangle
		id       int
		row, col int // in the image, of its first
	}
	var all []run
	screen := uv.NewScreenBuffer(max(x.m.w, 1), max(x.m.h, 1))
	uv.NewStyledString(x.view.Content).Draw(screen, screen.Bounds())
	for y := range x.m.h {
		var is *run
		for at := range x.m.w {
			c := screen.CellAt(at, y)
			tile := []rune(c.Content)
			if len(tile) != 4 || tile[0] != kitty.Placeholder {
				is = nil
				continue
			}
			low, _ := c.Style.Fg.(ansi.IndexedColor)
			id, row, col := tileMarks[tile[3]]<<24|int(low), tileMarks[tile[1]], tileMarks[tile[2]]
			if img := x.wall.image(id); img == nil || row >= img.rows || col >= img.cols {
				x.t.Fatalf("at %d, %d there is row %d, column %d of the image %x: %v", at, y, row, col, id, x.wall)
			}
			if is != nil && is.id == id && is.row == row && is.col+is.at.Dx() == col {
				is.at.Max.X++
				continue
			}
			all = append(all, run{image.Rect(at, y, at+1, y+1), id, row, col})
			is = &all[len(all)-1]
		}
	}
	var out []run
	for _, r := range all {
		i := slices.IndexFunc(out, func(o run) bool {
			return o.id == r.id && o.col == r.col && o.at.Min.X == r.at.Min.X && o.at.Max.X == r.at.Max.X && o.at.Max.Y == r.at.Min.Y && o.row+o.at.Dy() == r.row
		})
		if i < 0 {
			out = append(out, r)
		} else {
			out[i].at.Max.Y++
		}
	}
	var at []image.Rectangle
	for _, r := range out {
		at = append(at, r.at)
	}
	return at
}

// tileMarks are the numbers that marks on a tile stand for.
var tileMarks = func() map[rune]int {
	out := map[rune]int{}
	for i := range 297 {
		out[kitty.Diacritic(i)] = i
	}
	return out
}()

func (x *world) sees(want ...image.Rectangle) {
	x.t.Helper()
	if got := x.covered(); fmt.Sprint(got) != fmt.Sprint(want) {
		x.t.Errorf("images are at %v, want %v:\n%s", got, want, x.screen())
	}
}

func TestPictureDrawingAndFailed(t *testing.T) {
	t.Parallel()
	in(t, 76, 30, "Before.\n\n"+diagram+"\nAfter.\n", drawsAll(drawn(200, 100), time.Second), func(x *world) {
		x.has("Before.", "Drawing…", "After.")
		x.sees()
		x.pass(2 * time.Second)
		x.hasNot("Drawing…")
		x.sees(image.Rect(4, 5, 24, 10))
	})
	in(t, 76, 30, "Before.\n\n"+diagram+"\nAfter.\n", drawsAll(failed(text.Const("It took too long")), time.Second), func(x *world) {
		x.has("Drawing…")
		x.pass(2 * time.Second)
		x.has("It took too long. Showing its source", "flowchart LR", "a --> b", "After.")
		x.sees()
	})
	in(t, 76, 30, diagram, drawsAll(failed(text.Line{}), 0), func(x *world) {
		x.pass(time.Second)
		x.has("Could not draw this diagram. Showing its source")
	})
}

func TestPicturesOfATerminalWithout(t *testing.T) {
	t.Parallel()
	in(t, 70, 30, diagram+"\nThe root $\\sqrt{x+1}$ and ![a cat](cat.png) here.\n", func(s setup) {
		s.world.shows.Protocol = tea.ImageProtocolHalfBlocks
		drawsAll(drawn(200, 100), 0)(s)
	}, func(x *world) {
		x.pass(time.Second)
		x.has("This terminal cannot show images. Showing its source", "flowchart LR", `\sqrt{x+1}`, "a cat")
		if len(x.view.Images) > 0 || len(x.easel.wanted()) > 0 {
			t.Errorf("it gives %d images and wants %d", len(x.view.Images), len(x.easel.wanted()))
		}
	})
}

// TestPicturesKeepThePlace has pictures arrive above, on and below the screen.
func TestPicturesKeepThePlace(t *testing.T) {
	t.Parallel()
	src := numbered(0, 5) + diagram + "\n" + numbered(5, 10) + diagram + "\n" + numbered(15, 30)
	for _, size := range []image.Point{{200, 20}, {200, 400}, {200, 3000}} {
		for _, down := range []int{12, 22, 40} {
			in(t, 60, 20, src, drawsAll(drawn(size.X, size.Y), time.Second), func(x *world) {
				for range down {
					x.keys("j")
				}
				was, _ := first(x)
				x.pass(5 * time.Second)
				if is, _ := first(x); is != was {
					t.Errorf("%v: %v was read, and now %v:\n%s", size, was, is, x.screen())
				}
			})
		}
	}
}

func TestPicturesDrawnAgain(t *testing.T) {
	t.Parallel()
	src := numbered(0, 3) + diagram + "\n![](cat.png)\n\n" + numbered(3, 40)
	size := func(r render.Request) image.Point {
		return image.Pt(200, 100+int(r.Scale*20)+int(r.Colors.Text.R)+100*r.Source.Reading)
	}
	in(t, 60, 30, src, func(s setup) {
		s.world.easel.draw = func(r render.Request) (picture.State, time.Duration) {
			p := size(r)
			return drawn(p.X, p.Y), time.Second
		}
	}, func(x *world) {
		x.pass(5 * time.Second)
		for range 8 {
			x.keys("j")
		}
		for name, change := range map[string]func(){
			"theme":  func() { x.sets("[theme]\nmode = \"light\"\nlight = \"github-light\"\n") },
			"size":   func() { x.sets("[images]\nsize = \"large\"\n") },
			"font":   func() { x.sets("[fonts]\nlatin = \"Arial\"\n") },
			"cell":   func() { x.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 12, CellHeight: 24}) },
			"window": func() { x.resize(50, 30) },
			"reload": func() { x.disk.write("New.\n\n" + x.disk.says()) },
		} {
			was, _ := first(x)
			asked := x.easel.asked
			change()
			for range 40 {
				x.pass(100 * time.Millisecond)
				if strings.Contains(x.screen(), "Drawing…") {
					t.Errorf("%s: the old picture is gone before the new one is there:\n%s", name, x.screen())
				}
				if is, _ := first(x); is != was {
					t.Fatalf("%s: %v was read, and now %v", name, was, is)
				}
			}
			if x.easel.asked == asked {
				t.Errorf("%s: nothing was asked for", name)
			}
			if name == "reload" {
				continue
			}
			for _, w := range x.easel.wanted() {
				if s := x.easel.Get(w.Request); s.Old || s.Picture == nil {
					t.Errorf("%s: %+v is still to be drawn", name, w.Request)
				}
			}
		}
	})
}

func TestRequests(t *testing.T) {
	t.Parallel()
	src := strings.Join([]string{
		"![](a%20b.png?raw=true#x)", "![](../up.svg)", "![](/abs.png)", "![](https://example.com/web.png)",
		`<img src="w.png" width="300">`, `<img src="half.png" width="50%">`,
		`<picture><source media="(prefers-color-scheme: dark)" srcset="dark.png"><source media="(prefers-color-scheme: light)" srcset="light.png"><img src="any.png"></picture>`,
		"![](mailto:a@example.com)", "$$x$$", "The $\\sqrt{x+1}$ of", diagram,
	}, "\n\n")
	in(t, 88, 200, src, drawsAll(drawn(20, 20), 0), func(x *world) {
		x.pass(time.Second)
		got := map[string]render.Request{}
		for _, w := range x.easel.wanted() {
			got[w.Source.File+w.Source.URL+w.Source.Data] = w.Request
		}
		for name, want := range map[string]struct {
			kind  string
			width int
		}{
			"/docs/a b.png": {render.KindImage, 0}, "/up.svg": {render.KindImage, 0}, "/abs.png": {render.KindImage, 0},
			"https://example.com/web.png": {render.KindImage, 0}, "/docs/w.png": {render.KindImage, 300},
			"/docs/half.png": {render.KindImage, 440}, "/docs/dark.png": {render.KindImage, 0},
			"x": {render.KindMath, 0}, "\\sqrt{x+1}": {render.KindInlineMath, 0}, "flowchart LR\n a --> b": {render.KindMermaid, 0},
		} {
			r, ok := got[name]
			if !ok || r.Kind != want.kind || r.Width != want.width {
				t.Errorf("%q: asked for %+v, want %+v", name, r, want)
			}
			if clear := r.Colors == (render.Colors{}); clear != (want.kind == render.KindImage) {
				t.Errorf("%q: has the colors %+v", name, r.Colors)
			}
			delete(got, name)
		}
		if len(got) > 0 {
			t.Errorf("asked for more: %v", got)
		}
		x.sets("[images]\nremote = false\n[theme]\nmode = \"light\"\nlight = \"github-light\"\n")
		x.pass(time.Second)
		x.has("Images from the web are turned off (images.remote). Showing its source")
		light := false
		for _, w := range x.easel.wanted() {
			if w.Source.URL != "" {
				t.Errorf("asked for %s", w.Source.URL)
			}
			light = light || w.Source.File == "/docs/light.png"
		}
		if !light {
			t.Error("not the picture for a light screen")
		}
	})
}

// TestPicturesUnderWords has the message on the last row not be under one.
func TestPicturesUnderWords(t *testing.T) {
	t.Parallel()
	in(t, 76, 12, diagram, drawsAll(drawn(400, 2000), 0), func(x *world) {
		x.pass(time.Second)
		x.sees(image.Rect(4, 3, 44, 12))
		x.keys("<")
		x.has("Text width")
		words := image.Rectangle{}
		for _, p := range x.m.screen().Places {
			if _, ok := p.Target.(messagePlace); ok {
				words = image.Rect(p.X, p.Y, p.X+p.W, p.Y+p.H)
			}
		}
		area := 0
		for _, r := range x.covered() {
			area += r.Dx() * r.Dy()
			if r.Overlaps(words) {
				t.Errorf("an image is on %v, over the words at %v", r, words)
			}
		}
		if over := words.Intersect(image.Rect(4, 3, 44, 12)); area != 40*9-over.Dx()*over.Dy() {
			t.Errorf("%d cells of the image are seen beside %v", area, over)
		}
	})
}

// TestPictureOfAFold has the same picture be drawn for another place while one
// is folded away.
func TestPictureOfAFold(t *testing.T) {
	t.Parallel()
	in(t, 60, 40, diagram+"\n<details><summary>More</summary>\n\n"+diagram+"\n</details>\n", func(s setup) {
		with(t, "details.start", "closed")(s)
		drawsAll(drawn(200, 100), time.Second)(s)
	}, func(x *world) {
		x.pass(3 * time.Second)
		if n := len(x.covered()); n != 1 {
			t.Fatalf("%d images", n)
		}
		x.keys("O")
		x.pass(time.Second)
		x.hasNot("Drawing…")
		if n := len(x.covered()); n != 2 {
			t.Errorf("%d images when it is open", n)
		}
	})
}

// TestPicturesLetGo comes back to pictures whose pixels are gone.
func TestPicturesLetGo(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, diagram+"\n"+numbered(0, 2)+strings.Replace(diagram, "a -", "c -", 1)+"\n"+numbered(2, 30), drawsAll(drawn(200, 200), 0), func(x *world) {
		x.pass(time.Second)
		x.pass(time.Minute) // the scrollbar goes
		rows := x.screen()
		x.easel.letGo()
		asked := x.easel.asked
		x.keys("j")
		x.keys("k")
		x.pass(time.Minute)
		if x.screen() != rows {
			t.Errorf("the rows are others without the pixels:\n%s", x.screen())
		}
		x.sees(image.Rect(2, 2, 22, 12)) // the terminal has it still
		for range 12 {                   // the first one leaves the screen
			x.keys("j")
		}
		if x.easel.asked == asked {
			t.Error("nothing was asked for")
		}
		for _, w := range x.easel.wanted()[1:] {
			if w.Rows != 0 {
				t.Errorf("the one on the screen is %d rows away", w.Rows)
			}
		}
	})
}

// TestPicturesOfOneParagraph scrolls to a picture without another block coming to
// the screen.
func TestPicturesOfOneParagraph(t *testing.T) {
	t.Parallel()
	src := "One ![](a.png) two ![](b.png) three ![](c.png) four\n\n" + numbered(0, 40)
	in(t, 60, 20, src, drawsAll(drawn(200, 200), 0), func(x *world) {
		x.pass(time.Second)
		seen := map[string]bool{}
		for range 25 {
			for _, w := range x.easel.wanted() {
				if w.Rows == 0 {
					seen[filepath.Base(w.Source.File)] = true
				}
			}
			on := map[layout.Ref]bool{}
			d := x.m.doc()
			for _, r := range d.rows.Rows(d.top, d.top+x.m.geometry().room) {
				for _, s := range r.Segs {
					if s.Pic != nil {
						on[s.Pic.Ref] = true
					}
				}
			}
			for ref := range on {
				if req := d.pics.requests[ref]; !slices.ContainsFunc(x.easel.wanted(), func(w picture.Want) bool { return w.Request == req && w.Rows == 0 }) {
					t.Fatalf("%s is on the screen, and nobody was told", req.Source.File)
				}
			}
			x.keys("j")
		}
		if len(seen) != 3 {
			t.Errorf("only %v came to the screen", seen)
		}
	})
}

// TestPicturesTooLargeForACell looks that what is not shown for its size is not
// said to be on the screen, which would keep its pixels.
func TestPicturesTooLargeForACell(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, "|a|b|\n|-|-|\n|![x](a.png)|![y](b.png)|\n", func(s setup) {
		s.world.easel.draw = func(r render.Request) (picture.State, time.Duration) {
			if strings.HasSuffix(r.Source.File, "a.png") {
				return drawn(20, 20), 0
			}
			return drawn(200, 2000), 0
		}
	}, func(x *world) {
		x.pass(time.Second)
		for _, w := range x.easel.wanted() {
			if small := strings.HasSuffix(w.Source.File, "a.png"); (w.Rows == 0) != small {
				t.Errorf("%s is %d rows away", w.Source.File, w.Rows)
			}
		}
	})
}

// TestPicturesOfTheTabBefore follows what is on the screen from one document to
// the next, which takes a while to come.
func TestPicturesOfTheTabBefore(t *testing.T) {
	t.Parallel()
	in(t, 80, 24, diagram, all(beside("/k/b.md", numbered(0, 40)), drawsAll(drawn(200, 200), 0)), func(x *world) {
		x.pass(time.Second)
		was := fmt.Sprint(x.covered())
		if was == "[]" {
			t.Fatal("there is no image")
		}
		x.disks[1].wait = func() time.Duration { return time.Second }
		x.keys("tab")
		if !x.m.doc().coming {
			t.Fatal("the next one is there at once")
		}
		if got := fmt.Sprint(x.covered()); got != was {
			t.Errorf("while the next one comes the image is on %v, not %v", got, was)
		}
		x.pass(patience)
		x.has("Loading…")
		x.sees()
		x.pass(5 * time.Second)
		x.has("Paragraph 0.")
		x.sees()
		x.keys("tab")
		x.pass(5 * time.Second)
		if got := fmt.Sprint(x.covered()); got != was {
			t.Errorf("back again the image is on %v, not %v", got, was)
		}
	})
}

// TestPicturesOfAClosedTab closes one while the next has nothing to show yet.
func TestPicturesOfAClosedTab(t *testing.T) {
	t.Parallel()
	in(t, 80, 24, diagram, all(beside("/k/b.md", numbered(0, 40)), drawsAll(drawn(200, 200), 0)), func(x *world) {
		x.pass(time.Second)
		x.disks[1].wait = func() time.Duration { return time.Second }
		if x.m.closeTab(); len(x.easel.wanted()) != 1 {
			t.Fatal("the diagram was not asked for")
		}
		x.pass(time.Millisecond)
		x.send(tea.FocusMsg{})
		if w := x.easel.wanted(); len(w) != 0 {
			t.Errorf("still asks for %v", w)
		}
	})
}

// TestPicturesUnderTheBox has the file be gone.
func TestPicturesUnderTheBox(t *testing.T) {
	t.Parallel()
	in(t, 80, 24, diagram, drawsAll(drawn(790, 300), 0), func(x *world) {
		x.pass(time.Second)
		over := func() (n int) {
			for _, p := range x.m.screen().Places {
				if _, ok := p.Target.(lostPlace); !ok {
					continue
				}
				n++
				for _, r := range x.covered() {
					if r.Overlaps(image.Rect(p.X, p.Y, p.X+p.W, p.Y+p.H)) {
						t.Errorf("an image on %v is over %+v", r, p)
					}
				}
			}
			return n
		}
		x.disk.lose(fs.ErrNotExist)
		x.pass(3 * time.Second)
		if over() < 2 || len(x.covered()) < 2 {
			t.Fatalf("there is no box over an image:\n%s", x.screen())
		}
		x.pass(time.Minute)
		if over() != 1 {
			t.Errorf("there is no label:\n%s", x.screen())
		}
	})
}

// TestPicturesReadAgain has another image take the place of one, and the document
// be saved as it was.
func TestPicturesReadAgain(t *testing.T) {
	t.Parallel()
	in(t, 76, 20, "![](a.png)\n", drawsAll(drawn(200, 100), 0), func(x *world) {
		x.pass(time.Second)
		was := x.easel.wanted()[0]
		x.easel.draw = func(render.Request) (picture.State, time.Duration) { return drawn(100, 100), 0 }
		x.disk.write(x.disk.says())
		x.pass(10 * time.Second)
		is := x.easel.wanted()[0]
		if is.Source.Reading == was.Source.Reading {
			t.Error("the image is not read again")
		}
		x.sees(image.Rect(4, 3, 14, 8))
	})
}

// TestPicturesReadAgainInAFold has an image be gone that is in two folds, where
// it is as wide. Nothing is drawn any more when the second is opened.
func TestPicturesReadAgainInAFold(t *testing.T) {
	t.Parallel()
	fold := "<details open><summary>%s</summary>\n\n![](a.png)\n\n</details>\n\n"
	in(t, 60, 40, fmt.Sprintf(fold+fold, "First", "Second"), drawsAll(drawn(200, 100), 0), func(x *world) {
		x.pass(time.Second)
		if n := len(x.covered()); n != 2 {
			t.Fatalf("there are %d images:\n%s", n, x.screen())
		}
		x.clickOn("Second")
		if n := len(x.covered()); n != 1 {
			t.Fatalf("there are %d images with one closed:\n%s", n, x.screen())
		}
		x.easel.draw = func(render.Request) (picture.State, time.Duration) { return failed(text.Const("It is gone")), 0 }
		x.disk.write(x.disk.says())
		x.pass(10 * time.Second)
		x.clickOn("Second")
		x.pass(10 * time.Second)
		if n := strings.Count(x.screen(), "It is gone"); n != 2 {
			t.Errorf("%d of them say so:\n%s", n, x.screen())
		}
	})
}

// TestPicturesForgottenInFolds has an image be gone while nobody wants it, as both
// folds that it is in are closed. The first to be opened finds that out.
func TestPicturesForgottenInFolds(t *testing.T) {
	t.Parallel()
	fold := "<details open><summary>%s</summary>\n\n![](a.png)\n\n</details>\n\n"
	in(t, 60, 40, fmt.Sprintf(fold+fold, "First", "Second"), drawsAll(drawn(200, 100), 0), func(x *world) {
		x.pass(time.Second)
		x.clickOn("Second")
		x.clickOn("First")
		if n := len(x.easel.wanted()); n != 0 {
			t.Fatalf("%d are wanted", n)
		}
		x.easel.forget()
		x.easel.draw = func(render.Request) (picture.State, time.Duration) { return failed(text.Const("It is gone")), 0 }
		x.clickOn("First")
		x.pass(time.Second)
		x.clickOn("Second")
		x.pass(time.Second)
		if n := strings.Count(x.screen(), "It is gone"); n != 2 {
			t.Errorf("%d of them say so:\n%s", n, x.screen())
		}
	})
}

// TestReadingOfWhatIsShown gives up new versions one after the other. The rows on
// the screen hold on to the number of theirs.
func TestReadingOfWhatIsShown(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, "![](a.png)\n", drawsAll(drawn(200, 100), 0), func(x *world) {
		d := x.m.doc()
		was := d.source(x.m, d.doc).reading
		for range 3 {
			if d.source(x.m, &doc.Doc{}).reading == was {
				t.Error("another version has the same number")
			}
			if d.source(x.m, d.doc).reading != was {
				t.Fatal("the version on the screen has another number")
			}
		}
		next := &doc.Doc{}
		is := d.source(x.m, next).reading
		d.doc = next
		d.source(x.m, &doc.Doc{})
		if d.source(x.m, next).reading != is {
			t.Error("the next one has another number once it is on the screen")
		}
	})
}

// TestPicturesBeforeTheColors has the terminal tell that it shows no images while
// its colors are still waited for, and rows are there.
func TestPicturesBeforeTheColors(t *testing.T) {
	t.Parallel()
	begin(t, 60, 20, diagram, func(s setup) {
		s.world.shows.Protocol = tea.ImageProtocolAuto // it is told below
		s.world.back = nil
	}, func(x *world) {
		x.pass(50 * time.Millisecond)
		d := x.m.doc()
		if !x.m.terminal.waits || d.rows == nil {
			t.Fatalf("waits %v, with rows %v", x.m.terminal.waits, d.rows != nil)
		}
		x.send(tea.ImageSupportMsg{Protocol: tea.ImageProtocolHalfBlocks, CellWidth: 10, CellHeight: 20})
		x.pass(time.Minute)
		x.has("This terminal cannot show images", "flowchart LR")
		x.hasNot("Drawing…")
	})
}

func TestTallPictureOfSixel(t *testing.T) {
	t.Parallel()
	for _, p := range []tea.ImageProtocol{tea.ImageProtocolSixel, tea.ImageProtocolITerm2} {
		in(t, 60, 20, diagram, func(s setup) {
			s.world.shows.Protocol = p
			drawsAll(drawn(200, 2000), 0)(s)
		}, func(x *world) {
			x.pass(time.Second)
			for range 5 {
				x.keys("j")
			}
			was := x.view.Images[0]
			x.keys("j")
			is := x.view.Images[0]
			if was.Key == is.Key {
				t.Errorf("%v: scrolled from %q to %q", p, was.Key, is.Key)
			}
			if p != tea.ImageProtocolSixel {
				return
			}
			for _, r := range x.covered() {
				if r.Max.Y > 19 {
					t.Errorf("an image is on the last row: %v", r)
				}
			}
		})
	}
}

// TestPicturesOverTheGround has pictures be mixed into the ground of the terminal
// where nothing else would do it: Sixel has no pixels that are half clear, and
// Bubble Tea mixes them only into a ground that the text has.
func TestPicturesOverTheGround(t *testing.T) {
	t.Parallel()
	const light, dark = 0xfa, 0x20
	src := diagram + "\n![](cat.png)\n\nThe $\\sqrt{x+1}$ of\n\n# The $\\sqrt{y+1}$\n\nA <mark>$\\sqrt{z+1}$</mark>\n"
	over := func(x *world) map[string]color.RGBA {
		out := map[string]color.RGBA{}
		for _, w := range x.easel.wanted() {
			out[filepath.Base(w.Source.File)+w.Source.Data] = w.Over
		}
		return out
	}
	for _, protocol := range []tea.ImageProtocol{tea.ImageProtocolSixel, tea.ImageProtocolITerm2, tea.ImageProtocolKitty} {
		in(t, 60, 60, src, all(with(t, "text.headings", "band"), drawsAll(drawn(20, 20), 0), func(s setup) { s.world.shows.Protocol = protocol }), func(x *world) {
			said := func(what string, v uint8) {
				t.Helper()
				x.pass(time.Second)
				got := over(x)
				if len(got) != 5 {
					t.Fatalf("%v: wanted are %v", protocol, got)
				}
				for name, c := range got {
					var want color.RGBA
					if on := strings.Contains(name, "{y+1}") || strings.Contains(name, "{z+1}"); protocol == tea.ImageProtocolSixel && v > 0 && !on {
						want = color.RGBA{v, v, v, 0xff}
					}
					if c != want {
						t.Errorf("%v, %s: %q is mixed into %v, want %v", protocol, what, name, c, want)
					}
				}
			}
			x.send(tea.BackgroundColorMsg{Color: color.RGBA{light, light, light, 0xff}})
			said("light", light)
			x.send(tea.BackgroundColorMsg{Color: color.RGBA{dark, dark, dark, 0xff}})
			said("dark", dark)
			x.sets("[theme]\ndark = \"nord\"\n")
			said("a theme with a ground", 0)
			x.sets("")
			said("back again", dark)
		})
	}
}

func TestMissingFonts(t *testing.T) {
	t.Parallel()
	in(t, 70, 20, diagram, func(s setup) {
		s.world.easel.draw = func(r render.Request) (picture.State, time.Duration) {
			p := drawn(100, 100)
			p.Picture.Missing = render.Missing{Latin: r.Fonts.Latin == "Nope", Japanese: r.Fonts.Japanese == "No"}
			return p, 0
		}
		s.options.Live = config.NewLive(config.Parse([]byte("[fonts]\nlatin = \"Nope\"\n")).Settings)
	}, func(x *world) {
		x.pass(time.Second)
		x.has("Font not found: Nope")
		x.keys("j")
		x.hasNot("Font not found")
		x.sets("[fonts]\nlatin = \"Nope\"\njapanese = \"No\"\n")
		x.pass(time.Second)
		x.has("Fonts not found: Nope, No")
		x.sets("[fonts]\nlatin = \"Arial\"\n")
		x.pass(time.Second)
		x.hasNot("not found")
	})
}

// TestPicturesBesideAnother is for a program that takes the terminal over.
func TestPicturesBesideAnother(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, diagram, drawsAll(drawn(200, 100), 0), func(x *world) {
		x.pass(time.Second)
		x.m.pictures.leave()
		x.view = x.m.View()
		x.sees()
		x.m.pictures.back()
		x.view = x.m.View()
		if len(x.covered()) == 0 {
			t.Error("they do not come back")
		}
	})
}

// TestManyFormulas has a thousand arrive one by one, in one paragraph.
func TestManyFormulas(t *testing.T) {
	t.Parallel()
	const n = 1000
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "word $\\sqrt{x+%d}$ ", i)
	}
	i, updates := 0, 0
	in(t, 100, 40, b.String(), func(s setup) {
		s.world.easel.draw = func(render.Request) (picture.State, time.Duration) {
			i++
			return drawn(40, 20), time.Duration(i) * 5 * time.Millisecond
		}
		s.world.each = func(msg tea.Msg) {
			if _, ok := msg.(drawnMsg); ok {
				updates++
			}
		}
	}, func(x *world) {
		x.pass(time.Minute)
		if i != n {
			t.Errorf("drew %d", i)
		}
		if most := n*5/50 + 2; updates > most || updates == 0 {
			t.Errorf("they came in %d messages, want at most %d", updates, most)
		}
		for _, w := range x.easel.wanted() {
			if s := x.easel.Get(w.Request); s.Picture == nil {
				t.Fatal("one is not drawn")
			}
		}
		if n := len(x.covered()); n < 100 {
			t.Errorf("%d formulas are on the screen", n)
		}
	})
}

// TestMorePicturesThanAreWanted has only the nearest be asked for, in the tab that is
// shown before the others, and the rest when one comes to them.
func TestMorePicturesThanAreWanted(t *testing.T) {
	t.Parallel()
	many := func(name string) string {
		var b strings.Builder
		for i := range mostWanted + 500 {
			fmt.Fprintf(&b, "![a](%s%d.png)\n\n", name, i)
		}
		return b.String()
	}
	of := func(x *world, name string) (n, on int) {
		for _, w := range x.easel.wanted() {
			if strings.HasPrefix(filepath.Base(w.Source.File), name) {
				n++
				if w.Rows == 0 && !w.Behind {
					on++
				}
			}
		}
		return n, on
	}
	few := "![a](few.png)\n\n" + numbered(0, 40)
	in(t, 80, 24, few, all(beside("/k/b.md", many("b"), "/k/c.md", many("c")), drawsAll(drawn(40, 60), 0), func(s setup) {
		s.world.easel.forgets = true
	}), func(x *world) {
		x.pass(time.Minute)
		x.keys("tab")
		x.pass(time.Minute)
		x.keys("tab")
		x.pass(time.Minute)
		if n, on := of(x, "c"); n != mostWanted || on == 0 || len(x.easel.wanted()) != mostWanted {
			t.Errorf("%d pictures of the tab, %d of them on the screen, of %d", n, on, len(x.easel.wanted()))
		}
		first := fmt.Sprint(x.covered())
		x.keys("G")
		x.pass(time.Minute)
		if len(x.covered()) == 0 {
			t.Errorf("nothing is drawn at the end:\n%s", x.screen())
		}
		x.keys("g", "g")
		x.pass(time.Minute)
		if now := fmt.Sprint(x.covered()); now != first || first == "[]" {
			t.Errorf("the images are on %v, and were on %v", now, first)
		}
		x.keys("tab") // the first again
		x.pass(time.Minute)
		if n, _ := of(x, "few"); n != 1 || len(x.easel.wanted()) != mostWanted {
			t.Errorf("%d of the first tab, of %d", n, len(x.easel.wanted()))
		}
		if len(x.covered()) == 0 {
			t.Error("the image of the first tab is not drawn")
		}
	})
}

// TestPicturesUnderAList has no image be over a popup, and all of it be there
// again when that is closed.
func TestPicturesUnderAList(t *testing.T) {
	t.Parallel()
	for k := range popupKinds {
		for _, w := range []int{60, 120} {
			in(t, w, 40, diagram, all(manyFiles(3), drawsAll(drawn(2000, 760), 0)), func(x *world) {
				x.pass(time.Second)
				was := fmt.Sprint(x.covered())
				x.popup(k)
				r := x.m.over.box.Rect(x.m.popupScreen())
				seen := 0
				for _, c := range x.covered() {
					seen++
					if c.Overlaps(image.Rect(r.X, r.Y, r.X+r.W, r.Y+r.H)) {
						t.Errorf("popup %d: an image on %v is over %v", k, c, r)
					}
				}
				if seen == 0 {
					t.Errorf("popup %d: nothing is left of the image:\n%s", k, x.screen())
				}
				if x.keys("esc"); fmt.Sprint(x.covered()) != was {
					t.Errorf("popup %d: the image is on %v, not %v", k, x.covered(), was)
				}
			})
		}
	}
}

// TestPicturesBesideTheTree drags the edge of the column. The old image stays
// until the button is let go and a new one is there, and none waits but the last.
func TestPicturesBesideTheTree(t *testing.T) {
	t.Parallel()
	in(t, 120, 40, diagram, all(beside("/k/b.md", numbered(0, 40)), manyFiles(3), with(t, "files.view", "sidebar"), func(s setup) {
		s.world.easel.draw = func(r render.Request) (picture.State, time.Duration) {
			return drawn(r.Max.X, 300), time.Second
		}
	}), func(x *world) {
		beside := func() image.Rectangle {
			t.Helper()
			all := x.covered()
			if len(all) != 1 || all[0].Min.X <= x.m.side() || all[0].Max.X > x.m.w-barCells {
				t.Fatalf("beside a column of %d images are on %v:\n%s", x.m.side(), all, x.screen())
			}
			return all[0]
		}
		x.pass(3 * time.Second)
		was := beside()
		x.send(tea.MouseClickMsg{X: 30, Y: 9, Button: tea.MouseLeft})
		for at := 31; at <= 50; at++ {
			x.send(tea.MouseMotionMsg{X: at, Y: 9, Button: tea.MouseLeft})
			x.pass(20 * time.Millisecond)
			beside()
			if n := len(x.easel.wanted()); n != 1 {
				t.Errorf("%d pictures are asked for", n)
			}
		}
		x.send(tea.MouseReleaseMsg{X: 50, Y: 9, Button: tea.MouseLeft})
		x.pass(3 * time.Second)
		if is := beside(); is.Dx() >= was.Dx() || is.Min.X <= was.Min.X {
			t.Errorf("the image is on %v, after %v", is, was)
		}
		if w := x.easel.wanted(); len(w) != 1 || x.easel.Get(w[0].Request).Old {
			t.Errorf("the one of the size it has now is not there: %v", w)
		}
		x.disks[1].wait = func() time.Duration { return time.Second }
		x.keys("tab")
		if !x.m.doc().coming {
			t.Fatal("the next one is there at once")
		}
		beside() // that of the document before
	})
}
