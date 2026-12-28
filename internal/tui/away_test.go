package tui

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
	"weak"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/state"
	"github.com/babarot/teletext/internal/text"
)

// lets has all documents in the back be let go of at once.
func (x *world) lets() { x.m.spare = 0 }

// isAway fails unless a document has nothing but its text.
func (x *world) isAway(d *document) {
	x.t.Helper()
	if d.away == nil || d.doc != nil || d.rows != nil {
		x.t.Fatalf("%s is not let go of", d.src.Path)
	}
}

// TestLetsGo has the documents that were left the longest ago be let go of, and
// no more of them than have to be.
func TestLetsGo(t *testing.T) {
	t.Parallel()
	src := story(40)
	in(t, 70, 16, src, beside("/k/b.md", src+"B", "/k/c.md", src+"C", "/k/d.md", src+"D"), func(x *world) {
		is := func() (out string) {
			for _, d := range x.m.docs {
				switch {
				case d.away != nil:
					out += "a"
				case d.rows != nil:
					out += "r"
				default:
					out += "-"
				}
			}
			return out
		}
		x.keys("tab", "tab", "tab")
		if got := is(); got != "rrrr" {
			t.Fatalf("%s with little of them", got)
		}
		x.m.spare = x.m.docs[0].weight() * 5 / 2 // room for two
		x.keys("j")
		if got := is(); got != "arrr" {
			t.Errorf("%s, and the first was left the longest ago", got)
		}
		x.keys("tab") // to the first
		if got := is(); got != "rarr" {
			t.Errorf("%s, and the second was", got)
		}
		x.m.spare = 0
		x.keys("j")
		if got := is(); got != "raaa" {
			t.Errorf("%s, and there is no room", got)
		}
		x.pass(time.Minute)
		x.has("Paragraph 1.")
	})
}

// TestLetsGoOfMemory has nothing hold a tree that was let go of.
func TestLetsGoOfMemory(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	in(t, 70, 16, story(40), all(kept.keeps, beside("/k/b.md", "The other.\n")), func(x *world) {
		x.keys("O", "m", "/")
		x.types("words")
		x.keys("enter", "'", "esc")
		x.pass(time.Second)
		was := weak.Make(x.m.shown.doc)
		x.lets()
		x.keys("tab")
		x.pass(time.Minute)
		x.isAway(x.m.docs[0])
		for range 5 {
			runtime.GC()
		}
		if was.Value() != nil {
			t.Error("something still has the tree")
		}
	})
}

// TestLetsGoForAnother has a document be followed by one that nothing is kept of.
func TestLetsGoForAnother(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, story(40), all(newMemory(t).keeps, func(s setup) {
		s.options.Sources = append(s.options.Sources, Source{Name: text.Const("(stdin)"), Read: once("Piped.\n")})
	}), func(x *world) {
		x.keys("space")
		x.pass(time.Minute)
		was := weak.Make(x.m.shown.doc)
		x.lets()
		x.keys("tab")
		x.pass(time.Minute)
		x.isAway(x.m.docs[0])
		for range 5 {
			runtime.GC()
		}
		if was.Value() != nil {
			t.Error("something still has the tree")
		}
	})
}

// TestComesBack has a document be as it was left.
func TestComesBack(t *testing.T) {
	t.Parallel()
	src := "[one](#story) and [two](#story)\n\n" + story(60)
	for _, tt := range []struct {
		name string
		do   func(x *world)
	}{
		{"at the start", func(*world) {}},
		{"unfolded in the middle", func(x *world) { x.keys("O"); x.to("Paragraph 25.") }},
		{"at the end", func(x *world) { x.keys("O", "G") }},
		{"folded", func(x *world) { x.keys("O"); x.to("Paragraph 25."); x.keys("C") }},
		{"bookmarked", func(x *world) { x.keys("O"); x.to("Paragraph 9."); x.keys("m") }},
		{"on a link", func(x *world) { x.keys("n", "n") }},
		{"after a jump", func(x *world) { x.keys("O"); x.to("Paragraph 25."); x.keys("o", "enter") }},
	} {
		in(t, 100, 20, src, all(newMemory(t).keeps, plainBar(t), beside("/k/b.md", "The other.\n")), func(x *world) {
			tt.do(x)
			x.pass(time.Minute)
			d := x.m.shown
			was, on, marks, back := x.screen(), d.focus.on, fmt.Sprint(d.marks), len(d.trail.back)
			x.lets()
			for range 3 {
				x.keys("tab")
				x.pass(time.Minute)
				x.isAway(d)
				x.keys("shift+tab")
				x.pass(time.Minute)
				if got := x.screen(); got != was {
					t.Fatalf("%s: it comes back as\n%swant\n%s", tt.name, got, was)
				}
				is := d.focus.on
				if (is.Block == nil) != (on.Block == nil) || is.Link != on.Link || is.Block != nil && is.Block.Key != on.Block.Key {
					t.Errorf("%s: %+v is chosen, and it was %+v", tt.name, is, on)
				}
				if got := fmt.Sprint(d.marks); got != marks || len(d.trail.back) != back {
					t.Errorf("%s: it has the bookmarks %s and %d places, and had %s and %d", tt.name, got, len(d.trail.back), marks, back)
				}
			}
			if x.disk.reads != 1 {
				t.Errorf("%s: it was read %d times", tt.name, x.disk.reads)
			}
		})
	}
}

// TestAwayAndTheFile has the file change while its document is let go of.
func TestAwayAndTheFile(t *testing.T) {
	t.Parallel()
	src := story(40)
	setup := func(f func(x *world, d *document)) {
		in(t, 100, 16, src, all(shown, beside("/k/b.md", "The other.\n")), func(x *world) {
			x.to("Paragraph 9.")
			x.keys("O")
			x.lets()
			x.keys("tab")
			x.pass(aSecond)
			x.isAway(x.m.docs[0])
			f(x, x.m.docs[0])
		})
	}
	comes := func(x *world, want string) {
		t.Helper()
		x.keys("shift+tab")
		x.pass(2 * time.Second)
		if !strings.Contains(x.row(0), "Paragraph 9.") {
			t.Errorf("another text is read:\n%s", x.screen())
		}
		x.has(want)
	}
	setup(func(x *world, d *document) {
		x.disk.write("New.\n\n" + src)
		x.pass(3 * time.Second)
		x.hasDots("changed", "a.md")
		if !d.due() || x.disk.reads != 1 {
			t.Errorf("due %v after %d reads", d.due(), x.disk.reads)
		}
		comes(x, "File changed, reloaded (lines 1-2)")
	})
	setup(func(x *world, d *document) {
		x.disk.lose(errGone)
		x.pass(8 * time.Second)
		if _, strike := x.tabRun("a.md"); !strike || !d.gone() {
			t.Errorf("struck %v, gone %v", strike, d.gone())
		}
		if b := d.place(x.m); b.there.Err == nil {
			t.Error("the history would not know that its text is nowhere else")
		}
		comes(x, "Paragraph 9.")
		x.keys("tab")
		x.pass(time.Second)
		x.isAway(d)
		x.disk.back()
		x.pass(8 * time.Second)
		comes(x, "Paragraph 9.")
	})
	setup(func(x *world, _ *document) { // while it comes back
		x.layout = func() time.Duration { return time.Second }
		x.keys("shift+tab")
		x.pass(100 * time.Millisecond)
		x.disk.write("New.\n\n" + src)
		x.pass(4 * time.Second)
		if !strings.Contains(x.row(0), "Paragraph 9.") {
			t.Errorf("another text is read:\n%s", x.screen())
		}
		x.has("File changed, reloaded (lines 1-2)")
	})
	setup(func(x *world, d *document) { // left while it comes back, on another screen
		x.layout = func() time.Duration { return time.Second }
		x.keys("shift+tab")
		x.pass(100 * time.Millisecond)
		x.keys("tab")
		x.pass(5 * time.Second)
		x.isAway(d)
		x.resize(80, 16)
		x.pass(5 * time.Second)
		comes(x, "Paragraph 9.")
	})
}

// TestAwayOnce has what can be read only once stay.
func TestAwayOnce(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"", "/k/pipe"} {
		reads := 0
		read := func(ctx context.Context) (string, files.Stamp, error) {
			reads++
			return once(story(40))(ctx)
		}
		in(t, 70, 16, "First.\n", func(s setup) {
			s.options.Sources = append(s.options.Sources, Source{Path: path, Name: text.Const("piped"), Read: read})
		}, func(x *world) {
			x.keys("tab")
			x.to("Paragraph 9.")
			x.lets()
			for range 2 {
				x.keys("tab")
				x.pass(time.Minute)
				x.isAway(x.m.docs[1])
				x.keys("tab")
				x.pass(time.Minute)
				if !strings.Contains(x.row(0), "Paragraph 9.") || reads != 1 {
					t.Errorf("after %d reads:\n%s", reads, x.screen())
				}
			}
		})
	}
}

// TestAwayIsKept has what is written of a document that is let go of be what it
// was when it was left.
func TestAwayIsKept(t *testing.T) {
	t.Parallel()
	for _, end := range []string{"end", "close"} {
		kept, at := newMemory(t), ""
		setup := all(kept.keeps, beside("/k/b.md", "The other.\n"))
		in(t, 80, 20, sentences(0, 90), setup, func(x *world) {
			x.keys("space", "m")
			at = x.firstText()
			x.lets()
			x.keys("tab")
			x.pass(5 * time.Second)
			x.isAway(x.m.docs[0])
			// Another program has it open too, and is at its start
			now, err := doc.Parse(context.Background(), sentences(0, 90))
			if err != nil {
				t.Fatal(err)
			}
			tr := now.Traces([]doc.Place{{Key: now.Blocks[0].Key}})
			if _, err := kept.Store.Save(context.Background(), "/k/a.md", state.Change{Reading: &state.Reading{Sum: state.Sum(sentences(0, 90)), Trace: tr[0]}}); err != nil {
				t.Fatal(err)
			}
			if end == "close" {
				x.m.docs[0].drop()
				x.do(x.m.closeMany())
				x.pass(5 * time.Second)
			}
			x.ends()
		})
		in(t, 80, 20, sentences(0, 90), setup, func(x *world) {
			if x.firstText() != at {
				t.Errorf("%s: it is at %q, and was at %q", end, x.firstText(), at)
			}
			if n := len(kept.marked(t, "/k/a.md")); n != 1 {
				t.Errorf("%s: %d bookmarks are kept", end, n)
			}
			// Taken away in the list, while it is let go of
			x.lets()
			x.keys("tab")
			x.pass(time.Second)
			x.isAway(x.m.docs[0])
			x.keys("'")
			x.pass(time.Second)
			x.has(" Bookmarks ")
			x.keys("x", "esc")
			x.pass(5 * time.Second)
			if n := len(kept.marked(t, "/k/a.md")); n != 0 {
				t.Errorf("%s: %d bookmarks are kept that were taken away", end, n)
			}
		})
	}
}

// TestAwayInLessTime goes to a place in a version that was given less time than
// what is there, though both say the same.
func TestAwayInLessTime(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, strings.Repeat("Words.\n\n", 3)+story(40), nil, func(x *world) {
		x.keys("O")
		now := x.m.shown.doc
		old, err := doc.Seed{Source: now.Source(), Slow: 6}.Parse(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		last := old.Blocks[len(old.Blocks)-1]
		if now.Block(last.Key) != nil {
			t.Fatal("they are the same")
		}
		b := x.m.shown.here(x.m)
		b.slow, b.held = 6, spot{at: doc.Place{Key: last.Key}}
		if b.seed() == now.Seed() {
			t.Fatal("they are taken for the same")
		}
		x.m.shown.reviving = b
		x.do(x.m.shown.resume(x.m))
		x.settle()
		at := now.Block(x.m.shown.held.at.Key)
		if x.m.shown.reviving != nil || at == nil || at.From < old.Blocks[len(old.Blocks)-2].From { // the last that both have
			t.Errorf("it is at %+v", at)
		}
	})
}

// TestAwayIsRead has a document that changed before it was ever seen not be marked
// once more when it is let go of.
func TestAwayIsRead(t *testing.T) {
	t.Parallel()
	in(t, 100, 16, "First.\n", all(shown, beside("/k/b.md", story(40))), func(x *world) {
		x.pass(aSecond)
		x.disks[1].write("New.\n\n" + story(40))
		x.pass(aSecond)
		x.hasDots("changed", "b.md")
		x.lets()
		x.keys("tab")
		x.pass(time.Second)
		x.keys("tab")
		x.pass(aSecond)
		x.isAway(x.m.docs[1])
		x.hasDots("read", "")
	})
}

// TestBookmarksWhileAway has another program add a bookmark to a document that is
// let go of.
func TestBookmarksWhileAway(t *testing.T) {
	t.Parallel()
	kept, src := newMemory(t), parts("Part", 9)
	in(t, 100, 24, src, all(kept.keeps, beside("/k/b.md", "The other.\n")), func(x *world) {
		x.lets()
		x.keys("tab")
		x.pass(5 * time.Second)
		d := x.m.docs[0]
		x.isAway(d)
		now, err := doc.Parse(context.Background(), src)
		if err != nil {
			t.Fatal(err)
		}
		other := state.Bookmark{ID: "other", Made: time.Now().UnixMilli(), Sum: state.Sum(src),
			Trace: now.Traces([]doc.Place{{Key: now.Headings[7].Key}})[0]}
		if _, err := kept.Store.Save(context.Background(), "/k/a.md", state.Change{Add: []state.Bookmark{other}}); err != nil {
			t.Fatal(err)
		}
		x.filter = func(msg tea.Msg) tea.Msg {
			if is, ok := msg.(markedMsg); ok && is.now[d].in != nil {
				t.Error("the tree that was made to look for it is kept")
			}
			return msg
		}
		x.keys("'")
		x.pass(time.Second)
		x.has("a.md                  Part 7")
		x.isAway(d)
		x.keys("enter")
		x.pass(time.Second)
		if x.m.shown != d || !strings.HasSuffix(x.firstText(), "Part 7") {
			t.Errorf("it went to %q", x.firstText())
		}
	})
}

// TestAwayKnowsNothing opens a document once more while nothing can be looked up.
// What another program wrote of it since stays, as one did nothing with it.
func TestAwayKnowsNothing(t *testing.T) {
	t.Parallel()
	kept, src := newMemory(t), sentences(200, 290)
	in(t, 80, 20, sentences(0, 90), all(kept.keeps, among("c.md", src)), func(x *world) {
		x.do(x.m.openFile("/k/c.md"))
		x.pass(time.Second)
		x.keys("space", "space")
		x.pass(5 * time.Second)
		x.keys("x")
		x.pass(5 * time.Second)
		kept.set(func() { kept.hung = true })
		x.do(x.m.openFile("/k/c.md"))
		x.pass(2 * recallTime)
		d := x.m.shown
		x.lets()
		x.keys("tab")
		x.pass(5 * time.Second)
		x.isAway(d)
		now, err := doc.Parse(context.Background(), src)
		if err != nil {
			t.Fatal(err)
		}
		tr := now.Traces([]doc.Place{{Key: now.Blocks[60].Key}})[0]
		if _, err := kept.Store.Save(context.Background(), "/k/c.md", state.Change{Reading: &state.Reading{Sum: state.Sum(src), Trace: tr}}); err != nil {
			t.Fatal(err)
		}
		kept.set(func() { kept.hung = false })
		x.pass(time.Minute)
		x.ends()
		r, err := kept.Store.Load("/k/c.md")
		if err != nil {
			t.Fatal(err)
		}
		if r.Reading == nil || r.Reading.Trace.Key != tr.Key {
			t.Errorf("%+v is kept, and not what the other wrote", r.Reading)
		}
	})
}

// TestAwayEndsOnTheWay ends the program while a document that has come back is on
// its way to a place in a version before. What was folded is as it was left.
func TestAwayEndsOnTheWay(t *testing.T) {
	t.Parallel()
	kept, src := newMemory(t), far()+"\n\n"+story(60)
	in(t, 100, 20, src, all(plainBar(t), kept.keeps, beside("/k/b.md", "The other.\n")), func(x *world) {
		d := x.m.shown
		x.keys("O")
		x.to("Paragraph 25.")
		x.keys("o", "enter")
		x.disk.write("New.\n\n" + src)
		x.pass(aSecond)
		x.lets()
		x.keys("tab")
		x.pass(5 * time.Second)
		x.isAway(d)
		was, err := kept.Store.Load("/k/a.md")
		if err != nil {
			t.Fatal(err)
		}
		on := false
		x.filter = func(msg tea.Msg) tea.Msg {
			if is, ok := msg.(recalledMsg); ok && is.now != nil {
				on = true
				return nil // it takes long
			}
			return msg
		}
		x.layout = func() time.Duration { return time.Second }
		x.keys("tab", "H")
		x.pass(5 * time.Second)
		if !on || d.rows == nil || d.reviving == nil {
			t.Fatal("it is not on its way")
		}
		x.ends()
		is, err := kept.Store.Load("/k/a.md")
		if err != nil {
			t.Fatal(err)
		}
		if was.Folds == nil || len(was.Folds.Blocks) == 0 || fmt.Sprint(is.Folds) != fmt.Sprint(was.Folds) {
			t.Errorf("%+v is kept, and it was %+v", is.Folds, was.Folds)
		}
	})
}
