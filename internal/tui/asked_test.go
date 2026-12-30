package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/remote"
)

// caller is another process that asks to open files.
type caller struct {
	asks chan []remote.Ask

	mu          sync.Mutex
	waits, tabs int // how many are not open, and how many tabs were made
	shows       string
}

func (c *caller) Next(ctx context.Context) ([]remote.Ask, error) {
	select {
	case a := <-c.asks:
		return a, nil
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

func (c *caller) Shows(paths []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.shows = strings.Join(paths, " ")
}

func (c *caller) Stop() {}

func (c *caller) Close() {}

func (c *caller) counts() (waits, tabs int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.waits, c.tabs
}

// calls has there be another process. It needs a folder.
func calls(s setup) {
	s.world.caller = &caller{asks: make(chan []remote.Ask, 1000)}
	s.options.Requests = s.world.caller
}

// calling has more files be there, for another process to ask for.
func calling(pairs ...string) func(setup) { return all(among(pairs...), calls) }

// asks has the other process ask for files at once: a path, a heading or
// nothing, and so on. They may not have come yet after that.
func (x *world) asks(pairs ...string) {
	c := x.caller
	var asks []remote.Ask
	add := func(waits, tabs int) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.waits, c.tabs = c.waits+waits, c.tabs+tabs
	}
	for i := 0; i < len(pairs); i += 2 {
		add(1, 0)
		asks = append(asks, remote.Ask{
			Path: pairs[i], Heading: pairs[i+1],
			Opened: func(tab bool) {
				if add(-1, 0); tab {
					add(0, 1)
				}
			},
			Closed: func() { add(0, -1) },
		})
	}
	c.asks <- asks
}

// reads looks for these tabs, and for a first row that begins so.
func (x *world) reads(what, names, top string) {
	x.t.Helper()
	if x.names() != names || !strings.HasPrefix(strings.TrimPrefix(x.top(), "▎ "), top) {
		x.t.Errorf("%s: %s with %q, want %s with %q\n%s", what, x.names(), x.top(), names, top, x.screen())
	}
}

func TestAsked(t *testing.T) {
	t.Parallel()
	for _, sort := range []string{"none", "name"} {
		in(t, 100, 20, far(), all(with(t, "scrollbar", "never", "files.open_in", "same_tab", "tabs.sort", sort), beside("/k/m.md", far()),
			calling("b.md", "# B\n", "z.md", far(), "c.md", "# C\n")), func(x *world) {
			ask := func(pairs ...string) {
				t.Helper()
				x.asks(pairs...)
				x.pass(100 * time.Millisecond)
			}
			x.keys("space", "j")
			was := x.screen()
			ask("/k/a.md", "") // which is read now
			if x.screen() != was {
				t.Errorf("what is read moves:\n%s", x.screen())
			}
			top := x.top()
			ask("/k/m.md", "")
			x.reads("one in the back", "a.md m.md*", "The start")
			ask("/k/a.md", "")
			x.reads("back", "a.md* m.md", top)
			ask("/k/b.md", "")
			names := map[string]string{"none": "a.md m.md b.md*", "name": "a.md b.md* m.md"}[sort]
			x.reads("a new one", names, "B")
			ask("/k/z.md", "none", "/k/z.md", "by-hand", "/k/c.md", "", "/k/z.md", "")
			names = map[string]string{"none": "a.md m.md b.md z.md* c.md", "name": "a.md b.md c.md m.md z.md*"}[sort]
			x.reads("several", names, "By hand")
			if n := x.folder.files["/k/c.md"].wasRead(); n != 0 {
				t.Errorf("one that was not chosen was read %d times", n)
			}
			ask("/k/none.md", "")
			x.has("File not found: none.md")
			x.folder.files["/k/none.md"].write("# Here\n")
			x.pass(2 * time.Second)
			x.has("Here")
			if waits, tabs := x.caller.counts(); waits != 0 || tabs != 4 {
				t.Errorf("%d wait, and %d tabs", waits, tabs)
			}
			for range 3 {
				x.keys("x")
				x.pass(100 * time.Millisecond)
			}
			ask("/k/a.md", "")
			x.m.closeMany()
			if _, tabs := x.caller.counts(); tabs != 0 || len(x.m.docs) != 1 {
				t.Errorf("%d tabs are said to be open, of %s", tabs, x.names())
			}
		})
	}
}

// TestAskedHeading goes to a heading of the file as it is now.
func TestAskedHeading(t *testing.T) {
	t.Parallel()
	more := far() + "\n\n## New\n\n" + strings.Repeat("new\n\n", 40)
	less := strings.Replace(far(), "### By hand", "### By others", 1)
	for _, back := range []bool{false, true} {
		for _, tt := range []struct {
			name, now, heading, top, says string
			returns                       bool
		}{
			{name: "one that is there", now: far(), heading: "by-hand", top: "By hand", returns: true},
			{name: "one that was just written", now: more, heading: "new", top: "New", returns: true},
			{name: "one that is gone", now: less, heading: "by-hand", says: "Heading not found: #by-hand"},
			{name: "one that never was", now: far(), heading: "none", says: "Heading not found: #none"},
		} {
			t.Run(fmt.Sprint(tt.name, " ", back), func(t *testing.T) {
				in(t, 100, 20, far(), all(plainBar(t), beside("/k/b.md", "# B\n"), calling()), func(x *world) {
					x.disk.waits(50 * time.Millisecond)
					x.keys("j", "j", "j")
					top := x.top()
					if back {
						x.keys("tab")
						x.pass(time.Second)
					}
					if tt.now != far() {
						x.disk.write(tt.now)
					}
					x.asks("/k/a.md", tt.heading)
					x.pass(time.Second)
					want := tt.top
					if want == "" {
						want = top
					}
					x.reads("asked", "a.md* b.md", want)
					if tt.says != "" {
						x.has(tt.says)
					}
					x.keys("H")
					if back {
						x.reads("back", "a.md b.md*", "B")
						x.keys("shift+tab", "H")
					}
					if !tt.returns {
						x.has("Nothing to go back to")
					} else {
						x.reads("back", "a.md* b.md", top)
					}
				})
			})
		}
	}
}

// TestAskedHeadingLater goes to a heading once its tab is chosen, when another
// file was asked for before it was found.
func TestAskedHeadingLater(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), all(plainBar(t), calling("b.md", "# B\n")), func(x *world) {
		x.disk.hangs(500 * time.Millisecond)
		x.asks("/k/a.md", "by-hand")
		x.settle()
		x.asks("/k/b.md", "")
		x.pass(2 * time.Second)
		x.reads("the last", "a.md b.md*", "B")
		x.keys("shift+tab")
		x.pass(time.Second)
		x.reads("the one before", "a.md* b.md", "By hand")
		x.keys("g", "tab")
		x.pass(time.Second)
		x.keys("shift+tab")
		x.pass(time.Second)
		x.reads("once more", "a.md* b.md", "The start")
	})
}

// TestAskedHeadingOnTheWay asks for a heading of a document that is on its way
// back to where it was read. It goes on from there, and not the other way round.
func TestAskedHeadingOnTheWay(t *testing.T) {
	t.Parallel()
	const step = 200 * time.Millisecond
	for _, changed := range []bool{false, true} {
		for wait := time.Duration(0); wait < 5*step; wait += step / 2 {
			in(t, 100, 20, far(), all(plainBar(t), with(t, "files.open_in", "same_tab"), linking("b.md", "# B\n"), calls), func(x *world) {
				x.keys("]")
				x.do(x.m.openFile("/k/b.md"))
				x.pass(time.Second)
				if changed {
					x.disk.write("New.\n\n" + far())
				}
				x.layout = func() time.Duration { return step }
				x.disk.waits(step)
				x.keys("H")
				x.pass(wait)
				x.asks("/k/a.md", "by-hand")
				x.pass(5 * time.Second)
				x.reads(fmt.Sprint("asked after ", wait, ", ", changed), "a.md*", "By hand")
			})
		}
	}
}

// TestAskedHeadingFirst has the disk answer before it is known where the place is
// in the version that is there now.
func TestAskedHeadingFirst(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), all(plainBar(t), calling()), func(x *world) {
		x.keys("]", "o", "/")
		x.types("end")
		x.keys("enter")
		x.disk.write("New.\n\n" + far())
		x.pass(5 * time.Second)
		_, back := x.m.Update(tea.KeyPressMsg{Code: 'H', Text: "H"})
		if x.m.shown.recalling == nil {
			t.Fatal("it is not on its way")
		}
		x.asks("/k/a.md", "by-hand")
		x.pass(time.Second)
		if x.m.shown.recalling == nil || x.m.shown.checking != nil {
			t.Fatal("it did not wait for the place, or the disk was not first")
		}
		x.do(back)
		x.pass(time.Second)
		x.reads("after it", "a.md*", "By hand")
	})
}

// TestAskedHeadings asks for several headings of one document. The last counts.
func TestAskedHeadings(t *testing.T) {
	t.Parallel()
	names := []string{"the-start", "setting-up", "by-hand"}
	tops := []string{"The start", "Setting up", "By hand"}
	for _, wait := range []time.Duration{0, 30 * time.Millisecond, 200 * time.Millisecond} {
		for _, where := range []string{"on the screen", "in the back", "not open"} {
			for last := range names {
				in(t, 100, 20, far(), all(plainBar(t), beside("/k/b.md", far()), calling("c.md", far())), func(x *world) {
					x.disk.waits(50 * time.Millisecond)
					for _, d := range x.folder.files {
						d.waits(50 * time.Millisecond)
					}
					path, tabs := "/k/a.md", "a.md* b.md"
					switch where {
					case "in the back":
						path, tabs = "/k/b.md", "a.md b.md*"
					case "not open":
						path, tabs = "/k/c.md", "a.md b.md c.md*"
					}
					for i := range names {
						x.asks(path, names[(last+1+i)%len(names)])
						x.pass(wait)
					}
					x.pass(time.Second)
					x.reads(fmt.Sprint(where, " after ", wait), tabs, tops[last])
				})
			}
		}
	}
	in(t, 100, 20, far(), all(plainBar(t), calling()), func(x *world) {
		x.asks("/k/a.md", "by-hand", "/k/a.md", "", "/k/a.md", "setting-up")
		x.pass(time.Second)
		x.reads("all at once", "a.md*", "Setting up")
	})
}

// TestAskedOften asks for a heading again and again, of a disk that answers and
// of one that does not.
func TestAskedOften(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), calling(), func(x *world) {
		var jobs []*job
		ask := func(heading string) {
			x.asks("/k/a.md", heading)
			x.settle()
			if j := x.m.shown.checking; j != nil {
				jobs = append(jobs, j)
			}
		}
		x.disk.hangs(time.Hour)
		for range 100 {
			ask("by-hand")
		}
		going := 0
		for _, j := range jobs {
			if j.ctx.Err() == nil {
				going++
			}
		}
		if len(jobs) != 100 || going != 1 {
			t.Errorf("%d of %d looks go on", going, len(jobs))
		}
		x.pass(2 * time.Second)
		x.reads("without an answer", "a.md*", "By hand")
		x.has("Showing the last version read, waiting for the file")
		x.pass(time.Hour)
		x.hasNot("Showing the last version read")
	})
}

// TestAskedMeanwhile has what the user does go on until it is done.
func TestAskedMeanwhile(t *testing.T) {
	t.Parallel()
	src := "[b](b.md)\n\n" + far()
	mouse := func(x, y int) tea.Mouse { return tea.Mouse{X: x, Y: y, Button: tea.MouseLeft} }
	press := func(col, row int) func(*world) {
		return func(x *world) { x.send(tea.MouseClickMsg(mouse(col, row))); x.settle() }
	}
	letGo := func(x *world) { x.send(tea.MouseReleaseMsg(mouse(70, 9))); x.settle() }
	keys := func(names ...string) func(*world) { return func(x *world) { x.keys(names...) } }
	for _, tt := range []struct {
		name        string
		begin, ends func(*world)
		view        string
	}{
		{"the list of files", keys("f"), keys("esc"), "overlay"},
		{"the outline", keys("o"), keys("esc"), "overlay"},
		{"the settings", keys(","), keys("esc"), "overlay"},
		{"the keys", keys("?"), keys("esc"), "overlay"},
		{"what is written in a list", keys("f", "a"), keys("esc", "esc"), "overlay"},
		{"a search", keys("/", "w"), keys("enter"), "overlay"},
		{"a selection", func(x *world) {
			press(30, 5)(x)
			x.send(tea.MouseMotionMsg(mouse(50, 8)))
		}, letGo, "overlay"},
		{"a press", press(30, 5), letGo, "overlay"},
		{"the scrollbar", func(x *world) { press(x.m.w-1, 5)(x) }, letGo, "overlay"},
		{"the edge of the files", func(x *world) { press(x.m.geometry().x-1, 9)(x) }, letGo, "sidebar"},
		{"a link", func(x *world) {
			x.folder.files["/k/b.md"].hangs(5 * time.Second)
			x.keys("n", "enter")
		}, func(x *world) { x.pass(findTime) }, "overlay"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, w := range []int{100, 150} {
				in(t, w, 20, src, all(with(t, "scrollbar", "always", "files.view", tt.view), linking("b.md", "# B\n", "c.md", "# C\n", "d.md", "# D\n"), calls), func(x *world) {
					tt.begin(x)
					rows := x.lines()
					x.asks("/k/c.md", "")
					x.settle()
					x.has("Waiting to open c.md")
					x.asks("/k/d.md", "", "/k/c.md", "")
					x.settle()
					x.has("Waiting to open 3 files")
					now := x.lines()
					for y := range len(rows) - 1 - x.m.geometry().below {
						if rows[y] != now[y] && !strings.Contains(now[y], "Waiting to open") {
							t.Errorf("row %d is %q, and was %q", y, now[y], rows[y])
						}
					}
					if x.names() != "a.md*" {
						t.Errorf("there is %s", x.names())
					}
					tt.ends(x)
					x.pass(100 * time.Millisecond)
					if x.names() != "a.md c.md* d.md" {
						t.Errorf("after it there is %s", x.names())
					}
					x.hasNot("Waiting to open")
				})
			}
		})
	}
}

// TestAskedAtOnce opens a file as soon as nothing keeps it, also where that ends
// only by what comes of a message, and not by the message itself.
func TestAskedAtOnce(t *testing.T) {
	t.Parallel()
	choose := func(x *world) {
		x.send(tea.MouseClickMsg{X: 30, Y: 5, Button: tea.MouseLeft})
		x.send(tea.MouseMotionMsg{X: 50, Y: 8, Button: tea.MouseLeft})
	}
	for _, tt := range []struct {
		name  string
		width int
		begin func(*world)
		to    int
		still bool
	}{
		{"a selection there is no room for", 100, choose, 60, false},
		{"the edge of files there is no room for", 100, func(x *world) {
			x.send(tea.MouseClickMsg{X: x.m.geometry().x - 1, Y: 9, Button: tea.MouseLeft})
		}, 60, false},
		{"a selection that goes on", 100, choose, 90, true},
		{"the row of tabs on a screen without one", 100, func(x *world) {
			x.send(pressAt(x.m.geometry().x+9, 0))
			x.send(slide(x.m.geometry().x+14, 0))
		}, 60, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in(t, tt.width, 20, far(), all(shown, with(t, "files.view", "sidebar"), calling("b.md", "# B\n", "c.md", "# C\n")), func(x *world) {
				tt.begin(x)
				x.asks("/k/b.md", "", "/k/c.md", "")
				x.settle()
				if !x.m.engaged() || len(x.m.asked.wait) != 2 {
					t.Fatalf("%d wait", len(x.m.asked.wait))
				}
				x.send(tea.WindowSizeMsg{Width: tt.to, Height: 20})
				if x.m.engaged() != tt.still || (len(x.m.asked.wait) > 0) != tt.still {
					t.Errorf("%d wait right after that, and what keeps them: %v", len(x.m.asked.wait), x.m.engaged())
				}
			})
		})
	}
}

func TestAskedInEditor(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, far(), calling("b.md", "# B\n"), func(x *world) {
		x.hushes = func() time.Duration { return 100 * time.Millisecond }
		x.editor.do = func() {
			x.asks("/k/b.md", "")
			time.Sleep(time.Minute)
		}
		x.keys("e")
		x.asks("/k/b.md", "by-hand") // before it has the terminal
		x.settle()
		if x.m.shown.src.Path != "/k/a.md" {
			t.Error("the editor is opened for another document")
		}
		x.has("Waiting to open b.md")
		x.pass(2 * time.Minute)
		x.reads("after the editor", "a.md b.md*", "B")
		if len(x.editor.opened) != 1 {
			t.Errorf("it opened %q", x.editor.opened)
		}
	})
	// One that has a window does not keep the screen
	in(t, 100, 20, far(), calling("b.md", "# B\n"), func(x *world) {
		x.editor.window, x.editor.do = true, func() { time.Sleep(time.Minute) }
		x.keys("e")
		x.asks("/k/b.md", "")
		x.pass(time.Second)
		x.reads("beside the editor", "a.md b.md*", "B")
	})
}

// TestAskedWhileAway opens a file in a window that is not used, though the button
// is still down as far as it was told.
func TestAskedWhileAway(t *testing.T) {
	t.Parallel()
	for _, moves := range []bool{false, true} {
		in(t, 100, 20, far(), calling("b.md", far()), func(x *world) {
			x.send(tea.MouseClickMsg{X: 30, Y: 5, Button: tea.MouseLeft})
			if moves {
				x.send(tea.MouseMotionMsg{X: 40, Y: 19, Button: tea.MouseLeft})
			}
			x.send(tea.BlurMsg{})
			x.asks("/k/b.md", "")
			x.pass(time.Second)
			x.reads("away", "a.md b.md*", "The start")
			x.send(tea.FocusMsg{})
			x.asks("/k/a.md", "")
			x.pass(time.Second)
			if x.names() != "a.md* b.md" || x.m.holds() {
				t.Errorf("the button is still held: %s", x.names())
			}
			// Let go where nobody told of it: the next press tells
			x.send(tea.MouseClickMsg{X: 30, Y: 5, Button: tea.MouseLeft})
			x.send(tea.BlurMsg{})
			x.send(tea.FocusMsg{})
			x.asks("/k/b.md", "")
			x.pass(time.Second)
			x.has("Waiting to open b.md")
			x.click(30, 9)
			x.pass(time.Second)
			x.reads("after a press", "a.md b.md*", "The start")
		})
	}
	// The scrollbar and the edge of the files are held on to as well
	hold := map[string]struct {
		col  func(x *world) int
		held func(x *world) bool
	}{
		"the scrollbar":         {func(*world) int { return 99 }, func(x *world) bool { return x.m.bar.grip.Held() }},
		"the edge of the files": {func(x *world) int { return x.m.geometry().x - 1 }, func(x *world) bool { return x.m.tree.held }},
	}
	for name, h := range hold {
		for path, names := range map[string]string{"/k/b.md": "a.md b.md*", "/k/a.md": "a.md*"} {
			t.Run(fmt.Sprint(name, " ", path), func(t *testing.T) {
				in(t, 100, 20, far(), all(with(t, "scrollbar", "always", "files.view", "sidebar"), calling("b.md", far())), func(x *world) {
					col := h.col(x)
					x.send(tea.MouseClickMsg{X: col, Y: 5, Button: tea.MouseLeft})
					x.send(tea.MouseMotionMsg{X: col + 1, Y: 6, Button: tea.MouseLeft})
					if !h.held(x) {
						t.Fatal("it is not held")
					}
					x.send(tea.BlurMsg{})
					x.asks(path, "")
					x.pass(time.Second)
					if x.names() != names {
						t.Errorf("there is %s", x.names())
					}
					x.send(tea.FocusMsg{})
					was, width := x.m.doc().top, x.m.geometry().x
					x.send(tea.MouseMotionMsg{X: 40, Y: 15, Button: tea.MouseLeft})
					x.settle()
					if x.m.holds() || x.m.doc().top != was || x.m.geometry().x != width {
						t.Errorf("it is still held:\n%s", x.screen())
					}
				})
			})
		}
	}
	// Nothing is let go when there is nothing to open
	in(t, 100, 20, far(), calling(), func(x *world) {
		x.send(tea.MouseClickMsg{X: 30, Y: 5, Button: tea.MouseLeft})
		x.send(tea.MouseMotionMsg{X: 40, Y: 8, Button: tea.MouseLeft})
		x.send(tea.BlurMsg{})
		x.send(tea.FocusMsg{})
		if !x.m.selecting() {
			t.Error("the selection is over")
		}
	})
}

// TestAskedOnSheet tells of it for a while only: it lies over the buttons there.
func TestAskedOnSheet(t *testing.T) {
	t.Parallel()
	in(t, 48, 30, far(), calling("b.md", "# B\n"), func(x *world) {
		x.keys("f")
		was := x.screen()
		x.asks("/k/b.md", "")
		x.settle()
		x.has("Waiting to open b.md")
		x.pass(messageTime + time.Second)
		if x.screen() != was {
			t.Errorf("the list is now\n%s", x.screen())
		}
		x.asks("/k/a.md", "")
		x.settle()
		x.has("Waiting to open 2 files")
		x.keys("esc")
		x.pass(time.Second)
		if x.names() != "a.md* b.md" {
			t.Error(x.names())
		}
	})
}

// TestAskedAtStart opens a file before the first size of the screen is known.
func TestAskedAtStart(t *testing.T) {
	t.Parallel()
	begin(t, 100, 20, far(), all(calling("b.md", "# B\n"), func(s setup) { s.world.asks("/k/b.md", "") }), func(x *world) {
		x.pass(time.Second)
		x.reads("at the start", "a.md b.md*", "B")
	})
}
