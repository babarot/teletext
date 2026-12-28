package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/state"
	"github.com/babarot/teletext/internal/tui/keymap"
)

// parts are sections with a heading each.
func parts(name string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "# %s %d\n\n%s", name, i, sentences(100*i, 100*i+8))
	}
	return b.String()
}

func TestBookmarks(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	src := parts("Part", 9)
	disk := all(kept.keeps, beside("/k/b.md", parts("Other", 9)), among("c.md", parts("Third", 9)), func(x setup) { x.options.Sources[0].Dir = "/k" })
	in(t, 100, 24, src, disk, func(x *world) {
		x.keys("'")
		x.has("No bookmarks yet (m adds one)")
		x.keys("]", "]", "m")
		x.has("Bookmarked (' lists them)")
		x.keys("m")
		x.has("Already bookmarked (' lists them)")
		x.pass(time.Second)
		x.keys("j", "j", "m")
		at := x.firstText()
		if n := len(kept.marked(t, "/k/a.md")); n != 2 {
			t.Errorf("%d are written", n)
		}
		x.pass(time.Second)
		x.keys("tab", "]", "m", "g", "'")
		x.has(" Bookmarks ", "b.md                  Other 1", "a.md                  Part 2", "⏎ go   x remove")
		list := x.screen()
		if strings.Index(list, "Other 1") > strings.Index(list, "Part 2") {
			t.Errorf("the newest is not the first:\n%s", list)
		}

		// To another tab, and back
		x.keys("j", "enter")
		if x.m.doc().src.Path != "/k/a.md" || x.firstText() != at {
			t.Errorf("it went to %q of %s", x.firstText(), x.m.doc().src.Path)
		}
		x.keys("g", "'", "G", "enter")
		if !strings.HasSuffix(x.firstText(), "Part 2") {
			t.Errorf("it went to %q", x.firstText())
		}
		if x.keys("H"); x.m.doc().top != 0 {
			t.Errorf("H goes to %q", x.firstText())
		}

		// With the mouse
		x.keys("'")
		x.clickOn("Other 1")
		if !strings.HasSuffix(x.firstText(), "Other 1") {
			t.Errorf("a click goes to %q", x.firstText())
		}
		x.keys("H")
		if x.m.doc().src.Path != "/k/a.md" || x.m.doc().top != 0 {
			t.Errorf("H goes to %q of %s", x.firstText(), x.m.doc().src.Path)
		}
		x.keys("tab", "H")
		if x.m.doc().src.Path != "/k/b.md" || x.m.doc().top != 0 {
			t.Errorf("H goes to %q of %s", x.firstText(), x.m.doc().src.Path)
		}

		// The first of all is taken away, and the next is chosen
		x.keys("'", "x")
		x.has("Bookmark removed", " Bookmarks ")
		x.hasNot("b.md       ")
		if n := len(kept.marked(t, "/k/b.md")); n != 0 {
			t.Errorf("%d are left in the file", n)
		}
		x.keys("x")
		x.clickOn("remove")
		x.hasNot(" Bookmarks ")
		x.has("Bookmark removed")
		x.pass(5 * time.Second)
		x.keys("'")
		x.has("No bookmarks yet")
	})
}

// TestBookmarksOfOthers goes to those of files that are not open.
func TestBookmarksOfOthers(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"new_tab", "same_tab"} {
		t.Run(how, func(t *testing.T) {
			kept := newMemory(t)
			disk := all(kept.keeps, with(t, "files.open_in", how), among("c.md", parts("Third", 9), "gone.md", parts("Gone", 9)))
			in(t, 100, 24, "Words\n", disk, func(x *world) {
				for _, path := range []string{"/k/gone.md", "/k/c.md"} {
					x.do(x.m.openFile(path))
					x.settle()
					x.keys("]", "]", "m", "g")
					x.pass(time.Second)
				}
				x.ends()
			})
			in(t, 100, 24, "Words\n", disk, func(x *world) {
				x.folder.files["/k/c.md"].write("# New\n\n" + parts("Third", 9))
				x.folder.files["/k/gone.md"].lose(errGone)
				x.keys("'")
				x.pass(time.Second)
				x.has("c.md                  Third 2", "gone.md               File not found")
				x.keys("enter")
				if !strings.HasSuffix(x.firstText(), "Third 2") || x.m.doc().src.Path != "/k/c.md" {
					t.Errorf("it went to %q of %s", x.firstText(), x.m.doc().src.Path)
				}
				if want := map[string]int{"new_tab": 2, "same_tab": 1}[how]; len(x.m.docs) != want {
					t.Errorf("there are %d tabs", len(x.m.docs))
				}
				x.keys("'", "j", "enter")
				x.pass(time.Second)
				x.has("File not found: gone.md")
				x.keys("'")
				x.has("gone.md") // it may come back
				x.keys("j", "x")
				x.pass(time.Second)
				if n := len(kept.marked(t, "/k/gone.md")); n != 0 {
					t.Errorf("%d are left", n)
				}
			})
		})
	}
}

// TestBookmarksMove has the document change, and the bookmarks be at the same
// text.
func TestBookmarksMove(t *testing.T) {
	t.Parallel()
	kept, src := newMemory(t), parts("Part", 9)
	in(t, 100, 24, src, kept.keeps, func(x *world) {
		x.keys("]", "]", "]", "j", "j", "m")
		at := x.firstText()
		goes := func(when string) {
			t.Helper()
			x.keys("g", "'", "enter")
			if x.firstText() != at {
				t.Errorf("%s it goes to %q, and not to %q", when, x.firstText(), at)
			}
		}
		x.disk.write("# New\n\n" + sentences(900, 930) + src)
		x.pass(5 * time.Second)
		goes("written above")
		x.disk.write("")
		x.pass(5 * time.Second)
		x.disk.write(src + "The end\n")
		x.pass(5 * time.Second)
		goes("after it was empty")
		x.pass(5 * time.Second)
		is := kept.marked(t, "/k/a.md")
		if len(is) != 1 || is[0].Sum != state.Sum(src+"The end\n") {
			t.Errorf("the file has %+v", is)
		}
	})
	in(t, 100, 24, "# Again\n\n"+src, kept.keeps, func(x *world) {
		x.keys("g", "'", "enter")
		if !strings.HasPrefix(x.firstText(), "Paragraph 300 ") {
			t.Errorf("later it goes to %q", x.firstText())
		}
	})
}

// TestBookmarksBehind goes to one in a tab whose file has changed since it was
// seen.
func TestBookmarksBehind(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	in(t, 100, 24, parts("Part", 9), all(kept.keeps, beside("/k/b.md", parts("Other", 9))), func(x *world) {
		x.keys("]", "]", "m", "g", "tab")
		x.disk.write("# New\n\n" + sentences(900, 930) + parts("Part", 9))
		x.pass(5 * time.Second)
		x.keys("'", "enter")
		x.pass(time.Second)
		if !strings.HasSuffix(x.firstText(), "Part 2") {
			t.Errorf("it goes to %q", x.firstText())
		}
	})
}

// TestBookmarkInFold is for what is folded away, and for the settings at the top.
func TestBookmarkInFold(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	src := "---\ntitle: One\n---\n\nWords\n\n<details><summary>More</summary>\n\nHidden words\n\n</details>\n\n" + sentences(0, 40)
	in(t, 100, 24, src, all(kept.keeps, with(t, "front_matter", "folded")), func(x *world) {
		x.keys("m", "O")
		x.pass(time.Second)
		for x.firstText() != "│ Hidden words" {
			x.keys("j")
			if x.m.doc().top > 30 {
				t.Fatalf("it is not there:\n%s", x.screen())
			}
		}
		x.keys("m", "C", "G", "'", "enter")
		if x.firstText() != "│ Hidden words" {
			t.Errorf("it goes to %q", x.firstText())
		}
		x.keys("'", "j", "enter")
		if x.m.doc().top != 0 {
			t.Errorf("it goes to %q", x.firstText())
		}
	})
}

// TestTwoWithBookmarks has another teletext add and take away some.
func TestTwoWithBookmarks(t *testing.T) {
	t.Parallel()
	kept, src := newMemory(t), parts("Part", 9)
	in(t, 100, 24, src, kept.keeps, func(x *world) {
		x.keys("]", "m")
		x.pass(time.Second)
		x.keys("]", "m")
		now, err := doc.Parse(context.Background(), src)
		if err != nil {
			t.Fatal(err)
		}
		is := kept.marked(t, "/k/a.md")
		other := state.Bookmark{ID: "other", Made: time.Now().Add(time.Second).UnixMilli(), Sum: state.Sum(src),
			Trace: now.Traces([]doc.Place{{Key: now.Headings[7].Key}})[0]}
		if _, err := kept.Store.Save(context.Background(), "/k/a.md", state.Change{Add: []state.Bookmark{other}, Remove: []string{is[0].ID}}); err != nil {
			t.Fatal(err)
		}
		x.keys("'")
		x.has("Part 7", "Part 2")
		x.hasNot("Part 1  ")
		x.keys("esc")
		x.ends()
		var ids []string
		for _, b := range kept.marked(t, "/k/a.md") {
			ids = append(ids, b.ID)
		}
		if !slices.Equal(ids, []string{is[1].ID, "other"}) {
			t.Errorf("there are %v, and there were %v", ids, is)
		}
	})
}

// TestBookmarkRefused tells why there is none, and has those that cannot be
// written be there for as long as the program runs.
func TestBookmarkRefused(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, says string
		change     func(kept *memoryOf, s *Source)
		there      bool
	}{
		{"standard input", "Cannot bookmark standard input", func(_ *memoryOf, s *Source) { s.Path, s.File, s.Look = "", "", nil }, false},
		{"read once", "Cannot bookmark, this can be read only once", func(_ *memoryOf, s *Source) { s.Look = nil }, false},
		{"vague", "Bookmark not kept: the directory of the file cannot be found", func(_ *memoryOf, s *Source) { s.Vague = true }, true},
		{"no room", "Bookmark not kept: permission denied", func(k *memoryOf, _ *Source) { k.wrong = errClosed }, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kept := newMemory(t)
			in(t, 100, 24, parts("Part", 9), all(kept.keeps, func(x setup) { tt.change(kept, &x.options.Sources[0]) }), func(x *world) {
				x.keys("]", "]", "m")
				x.has(tt.says)
				x.keys("g", "'")
				if !tt.there {
					x.has("No bookmarks yet")
					return
				}
				x.has("Part 2")
				if x.keys("enter"); !strings.HasSuffix(x.firstText(), "Part 2") {
					t.Errorf("it goes to %q", x.firstText())
				}
			})
		})
	}
}

// TestSlowBookmarks opens the list with what is known while the rest is read.
func TestSlowBookmarks(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	in(t, 100, 24, parts("Part", 9), all(kept.keeps, among("c.md", parts("Third", 9))), func(x *world) {
		x.do(x.m.openFile("/k/c.md"))
		x.settle()
		x.keys("m", "x")
		x.keys("]", "m")
		kept.set(func() { kept.slow = 2 * time.Second })
		x.keys("'")
		x.hasNot(" Bookmarks ")
		x.pass(patience)
		x.has(" Bookmarks ", "Part 1", "Reading the bookmarks…")
		x.hasNot("Third")
		x.pass(3 * time.Second)
		x.has("Part 1", "Third 0")
		x.hasNot("Reading the bookmarks…")
		x.keys("esc")

		x.keys("'", "?") // another list was asked for meanwhile
		x.pass(5 * time.Second)
		x.hasNot(" Bookmarks ")
		x.keys("esc")

		x.keys("'")
		x.pass(patience)
		x.keys("esc")
		x.pass(5 * time.Second)
		x.hasNot(" Bookmarks ")

		// And a file that does not answer keeps nothing else
		kept.set(func() { kept.slow = 0 })
		x.folder.files["/k/c.md"].wait = func() time.Duration { return 20 * time.Second }
		x.keys("'")
		x.pass(5 * time.Second)
		x.has("c.md", "Part 1")
		asked := x.folder.files["/k/c.md"].asked()
		x.keys("esc", "'", "esc", "'")
		x.pass(5 * time.Second)
		if n := x.folder.files["/k/c.md"].asked(); n != asked {
			t.Errorf("it is asked again before it has answered")
		}
		x.pass(time.Minute)
	})
}

// TestBookmarksNarrow adds one and goes there with a finger.
func TestBookmarksNarrow(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	in(t, 48, 40, parts("Part", 9), kept.keeps, func(x *world) {
		run := func(name string) {
			t.Helper()
			x.clickOn("⋯")
			for i := 0; !strings.Contains(x.screen(), name); i++ {
				if i > 60 {
					t.Fatalf("no %q:\n%s", name, x.screen())
				}
				x.send(tea.MouseWheelMsg{X: 5, Y: 30, Button: tea.MouseWheelDown})
			}
			x.clickOn(name)
		}
		x.keys("]", "]")
		run("Add a bookmark")
		x.has("Bookmarked")
		x.keys("g")
		run("Bookmarks")
		x.has("Part 2")
		x.clickOn("Part 2")
		if !strings.HasSuffix(x.firstText(), "Part 2") {
			t.Errorf("it goes to %q", x.firstText())
		}
		run("Bookmarks")
		x.clickOn("remove")
		x.has("Bookmark removed")
	})
}

// TestEveryAction does all there is, on a wide and on a narrow screen.
func TestEveryAction(t *testing.T) {
	t.Parallel()
	for _, w := range []int{48, 150} {
		for _, d := range keymap.CommandDefs() {
			t.Run(fmt.Sprint(w, " ", d.Action), func(t *testing.T) {
				kept := newMemory(t)
				in(t, w, 40, sample(t, walkthrough), all(kept.keeps, beside("/k/b.md", parts("Other", 9), "/k/c.md", "")), func(x *world) {
					do := x.m.actions[d.Action]
					if do == nil {
						t.Fatal("it does nothing")
					}
					x.do(do(x.m))
					x.settle()
					checkScreen(x)
					x.pass(5 * time.Second)
					checkScreen(x)
				})
			})
		}
	}
}

// TestAskedReadsOn has another process open documents that were read before, one
// that has no tab and one that has, with a heading and without.
func TestAskedReadsOn(t *testing.T) {
	t.Parallel()
	kept, was := newMemory(t), ""
	src := parts("Part", 9)
	in(t, 100, 24, src, all(kept.keeps, func(x setup) { x.options.Sources[0].Path, x.options.Sources[0].File = "/k/b.md", "/k/b.md" }), func(x *world) {
		x.keys("]", "]", "]", "m", "j", "j", "j", "j")
		was = x.firstText()
		x.ends()
	})
	disk := all(kept.keeps, calling("b.md", src))
	in(t, 100, 24, "Words\n", disk, func(x *world) {
		x.asks("/k/b.md", "")
		x.pass(time.Second)
		if is := x.firstText(); is != was {
			t.Errorf("it goes on at %q, and was at %q", is, was)
		}
		x.keys("g", "'", "enter")
		if is := x.firstText(); !strings.HasSuffix(is, "Part 3") {
			t.Errorf("the bookmark is at %q", is)
		}
		x.keys("shift+tab")
		x.asks("/k/b.md", "part-6")
		x.pass(time.Second)
		if is := x.firstText(); !strings.HasSuffix(is, "Part 6") {
			t.Errorf("in a tab that is open the heading is at %q", is)
		}
	})
	in(t, 100, 24, "Words\n", disk, func(x *world) {
		x.asks("/k/b.md", "part-6")
		x.pass(time.Second)
		if is := x.firstText(); !strings.HasSuffix(is, "Part 6") {
			t.Errorf("the heading is at %q", is)
		}
		x.keys("'")
		x.has("b.md                  Part 3")
	})
}
