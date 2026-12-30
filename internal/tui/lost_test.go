package tui

import (
	"image/color"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// tabRun is how the name of a document is drawn on its tab.
func (x *world) tabRun(name string) (ink color.Color, strike bool) {
	x.t.Helper()
	for _, r := range x.m.screen().Lines[0].Runs() {
		if r.Text.String() == name {
			return r.Ink, r.Strike
		}
	}
	x.t.Fatalf("no tab %q: %q", name, x.lines()[0])
	return nil, false
}

// TestChangedInTheBack has the file of a tab in the back change, which its tab
// tells, and nothing else does until it is chosen.
func TestChangedInTheBack(t *testing.T) {
	t.Parallel()
	src := story(60)
	for _, w := range []int{150, 80, 48} {
		in(t, w, 20, src, beside("/k/b.md", story(3)), func(x *world) {
			x.to("Paragraph 25.")
			x.keys("tab")
			x.pass(3 * time.Second)
			x.hasNot("●")
			before := x.lines()
			for _, more := range []string{"One.\n\n", "One.\n\nTwo.\n\n"} {
				x.disk.write(more + src)
				x.pass(3 * time.Second)
				now := x.lines()
				if w < narrow {
					x.has("‹ b.md ›", "● 2/2")
				} else if !strings.HasPrefix(x.tabRow(), " ● a.md     b.md") {
					t.Errorf("%d columns: it is not marked: %q", w, now[0])
				}
				if now[0] = before[0]; !slices.Equal(now, before) {
					t.Errorf("%d columns: more than the mark changed:\n%s", w, x.screen())
				}
			}
			if x.disk.reads != 1 {
				t.Errorf("it was read %d times", x.disk.reads)
			}
			if w < narrow {
				x.clickOn("‹")
			} else {
				x.clickOn("●") // it is a part of the tab
			}
			x.hasNot("●")
			if x.disk.reads != 2 || !strings.Contains(x.row(0), "Paragraph 25.") {
				t.Errorf("%d columns, after %d reads:\n%s", w, x.disk.reads, x.screen())
			}
			x.has("File changed, reloaded (lines 1-4)")
		})
	}
	// One that is out of sight is told when its tab is seen, and by nothing else
	in(t, 110, 20, "Words of 1.\n", ten(), func(x *world) {
		row := func() string { return x.m.screen().Lines[0].String() }
		x.glides("tab")
		x.glides("shift+tab", "shift+tab")
		x.pass(time.Second)
		was := row()
		x.disk.write("Others.\n")
		x.pass(2 * time.Second)
		if x.hasDots("the first", "a.md"); row() != was || !strings.HasPrefix(x.tabRow(), "  ‹ 7 ") {
			t.Errorf("out of sight it changes the row: %q", x.lines()[0])
		}
		x.onRow(100, tea.MouseWheelUp, 0)
		if !strings.HasPrefix(x.tabRow(), "       ● a.md") {
			t.Errorf("it is not marked: %q", x.lines()[0])
		}
		x.glides("tab")
		was = row()
		x.disks[9].write("The last.\n")
		x.pass(2 * time.Second)
		if x.hasDots("the last", "file-number-10.md"); row() != was || !strings.HasSuffix(strings.TrimRight(x.lines()[0], " "), " 6 ›") {
			t.Errorf("out of sight it changes the row: %q", x.lines()[0])
		}
	})
}

// TestDeleted takes away the file that is read. All that was read of it stays,
// and one is told until it is back.
func TestDeleted(t *testing.T) {
	t.Parallel()
	src := story(60)
	for _, w := range []int{150, 48} {
		in(t, w, 30, src, beside("/k/b.md", "The other.\n"), func(x *world) {
			x.to("Paragraph 25.")
			rows, top, g := x.m.shown.rows.Len(), x.m.shown.top, x.m.geometry()
			x.disk.lose(errGone)
			x.pass(aSecond)
			x.has("File deleted", "Showing the last version read", "Close tab")
			if _, strike := x.tabRun("a.md"); !strike {
				t.Error("the name is not struck out")
			}
			x.pass(4 * time.Second)
			x.has("File deleted")
			x.pass(aSecond)
			x.hasNot("File deleted")
			if l := strings.TrimRight(x.lines()[1], " ─"); !strings.HasSuffix(l, " Deleted") {
				t.Errorf("%d columns: no label: %q", w, l)
			}
			x.has("Paragraph 25.")
			if d := x.m.shown; d.rows.Len() != rows || d.top != top || x.m.geometry() != g {
				t.Errorf("%d columns: the text moved", w)
			}
			// The label brings the box back, and × the label
			x.clickOn("Deleted")
			x.has("File deleted")
			x.clickOn("×")
			x.hasNot("File deleted")
			x.has("Deleted")
			// It is not told on another tab, whose own row tells
			x.keys("tab")
			x.hasNot("eleted")
			if w >= narrow { // else it has no tab
				if ink, strike := x.tabRun("a.md"); !strike || ink != x.m.theme.Error {
					t.Errorf("the tab in the back is %v, %v", ink, strike)
				}
			}
			x.keys("tab")
			x.has("File deleted", "Paragraph 25.")
			x.disk.back()
			x.pass(2 * time.Second)
			x.hasNot("eleted")
			x.has("File is back, reloaded")
			if _, strike := x.tabRun("a.md"); strike || !strings.Contains(x.row(0), "Paragraph 25.") {
				t.Errorf("%d columns: it is not as before:\n%s", w, x.screen())
			}
			// In the back, one that is there again is one that changed
			x.disk.lose(errGone)
			x.pass(aSecond)
			x.keys("tab")
			x.disk.back()
			x.pass(2 * time.Second)
			if w < narrow {
				x.has("● 2/2")
			} else if ink, strike := x.tabRun("a.md"); strike || ink == x.m.theme.Error || !strings.Contains(x.lines()[0], "● a.md") {
				t.Errorf("one that is back: %q, %v", x.lines()[0], ink)
			}
			x.keys("tab")
			x.has("File is back, reloaded")
			x.hasNot("●")
			// The button of the box
			x.disk.lose(errGone)
			x.pass(aSecond)
			x.clickOn("Close tab")
			x.has("The other.")
			if len(x.m.docs) != 1 {
				t.Error("it was not closed")
			}
		})
	}
	in(t, 100, 30, src, shown, func(x *world) {
		x.disk.lose(errGone)
		x.pass(aSecond)
		x.has("File deleted")
		x.hasNot("Close tab") // it is the last one
		// What is below the box cannot be pressed through it
		x.click(80, 6)
		x.has("File deleted")
	})
}

// TestDeletedMeanwhile has the file be taken away while its next version is laid
// out, and the tab left before that is done.
func TestDeletedMeanwhile(t *testing.T) {
	t.Parallel()
	src := story(20)
	in(t, 100, 30, src, beside("/k/b.md", "The other.\n"), func(x *world) {
		x.layout = func() time.Duration { return 4 * time.Second }
		x.disk.write("New.\n\n" + src)
		x.pass(1200 * time.Millisecond)
		x.disk.lose(errGone)
		x.pass(1200 * time.Millisecond)
		if d := x.m.shown; d.next == nil || !d.gone() {
			t.Fatalf("next %v, err %v", d.next, d.err)
		}
		x.keys("tab")
		x.pass(time.Second)
		if _, strike := x.tabRun("a.md"); !strike {
			t.Error("its tab does not tell")
		}
		x.keys("tab")
		x.pass(time.Second)
		x.has("File deleted")
	})
}

// TestUnreadable has a file that is there and cannot be read.
func TestUnreadable(t *testing.T) {
	t.Parallel()
	denied := &fs.PathError{Op: "open", Path: "/k/a.md", Err: fs.ErrPermission}
	in(t, 100, 30, story(60), beside("/k/b.md", "The other.\n"), func(x *world) {
		x.disk.closed = denied
		x.disk.write("New.\n")
		x.pass(aSecond)
		x.has("Cannot read the file", "permission denied", "Close tab")
		if _, strike := x.tabRun("a.md"); strike {
			t.Error("it is struck out as one that is gone")
		}
		x.pass(5 * time.Second) // it is tried again meanwhile, for the same reason
		x.hasNot("Cannot read the file")
		x.has(" Unreadable")
		// Another reason is news
		x.disk.lose(errGone)
		x.pass(aSecond)
		x.has("File deleted")
		x.disk.back()
		x.pass(aSecond)
		x.has("Cannot read the file")
		x.keys("tab")
		if ink, strike := x.tabRun("a.md"); strike || ink != x.m.theme.Error {
			t.Errorf("in the back it is %v, %v", ink, strike)
		}
		x.pass(3 * time.Second)
		x.hasNot("●") // choosing it would give nothing new
		x.disk.closed = nil
		x.disk.write("Newer.\n")
		x.pass(2 * time.Second)
		x.has("●")
		x.keys("tab")
		x.has("Newer.")
		x.hasNot("nreadable")
	})
	in(t, 100, 30, "The first.\n", beside("/k/b.md", ""), func(x *world) { // it never was there
		x.disks[1].lose(errGone)
		x.keys("tab")
		x.has("File not found: b.md")
		x.hasNot("deleted", "Deleted")
		x.keys("tab")
		if ink, strike := x.tabRun("b.md"); strike || ink != x.m.theme.Error {
			t.Errorf("it is %v, %v", ink, strike)
		}
	})
	in(t, 100, 30, "The first.\n", nil, func(x *world) {
		x.disk.closed = &fs.PathError{Op: "read", Path: "/k/a.md", Err: errClosedLong}
		x.disk.write("New.\n")
		x.pass(aSecond)
		x.has("a reason that is longer than th… │")
		checkScreen(x)
	})
}

type longError struct{}

func (longError) Error() string {
	return "a reason that is longer than\n there is room for \x1b[31m in the box"
}

var errClosedLong = longError{}

// TestLostOnSmallScreens has no box where there is no room for one.
func TestLostOnSmallScreens(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, story(20), beside("/k/b.md", "The other.\n"), func(x *world) {
		x.disk.lose(errGone)
		x.pass(aSecond)
		for w := 1; w < 120; w++ {
			for _, h := range []int{1, 2, 3, 7, 8, 9, 30} {
				x.resize(w, h)
				checkScreen(x)
				box := strings.Contains(x.screen(), "File deleted")
				if want := w >= 42 && h >= 8+x.m.geometry().below; box != want {
					t.Fatalf("%dx%d: the box is there: %v\n%s", w, h, box, x.screen())
				}
				if !box && w >= 12 && h >= 2 && !strings.Contains(x.lines()[1], " Deleted ") {
					t.Fatalf("%dx%d: nothing tells:\n%s", w, h, x.screen())
				}
				for _, p := range x.m.screen().Places {
					if p.X < 0 || p.Y < 0 || p.W < 1 || p.H < 1 || p.X+p.W > w || p.Y+p.H > h {
						t.Fatalf("%dx%d: %+v is a place", w, h, p)
					}
				}
			}
		}
	})
}

// TestLostScreen has the box and the label as they are drawn.
func TestLostScreen(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for _, w := range []int{100, 60} {
		in(t, w, 16, story(20), beside("/k/b.md", "The other.\n"), func(x *world) {
			x.disk.lose(errGone)
			x.pass(aSecond)
			b.WriteString(x.screen())
			x.pass(5 * time.Second)
			b.WriteString(x.screen())
			x.disk.lose(&fs.PathError{Op: "open", Path: "/k/a.md", Err: fs.ErrPermission})
			x.pass(aSecond)
			b.WriteString(x.screen())
			x.send(tea.KeyPressMsg{Code: tea.KeyTab})
		})
	}
	golden(t, "lost", b.String())
}
