package tui

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"
)

// longFront are settings whose summary takes three rows of a screen of 72 columns.
var longFront = func() string {
	var b strings.Builder
	for i := range 7 {
		fmt.Fprintf(&b, "a_name_of_many_cells_%d: 1\n", i)
	}
	return "---\n" + b.String() + "---\n\n"
}()

// rowsBefore is the first row of the document that has s.
func rowsBefore(x *world, s string) int {
	d := x.m.doc()
	for i, r := range d.rows.Rows(0, d.rows.Len()) {
		for _, seg := range r.Segs {
			if strings.Contains(seg.Text.String(), s) {
				return i
			}
		}
	}
	return -1
}

// TestStartSpace has the blank rows be there at the start, and nowhere else.
func TestStartSpace(t *testing.T) {
	t.Parallel()
	for name, front := range map[string]string{"plain": "", "front matter": "---\ntitle: a\n---\n\n"} {
		in(t, 100, 20, front+story(40)+"\n[to the story](#story)\n\n[up](#top)\n", nil, func(x *world) {
			d := x.m.doc()
			starts := func(when string) {
				x.t.Helper()
				if d.top != 0 || strings.TrimRight(x.row(0), " │┃") != "" || strings.TrimRight(x.row(1), " │┃") != "" || !strings.ContainsAny(x.row(2), "S▸") {
					x.t.Errorf("%s, %s: row %d is the first:\n%s", name, when, d.top, x.screen())
				}
			}
			starts("opened")
			x.keys("j")
			if strings.TrimRight(x.row(0), " │┃") != "" || d.top != 1 {
				x.t.Errorf("%s: they do not scroll:\n%s", name, x.screen())
			}
			x.keys("j")
			if !strings.ContainsAny(x.row(0), "S▸") {
				x.t.Errorf("%s: they stay:\n%s", name, x.screen())
			}
			x.keys("space", "g")
			starts("back at the top")
			x.keys("G")
			x.click(x.where("up"))
			starts("by a link to the top")
			// What is kept or edited there is the first row of the text
			if n := d.lineRead(); n != 1 {
				x.t.Errorf("%s: at the start line %d is read", name, n)
			}
			x.keys("m")
			if at := d.marks[0].at; at.Key != d.doc.Blocks[0].Key || at.Off != 0 {
				x.t.Errorf("%s: the bookmark is at %+v", name, at)
			}
			x.keys("space", "space", "'", "enter")
			starts("by a bookmark")
			if front != "" {
				return
			}
			x.keys("space", "space", "[")
			starts("at the heading before")
			x.keys("j", "]")
			if d.top == rowsBefore(x, "Story") {
				x.t.Errorf("the next heading is the one that is there:\n%s", x.screen())
			}
			x.keys("space", "o", "g", "enter")
			starts("by the outline")
			x.keys("G")
			x.click(x.where("to the story"))
			starts("by a link to the heading")
		})
	}
	in(t, 100, 20, story(40), func(s setup) { s.options.Sources[0].Heading = "story" }, func(x *world) {
		if x.m.doc().top != 0 {
			t.Errorf("it is opened at row %d", x.m.doc().top)
		}
	})
}

// TestStartSpaceLimits has them where there is room for them.
func TestStartSpaceLimits(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, story(40), shown, func(x *world) {
		for _, tt := range []struct{ w, h, want int }{{100, 30, 2}, {72, 30, 2}, {71, 30, 0}, {72, 10, 2}, {72, 9, 0}, {100, 1, 0}} {
			x.resize(tt.w, tt.h)
			if got := x.m.doc().rows.First(); got != tt.want {
				t.Errorf("%d by %d: %d blank rows, want %d", tt.w, tt.h, got, tt.want)
			}
		}
		x.resize(100, 30)
		x.changes("")
		if n := x.m.doc().rows.Len(); n != 0 {
			t.Errorf("an empty document has %d rows", n)
		}
	})
	// What is said in the place of a text begins where the text would
	in(t, 100, 20, "", func(s setup) {
		s.options.Sources[0] = Source{Name: s.options.Sources[0].Name, Read: failing(fs.ErrNotExist)}
	}, func(x *world) {
		if !strings.Contains(x.row(2), "File not found") {
			t.Errorf("it is told elsewhere:\n%s", x.screen())
		}
	})
}

// TestStartSpaceShort has documents that are nearly as long as the screen. The blank
// rows count as the others do, so that nothing moves when there is one more.
func TestStartSpaceShort(t *testing.T) {
	t.Parallel()
	for _, space := range []bool{true, false} {
		for more := -3; more <= 1; more++ {
			in(t, 100, 20, "- a\n", with(t, "end_space", space), func(x *world) {
				d, room := x.m.doc(), x.m.geometry().room
				src := strings.Repeat("- item\n", room+more-1) + "- last\n"
				x.changes(src)
				x.pass(10 * time.Second) // what is said of that is on the last row
				what := fmt.Sprintf("end_space %v, %d rows more than there is room for", space, more)
				if scrolls := d.maxTop(x.m) > 0; scrolls != (more > -leadRows) || d.bar(x.m).Shown() != scrolls {
					t.Errorf("%s: it goes to row %d", what, d.maxTop(x.m))
				}
				if x.keys("G"); !strings.Contains(x.screen(), "last") {
					t.Errorf("%s: the end is not seen:\n%s", what, x.screen())
				}
				for top := range leadRows + 1 {
					d.scroll(x.m, top)
					if d.top != top {
						continue
					}
					x.changes(src + strings.Repeat("- more\n", 100))
					if d.top != top {
						t.Errorf("%s: what is added moves row %d to %d", what, top, d.top)
					}
					x.changes(src)
				}
			})
		}
	}
}

// TestEndThroughShort is at the end of a document that has only the blank rows too
// many for a while, and is at its end again.
func TestEndThroughShort(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, story(40), all(with(t, "end_space", false), beside("/k/b.md", "Other.\n")), func(x *world) {
		d := x.m.doc()
		x.keys("G")
		x.changes(strings.Repeat("- item\n", x.m.geometry().room))
		if n := d.maxTop(x.m); n != leadRows {
			t.Fatalf("it goes to row %d", n)
		}
		x.keys("tab", "tab")
		x.pass(time.Second)
		x.changes(story(40))
		if d.top != d.maxTop(x.m) {
			t.Errorf("at %d of %d", d.top, d.maxTop(x.m))
		}
	})
}

// TestStartStays is at each of the first rows while the blank ones go and come back,
// and while all else changes.
func TestStartStays(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{"a title": story(40), "a summary": longFront + story(40)} {
		for top := range 6 {
			t.Run(fmt.Sprint(name, " ", top), func(t *testing.T) {
				t.Parallel()
				kept := newMemory(t)
				change := all(kept.keeps, shown, beside("/k/b.md", "Other.\n"))
				in(t, 72, 30, src, change, func(x *world) {
					d := x.m.doc()
					if n := rowsBefore(x, "Story") - leadRows; name == "a summary" && n < 4 {
						t.Fatalf("the summary and the blank row after it are only %d rows", n)
					}
					d.scroll(x.m, top)
					row := func(i int) string { return strings.TrimRight(x.row(i), " │┃") }
					was := row(max(leadRows-top, 0))
					stays := func(what string) {
						x.t.Helper()
						if d.rows.First() != leadRows || d.top != top {
							x.t.Fatalf("%s: row %d is the first", what, d.top)
						}
					}
					// Without them the same row is the first, or the one after them
					less := func(what string) {
						x.t.Helper()
						if want := max(top-leadRows, 0); d.rows.First() != 0 || d.top != want {
							x.t.Fatalf("%s: row %d is the first, and not %d", what, d.top, want)
						}
					}
					x.do(x.m.try("start_space", false))
					x.settle()
					less("start_space")
					if row(0) != was {
						x.t.Errorf("without them the first is %q, and was %q", row(0), was)
					}
					x.do(x.m.try("start_space", true))
					x.settle()
					stays("start_space")
					x.resize(72, 9)
					less("a low screen")
					x.resize(72, 30)
					stays("a low screen")
					x.resize(71, 30)
					x.resize(72, 30)
					stays("a narrow screen")
					x.changes(src + "More.\n")
					stays("more at the end")
					x.keys("tab", "tab")
					x.pass(time.Second)
					stays("another tab")
					x.ends()
				})
				begin(t, 72, 30, src+"More.\n", change, func(x *world) {
					if x.settle(); x.m.doc().top != top {
						t.Errorf("opened again, row %d is the first", x.m.doc().top)
					}
				})
			})
		}
	}
}

// TestStartFromNarrow has the start be the start on every screen: what is kept of it
// says nothing of blank rows.
func TestStartFromNarrow(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	in(t, 60, 30, story(40), kept.keeps, func(x *world) {
		x.keys("j", "k")
		x.resize(100, 30)
		if x.m.doc().top != 0 {
			t.Errorf("wider, row %d is the first", x.m.doc().top)
		}
		x.resize(60, 30)
		x.ends()
	})
	r, err := kept.Store.Load("/k/a.md")
	if err != nil || r.Reading == nil || !r.Reading.Head || r.Reading.Below != 0 {
		t.Fatalf("kept is %+v, %v", r.Reading, err)
	}
	begin(t, 100, 30, story(40), kept.keeps, func(x *world) {
		if x.settle(); x.m.doc().top != 0 || strings.TrimSpace(x.row(0)) != "" {
			t.Errorf("opened again at row %d:\n%s", x.m.doc().top, x.screen())
		}
	})
}

// TestSelectFromTheStart drags from the blank rows into the text.
func TestSelectFromTheStart(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "One two\n", nil, func(x *world) {
		col, row := x.where("two")
		x.down(col, row-2)
		x.move(col+2, row)
		x.up(col+2, row)
		x.copies("One two")
	})
}
