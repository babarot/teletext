package tui

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/files"
)

// first is the first text on the screen, without the mark of what changed.
func (x *world) first() string { return strings.TrimPrefix(x.top(), "▎ ") }

// travels presses a key, if there is one, and looks where that leads.
func (x *world) travels(key, names, top string) {
	x.t.Helper()
	if key != "" {
		x.keys(key)
	}
	x.pass(200 * time.Millisecond)
	if x.names() != names || !strings.HasPrefix(x.first(), top) {
		x.t.Errorf("%s goes to %s with %q, want %s with %q", key, x.names(), x.first(), names, top)
	}
}

var plainBar = func(t *testing.T) func(setup) { return with(t, "scrollbar", "never") }

func TestFollowAndBack(t *testing.T) {
	t.Parallel()
	src := "[deep](b.md#by-hand)\n\n" + story(60) + "[on](#story)\n"
	in(t, 100, 20, src, all(plainBar(t), linking("b.md", "[c](c.md)\n\n"+far(), "c.md", "# C\n")), func(x *world) {
		x.travels("n", "a.md*", "deep")
		x.travels("enter", "b.md*", "By hand")
		x.keys("j", "j", "j")
		was := x.screen()
		x.travels("H", "a.md*", "deep")
		if x.selected() != "" {
			t.Errorf("%q is chosen", x.selected())
		}
		x.keys("L")
		x.pass(6 * time.Second)
		if x.screen() != was {
			t.Errorf("it comes back as\n%swant\n%s", x.screen(), was)
		}
		x.travels("L", "b.md*", "words")
		x.has("Nothing to go forward to")
		x.keys("g", "n", "enter")
		x.pass(time.Second)
		x.travels("H", "b.md*", "c")
		x.travels("H", "a.md*", "deep")
		x.travels("L", "b.md*", "c")
		x.travels("L", "c.md*", "C")
		// Another way from there leaves what was ahead
		x.keys("H", "H")
		x.pass(time.Second)
		x.keys("o", "down", "enter", "L")
		x.has("Nothing to go forward to")
	})
}

// TestBackInDocument goes back in one document: from a heading, the outline and
// a search, and to what was folded then.
func TestBackInDocument(t *testing.T) {
	t.Parallel()
	src := "[deep](#deep-in-it) x\n\n" + far()
	in(t, 100, 20, src, plainBar(t), func(x *world) {
		x.keys("j", "j", "j", "j")
		at := x.m.shown.top
		back := func(what string) {
			t.Helper()
			if x.m.shown.top == at {
				t.Errorf("%s goes nowhere", what)
			}
			x.keys("H")
			d := x.m.shown
			if d.top != at {
				t.Errorf("back from %s row %d is the first, want %d", what, d.top, at)
			}
			for b := range d.doc.All() {
				if b.Kind == doc.Details && d.rows.Open(b) {
					t.Errorf("back from %s it is still open", what)
				}
			}
		}
		x.keys("o", "/")
		x.types("deep")
		x.keys("enter")
		back("the outline")
		x.keys("/")
		x.types("four")
		x.settle()
		x.keys("enter", "n", "n", "esc")
		back("a search")
		x.keys("L")
		x.has("four")
		x.keys("H", "/")
		x.types("words")
		x.settle()
		x.keys("enter", "esc", "H") // it is on the screen already
		x.has("Nothing to go back to")
		x.keys("/")
		x.types("four")
		x.settle()
		x.keys("esc", "H") // it was not agreed to
		x.has("Nothing to go back to")
		x.keys("g")
		at = 0
		x.keys("n", "enter")
		back("a link")
	})
}

func TestSameTabBack(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), all(plainBar(t), with(t, "files.open_in", "same_tab"), linking("b.md", "# B\n")), func(x *world) {
		x.keys("]")
		x.do(x.m.openFile("/k/b.md"))
		x.pass(time.Second)
		x.travels("H", "a.md*", "Setting up")
		x.travels("L", "b.md*", "B")
		x.keys("H")
		x.pass(time.Second)
		if n := x.disk.reads; n != 1 {
			t.Errorf("it was read %d times, and has not changed", n)
		}
	})
}

// TestBackAfterChanges comes back to the same text, whatever happened to the
// document, the screen and the text that was kept.
func TestBackAfterChanges(t *testing.T) {
	t.Parallel()
	src := story(60)
	in(t, 100, 20, "[top](#story) [b](b.md)\n\n"+src, all(plainBar(t), linking("b.md", "# B\n")), func(x *world) {
		x.to("Paragraph 25.")
		x.keys("o", "enter")
		if strings.HasPrefix(x.first(), "Paragraph 25.") {
			t.Fatal("it stays")
		}
		// In the same document
		x.disk.write("New.\n\nNew too.\n\n[top](#story) [b](b.md)\n\n" + src)
		x.pass(time.Second)
		x.resize(60, 24)
		x.travels("H", "a.md*", "Paragraph 25.")
		x.travels("L", "a.md*", "Story")
		x.travels("H", "a.md*", "Paragraph 25.")

		// From another one
		open := func() {
			x.do(x.m.openPath(x.m.shown, destination{paths: []string{"/k/b.md"}}, false))
			x.pass(time.Second)
			if x.names() != "b.md*" {
				t.Fatal(x.names())
			}
		}
		open()
		x.disk.write("[top](#story) [b](b.md)\n\n" + strings.Repeat("Newer.\n\n", 9) + src)
		x.pass(time.Second)
		x.resize(100, 20)
		x.travels("H", "a.md*", "Paragraph 25.")
		x.has("File changed, reloaded")

		// Without its text there are its key and its line
		open()
		trimTexts(x.m.all(), 0)
		if x.m.shown.trail.back[0].whole {
			t.Fatal("the text is kept")
		}
		x.travels("H", "a.md*", "Paragraph 25.")
		open()
		trimTexts(x.m.all(), 0)
		x.disk.write("[top](#story) [b](b.md)\n\n" + strings.Repeat("Newer.\n\n", 9) + strings.ReplaceAll(src, "Paragraph 25.", "Paragraph 25 it was."))
		x.travels("H", "a.md*", "Paragraph 25 it was.")

		// The version that comes while it is on its way
		open()
		x.disk.write("[top](#story) [b](b.md)\n\nNewest.\n\n" + src)
		x.layout = func() time.Duration { return 700 * time.Millisecond }
		x.keys("H")
		x.pass(300 * time.Millisecond)
		x.disk.write("[top](#story) [b](b.md)\n\nNewest.\n\nOf all.\n\n" + src)
		x.pass(5 * time.Second)
		if !strings.HasPrefix(x.first(), "Paragraph 25") {
			t.Errorf("%q is the first row", x.first())
		}
	})
}

// TestDeletedStaysWithDocument has what is known of a file that is gone be that
// of its document, and not of the tab.
func TestDeletedStaysWithDocument(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "[b](b.md)\n\n"+far(), all(plainBar(t), linking("b.md", "# B\n\nwords\n")), func(x *world) {
		x.keys("O", "]", "]")
		x.disk.lose(errGone)
		x.pass(6 * time.Second)
		x.has("Deleted")
		was := x.first()
		x.do(x.m.openPath(x.m.shown, destination{paths: []string{"/k/b.md"}}, false))
		x.pass(time.Second)
		x.hasNot("Deleted", "deleted")
		if x.names() != "b.md*" {
			t.Fatal(x.names())
		}
		x.travels("H", "a.md*", was)
		x.has("File deleted")
		x.pass(6 * time.Second)
		x.has("Deleted")
		if d := x.m.shown; !d.gone() || !strings.Contains(d.doc.Source(), "Deep in it") {
			t.Error("what was read last is lost")
		}
		x.disk.back()
		x.pass(time.Second)
		x.has("File is back, reloaded")
		x.hasNot("Deleted")

		// One goes to another tab before it is there, and comes back
		x.disk.lose(errGone)
		x.pass(6 * time.Second)
		x.do(x.m.openPath(x.m.shown, destination{paths: []string{"/k/b.md"}}, false))
		x.pass(time.Second)
		x.folder.put("c.md", "# C\n")
		x.do(x.m.openFile("/k/c.md"))
		x.pass(time.Second)
		x.keys("shift+tab")
		x.layout = func() time.Duration { return time.Second }
		x.keys("H")
		x.pass(100 * time.Millisecond)
		x.keys("tab")
		x.pass(3 * time.Second)
		x.travels("shift+tab", "a.md* c.md", "")
		x.pass(8 * time.Second)
		if !strings.HasPrefix(x.first(), was) || !x.m.shown.gone() {
			t.Errorf("it comes back with %q:\n%s", x.first(), x.screen())
		}
	})
}

// TestBackWhileComing goes back twice before the first is there.
func TestBackWhileComing(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), all(plainBar(t), linking("b.md", far(), "c.md", "# C\n")), func(x *world) {
		x.keys("]")
		for _, p := range []string{"/k/b.md", "/k/c.md"} {
			x.do(x.m.openPath(x.m.shown, destination{paths: []string{p}, heading: "by-hand"}, false))
			x.pass(time.Second)
		}
		x.layout = func() time.Duration { return time.Second }
		x.keys("H", "H")
		x.pass(5 * time.Second)
		x.travels("", "a.md*", "Setting up")
		x.keys("L", "L", "H")
		x.pass(5 * time.Second)
		x.travels("", "b.md*", "By hand")
		if n := len(x.m.shown.trail.back) + len(x.m.shown.trail.next); n != 2 {
			t.Errorf("%d places are remembered", n)
		}
	})
}

// TestBackToTab goes to the tab that has the document by now.
func TestBackToTab(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "[b](b.md)", all(plainBar(t), linking("b.md", far())), func(x *world) {
		x.keys("n", "enter")
		x.pass(time.Second)
		x.do(x.m.openFile("/k/a.md"))
		x.pass(time.Second)
		x.travels("shift+tab", "b.md* a.md", "The start")
		x.travels("H", "b.md a.md*", "b")
		x.travels("L", "b.md* a.md", "The start")
		x.travels("H", "b.md a.md*", "b")
		x.keys("H")
		x.has("Nothing to go back to")
	})
}

func TestTrailEnds(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "[x](#deep-in-it)\n\n"+far(), nil, func(x *world) {
		for range mostPlaces + 20 {
			x.keys("g", "esc", "n", "enter")
		}
		if n := len(x.m.shown.trail.back); n != mostPlaces {
			t.Errorf("%d places are remembered", n)
		}
		for range mostPlaces {
			x.keys("H")
		}
		x.hasNot("Nothing to go back to")
		x.keys("H")
		x.has("Nothing to go back to")
	})
}

func TestTrimTexts(t *testing.T) {
	t.Parallel()
	at := 0
	b := func(path, s string, err error) *been {
		at++
		return &been{src: Source{Path: path, Look: func() files.Found { return files.Found{} }}, text: s, whole: true, at: at, err: err}
	}
	open, err := doc.Parse(t.Context(), "open")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		most int
		want string
	}{{100, "open aaaa bbbb cccc aaaa bbb"}, {15, "open aaaa bbbb cccc aaaa bbb"}, {14, "open aaaa - cccc aaaa bbb"}, {10, "open - - cccc - bbb"}, {6, "open - - cccc - -"}, {0, "open - - - - -"}} {
		at = 0
		one := &document{src: Source{Path: "/o"}, doc: open}
		one.trail.back = []*been{b("/o", "open", nil), b("/a", "aaaa", nil), b("/b", "bbbb", nil), b("/c", "cccc", errGone)}
		two := &document{src: Source{Path: "/p"}}
		two.trail.next = []*been{b("/a", strings.Clone("aaaa"), nil), b("/b", "bbb", nil)}
		trimTexts([]*document{one, two}, tt.most)
		var got []string
		for _, b := range slices.Concat(one.trail.back, two.trail.next) {
			if b.whole != (b.text != "") || !b.whole && (b.err != nil || b.stamp != files.Stamp{}) {
				t.Errorf("%d: a half is left of %+v", tt.most, b)
			}
			if !b.whole {
				b.text = "-"
			}
			got = append(got, b.text)
		}
		if s := strings.Join(got, " "); s != tt.want {
			t.Errorf("of at most %d there is %s, want %s", tt.most, s, tt.want)
		}
	}
}

// TestTrimAfterReload has the texts be counted when a file is read again: what is
// remembered is not what the document says any more.
func TestTrimAfterReload(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "# A\n", nil, func(x *world) {
		d := x.m.shown
		b := d.place(x.m)
		b.text = strings.Repeat("x", mostText+1)
		d.trail.back = []*been{b}
		x.disk.write("# B\n")
		x.pass(time.Second)
		if b.whole {
			t.Error("it is kept")
		}
	})
}

// TestTrimShares has what is remembered of an open document be the same bytes as
// what that says, also when it was read again.
func TestTrimShares(t *testing.T) {
	t.Parallel()
	src := "open"
	open, err := doc.Parse(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	d := &document{src: Source{Path: "/o"}, doc: open}
	b := &been{src: d.src, text: strings.Clone(src), whole: true}
	d.trail.back = []*been{b}
	trimTexts([]*document{d}, 0)
	if !b.whole || unsafe.StringData(b.text) != unsafe.StringData(open.Source()) {
		t.Error("there are two of them")
	}
}

// TestTrimOnTheWay has the text be counted of a place that a document was on its
// way to when one left it. It gets there without it, too.
func TestTrimOnTheWay(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), all(plainBar(t), beside("/k/b.md", "# B\n"), linking()), func(x *world) {
		x.keys("]")
		x.follows("b.md", "", false)
		x.disk.write("New\n\n" + far())
		x.keys("shift+tab")
		x.pass(time.Second)
		x.keys("tab")
		x.send(tea.KeyPressMsg(keyNamed("H")))
		d := x.m.shown
		x.send(tea.KeyPressMsg(keyNamed("L")))
		if d.reviving == nil || !d.reviving.whole {
			t.Fatal("it is not on its way")
		}
		trimTexts(x.m.all(), 0)
		if d.reviving.whole {
			t.Error("it is kept")
		}
		x.pass(time.Second)
		x.travels("H", "a.md* b.md", "Setting up")
	})
}

// TestBackSlowly has it take so long that what was read is shown before it is
// known to be that of the file, which it then turns out to be.
func TestBackSlowly(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "[b](b.md)\n\n"+far(), all(plainBar(t), linking("b.md", "# B\n")), func(x *world) {
		x.keys("n", "enter")
		x.pass(time.Second)
		x.layout = func() time.Duration { return readTime - 100*time.Millisecond }
		x.disk.hangs(readTime + 300*time.Millisecond)
		x.keys("H")
		x.pass(readTime + 100*time.Millisecond)
		x.has("Showing the last version read")
		x.pass(time.Second)
		x.hasNot("Showing the last version read")
	})
}

// TestBackTwiceToDeleted goes back twice at once to a file that is gone, to a
// place in a version before the last one. What was read last is not lost by it.
func TestBackTwiceToDeleted(t *testing.T) {
	t.Parallel()
	src := "[deep](#story)\n\n" + story(60) + "[b](b.md)\n"
	for _, given := range []bool{false, true} { // whether the text of the first place was given up
		for _, wait := range []time.Duration{0, 300 * time.Millisecond} {
			for _, slow := range []time.Duration{0, 700 * time.Millisecond} {
				in(t, 100, 20, src, all(plainBar(t), linking("b.md", "# B\n", "c.md", "# C\n")), func(x *world) {
					x.to("Paragraph 25.")
					x.keys("o", "enter")
					x.disk.write("The last version\n\n" + strings.Repeat("Newer.\n\n", 9) + src)
					x.pass(time.Second)
					if given {
						x.m.shown.trail.back[0].giveUp()
					}
					x.disk.lose(errGone)
					x.pass(8 * time.Second)
					away := func(p string) {
						x.do(x.m.openPath(x.m.shown, destination{paths: []string{p}}, false))
						x.pass(50 * time.Millisecond)
					}
					away("/k/b.md")
					x.pass(2 * time.Second)
					is := func(what, top string) {
						t.Helper()
						x.pass(12 * time.Second)
						d := x.m.shown
						if d.doc == nil || !strings.HasPrefix(d.doc.Source(), "The last version") || !d.gone() || !strings.HasPrefix(x.first(), top) {
							t.Fatalf("given up %v, %v, %v, %s: %q in\n%s", given, wait, slow, what, x.first(), x.screen())
						}
					}
					x.layout = func() time.Duration { return slow }
					x.send(tea.KeyPressMsg(keyNamed("H")))
					if wait > 0 { // else it is not even read yet
						x.pass(wait)
					}
					x.send(tea.KeyPressMsg(keyNamed("H")))
					is("back twice", "Paragraph 25.")
					x.keys("L")
					is("forward", "Story")

					// Another document is opened before it is there
					away("/k/b.md")
					x.pass(2 * time.Second)
					x.send(tea.KeyPressMsg(keyNamed("H")))
					if wait > 0 { // else it is not even read yet
						x.pass(wait)
					}
					x.send(tea.KeyPressMsg(keyNamed("H")))
					away("/k/c.md")
					x.pass(2 * time.Second)
					if x.names() != "c.md*" {
						t.Fatal(x.names())
					}
					x.keys("H")
					is("back after another", "Paragraph 25.")
				})
			}
		}
	}
}

// TestBackToDeletedBetween has another document between two versions of one that
// is gone by now. The last of them is what one comes back to, also when what was
// ahead is given up.
func TestBackToDeletedBetween(t *testing.T) {
	t.Parallel()
	src := "[deep](#story)\n\n" + story(60)
	in(t, 100, 20, src, all(plainBar(t), linking("b.md", "# B\n", "c.md", "# C\n")), func(x *world) {
		follow := func(p string) {
			x.do(x.m.openPath(x.m.shown, destination{paths: []string{p}}, false))
			x.pass(time.Second)
		}
		is := func() {
			t.Helper()
			x.pass(8 * time.Second)
			d := x.m.shown
			if x.names() != "a.md*" || !strings.HasPrefix(d.doc.Source(), "The last version") || !d.gone() || !strings.HasPrefix(x.first(), "Paragraph 25.") {
				t.Fatalf("%q in\n%s", x.first(), x.screen())
			}
		}
		x.folder.files["/k/a.md"] = x.disk
		x.to("Paragraph 25.")
		follow("/k/b.md")
		x.disk.write("The last version\n\n" + src)
		follow("/k/a.md")
		x.disk.lose(errGone)
		x.pass(8 * time.Second)
		x.keys("H")
		x.pass(time.Second)
		x.keys("H")
		is()
		x.keys("L")
		x.pass(time.Second)
		follow("/k/c.md") // and what was ahead is given up
		x.keys("H")
		x.pass(time.Second)
		x.keys("H")
		is()
	})
}

// TestBackToShut comes back to a section that was folded while one was in it.
func TestBackToShut(t *testing.T) {
	t.Parallel()
	src := "# One\n\n" + strings.Repeat("words\n\n", 9) + "<details>\n<summary>more</summary>\n\n" + story(40) + "</details>\n\n" + strings.Repeat("after\n\n", 40) + "# Two\n\n" + strings.Repeat("last\n\n", 40)
	in(t, 100, 20, src, plainBar(t), func(x *world) {
		x.keys("O")
		x.to("Paragraph 25.")
		x.keys("C")
		was := x.screen()
		x.keys("o", "/")
		x.types("two")
		x.keys("enter")
		x.travels("H", "a.md*", "▸ more")
		if x.screen() != was {
			t.Errorf("it comes back as\n%swant\n%s", x.screen(), was)
		}
		x.keys("O") // and it is still known where in it one was
		if !strings.HasPrefix(x.first(), "│ Paragraph 25.") {
			t.Errorf("%q is the first row", x.first())
		}
	})
}

// TestBackToDeletedOfAnotherTab has the last version of a file that is gone be
// ahead in one tab, where it is given up, and an older one be behind in another.
func TestBackToDeletedOfAnotherTab(t *testing.T) {
	t.Parallel()
	src := "[deep](#story)\n\n" + story(60)
	in(t, 100, 20, src, all(plainBar(t), linking("b.md", "# B\n", "c.md", "# C\n", "d.md", "# D\n")), func(x *world) {
		follow := func(p string, tab bool) {
			x.do(x.m.openPath(x.m.shown, destination{paths: []string{p}}, tab))
			x.pass(time.Second)
		}
		x.folder.files["/k/a.md"] = x.disk
		x.to("Paragraph 25.")
		follow("/k/b.md", false)
		x.disk.write("The last version\n\n" + src)
		follow("/k/c.md", true)
		follow("/k/a.md", false)
		x.disk.lose(errGone)
		x.pass(8 * time.Second)
		x.keys("H")
		x.pass(time.Second)
		follow("/k/d.md", false)
		x.keys("shift+tab", "H")
		x.pass(8 * time.Second)
		if d := x.m.shown; x.names() != "a.md* d.md" || !strings.HasPrefix(d.doc.Source(), "The last version") || !strings.HasPrefix(x.first(), "Paragraph 25.") {
			t.Errorf("%s: %q in\n%s", x.names(), x.first(), x.screen())
		}
	})
}

// TestBackWhileEmpty goes back while the file is empty, as one is that is being
// written anew.
func TestBackWhileEmpty(t *testing.T) {
	t.Parallel()
	src := far() + "\n\n" + story(60)
	for _, old := range []bool{false, true} { // whether the place is in a version before
		in(t, 100, 20, src, plainBar(t), func(x *world) {
			x.keys("O")
			x.to("Paragraph 25.")
			x.keys("o", "enter")
			x.keys("g", "C")
			if old {
				src = "New\n\n" + src
				x.disk.write(src)
				x.pass(time.Second)
			}
			x.disk.write("")
			x.pass(3 * time.Second)
			if len(x.m.shown.doc.Blocks) > 0 {
				t.Fatal("it is not empty")
			}
			x.keys("H")
			x.pass(time.Second)
			x.disk.write("Newer\n\n" + src)
			x.pass(3 * time.Second)
			if !strings.HasPrefix(x.first(), "Paragraph 25.") {
				t.Errorf("before %v: %q in\n%s", old, x.first(), x.screen())
			}
			for b := range x.m.shown.doc.All() {
				if b.Kind == doc.Details && !x.m.shown.rows.Open(b) {
					t.Errorf("before %v: %q is folded", old, b.Text)
				}
			}
		})
	}
}

// TestBackFromAHeading goes back from a heading of a tab whose file changed, before
// the file is read.
func TestBackFromAHeading(t *testing.T) {
	t.Parallel()
	src := "[on](#part-3)\n\n" + parts("Part", 9)
	in(t, 100, 20, src, linking("b.md", "[there](a.md#part-7)\n"), func(x *world) {
		x.clickOn("on")
		x.has("Part 3")
		x.do(x.m.openFile("/k/b.md"))
		x.pass(time.Second)
		x.disk.wait = func() time.Duration { return 3 * readTime }
		x.disk.write(src + "The end\n")
		x.clickOn("there")
		x.pass(readTime + time.Second)
		x.has("Part 7")
		x.keys("H")
		x.has("there")
		x.keys("tab")
		x.pass(readTime + time.Second)
		x.keys("H")
		x.has("Part 3")
		x.pass(3 * readTime)
		x.has("Part 3")
		if x.m.doc().doc.Source() == src {
			t.Error("it is not read again")
		}
	})
}
