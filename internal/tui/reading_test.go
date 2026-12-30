package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
)

// isRead tells the rows with something to read. A picture is, and so is the source
// of an image that failed, though neither has a place in the text of its block.
func isRead(r layout.Row) bool {
	return hasText(r) || r.Block != nil && r.Block.Kind == doc.Picture && !r.Gap
}

// first is the place of the first text on the screen, by the rows alone.
func first(x *world) (key doc.Key, off int) {
	d := x.m.doc()
	for _, r := range d.rows.Rows(d.top, d.rows.Len()) {
		if isRead(r) {
			return r.Block.Key, max(r.Off, 0)
		}
	}
	return doc.Key{}, -1
}

// reads reports whether the first text on the screen is a row that shows a place,
// or in code that is cut, the row that would if it were not.
func reads(x *world, key doc.Key, off int) bool {
	d := x.m.doc()
	var rows []layout.Row // the first with text, and the next
	for _, r := range d.rows.Rows(d.top, d.rows.Len()) {
		if isRead(r) {
			if rows = append(rows, r); len(rows) == 2 {
				break
			}
		}
	}
	if len(rows) == 0 || rows[0].Block.Key != key {
		return false
	}
	r := rows[0]
	if r.Block.Kind == doc.Picture {
		return true // it has one place, in all of its rows
	}
	if d.plan.cut && (r.Block.Kind == doc.Code || r.Block.Kind == doc.Front) && r.Off <= off {
		return len(rows) == 1 || rows[1].Block != r.Block || rows[1].Off > off
	}
	end := 0 // the address of a link, which can be left out, is at the end of its text
	if len(rows) == 1 || rows[1].Block != r.Block || rows[1].Off != off {
		end = 1
	}
	if r.Block.Kind == doc.Table && r.Off <= off { // an empty cell has no segment
		t := r.Block.Text + "\n"
		if strings.IndexByte("\t\n", t[off]) >= 0 && !strings.Contains(t[r.Off:off], "\n") {
			return true
		}
	}
	return r.Off == off || slices.ContainsFunc(r.Segs, func(s layout.Seg) bool {
		return s.Off >= 0 && s.Off <= off && off < s.Off+s.Len+end
	})
}

// atSummary reports whether the summary at the top of the file is the first on
// the screen. It has no place of its own.
func atSummary(d *document) bool { return frontSummary(d.rows.Rows(d.top, d.top+1)[0]) }

// TestResize is at every row of a document, and makes the screen narrower and
// wider again.
func TestResize(t *testing.T) {
	t.Parallel()
	for _, path := range []string{walkthrough, blocks} {
		in(t, 110, 30, sample(t, path), with(t, "details.start", "open"), func(x *world) {
			d := x.m.doc()
			for row := range d.maxTop(x.m) { // the end has a rule of its own
				d.scroll(x.m, row)
				key, off := first(x)
				if off < 0 {
					continue
				}
				for _, w := range []int{90, 61, 40, 75, 52, 33} {
					x.resize(w, 30)
					if d.top < d.maxTop(x.m) && row > 0 && !reads(x, key, off) {
						x.t.Fatalf("%s: row %d is not read any more at %d columns:\n%s", path, row, w, x.screen())
					}
				}
				if x.resize(110, 30); d.top != row {
					x.t.Fatalf("%s: row %d is row %d after the screen was narrow for a while", path, row, d.top)
				}
			}
		})
	}
}

// TestHeight has the place survive a screen that has no room for it.
func TestHeight(t *testing.T) {
	t.Parallel()
	in(t, 80, 20, sample(t, walkthrough), with(t, "end_space", false), func(x *world) {
		d := x.m.doc()
		d.scroll(x.m, d.maxTop(x.m)-3)
		was := d.top
		x.resize(80, 60)
		if d.top >= was || d.top != d.maxTop(x.m) {
			t.Errorf("row %d of at most %d is the first on a higher screen", d.top, d.maxTop(x.m))
		}
		x.resize(80, 20)
		if d.top != was {
			t.Errorf("row %d is the first, and was %d", d.top, was)
		}
	})
}

// TestEnd stays at the end, unless something folds.
func TestEnd(t *testing.T) {
	t.Parallel()
	src := sample(t, walkthrough) + "\n<details><summary>more</summary>\n\n" + strings.Repeat("words of it\n\n", 30) + "</details>\n"
	for _, space := range []bool{true, false} {
		in(t, 100, 30, src, with(t, "end_space", space), func(x *world) {
			d := x.m.doc()
			x.keys("G")
			for _, w := range []int{60, 90, 45} {
				x.resize(w, 30)
				if d.top != d.maxTop(x.m) {
					t.Errorf("end_space %v, %d columns: at %d of %d", space, w, d.top, d.maxTop(x.m))
				}
			}
			key, off := first(x)
			x.clickOn("more")
			x.has("▾ more")
			if !reads(x, key, off) {
				t.Errorf("end_space %v: the fold moved the text:\n%s", space, x.screen())
			}
		})
	}
}

// TestEndAndFolds has the settings fold and unfold what is long while the end is
// on the screen.
func TestEndAndFolds(t *testing.T) {
	t.Parallel()
	src := sample(t, walkthrough) + "\n<details><summary>more</summary>\n\n" + strings.Repeat("words of it\n\n", 200) + "</details>\n\nlast\n"
	for _, space := range []bool{true, false} {
		in(t, 100, 30, src, with(t, "end_space", space, "details.start", "closed"), func(x *world) {
			x.keys("G")
			key, off := first(x)
			for _, v := range []string{"open", "closed", "open"} {
				x.do(x.m.try("details.start", v))
				x.settle()
				if !reads(x, key, off) {
					t.Errorf("end_space %v, %s: another text is read:\n%s", space, v, x.screen())
				}
			}
		})
	}
}

// TestSettingsKeepThePlace changes every setting to each of its values.
func TestSettingsKeepThePlace(t *testing.T) {
	t.Parallel()
	src := sample(t, blocks)
	for _, s := range config.All() {
		values := s.Choices(config.Default())
		if s.Name == "text.width" {
			values = []any{20, 45, 80, config.FullWidth}
		}
		for _, v := range values {
			in(t, 100, 20, src, with(t, "details.start", "open"), func(x *world) {
				d := x.m.doc()
				for row := d.rows.First() + 1; row < d.maxTop(x.m); row += 3 { // those before are in TestStartStays
					d.scroll(x.m, row)
					key, off := first(x)
					if off < 0 {
						continue
					}
					was := s.Get(x.m.settings)
					x.do(x.m.try(s.Name, v))
					x.settle()
					if got := s.Get(x.m.settings); got != v {
						x.t.Fatalf("%s is %v, not %v", s.Name, got, v)
					}
					_, shown := d.rows.RowOf(doc.Place{Key: key, Off: off})
					if shown && d.top < d.maxTop(x.m) && !reads(x, key, off) {
						x.t.Fatalf("%s = %v moved row %d:\n%s", s.Name, v, row, x.screen())
					}
					x.do(x.m.try(s.Name, was))
					x.settle()
					if d.top != row {
						x.t.Fatalf("%s = %v and back has row %d where %d was", s.Name, v, d.top, row)
					}
				}
			})
		}
	}
}

func TestFold(t *testing.T) {
	t.Parallel()
	src := "---\ntitle: a\ntags: b\n---\n\n# Top\n\n<details><summary>first</summary>\n\nin the first\n\n<details><summary>inner</summary>\n\ndeep\n\n</details>\n\n</details>\n\n" +
		strings.Repeat("some text\n\n", 40)
	in(t, 60, 20, src, nil, func(x *world) {
		x.clickOn("first") // the text does
		x.has("▾ first", "in the first", "▸ inner")
		x.clickOn("inner")
		x.has("▾ inner", "deep")
		x.clickOn("▾ first") // and so does the mark
		x.has("▸ first")
		x.hasNot("in the first")
		x.keys("O")
		x.has("deep", "title: a")
		x.keys("C")
		x.has("▸ first")
		x.hasNot("deep", "title: a")
	})
	// What is pressed stays on the screen, also at the very top.
	in(t, 60, 20, src, nil, func(x *world) {
		x.clickOn("front matter")
		x.has("title: a")
		if x.m.doc().top != 0 {
			t.Errorf("row %d is the first", x.m.doc().top)
		}
	})
	// One who reads inside of what is folded is at its summary, and back there
	// when all is opened again.
	in(t, 60, 20, src, nil, func(x *world) {
		x.keys("O")
		d := x.m.doc()
		for !strings.Contains(x.row(0), "deep") {
			x.keys("j")
		}
		was := d.top
		x.keys("C")
		if !strings.Contains(x.row(0), "▸ first") {
			t.Errorf("not at the summary:\n%s", x.screen())
		}
		x.keys("O")
		if d.top != was {
			t.Errorf("row %d is the first, and was %d", d.top, was)
		}
		// But a press opens what is seen, and leaves it where it is
		x.keys("C")
		x.clickOn("▸ first")
		if !strings.Contains(x.row(0), "▾ first") {
			t.Errorf("the press moved the summary:\n%s", x.screen())
		}
	})
	// Only the text can be pressed, and only where the button went down.
	in(t, 60, 20, src, nil, func(x *world) {
		x.click(50, 5)
		x.hasNot("in the first")
		// One that is dragged away and back is no press
		x.has("▸ first")
		y := slices.IndexFunc(x.lines(), func(l string) bool { return strings.Contains(l, "▸ first") })
		x.send(tea.MouseClickMsg{X: 4, Y: y, Button: tea.MouseLeft})
		x.send(tea.MouseMotionMsg{X: 5, Y: y, Button: tea.MouseLeft})
		x.send(tea.MouseReleaseMsg{X: 4, Y: y, Button: tea.MouseLeft})
		x.hasNot("in the first")
		x.click(4, y)
		x.has("in the first")
	})
}

func TestScroll(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for i := range 100 {
		fmt.Fprintf(&b, "%d. item\n", i+1)
	}
	in(t, 60, 25, b.String(), with(t, "end_space", false), func(x *world) {
		d := x.m.doc()
		for _, tt := range []struct {
			do   func()
			want int
		}{
			{func() { x.keys("k") }, 0},
			{func() { x.keys("j", "down") }, 2},
			{func() { x.keys("k") }, 1},
			{func() { x.keys("space") }, 19},
			{func() { x.keys("pgdown") }, 37},
			{func() { x.keys("b", "up") }, 18},
			{func() { x.wheel(mouseDown, 0) }, 21},
			{func() { x.wheel(mouseUp, 0) }, 18},
			{func() { x.keys("G") }, 80},
			{func() { x.keys("space", "j") }, 80},
			{func() { x.keys("pgup") }, 62},
			{func() { x.keys("home") }, 0},
			{func() { x.keys("end", "g") }, 0},
		} {
			if tt.do(); d.top != tt.want {
				t.Errorf("row %d is the first, want %d", d.top, tt.want)
			}
		}
	})
	in(t, 60, 25, b.String(), nil, func(x *world) {
		if x.keys("G"); x.m.doc().top != 90 { // half of the screen is blank
			t.Errorf("row %d is the first at the end", x.m.doc().top)
		}
	})
	in(t, 60, 25, "a\n", nil, func(x *world) {
		if x.keys("G", "j"); x.m.doc().top != 0 {
			t.Error("a document that is all there scrolls")
		}
	})
}

func TestHeadings(t *testing.T) {
	t.Parallel()
	src := "# One\n\n" + strings.Repeat("a\n\n", 20) + "## Two\n\n" + strings.Repeat("b\n\n", 20) +
		"<details><summary>folded</summary>\n\n## Hidden\n\n</details>\n\n## Three\n\n" + strings.Repeat("c\n\n", 30)
	in(t, 60, 20, src, nil, func(x *world) {
		for _, tt := range []struct{ key, want string }{
			{"]", "Two"}, {"]", "Three"}, {"]", "Three"}, {"[", "Two"}, {"[", "One"}, {"[", "One"},
		} {
			if x.keys(tt.key); !strings.Contains(x.row(0), tt.want) {
				t.Errorf("%s is not at %s:\n%s", tt.key, tt.want, x.screen())
			}
		}
	})
	at := func(heading string) func(setup) {
		return func(s setup) { s.options.Sources[0].Heading = heading }
	}
	in(t, 60, 20, src, at("hidden"), func(x *world) {
		if !strings.Contains(x.row(0), "Hidden") {
			t.Errorf("not at the heading:\n%s", x.screen())
		}
		x.resize(40, 20)
		if !strings.Contains(x.row(0), "Hidden") {
			t.Errorf("not at the heading on a smaller screen:\n%s", x.screen())
		}
	})
	in(t, 60, 20, src, at("nope"), func(x *world) {
		x.has("Heading not found: #nope")
		if x.keys("j"); x.m.doc().top != 1 {
			t.Error("the key did not scroll")
		}
		x.hasNot("Heading not found")
	})
}

// TestLongSummary is in the middle of the summary at the top of a file, which
// has several rows on a narrow screen.
func TestLongSummary(t *testing.T) {
	t.Parallel()
	src := "---\nsome: 1\nmore: 2\nnames: 3\nthan: 4\nfit: 5\n---\n\n# Title\n\n" + strings.Repeat("words\n\n", 40)
	in(t, 16, 10, src, nil, func(x *world) {
		x.keys("j", "j")
		if !atSummary(x.m.doc()) {
			x.t.Fatalf("the summary is too short:\n%s", x.screen())
		}
		x.resize(100, 10)
		x.has("front matter")
		if x.resize(16, 10); x.m.doc().top != 2 {
			t.Errorf("row %d is the first, and was 2", x.m.doc().top)
		}
	})
}
