package tui

import (
	"fmt"
	"image"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
	"weak"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/babarot/teletext/internal/picture"
	"github.com/babarot/teletext/internal/picture/render"
)

// large is a picture that is shown much larger than it is made.
func large(w, h int, sum uint64) picture.State {
	s := drawn(20, 20)
	s.Size, s.Picture.Size, s.Sum = image.Pt(w, h), image.Pt(w, h), sum
	return s
}

// each draws every picture with pixels of its own.
func each(w, h int) func(setup) {
	return func(s setup) {
		n := uint64(0)
		s.world.easel.draw = func(render.Request) (picture.State, time.Duration) {
			n++
			return large(w, h, n), 0
		}
	}
}

func images(from, n, apart int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "![](%d.png)\n\n%s", from+i, numbered(from+i, apart))
	}
	return b.String()
}

// TestSupplyStays goes up and down in a document, and to another tab and back. No image is
// sent a second time.
func TestSupplyStays(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, images(0, 3, 20), all(each(300, 200), beside("/k/b.md", images(5, 1, 3))), func(x *world) {
		x.pass(time.Second)
		x.sees(image.Rect(2, 2, 32, 12))
		for range 3 {
			x.keys("G")
			x.pass(time.Second)
			x.keys("g")
			x.pass(time.Second)
			for range 40 {
				x.keys("j")
			}
			x.pass(time.Second)
			x.keys("g", "tab")
			x.pass(time.Second)
			if len(x.covered()) != 1 {
				t.Errorf("images are at %v:\n%s", x.covered(), x.screen())
			}
			x.keys("tab")
			x.pass(time.Second)
		}
		if n, dropped, _ := x.wall.counts(); n != 4 || dropped != 0 {
			t.Errorf("of 4 images there are %v", x.wall)
		}
	})
}

// rests looks whether nothing is sent any more while nothing happens.
func (x *world) rests() {
	x.t.Helper()
	x.pass(5 * time.Second)
	was := x.wall.String()
	x.send(nil)
	if x.pass(5 * time.Second); x.wall.String() != was {
		x.t.Errorf("while nothing happens there were %s, and are %v", was, x.wall)
	}
	if x.wall.lost > 0 {
		x.t.Errorf("the terminal had to drop %d", x.wall.lost)
	}
	if x.wall.most > mostHeld {
		x.t.Errorf("it had %d MiB", x.wall.most>>20)
	}
}

// TestSupplyLimit scrolls through more than there is room for.
func TestSupplyLimit(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, images(0, 30, 1), func(s setup) {
		each(1800, 1000)(s)
		s.world.shows.CellWidth, s.world.shows.CellHeight = 20, 40
	}, func(x *world) {
		x.rests()
		for range 30 {
			x.keys("space")
			x.pass(500 * time.Millisecond)
			if len(x.covered()) == 0 {
				t.Errorf("no image is there:\n%s", x.screen())
			}
		}
		x.rests()
		if n, dropped, has := x.wall.counts(); n != 30 || dropped == 0 || has < 10 {
			t.Errorf("of 30 images there are %v", x.wall)
		}
	})
}

// TestSupplyOfTheLargest has images of 54 MiB each. Two have room at once: a third that is
// near waits, and once it is seen too all are made of fewer pixels.
func TestSupplyOfTheLargest(t *testing.T) {
	t.Parallel()
	in(t, 100, 100, images(0, 3, 0), func(s setup) {
		each(3520, 4000)(s)
		s.world.shows.CellWidth, s.world.shows.CellHeight = 40, 80
	}, func(x *world) {
		x.rests()
		if n, _, _ := x.wall.counts(); n != 2 || len(x.covered()) != 2 {
			t.Fatalf("there are %v, seen at %v", x.wall, x.covered())
		}
		for range 10 {
			x.keys("j")
		}
		x.rests()
		if _, _, has := x.wall.counts(); has != 3 || len(x.covered()) != 3 {
			t.Errorf("there are %v, seen at %v", x.wall, x.covered())
		}
		x.keys("g")
		x.rests()
		for id := range x.wall.has {
			if is := x.wall.has[id]; is.bytes() < 50<<20 {
				t.Errorf("it stays at %v", is.size)
			}
		}
	})
}

// TestSupplyWhileTheSizeChanges has the screen be erased while an image is half sent, and
// be another size many times. They are sent again once that is over, and one that is far when
// it is come back to.
func TestSupplyWhileTheSizeChanges(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, images(0, 1, 100)+images(1, 1, 20), each(300, 200), func(x *world) {
		x.pass(time.Second)
		sent, _, _ := x.wall.counts()
		if sent != 1 {
			t.Fatalf("there are %v", x.wall)
		}
		x.keys("G")
		x.pass(time.Second)
		for h := range 10 {
			x.resize(60, 21+h)
			x.pass(50 * time.Millisecond)
		}
		if n, _, _ := x.wall.counts(); n != 2 {
			t.Errorf("while it changes there are %v", x.wall)
		}
		x.pass(time.Second)
		if n, _, _ := x.wall.counts(); n != 3 {
			t.Errorf("then there are %v", x.wall)
		}
		x.keys("g")
		x.pass(time.Second)
		if n, _, _ := x.wall.counts(); n != 4 || len(x.covered()) != 1 {
			t.Errorf("at the first there are %v", x.wall)
		}
		x.rests()
	})
}

// TestSupplyHalfSent has the terminal be taken away and the screen be erased at each
// moment while images are sent.
func TestSupplyHalfSent(t *testing.T) {
	t.Parallel()
	for wait := range 12 {
		for _, how := range []string{"editor", "size", "end"} {
			in(t, 60, 20, images(0, 4, 0), func(s setup) {
				s.world.easel.draw = func(r render.Request) (picture.State, time.Duration) {
					p := noise(500, 300, r.Source.File)
					return p, 0
				}
			}, func(x *world) {
				x.pass(time.Duration(wait) * time.Millisecond)
				switch how {
				case "editor": // which looks whether they are gone
					x.keys("e")
				case "size":
					x.resize(60, 21)
				case "end":
					x.leaves()
					return
				}
				x.rests()
				if len(x.covered()) == 0 {
					t.Errorf("%s after %d ms: no image is there: %v", how, wait, x.wall)
				}
			})
		}
	}
}

// noise is a picture that cannot be made small.
func noise(w, h int, name string) picture.State {
	s := drawn(w, h)
	v := uint32(len(name))
	for _, r := range name {
		v = v*31 + uint32(r) //nolint:gosec // any number will do
	}
	s.Sum = uint64(v)
	for i := range s.Picture.Image.Pix {
		v = v*1664525 + 1013904223
		s.Picture.Image.Pix[i] = uint8(v >> 24) //nolint:gosec // it fits
		if i%4 == 3 {
			s.Picture.Image.Pix[i] = 0xff
		}
	}
	return s
}

// TestSupplyOfAChangedFile has a file have other pixels when it is read again, and then
// the same.
func TestSupplyOfAChangedFile(t *testing.T) {
	t.Parallel()
	sum := uint64(1)
	in(t, 60, 20, images(0, 1, 3), func(s setup) {
		s.world.easel.draw = func(render.Request) (picture.State, time.Duration) { return large(100, 100, sum), 0 }
	}, func(x *world) {
		x.pass(time.Second)
		x.disk.write(x.disk.says())
		x.pass(time.Second)
		if n, _, _ := x.wall.counts(); n != 1 {
			t.Errorf("the same is sent again: %v", x.wall)
		}
		sum = 2
		x.disk.write(x.disk.says())
		x.pass(time.Second)
		if n, _, _ := x.wall.counts(); n != 2 {
			t.Errorf("what changed is not sent: %v", x.wall)
		}
	})
}

// TestSupplyHoldsNoDocument has the text of a document be another one after the terminal
// could not be written to, when nothing more is looked for. Nothing may hold the one before.
func TestSupplyHoldsNoDocument(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, images(0, 1, 3), drawsAll(drawn(100, 100), 0), func(x *world) {
		x.pass(time.Second)
		was := weak.Make(x.m.doc().rows)
		x.m.pictures.supply.wire.broken.Store(true)
		x.disk.write("Another text.\n")
		x.pass(time.Minute)
		x.has("Another text.")
		for range 5 {
			runtime.GC()
		}
		if was.Value() != nil {
			t.Error("something still has the rows")
		}
	})
}

// TestSupplyInstead has the image for other colors be on the screen until the new one is
// there, cut to the box of that.
func TestSupplyInstead(t *testing.T) {
	t.Parallel()
	in(t, 60, 30, diagram+"\nAfter.\n", func(s setup) {
		s.world.easel.draw = func(r render.Request) (picture.State, time.Duration) {
			if r.Colors.Text.R < 0x80 {
				return large(150, 100, 2), time.Second
			}
			return large(200, 100, 1), 0
		}
	}, func(x *world) {
		x.pass(time.Second)
		x.sees(image.Rect(2, 2, 22, 7))
		x.sets("[theme]\nmode = \"light\"\nlight = \"github-light\"\n")
		x.pass(500 * time.Millisecond)
		if len(x.covered()) != 1 {
			t.Errorf("nothing is there meanwhile:\n%s", x.screen())
		}
		x.pass(2 * time.Second)
		x.sees(image.Rect(2, 2, 17, 7))
	})
}

// TestSupplyOfLinks has an image be a link, as a badge is.
func TestSupplyOfLinks(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, "[![a](a.png)](https://example.com) and ![b](b.png) here\n", drawsAll(drawn(40, 20), 0), func(x *world) {
		x.pass(time.Second)
		if n := len(x.covered()); n != 2 {
			t.Errorf("%d of 2 images are there:\n%s", n, x.screen())
		}
	})
}

// TestSupplyNearby has the images that are near be sent before they are seen, and those
// that are far not.
func TestSupplyNearby(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, images(0, 1, 5)+images(1, 1, 100)+images(2, 1, 5), each(100, 100), func(x *world) {
		x.pass(time.Second)
		if n, _, _ := x.wall.counts(); n != 2 {
			t.Errorf("of the first two there are %v", x.wall)
		}
	})
}

// TestSupplyOfAThousand has more small images on the screen than are easily looked
// through, and only the last be another one.
func TestSupplyOfAThousand(t *testing.T) {
	t.Parallel()
	const n = 1500
	src := strings.Repeat("![a](a.png)", n) + "![b](b.png)\n"
	in(t, 100, 40, src, func(s setup) {
		s.world.easel.draw = func(r render.Request) (picture.State, time.Duration) {
			return large(10, 20, uint64(len(r.Source.File))+uint64(r.Source.File[len(r.Source.File)-5])), 0
		}
	}, func(x *world) {
		x.pass(5 * time.Second)
		if sent, _, _ := x.wall.counts(); sent != 2 {
			t.Errorf("of 2 images there are %v", x.wall)
		}
		tiles := strings.Count(x.view.Content, string(kitty.Placeholder))
		if tiles != n+1 {
			t.Errorf("%d of %d are seen:\n%s", tiles, n+1, x.screen())
		}
	})
}

// TestSupplyOfManySmall has more images than are kept, though all would have room.
func TestSupplyOfManySmall(t *testing.T) {
	t.Parallel()
	p := newEasel().pictures()
	m := &model{pictures: p}
	s := p.supply
	p.draws.(*easel).draw = func(render.Request) (picture.State, time.Duration) { return picture.State{}, 0 } //nolint:errcheck,forcetypeassert // it is one
	seen := map[int]bool{}
	for i := range 3 * mostKept {
		s.views++
		r := render.Request{Width: i}
		p.draws.(*easel).states[r] = large(10, 20, uint64(i+1)) //nolint:errcheck,forcetypeassert,gosec // as above
		f := fitted{uint64(i + 1), 1, 1, image.Pt(10, 20)}      //nolint:gosec // as above
		take, _ := s.next(m, []due{{f, f.box(), r}})
		if len(take) != 1 {
			t.Fatalf("the image %d is not sent", i)
		}
		m.onSupplied(suppliedMsg{take, arrival{1, s.wire.stage()}})
		seen[take[0].to.id] = true
	}
	if len(s.all) != mostKept || len(s.whole) != mostKept || len(s.of) > mostKept || len(seen) != 3*mostKept {
		t.Errorf("%d are kept, and %d numbers were there", len(s.all), len(seen))
	}
}

// wideEnv has the test binary run only the part of TestSupplyOfWideCells that is for
// a computer that says that characters are two cells wide of which nobody knows. That
// is found out once in a process.
const wideEnv = "RUNEWIDTH_EASTASIAN"

// TestSupplyOfWideCells has Bubble Tea put the images there where a tile would be two
// cells wide.
func TestSupplyOfWideCells(t *testing.T) {
	t.Parallel()
	if os.Getenv(wideEnv) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestSupplyOfWideCells$", "-test.v") //nolint:gosec // it is this program
		cmd.Env = append(os.Environ(), wideEnv+"=1")
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS: TestSupplyOfWideCells") {
			t.Errorf("%v: %s", err, out)
		}
		return
	}
	in(t, 60, 20, diagram, drawsAll(drawn(200, 100), 0), func(x *world) {
		x.pass(time.Second)
		if n, _, _ := x.wall.counts(); n != 0 || len(x.view.Images) != 1 || strings.ContainsRune(x.view.Content, kitty.Placeholder) {
			t.Errorf("Bubble Tea has %d images, and there are %v:\n%s", len(x.view.Images), x.wall, x.view.Content)
		}
	})
}

// TestSupplyNot has the images go through Bubble Tea where a terminal has no tiles.
func TestSupplyNot(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, diagram, func(s setup) {
		drawsAll(drawn(200, 100), 0)(s)
		s.world.shows.Protocol = tea.ImageProtocolSixel
	}, func(x *world) {
		x.pass(time.Second)
		if n, _, _ := x.wall.counts(); n != 0 || len(x.view.Images) != 1 {
			t.Errorf("there are %v, and Bubble Tea has %d", x.wall, len(x.view.Images))
		}
	})
}
