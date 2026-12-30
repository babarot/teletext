package tui

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"weak"

	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
)

// follows goes where a link to a file leads, and waits until it is there.
func (x *world) follows(path, heading string, tab bool) {
	x.do(x.m.openPath(x.m.shown, destination{paths: []string{"/k/" + path}, heading: heading}, tab))
	x.pass(time.Second)
}

// looks is what tells one place from another: the tabs, and the text.
func (x *world) looks() string {
	x.settle()
	return x.names() + "\n" + strings.Join(x.lines()[1:], "\n")
}

// leadsTo presses a key, and looks that it leads to what was seen before.
func (x *world) leadsTo(key, what, want string) {
	x.t.Helper()
	x.keys(key)
	x.pass(time.Second)
	if got := x.looks(); got != want {
		x.t.Errorf("%s: %s leads to\n%s\nwant\n%s", what, key, got, want)
	}
}

// TestAcross goes to and fro between two tabs, all the way back, and forward
// again.
func TestAcross(t *testing.T) {
	t.Parallel()
	for _, headings := range [][]string{{"by-hand", "setting-up", "deep-in-it"}, {"", "", ""}, {"by-hand", "", "the-start"}} {
		for _, scrolls := range []bool{false, true} {
			in(t, 100, 20, far(), all(plainBar(t), beside("/k/b.md", far()), linking()), func(x *world) {
				what := fmt.Sprint(headings, " ", scrolls)
				x.keys("j", "j")
				var was []string
				for i, h := range headings {
					if scrolls {
						x.keys("j", "j", "j")
					}
					was = append(was, x.looks())
					x.follows([]string{"b.md", "a.md"}[i%2], h, false)
				}
				was = append(was, x.looks())
				for range 2 {
					for i := len(was) - 2; i >= 0; i-- {
						x.leadsTo("H", what, was[i])
					}
					for _, s := range was[1:] {
						x.leadsTo("L", what, s)
					}
				}
				x.keys("L")
				x.has("Nothing to go forward to")
				for range was[1:] {
					x.keys("H")
					x.pass(time.Second)
				}
				x.keys("H")
				x.has("Nothing to go back to")
			})
		}
	}
}

// TestAcrossRound goes through three tabs in a circle.
func TestAcrossRound(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), all(plainBar(t), beside("/k/b.md", far(), "/k/c.md", far()), linking()), func(x *world) {
		was := []string{x.looks()}
		for i, p := range []string{"b.md", "c.md", "a.md", "b.md", "c.md", "a.md"} {
			x.follows(p, []string{"by-hand", "setting-up", "", "deep-in-it"}[i%4], false)
			was = append(was, x.looks())
		}
		for i := len(was) - 2; i >= 0; i-- {
			x.leadsTo("H", fmt.Sprint(i), was[i])
			x.leadsTo("L", fmt.Sprint(i), was[i+1])
			x.leadsTo("H", fmt.Sprint(i), was[i])
		}
	})
}

// TestAcrossBefore reaches the place that was read in the other tab before, once
// one is past the one that one came from.
func TestAcrossBefore(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "[b](b.md)\n", all(plainBar(t), beside("/k/b.md", far()), linking()), func(x *world) {
		x.keys("tab", "j", "j", "j")
		x.pass(time.Second)
		read := x.first()
		x.keys("shift+tab")
		x.follows("b.md", "by-hand", false)
		x.travels("H", "a.md* b.md", "b")
		x.keys("tab")
		x.pass(time.Second)
		x.travels("", "a.md b.md*", "By hand")
		x.travels("H", "a.md b.md*", read)
		x.travels("L", "a.md b.md*", "By hand")
		x.travels("L", "a.md b.md*", "By hand")
		x.has("Nothing to go forward to")
	})
}

// TestAcrossBy leads from one tab to another in every way that there is.
func TestAcrossBy(t *testing.T) {
	t.Parallel()
	src := "[b](b.md#by-hand) [c](c.md)\n\n" + far()
	files := all(plainBar(t), beside("/k/b.md", far()), linking("c.md", far(), "d.md", far()), calls)
	mark := func(x *world) { // bookmarks of what is open, and of what is not
		for _, p := range []string{"b.md", "c.md"} {
			x.do(x.m.openFile("/k/" + p))
			x.pass(time.Second)
			x.keys("]", "]", "m")
			x.pass(time.Second)
		}
		x.keys("x")
		x.pass(time.Second)
		x.do(x.m.openFile("/k/a.md"))
		x.pass(time.Second)
	}
	for _, tt := range []struct {
		name, names string
		first       func(x *world)
		do          func(x *world)
		stays       bool // one goes there oneself
	}{
		{name: "enter", names: "a.md b.md*", do: func(x *world) { x.keys("n", "enter") }},
		{name: "click", names: "a.md b.md*", do: func(x *world) { x.clickOn("b c") }},
		{name: "t", names: "a.md c.md* b.md", do: func(x *world) { x.keys("n", "n", "t") }},
		{name: "a bookmark", names: "a.md b.md*", first: mark, do: func(x *world) {
			x.keys("'", "down", "enter")
		}},
		{name: "a bookmark of what is not open", names: "a.md c.md* b.md", first: mark, do: func(x *world) {
			x.keys("'", "enter")
		}},
		{name: "another process", names: "a.md b.md*", do: func(x *world) { x.asks("/k/b.md", "") }},
		{name: "another process, a heading", names: "a.md b.md*", do: func(x *world) { x.asks("/k/b.md", "by-hand") }},
		{name: "another process, not open", names: "a.md b.md c.md*", do: func(x *world) { x.asks("/k/c.md", "by-hand") }},
		{name: "another process, several", names: "a.md b.md c.md d.md*", do: func(x *world) { x.asks("/k/b.md", "by-hand", "/k/c.md", "", "/k/d.md", "") }},
		{name: "another process, after a wait", names: "a.md b.md*", do: func(x *world) {
			x.keys("o")
			x.asks("/k/b.md", "")
			x.pass(time.Second)
			x.keys("esc")
		}},
		{name: "tab", names: "a.md b.md*", do: func(x *world) { x.keys("tab") }, stays: true},
		{name: "the list", names: "a.md b.md*", do: func(x *world) {
			x.keys("ctrl+p")
			x.types("b.md")
			x.keys("enter")
		}, stays: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in(t, 100, 20, src, all(newMemory(t).keeps, files), func(x *world) {
				if tt.first != nil {
					tt.first(x)
				}
				is := x.top()
				tt.do(x)
				x.pass(time.Second)
				if x.names() != tt.names {
					t.Fatalf("%s:\n%s", x.names(), x.screen())
				}
				there := x.top()
				x.keys("H")
				x.pass(time.Second)
				if tt.stays {
					x.has("Nothing to go back to")
					return
				}
				if want := "a.md*" + strings.TrimPrefix(strings.ReplaceAll(tt.names, "*", ""), "a.md"); x.names() != want || x.top() != is {
					t.Errorf("back at %s with %q, want %s with %q", x.names(), x.top(), want, is)
				}
				x.keys("L")
				x.pass(time.Second)
				if x.names() != tt.names || x.top() != there {
					t.Errorf("forward at %s with %q, want %s with %q", x.names(), x.top(), tt.names, there)
				}
				x.keys("H", "H")
				x.pass(time.Second)
				x.has("Nothing to go back to")
			})
		})
	}
}

// TestAcrossAsked opens several files one after the other for another process, and
// goes back through all of them. What was ahead in the tab that was read stays.
func TestAcrossAsked(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), all(plainBar(t), linking("b.md", "# B\n", "c.md", "# C\n", "d.md", "# D\n"), calls), func(x *world) {
		x.keys("o", "/")
		x.types("hand")
		x.keys("enter", "H")
		x.travels("", "a.md*", "The start")
		for _, p := range []string{"b.md", "c.md", "d.md"} {
			x.asks("/k/"+p, "")
			x.pass(time.Second)
		}
		x.travels("H", "a.md b.md c.md* d.md", "C")
		x.travels("H", "a.md b.md* c.md d.md", "B")
		x.travels("H", "a.md* b.md c.md d.md", "The start")
		x.travels("L", "a.md b.md* c.md d.md", "B")
		x.travels("H", "a.md* b.md c.md d.md", "The start")
		// Below that is what was ahead before
		x.asks("/k/a.md", "") // which is there already
		x.pass(time.Second)
		if n := len(x.m.shown.trail.next); n != 2 {
			t.Errorf("%d places are ahead", n)
		}
	})
}

// TestAcrossMeanwhile has something happen between the way there and back.
func TestAcrossMeanwhile(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		do   func(x *world)
		// names are the tabs after H, and top the first row then
		names, top string
	}{
		{"nothing", func(*world) {}, "a.md* b.md", "Setting up"},
		{"one reads on there", func(x *world) { x.keys("shift+tab", "G", "tab") }, "a.md* b.md", "Setting up"},
		{"it is closed", func(x *world) { x.keys("shift+tab", "x") }, "b.md a.md*", "Setting up"},
		{"all others are closed", func(x *world) { x.do(x.m.closeMany()) }, "b.md a.md*", "Setting up"},
		{"it is opened again", func(x *world) {
			x.keys("shift+tab", "x")
			x.do(x.m.openFile("/k/a.md"))
			x.pass(time.Second)
			x.keys("g", "shift+tab")
		}, "b.md a.md*", "Setting up"},
		{"the tabs move", func(x *world) { x.keys("{") }, "b.md a.md*", "Setting up"},
		{"it is written anew", func(x *world) { x.disk.write("New\n\n" + far()) }, "a.md* b.md", "Setting up"},
		{"it is deleted", func(x *world) { x.disk.lose(errGone) }, "a.md* b.md", "Setting up"},
		{"it is written anew, deleted and closed", func(x *world) {
			x.keys("shift+tab")
			x.disk.write("New\n\n" + far() + "\n\nThe last")
			x.pass(2 * time.Second)
			x.disk.lose(errGone)
			x.pass(8 * time.Second)
			x.keys("x")
		}, "b.md a.md*", "Setting up"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in(t, 100, 20, far(), all(plainBar(t), beside("/k/b.md", far()), linking()), func(x *world) {
				x.keys("]")
				x.follows("b.md", "by-hand", false)
				tt.do(x)
				x.pass(2 * time.Second)
				there := x.looks()
				x.keys("H")
				x.pass(8 * time.Second)
				x.travels("", tt.names, tt.top)
				if strings.Contains(tt.name, "deleted") {
					x.has("Deleted")
				}
				if strings.Contains(tt.name, "anew") && !strings.HasPrefix(x.m.shown.doc.Source(), "New") {
					t.Error("an old version is there")
				}
				here := x.looks()
				x.keys("L")
				x.pass(2 * time.Second)
				if got, _, _ := strings.Cut(x.looks(), "\n"); !strings.Contains(got, "b.md*") || x.first() != "By hand" {
					t.Errorf("L leads to\n%s\nwant\n%s", x.looks(), there)
				}
				x.keys("H")
				x.pass(8 * time.Second)
				if got := x.looks(); got != here {
					t.Errorf("H leads to\n%s\nwant\n%s", got, here)
				}
			})
		})
	}
}

// TestAcrossReadOn can come back to where one had read on in the other tab.
func TestAcrossReadOn(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), all(plainBar(t), beside("/k/b.md", "# B\n"), linking()), func(x *world) {
		x.follows("b.md", "", false)
		x.keys("shift+tab", "]", "]")
		on := x.first()
		x.keys("tab")
		x.travels("H", "a.md* b.md", "The start")
		x.travels("L", "a.md b.md*", "B")
		x.travels("H", "a.md* b.md", "The start")
		x.keys("tab", "shift+tab", "L")
		x.travels("L", "a.md b.md*", "B")
		x.keys("shift+tab")
		x.travels("", "a.md* b.md", "The start")
		x.travels("L", "a.md* b.md", on)
	})
}

// TestAcrossTooSoon goes on before there is anything to see of a document. That is
// no place in it, and it begins where it would have.
func TestAcrossTooSoon(t *testing.T) {
	t.Parallel()
	slow := func(x *world) { x.layout = func() time.Duration { return 300 * time.Millisecond } }
	in(t, 100, 20, "# A\n", all(plainBar(t), linking("b.md", far(), "c.md", "# C\n"), calls), func(x *world) {
		slow(x)
		x.asks("/k/b.md", "by-hand")
		x.settle()
		x.asks("/k/c.md", "")
		x.pass(2 * time.Second)
		x.travels("", "a.md b.md c.md*", "C")
		x.keys("H")
		x.pass(2 * time.Second)
		x.travels("", "a.md b.md* c.md", "By hand")
		x.travels("L", "a.md b.md c.md*", "C")
		x.travels("H", "a.md b.md* c.md", "By hand")
		x.travels("H", "a.md* b.md c.md", "A")
	})
	// Closed before it had come
	in(t, 100, 20, "# A\n", all(plainBar(t), linking("b.md", far(), "c.md", "# C\n"), calls), func(x *world) {
		slow(x)
		x.asks("/k/b.md", "by-hand")
		x.settle()
		x.asks("/k/c.md", "")
		x.pass(2 * time.Second)
		x.m.docs[1].drop()
		x.do(x.m.closeMany())
		x.keys("H")
		x.pass(2 * time.Second)
		x.travels("", "c.md b.md*", "By hand")
		x.travels("L", "c.md* b.md", "C")
	})
	kept := newMemory(t)
	disk := all(plainBar(t), kept.keeps, linking("b.md", far()))
	in(t, 100, 20, "# A\n", disk, func(x *world) {
		x.do(x.m.openFile("/k/b.md"))
		x.pass(time.Second)
		x.keys("]", "m", "]")
		x.pass(time.Minute)
		x.keys("x")
	})
	for _, mark := range []bool{false, true} {
		for _, quick := range []bool{false, true} {
			in(t, 100, 20, "# A\n", disk, func(x *world) {
				slow(x)
				want := "By hand"
				if mark {
					want = "Setting up"
					x.keys("'", "enter")
				} else {
					x.do(x.m.openPath(x.m.shown, destination{paths: []string{"/k/b.md"}}, true))
				}
				x.pass(100 * time.Millisecond)
				if x.names() != "a.md b.md*" || !x.m.shown.coming {
					t.Fatalf("%s, and it is there", x.names())
				}
				x.keys("H")
				x.pass(100 * time.Millisecond)
				if x.names() != "a.md* b.md" {
					t.Fatal(x.names())
				}
				if x.keys("L"); quick {
					x.keys("H", "L")
				}
				x.pass(2 * time.Second)
				x.travels("", "a.md b.md*", want)
				if n := len(x.m.shown.trail.back); n != 1 {
					t.Errorf("mark %v: %d places are remembered", mark, n)
				}
				x.pass(time.Minute)
			})
		}
	}
}

// TestAcrossOnTheWay goes back while the document that one came to is still on its
// way to a heading. Forward leads there, and back to what was read before.
func TestAcrossOnTheWay(t *testing.T) {
	t.Parallel()
	for _, by := range []string{"link", "process"} {
		in(t, 100, 20, "# A\n", all(plainBar(t), beside("/k/b.md", far(), "/k/c.md", "# C\n"), linking(), calls), func(x *world) {
			x.keys("tab", "]")
			x.pass(time.Second)
			x.keys("shift+tab")
			x.disks[1].hangs(300 * time.Millisecond)
			if by == "link" {
				x.do(x.m.openPath(x.m.shown, destination{paths: []string{"/k/b.md"}, heading: "by-hand"}, false))
			} else {
				x.asks("/k/b.md", "by-hand")
				x.settle()
			}
			if x.names() != "a.md b.md* c.md" || !x.m.shown.coming {
				t.Fatal(by, x.names())
			}
			x.keys("H")
			x.travels("", "a.md* b.md c.md", "A")
			x.travels("L", "a.md b.md* c.md", "")
			x.pass(2 * time.Second)
			x.travels("", "a.md b.md* c.md", "By hand")
			x.travels("H", "a.md* b.md c.md", "A")
			x.travels("L", "a.md b.md* c.md", "By hand")
			x.keys("H", "tab")
			x.travels("H", "a.md b.md* c.md", "Setting up")
		})
	}
	// From there one goes on to a third, and back
	in(t, 100, 20, "# A\n", all(plainBar(t), beside("/k/b.md", far(), "/k/c.md", "# C\n"), linking(), calls), func(x *world) {
		x.keys("tab", "]")
		x.pass(time.Second)
		x.keys("shift+tab")
		x.disks[1].hangs(300 * time.Millisecond)
		x.asks("/k/b.md", "by-hand")
		x.settle()
		x.asks("/k/c.md", "")
		x.pass(2 * time.Second)
		x.travels("", "a.md b.md c.md*", "C")
		x.keys("H")
		x.pass(2 * time.Second)
		x.travels("", "a.md b.md* c.md", "By hand")
		x.travels("L", "a.md b.md c.md*", "C")
		x.travels("H", "a.md b.md* c.md", "By hand")
		x.travels("H", "a.md* b.md c.md", "A")
		x.keys("tab")
		x.pass(time.Second)
		x.travels("H", "a.md b.md* c.md", "Setting up")
	})
}

// TestAcrossLeftHeading has a heading be asked for in the tab that one goes from.
// Back is where one was, and not that.
func TestAcrossLeftHeading(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), all(plainBar(t), beside("/k/b.md", "# B\n", "/k/c.md", "# C\n"), linking(), calls), func(x *world) {
		x.keys("]")
		x.follows("b.md", "", false)
		x.asks("/k/a.md", "by-hand", "/k/c.md", "")
		x.pass(time.Second)
		x.travels("H", "a.md b.md* c.md", "B")
		x.travels("H", "a.md* b.md c.md", "Setting up")
		x.travels("L", "a.md b.md* c.md", "B")
		x.travels("L", "a.md b.md c.md*", "C")
		// One that one goes to oneself leaves what was read
		x.asks("/k/a.md", "by-hand", "/k/c.md", "")
		x.pass(time.Second)
		x.keys("tab")
		x.pass(time.Second)
		x.travels("", "a.md* b.md c.md", "By hand")
		x.travels("H", "a.md* b.md c.md", "Setting up")
	})
}

// TestAcrossNowhere has nothing be remembered of what leads nowhere, and only
// where one comes from when the heading is not there.
func TestAcrossNowhere(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), all(plainBar(t), beside("/k/b.md", far()), linking("x.txt", "x")), func(x *world) {
		for _, p := range []string{"none.md", "x.txt"} {
			x.follows(p, "", true)
		}
		if len(x.m.shown.trail.back) != 0 {
			t.Error("something is remembered")
		}
		x.keys("tab", "j", "j")
		x.pass(time.Second)
		at := x.first()
		x.keys("shift+tab")
		x.follows("b.md", "nothing", false)
		x.has("Heading not found: #nothing")
		x.travels("", "a.md b.md*", at)
		x.travels("H", "a.md* b.md", "The start")
		x.keys("tab", "H")
		x.has("Nothing to go back to")
	})
}

// TestAcrossSameTab has another document be in the tab that one came from, and the
// one that is there by now be the one to go back to.
func TestAcrossSameTab(t *testing.T) {
	t.Parallel()
	same := func(t *testing.T) func(setup) { return with(t, "files.open_in", "same_tab") }
	in(t, 100, 20, far(), all(plainBar(t), same(t), beside("/k/b.md", "# B\n"), linking("c.md", "# C\n")), func(x *world) {
		x.keys("]")
		x.follows("b.md", "", false)
		x.keys("shift+tab")
		x.do(x.m.openFile("/k/c.md"))
		x.pass(time.Second)
		x.keys("tab")
		x.travels("H", "c.md b.md a.md*", "Setting up")
		x.travels("L", "c.md b.md* a.md", "B")
	})
	// b leads to a and takes its place, and a is open elsewhere then
	in(t, 100, 20, "# A\n", all(plainBar(t), same(t), beside("/k/b.md", "# B\n"), linking("c.md", "# C\n")), func(x *world) {
		x.keys("tab")
		x.follows("a.md", "", false)
		x.keys("tab", "x")
		x.follows("b.md", "", false)
		x.travels("", "b.md*", "B")
		x.follows("a.md", "", true)
		x.travels("", "b.md a.md*", "A")
		x.travels("H", "b.md* a.md", "B")
		x.travels("H", "b.md a.md*", "A")
		x.travels("L", "b.md* a.md", "B")
		x.travels("H", "b.md a.md*", "A")
		for range 9 {
			x.keys("H")
			x.pass(time.Second)
		}
		x.has("Nothing to go back to")
	})
	// Two files that say the same are two
	in(t, 100, 20, "# A\n", all(plainBar(t), same(t), beside("/k/b.md", far()), linking("c.md", far())), func(x *world) {
		x.keys("tab")
		x.follows("c.md", "", false)
		x.follows("a.md", "", false)
		x.keys("tab", "]", "]", "tab")
		x.travels("H", "a.md c.md*", "The start")
		x.travels("H", "a.md b.md*", "The start")
	})
	// What had not come yet when one left it is no place in what is there now
	in(t, 100, 20, "# A\n", all(plainBar(t), same(t), linking("b.md", far()), calls), func(x *world) {
		x.layout = func() time.Duration { return 300 * time.Millisecond }
		x.asks("/k/b.md", "")
		x.settle()
		x.asks("/k/a.md", "")
		x.pass(time.Second)
		x.keys("tab", "x")
		x.pass(time.Second)
		x.follows("b.md", "", false)
		x.follows("a.md", "", true)
		x.travels("H", "b.md* a.md", "The start")
		x.pass(time.Second)
		x.travels("H", "b.md a.md*", "A")
		x.keys("shift+tab", "]")
		x.pass(time.Second)
		x.travels("H", "b.md* a.md", "Setting up")
		x.has("Nothing to go back to")
	})
}

// TestAcrossAims has a document be asked to go somewhere else before it has gone
// where it was to go. The place that was read stays the one to go back to.
func TestAcrossAims(t *testing.T) {
	t.Parallel()
	disk := all(plainBar(t), beside("/k/b.md", far(), "/k/c.md", "# C\n"), linking(), calls)
	in(t, 100, 20, "# A\n", disk, func(x *world) {
		x.keys("tab", "]")
		x.pass(time.Second)
		x.keys("shift+tab")
		x.disks[1].hangs(300 * time.Millisecond)
		x.asks("/k/b.md", "deep-in-it")
		x.settle()
		x.asks("/k/b.md", "by-hand")
		x.pass(2 * time.Second)
		x.travels("", "a.md b.md* c.md", "By hand")
		x.travels("H", "a.md* b.md c.md", "A")
		x.keys("tab")
		x.travels("H", "a.md b.md* c.md", "Setting up")
	})
	in(t, 100, 20, "# A\n", disk, func(x *world) {
		x.keys("tab", "]")
		x.pass(time.Second)
		x.asks("/k/b.md", "by-hand", "/k/c.md", "")
		x.pass(time.Second)
		x.follows("b.md", "", false)
		x.travels("", "a.md b.md* c.md", "By hand")
		x.travels("H", "a.md b.md c.md*", "C")
		x.keys("shift+tab")
		x.travels("H", "a.md b.md* c.md", "Setting up")
	})
}

// TestAcrossEnd comes back to the end of a document that has grown while one was
// there. That is one place.
func TestAcrossEnd(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), all(plainBar(t), beside("/k/b.md", "# B\n"), linking()), func(x *world) {
		x.keys("G")
		x.disk.write(far() + "\n\nmore\n\nand more")
		x.pass(time.Second)
		x.follows("b.md", "", false)
		x.travels("H", "a.md* b.md", "")
		if n := len(x.m.shown.trail.next); n != 1 {
			t.Errorf("%d places are ahead", n)
		}
	})
}

// TestAcrossOnce goes back to what can be read only once, and has been closed.
func TestAcrossOnce(t *testing.T) {
	t.Parallel()
	pipe := func(path string, wait time.Duration, reads *int) func(setup) {
		return func(s setup) {
			read := once(far())
			src := &s.options.Sources[0]
			src.Path, src.File, src.Look, src.Name = path, path, nil, text.Const("the pipe")
			*src = Source{Path: path, File: path, Name: src.Name, Dir: "/k", Read: read}
			if path != "" {
				src.Read = slowly(read, wait, reads)
			}
		}
	}
	for _, path := range []string{"", "/k/pipe"} {
		for _, given := range []bool{false, true} { // whether its text was given up
			reads := 0
			in(t, 100, 20, "", all(plainBar(t), beside("/k/b.md", "# B\n"), linking(), pipe(path, 0, &reads)), func(x *world) {
				x.keys("]")
				x.follows("b.md", "", false)
				x.keys("shift+tab", "x")
				if given {
					trimTexts(x.m.all(), 0)
				}
				x.keys("H")
				x.pass(time.Second)
				if path != "" && given {
					x.has("Cannot be opened again: the pipe")
					if x.names() != "b.md*" || reads != 1 {
						t.Errorf("%s, and it was read %d times", x.names(), reads)
					}
					x.keys("H")
					x.has("Nothing to go back to")
					return
				}
				if len(x.m.docs) != 2 || x.first() != "Setting up" || x.m.shown.src.Path != path || path != "" && reads != 1 {
					t.Errorf("%q, %v: %s with %q, read %d times", path, given, x.names(), x.first(), reads)
				}
				x.keys("L")
				x.pass(time.Second)
				x.keys("H")
				x.pass(time.Second)
				if len(x.m.docs) != 2 || x.first() != "Setting up" {
					t.Errorf("%q, %v: %s with %q", path, given, x.names(), x.first())
				}
			})
		}
	}
	// It is still being read, and then closed before that is done
	reads := 0
	in(t, 100, 20, "", all(plainBar(t), beside("/k/b.md", "# B\n"), linking(), calls, pipe("/k/pipe", 3*time.Second, &reads)), func(x *world) {
		x.asks("/k/b.md", "")
		x.pass(time.Second)
		x.travels("H", "pipe* b.md", "")
		x.hasNot("Cannot be opened")
		x.pass(4 * time.Second)
		x.travels("", "pipe* b.md", "The start")
	})
	reads = 0
	in(t, 100, 20, "", all(plainBar(t), beside("/k/b.md", "# B\n"), linking(), calls, pipe("/k/pipe", 3*time.Second, &reads)), func(x *world) {
		x.asks("/k/b.md", "")
		x.pass(time.Second)
		x.keys("shift+tab", "x", "H")
		x.has("Cannot be opened again: the pipe")
		x.pass(4 * time.Second)
		if x.names() != "b.md*" || reads != 1 {
			t.Errorf("%s, and it was read %d times", x.names(), reads)
		}
	})
}

// TestAcrossEnds has an end to what is remembered on both sides.
func TestAcrossEnds(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), all(plainBar(t), beside("/k/b.md", far()), linking()), func(x *world) {
		has := func() {
			t.Helper()
			for _, d := range x.m.docs {
				if len(d.trail.back) > mostPlaces || len(d.trail.next) > mostPlaces {
					t.Fatalf("%d and %d places", len(d.trail.back), len(d.trail.next))
				}
			}
		}
		for range mostPlaces + 9 {
			x.keys("tab", "g")
			x.follows("a.md", "", false)
			x.follows("b.md", "by-hand", false)
			has()
		}
		for _, d := range x.m.docs {
			d.trail.next = slices.Repeat([]*been{d.place(x.m)}, mostPlaces)
		}
		for range 2 * mostPlaces {
			x.keys("H")
			has()
		}
	})
}

// TestAcrossLetsGo has no place keep a document that is closed, nor one that was
// still on its way to a bookmark.
func TestAcrossLetsGo(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	in(t, 100, 20, "# A\n", all(plainBar(t), kept.keeps, beside("/k/b.md", far()), linking()), func(x *world) {
		x.keys("tab", "]", "m")
		x.pass(time.Second)
		x.keys("shift+tab")
		x.layout = func() time.Duration { return time.Second }
		x.disks[1].hangs(time.Second)
		x.keys("'", "enter")
		if x.names() != "a.md b.md*" || x.m.shown.aim == nil || x.m.shown.aim.mark.of == nil {
			t.Fatal("it is not on its way to the bookmark of a document")
		}
		of := weak.Make(x.m.shown)
		x.keys("H")
		if n := x.m.shown.trail.next; len(n) != 1 || n[0].aim == nil {
			t.Fatal("what it was to go to is not remembered")
		}
		x.do(x.m.closeMany())
		x.pass(time.Minute)
		x.keys("j", "'", "esc")
		x.m.press = press{}
		for range 9 {
			runtime.GC()
		}
		if of.Value() != nil {
			t.Error("the document is kept")
		}
		x.keys("L")
		x.pass(5 * time.Second)
		x.travels("", "a.md b.md*", "Setting up")
	})
}

// TestAcrossGone has nothing be left of a place that one went back to.
func TestAcrossGone(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"a.md", "b.md"} { // in one tab, and from another
		in(t, 100, 20, far(), all(plainBar(t), beside("/k/b.md", far()), linking()), func(x *world) {
			x.follows(path, "by-hand", false)
			b := weak.Make(x.m.shown.trail.back[0])
			x.keys("H")
			x.pass(time.Minute)
			for range 9 {
				runtime.GC()
			}
			if b.Value() != nil {
				t.Errorf("that of %s is kept", path)
			}
			runtime.KeepAlive(x.m)
		})
	}
	// Nor by a heading that the document has still to go to
	in(t, 100, 20, "# A\n", all(plainBar(t), beside("/k/b.md", far()), linking(), calls), func(x *world) {
		x.keys("tab")
		x.pass(time.Second)
		x.keys("shift+tab")
		x.disks[1].hangs(300 * time.Millisecond)
		x.asks("/k/b.md", "by-hand")
		x.settle()
		if x.m.shown.aim == nil {
			t.Fatal("it is there already")
		}
		b := weak.Make(x.m.shown.trail.back[0])
		x.keys("H")
		x.pass(time.Second)
		for range 9 {
			runtime.GC()
		}
		if b.Value() != nil {
			t.Error("the aim keeps it")
		}
		x.keys("tab") // where it goes now, as before
		x.pass(time.Second)
		x.travels("", "a.md b.md*", "By hand")
	})
}

// TestAcrossGiven has the last text of a file that is gone be the last to go, as
// that of a pipe.
func TestAcrossGiven(t *testing.T) {
	t.Parallel()
	look := func() files.Found { return files.Found{} }
	d := &document{src: Source{Path: "/o"}}
	d.trail.back = []*been{
		{src: Source{Path: "/pipe"}, text: "aaaa", whole: true, at: 1},
		{src: Source{Path: "/file", Look: look}, text: "bbbb", whole: true, at: 2},
	}
	trimTexts([]*document{d}, 4)
	if got := []bool{d.trail.back[0].whole, d.trail.back[1].whole}; !slices.Equal(got, []bool{true, false}) {
		t.Errorf("kept are %v", got)
	}
}

// TestAcrossRush goes back and forward faster than the screen is drawn. That leads
// to the same tabs and places as with a screen for each step.
func TestAcrossRush(t *testing.T) {
	t.Parallel()
	doc := func(s string) string { return s + "\n\n" + far() + "\n\n" + s }
	disk := func(t *testing.T, seed uint64) func(setup) {
		return all(plainBar(t), with(t, "files.open_in", []string{"new_tab", "same_tab"}[seed%2]),
			beside("/k/b.md", doc("[a](a.md#by-hand) [c](c.md#setting-up) [d](d.md)")),
			linking("c.md", doc("[b](b.md) [a](a.md#deep-in-it)"), "d.md", doc("[a](a.md) [c](c.md#by-hand)")))
	}
	src := doc("[b](b.md#by-hand) [c](c.md) [d](d.md#setting-up)")
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewPCG(seed, 2)) //nolint:gosec // it is to be the same again
			var steps []moment
			for len(steps) < 200 {
				switch r.IntN(4) {
				case 0: // to follow a link takes the disk a while
					steps = append(steps, moment{time.Second, typed("g")})
					for range 1 + r.IntN(3) {
						steps = append(steps, moment{msg: typed("n")})
					}
					steps = append(steps, moment{msg: typed([]string{"enter", "enter", "t"}[r.IntN(3)])}, moment{time.Second, typed("j")})
				case 1:
					steps = append(steps, moment{msg: typed([]string{"tab", "x", "]", "j", "m"}[r.IntN(5)])})
				default:
					for range 1 + r.IntN(6) {
						steps = append(steps, moment{msg: typed([]string{"H", "H", "L"}[r.IntN(3)])})
					}
				}
			}
			alike(t, 100, 20, src, disk(t, seed), steps)
		})
	}
	// And all the way at once, with nothing between
	in(t, 100, 20, src, disk(t, 0), func(x *world) {
		x.hurries()
		was := []string{x.looks()}
		for i := range 6 {
			x.follows([]string{"b.md", "c.md", "a.md"}[i%3], []string{"by-hand", "", "setting-up", "deep-in-it"}[i%4], false)
			was = append(was, x.looks())
		}
		for range 3 {
			for range 6 {
				x.send(typed("H"))
			}
			x.pass(time.Second)
			if got := x.looks(); got != was[0] {
				t.Errorf("back at\n%s\nwant\n%s", got, was[0])
			}
			for range 6 {
				x.send(typed("L"))
			}
			x.pass(time.Second)
			if got := x.looks(); got != was[6] {
				t.Errorf("forward at\n%s\nwant\n%s", got, was[6])
			}
		}
	})
}
