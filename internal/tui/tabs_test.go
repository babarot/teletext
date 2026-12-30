package tui

import (
	"fmt"
	"image/color"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/theme"
)

// ten has ten files of names that are not alike, on tabs that do not all fit.
func ten() func(setup) {
	var pairs []string
	for i := 2; i <= 10; i++ {
		pairs = append(pairs, fmt.Sprintf("/k/file-number-%d.md", i), fmt.Sprintf("Words of %d.\n", i))
	}
	return beside(pairs...)
}

// tabs are the names on the row of tabs, from left to right.
func (x *world) tabs() []string {
	var out []string
	v := x.m.screen()
	for _, p := range v.Places {
		if _, ok := p.Target.(tabPlace); ok {
			out = append(out, strings.Trim(cut(x, p), " ●"))
		}
	}
	return out
}

// cut is what is seen at a place.
func cut(x *world, p draw.Place) string {
	l := x.m.screen().Lines[p.Y]
	at, out := 0, ""
	for _, r := range l.Runs() {
		for i := 0; i < len(r.Text.String()); {
			n, w := x.m.pen.Next(r.Text, i)
			if at >= p.X && at < p.X+p.W {
				out += r.Text.String()[i : i+n]
			}
			at, i = at+w, i+n
		}
	}
	return out
}

// chosen is the name on the tab that is drawn as the chosen one.
func (x *world) chosen() string {
	t := &x.m.theme
	for _, r := range x.m.screen().Lines[0].Runs() {
		on := r.Ground == t.TabActive.Ground
		if !x.m.settings.Tabs.Fill { // the arrows look the same
			on = (r.Ink == t.Accent || r.Ink == t.Error) && !strings.ContainsAny(r.Text.String(), "‹›")
		}
		if name := strings.TrimSpace(r.Text.String()); r.Bold && on && name != "" {
			return name
		}
	}
	return ""
}

func TestTabNames(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("設定", 10) + ".md"
	for _, tt := range []struct {
		paths []string // after /k/a.md
		want  []string
	}{
		{nil, []string{"a.md"}},
		{[]string{"/k/b.md"}, []string{"a.md", "b.md"}},
		{[]string{"/a.md"}, []string{"k/a.md", "/a.md"}},
		{[]string{"/a/x/r.md", "/b/x/r.md", "/c/r.md"}, []string{"a.md", "a/x/r.md", "b/x/r.md", "c/r.md"}},
		{[]string{"/x/k/a.md", "/y/k/a.md"}, []string{"/k/a.md", "x/k/a.md", "y/k/a.md"}},
		{[]string{"/k/b\x1b[31m\n.md"}, []string{"a.md", `"b\x1b[31m\n.md"`}},
		{[]string{"/k/" + long}, []string{"a.md", strings.Repeat("設定", 6) + "設…"}},
		{[]string{"/k/" + strings.Repeat("x", 40)}, []string{"a.md", strings.Repeat("x", 27) + "…"}},
	} {
		var pairs []string
		for _, p := range tt.paths {
			pairs = append(pairs, p, "words")
		}
		in(t, 150, 10, "words", all(shown, beside(pairs...)), func(x *world) {
			if got := x.tabs(); !slices.Equal(got, tt.want) {
				t.Errorf("%q are called %q, want %q", tt.paths, got, tt.want)
			}
			checkScreen(x)
		})
	}
	// What is not a file has the name that it was given, and once a name is the
	// only one it is as short as it can be
	in(t, 150, 10, "words", all(beside("/b/a.md", "words"), func(s setup) {
		s.options.Sources = append(s.options.Sources, Source{Name: text.Const("(stdin)"), Read: once("Piped.")})
	}), func(x *world) {
		if got := x.tabs(); !slices.Equal(got, []string{"k/a.md", "b/a.md", "(stdin)"}) {
			t.Errorf("they are called %q", got)
		}
		if x.keys("x"); !slices.Equal(x.tabs(), []string{"a.md", "(stdin)"}) {
			t.Errorf("they are called %q", x.tabs())
		}
	})
}

func TestTabsShown(t *testing.T) {
	t.Parallel()
	in(t, 80, 12, "Words.", nil, func(x *world) { // the setting is auto in tests
		if !strings.Contains(x.lines()[3], "Words.") {
			t.Errorf("one tab has a row:\n%s", x.screen())
		}
		x.sets("[tabs]\nshow = \"always\"\n")
		if x.m.live.Settings().Tabs.Show != "auto" { // it is being tried
			t.Error("a try ended")
		}
	})
	in(t, 80, 12, story(40), beside("/k/b.md", "Others."), func(x *world) {
		x.to("Paragraph 9.")
		if !strings.Contains(x.lines()[2], "Paragraph 9.") {
			t.Errorf("no room for the row:\n%s", x.screen())
		}
		x.keys("tab", "x")
		if len(x.tabs()) != 0 || !strings.Contains(x.lines()[1], "Paragraph 9.") {
			t.Errorf("the last one is not read where it was:\n%s", x.screen())
		}
	})
	in(t, 80, 12, "Words.", shown, func(x *world) {
		if x.chosen() != "a.md" || !strings.Contains(x.lines()[4], "Words.") {
			t.Errorf("no row:\n%s", x.screen())
		}
	})
}

// place is the column where the tab of a document starts, or would if the row went
// on beyond the arrows.
func (x *world) place(name string) int {
	x.t.Helper()
	for i, d := range x.m.docs {
		if d.tab.name.String() == name {
			return x.m.tabStart(i) - x.m.tabs.to
		}
	}
	x.t.Fatalf("no tab %q", name)
	return 0
}

// glides presses keys, and waits until the row is where it goes for them.
func (x *world) glides(names ...string) {
	x.keys(names...)
	x.pass(glideTime + frameTime)
}

// onRow turns the wheel over the row of tabs.
func (x *world) onRow(n int, b tea.MouseButton, mod tea.KeyMod) {
	for range n {
		x.send(tea.MouseWheelMsg{X: 60, Y: 0, Button: b, Mod: mod})
	}
	x.settle()
}

// TestTabRowMoves has more tabs than the row has room for.
func TestTabRowMoves(t *testing.T) {
	t.Parallel()
	in(t, 110, 20, "Words of 1.\n", ten(), func(x *world) {
		row := x.tabRow
		if l := row(); strings.Contains(l, "‹") || !strings.HasSuffix(l, " 6 ›  ") {
			t.Errorf("at the start: %q", l)
		}
		x.glides("shift+tab") // around the end
		if x.chosen() != "file-number-10.md" || slices.Contains(x.tabs(), "a.md") {
			t.Errorf("the chosen one is not seen, or all are: %q", row())
		}
		x.has("Words of 10.")
		if l := row(); !strings.HasPrefix(l, "  ‹ 7  ") || strings.Contains(l, "›") {
			t.Errorf("at the end: %q", l)
		}
		was := x.m.tabs.to
		x.clickOn("‹")
		x.pass(aSecond)
		if x.m.tabs.to >= was || x.chosen() == "file-number-10.md" {
			t.Errorf("the arrow moved nothing: %q", row())
		}
		x.has("Words of 10.") // and only the row
		x.onRow(100, tea.MouseWheelUp, 0)
		if x.m.tabs.to != 0 || strings.Contains(row(), "‹") {
			t.Errorf("the wheel does not get to the first: %q", row())
		}
		at := 0
		for _, tt := range []struct {
			b    tea.MouseButton
			mod  tea.KeyMod
			want int
		}{
			{tea.MouseWheelUp, 0, 0},
			{tea.MouseWheelDown, 0, wheelCells},
			{tea.MouseWheelDown, 0, wheelCells},
			{tea.MouseWheelRight, 0, sideWheelCells},
			{tea.MouseWheelDown, tea.ModShift, sideWheelCells},
			{tea.MouseWheelLeft, 0, -sideWheelCells},
			{tea.MouseWheelUp, 0, -wheelCells},
		} {
			at += tt.want
			if x.onRow(1, tt.b, tt.mod); x.m.tabs.to != at {
				t.Errorf("%v with %v goes to %d, want %d", tt.b, tt.mod, x.m.tabs.to, at)
			}
		}
		was = x.m.tabs.to
		x.pass(aSecond) // it stays where it was moved to
		if x.m.tabs.to != was {
			t.Errorf("it went back: %q", row())
		}
		// Another tab, from what is chosen and not from what is seen
		x.glides("tab")
		x.has("Words of 1.")
		if x.chosen() != "a.md" {
			t.Errorf("the chosen one is not seen: %q", row())
		}
		for range 9 {
			if x.glides("tab"); !strings.HasPrefix(x.chosen(), "file-number-") {
				t.Errorf("the chosen one is not seen: %q", row())
			}
		}
		x.resize(72, 20)
		if x.chosen() != "file-number-10.md" {
			t.Errorf("the chosen one is not seen: %q", row())
		}
		x.resize(300, 20)
		if len(x.tabs()) != 10 || strings.ContainsAny(row(), "‹›") {
			t.Errorf("all fit: %q", row())
		}
		// Then nothing can move, and the text is not moved in its place
		if x.onRow(3, tea.MouseWheelDown, 0); x.m.tabs.to != 0 || x.m.tabs.free {
			t.Error("a row that all is seen of moved")
		}
	})
	in(t, 100, 12, "    "+strings.Repeat("code ", 40)+"\n", all(ten(), with(t, "code.wrap", false)), func(x *world) {
		if x.onRow(3, tea.MouseWheelRight, 0); x.m.doc().code != 0 || x.m.tabs.to != 3*sideWheelCells {
			t.Errorf("over the tabs the code went to %d, and they to %d", x.m.doc().code, x.m.tabs.to)
		}
	})
}

// TestTabDrag has the mouse take the row along.
func TestTabDrag(t *testing.T) {
	t.Parallel()
	in(t, 110, 20, story(60), ten(), func(x *world) {
		row := func() int { return x.m.tabs.to }
		start := x.m.tabLead().Lines[0].Width() + x.m.tabStrip().arrow
		is := func(when string, to int) {
			x.t.Helper()
			if row() != to || x.chosen() == "" && row() < 5 || x.m.shown != x.m.docs[0] || x.m.doc().pick.On() || x.m.doc().top != 0 {
				t.Errorf("%s: the row is at %d, want %d:\n%s", when, row(), to, x.screen())
			}
		}
		x.send(pressAt(90, 0))
		is("pressed", 0)
		x.send(slide(89, 0))
		is("one cell is none", 0)
		x.send(slide(80, 0))
		is("dragged", 10)
		x.send(slide(60, 0))
		is("dragged on", 30)
		for y := range 20 { // over the text and the scrollbar it goes on
			x.send(slide(60+y, y))
			is("out of the row", 30-y)
		}
		x.send(slide(300, 5))
		is("past the start", 0)
		x.send(slide(85, 5)) // the mouse has to come back as far as it went too far
		is("back", 5)
		x.send(letGoAt(70, 5))
		is("let go", 20)
		x.send(slide(20, 0))
		is("after that", 20)
		if x.m.holds() {
			t.Error("the button is held")
		}
		x.onRow(5, tea.MouseWheelUp, 0)

		// The button that went up out of sight
		x.send(pressAt(90, 0))
		x.send(slide(80, 0))
		x.send(tea.MouseMotionMsg{X: 70})
		x.send(slide(60, 0))
		is("the button is up", 10)
		x.onRow(5, tea.MouseWheelUp, 0)

		// Neither the button before the tabs nor an arrow takes the row along
		for _, at := range []int{4, 106} {
			x.send(pressAt(at, 0))
			x.send(slide(50, 0))
			x.send(letGoAt(50, 0))
			is("from something else", 0)
		}
		// And what begins on the text or the bar does not move it
		for _, at := range []int{30, 109} {
			x.send(pressAt(at, 9))
			x.send(slide(at-8, 0))
			if row() != 0 || x.m.tabs.grip.held {
				t.Errorf("from column %d the row went to %d", at, row())
			}
			x.send(letGoAt(at-8, 0))
			x.keys("g")
			x.click(1, 0)
		}
		// A press that the hand trembles in, and one from a tab to the next
		x.click(0, 1)
		at := start + x.place("file-number-3.md")
		x.send(pressAt(at, 0))
		x.send(slide(at-1, 0))
		x.send(letGoAt(at-1, 0))
		x.settle()
		is("from one tab to another", 0)
		x.send(pressAt(at, 0))
		x.send(slide(at+1, 0))
		x.send(letGoAt(at+1, 0))
		x.settle()
		if x.chosen() != "file-number-3.md" {
			t.Errorf("%q is chosen", x.chosen())
		}
	})
	// What is asked for from elsewhere waits until the button is up
	in(t, 110, 20, "Words of 1.\n", all(ten(), calling("z.md", "# Z\n")), func(x *world) {
		x.send(pressAt(90, 0))
		x.send(slide(70, 0))
		x.asks("/k/z.md", "")
		x.pass(time.Second)
		if x.m.shown != x.m.docs[0] || x.m.tabs.to != 20 {
			t.Errorf("another document came while the row is dragged: %q", x.tabRow())
		}
		x.send(letGoAt(70, 0))
		x.pass(time.Second)
		if x.chosen() != "z.md" {
			t.Errorf("it did not come after that: %q", x.tabRow())
		}
	})
	in(t, 110, 20, "Words of 1.\n", ten(), func(x *world) {
		x.send(pressAt(90, 0))
		x.send(slide(70, 0))
		x.keys("P") // a list takes the mouse
		x.send(slide(60, 0))
		if x.m.tabs.to != 20 || x.m.holds() {
			t.Errorf("below the list the row went to %d", x.m.tabs.to)
		}
	})
}

// TestTabGlide watches the row on its way.
func TestTabGlide(t *testing.T) {
	t.Parallel()
	const wait = glideTime + frameTime
	in(t, 110, 20, "Words of 1.\n", ten(), func(x *world) {
		tabs := &x.m.tabs
		x.keys("shift+tab")
		x.has("Words of 10.") // at once
		if tabs.off != 0 || tabs.to == 0 {
			t.Errorf("it begins at %d to go to %d", tabs.off, tabs.to)
		}
		last, step := 0, tabs.to
		for tabs.off != tabs.to {
			x.pass(frameTime)
			if by := tabs.off - last; by < 0 || by > step || tabs.off > tabs.to {
				t.Fatalf("a step from %d to %d of %d, after one of %d", last, tabs.off, tabs.to, step)
			} else if by > 0 {
				step = by + 1 // but for the rounding, each is less than the one before
			}
			last = tabs.off
		}
		x.pass(wait)
		views := x.views
		x.pass(100 * time.Millisecond)
		if x.views != views || tabs.glide.next.runs() {
			t.Errorf("it is at its place, and %d screens came after that", x.views-views)
		}
	})
	// The clock tells how far it is, and not how many steps there were
	in(t, 110, 20, "Words of 1.\n", ten(), func(x *world) {
		x.keys("shift+tab")
		time.Sleep(glideTime) // a terminal that takes that long for a screen
		if x.settle(); x.m.tabs.off != x.m.tabs.to {
			t.Errorf("it is at %d of %d", x.m.tabs.off, x.m.tabs.to)
		}
	})
	// What comes on its way. It is 40 ms on it, to the end
	for name, tt := range map[string]struct {
		do func(*world)
		is func(x *world, off, to int) bool // right after it, with where it was
	}{
		"another tab": {func(x *world) { x.keys("tab") }, func(x *world, off, _ int) bool {
			return x.m.tabs.off == off && x.m.tabs.to == 0
		}},
		"an arrow": {func(x *world) { x.m.pageRow(-1); x.send(nil) }, func(x *world, off, to int) bool {
			return x.m.tabs.off == off && x.m.tabs.to < to && x.m.tabs.to > to-x.m.tabStrip().win
		}},
		"the wheel": {func(x *world) { x.onRow(1, tea.MouseWheelUp, 0) }, func(x *world, off, _ int) bool {
			return x.m.tabs.to == off-wheelCells && x.m.tabs.off == x.m.tabs.to
		}},
		"a press": {func(x *world) { x.send(pressAt(60, 0)) }, func(x *world, off, _ int) bool {
			return x.m.tabs.to == off && x.m.tabs.off == off
		}},
		"a drag": {func(x *world) {
			x.send(pressAt(60, 0))
			x.send(slide(57, 0))
			x.send(slide(55, 0))
		}, func(x *world, off, _ int) bool { return x.m.tabs.to == off+5 && x.m.tabs.off == x.m.tabs.to }},
		"a screen for all": {func(x *world) { x.resize(300, 20) }, func(x *world, _, _ int) bool {
			return x.m.tabs.to == 0 && x.m.tabs.off == 0 && len(x.tabs()) == 10
		}},
		"a narrow screen": {func(x *world) { x.resize(60, 20); x.resize(110, 20) }, func(x *world, _, to int) bool {
			return x.m.tabs.to == to && x.m.tabs.off == to && x.chosen() == "file-number-10.md"
		}},
		"the tab is closed": {func(x *world) { x.keys("x") }, func(x *world, _, to int) bool {
			return x.m.tabs.to < to && len(x.m.docs) == 9 && x.m.shown == x.m.docs[8]
		}},
		"a list": {func(x *world) { x.keys("P") }, func(x *world, off, to int) bool {
			return x.m.tabs.to == to && x.m.tabs.off == off
		}},
	} {
		in(t, 110, 20, "Words of 1.\n", ten(), func(x *world) {
			x.keys("shift+tab")
			x.pass(40 * time.Millisecond)
			off, to := x.m.tabs.off, x.m.tabs.to
			if off == 0 || off == to {
				x.t.Fatalf("%s: it is at %d of %d", name, off, to)
			}
			if tt.do(x); !tt.is(x, off, to) {
				x.t.Errorf("%s: from %d on the way to %d it is at %d on the way to %d: %q", name, off, to, x.m.tabs.off, x.m.tabs.to, x.tabRow())
			}
			checkScreen(x)
			goal := x.m.tabs.to
			if x.pass(wait); x.m.tabs.off != goal || x.m.tabs.to != goal || x.m.tabs.glide.next.runs() {
				x.t.Errorf("%s: in the end it is at %d, on the way to %d", name, x.m.tabs.off, x.m.tabs.to)
			}
		})
	}
	// The images below it are left alone
	for _, p := range []tea.ImageProtocol{tea.ImageProtocolKitty, tea.ImageProtocolSixel} {
		in(t, 110, 30, diagram+"words\n", all(ten(), drawsAll(drawn(300, 200), 0), func(s setup) { s.world.shows.Protocol = p }), func(x *world) {
			x.pass(2 * time.Second)
			sent, images, views, asked := x.wall.sent, x.view.Images, x.views, x.easel.asked
			below := func() string { return strings.SplitN(x.view.Content, "\n", 3)[2] }
			was := below()
			x.clickOn("›")
			for x.m.tabs.off != x.m.tabs.to {
				x.pass(frameTime)
				if below() != was || !slices.EqualFunc(x.view.Images, images, func(a, b tea.Image) bool { return reflect.DeepEqual(a, b) }) {
					x.t.Fatalf("%v: more than the row changed", p)
				}
			}
			if x.views < views+4 || x.wall.sent != sent || x.easel.asked != asked || p == tea.ImageProtocolSixel && len(images) == 0 || p == tea.ImageProtocolKitty && sent == 0 {
				x.t.Errorf("%v: %d screens, %d images sent, and %d before", p, x.views-views, x.wall.sent, sent)
			}
		})
	}
	// The last tab is closed at the end of the row, and what is left is seen
	in(t, 110, 20, "Words of 1.\n", ten(), func(x *world) {
		x.glides("shift+tab")
		for range 8 {
			x.keys("x")
			if len(x.tabs()) == 0 || x.m.tabs.off > x.m.tabStrip().all-x.m.tabStrip().win {
				t.Errorf("nothing is seen: %q", x.tabRow())
			}
		}
	})
}

// TestTabNeighbors has a part of the tabs beside the chosen one be seen.
func TestTabNeighbors(t *testing.T) {
	t.Parallel()
	in(t, 110, 12, "Words of 1.\n", ten(), func(x *world) {
		win := x.m.tabStrip().win
		for i := range 30 {
			if i < 14 {
				x.glides("tab")
			} else {
				x.glides("shift+tab")
			}
			at := x.m.tabAt()
			from, to := x.place(x.chosen()), x.place(x.chosen())+x.m.shown.tab.size()
			if from < min(peekCells, x.m.tabStart(at)) || at < 9 && to > win-peekCells || to > win {
				t.Errorf("tab %d is at %d to %d of %d: %q", at, from, to, win, x.tabRow())
			}
		}
	})
}

// TestTabArrows goes to both ends by the arrows alone. No tab is passed without
// being seen, also when some are longer than the room for them.
func TestTabArrows(t *testing.T) {
	t.Parallel()
	pairs := []string{"/k/b.md", "", "/k/" + strings.Repeat("設定", 20) + ".md", "", "/k/" + strings.Repeat("x", 50), "", "/k/c.md", "", "/k/" + strings.Repeat("y", 27) + "日", "", "/k/d.md", "", "/k/e.md", ""}
	for _, w := range []int{72, 73, 80, 100, 110} {
		for _, view := range []string{"tabs", "sidebar"} {
			in(t, w, 12, "words", all(beside(pairs...), with(t, "files.view", view)), func(x *world) {
				r := x.m.tabStrip()
				for _, by := range []int{1, -1} {
					seen := x.m.tabs.to + r.win
					for n := 0; ; n++ {
						was := x.m.tabs.to
						arrow := map[int]string{1: "›", -1: "‹"}[by]
						if !strings.Contains(x.lines()[0], arrow) {
							break
						}
						x.clickOn(arrow)
						x.pass(glideTime + frameTime)
						now := x.m.tabs.to
						if now == was || n > 50 || now-was > r.win || was-now > r.win {
							x.t.Fatalf("%d columns, %s: %q goes from %d to %d, with %d seen", w, view, arrow, was, now, r.win)
						}
						seen = max(seen, now+r.win)
					}
					if want := map[int]int{1: r.all - r.win, -1: 0}[by]; x.m.tabs.to != want {
						x.t.Errorf("%d columns, %s: it ends at %d, want %d", w, view, x.m.tabs.to, want)
					}
				}
				// Where the arrow was, nothing is to be pressed
				if h := x.m.hit(x.m.geometry().x+x.m.tabLead().Lines[0].Width()+1, 0); h.Target != nil {
					x.t.Errorf("%+v is there", h.Target)
				}
			})
		}
	}
}

// TestTabRowStays has the tabs change in every way, and the one that is read stay
// where it was on the screen.
func TestTabRowStays(t *testing.T) {
	t.Parallel()
	stays := func(name string, w int, change func(setup), first func(*world), then func(*world)) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in(t, w, 20, "Words of 1.\n", all(ten(), change), func(x *world) {
				first(x)
				is := x.m.shown.tab.name.String()
				was := x.place(is)
				if then(x); x.m.shown.tab.name.String() == is && x.place(is) != was {
					x.t.Errorf("%s was at %d, and is at %d: %q", is, was, x.place(is), x.tabRow())
				}
			})
		})
	}
	middle := func(x *world) { x.glides("tab", "tab", "tab", "tab", "tab") }
	closes := func(at int) func(*world) {
		return func(x *world) {
			is := func(d *document) bool { return d == x.m.docs[at] }
			x.m.tabs.given = slices.DeleteFunc(x.m.tabs.given, is)
			x.m.docs = slices.Delete(x.m.docs, at, at+1)
			x.m.nameTabs()
			x.send(nil)
		}
	}
	stays("one is closed before it", 110, plain, middle, closes(1))
	stays("one is closed after it", 110, plain, middle, closes(8))
	stays("sorted", 110, beside("/k/b.md", "", "/k/0.md", ""), middle, func(x *world) { x.keys("s") })
	stays("narrow and back", 110, plain, middle, func(x *world) { x.resize(60, 20); x.resize(110, 20) })
	stays("wider", 110, plain, middle, func(x *world) { x.resize(114, 20) })
	stays("measured otherwise", 110, beside("/k/👍🏽👍🏽.md", "", "/k/then.md", "", "/k/this.md", "", "/k/and-one-more.md", ""), func(x *world) {
		for x.m.shown.src.Name.String() != "this.md" {
			x.glides("tab")
		}
	}, func(x *world) {
		was := x.m.docs[10].tab.cells
		x.send(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet})
		if now := x.m.docs[10].tab.cells; now >= was {
			x.t.Errorf("the one before it takes %d cells, after %d", now, was)
		}
	})

	// The row was moved, and what is chosen is out of sight: then it is the first
	// of those that are seen
	in(t, 110, 20, "Words of 1.\n", ten(), func(x *world) {
		x.onRow(20, tea.MouseWheelDown, 0)
		was := x.place("file-number-6.md")
		if closes(1)(x); x.place("file-number-6.md") != was {
			t.Errorf("the ones that are seen went from %d to %d", was, x.place("file-number-6.md"))
		}
	})
	// A tab that is closed leaves its place to the next
	in(t, 110, 20, "Words of 1.\n", ten(), func(x *world) {
		middle(x)
		was := x.place("file-number-6.md")
		if x.glides("x"); x.chosen() != "file-number-7.md" || x.place("file-number-7.md") != was {
			t.Errorf("%s is at %d, and the one before it was at %d", x.chosen(), x.place("file-number-7.md"), was)
		}
	})
	// One that is moved goes along the row
	in(t, 110, 20, "Words of 1.\n", ten(), func(x *world) {
		x.keys("tab", "tab")
		if x.keys("{"); x.m.tabs.to != 0 || x.place("file-number-3.md") != 9 {
			t.Errorf("the row went to %d, with the tab at %d", x.m.tabs.to, x.place("file-number-3.md"))
		}
	})
	// On a narrow screen they are sorted all the same
	in(t, 60, 20, "Words of 1.\n", beside("/k/c.md", "", "/k/b.md", ""), func(x *world) {
		x.keys("s", "tab")
		x.has("‹ b.md ›", "2/3")
	})
}

// TestTabRowWidths has every place be on a screen of any width, and seen.
func TestTabRowWidths(t *testing.T) {
	t.Parallel()
	in(t, 1, 8, "words", all(ten(), beside("/k/"+strings.Repeat("設定", 9), "words")), func(x *world) {
		check := func(w int) {
			checkScreen(x)
			for _, p := range x.m.screen().Places {
				if p.X < 0 || p.Y < 0 || p.W < 1 || p.X+p.W > w || p.Y+p.H > 8 {
					t.Fatalf("on %d columns %+v is a place", w, p)
				}
			}
		}
		for w := 1; w <= 330; w++ {
			x.resize(w, 8)
			for range 2 {
				x.glides("shift+tab")
				check(w)
				if x.pass(glideTime + frameTime); w >= narrow && x.chosen() == "" {
					t.Fatalf("on %d columns the chosen one is not seen: %q", w, x.lines()[0])
				}
			}
		}
		// And wherever the row stands
		for _, w := range []int{72, 99, 140} {
			x.resize(w, 8)
			x.onRow(200, tea.MouseWheelLeft, 0)
			for at := 0; at <= x.m.tabStrip().all-x.m.tabStrip().win; at++ {
				x.m.tabs.asks, x.m.tabs.asked = at, true
				if x.send(nil); x.m.tabs.to != at {
					t.Fatalf("on %d columns it is at %d, want %d", w, x.m.tabs.to, at)
				}
				check(w)
			}
		}
	})
}

func TestTabKeys(t *testing.T) {
	t.Parallel()
	files := beside("/k/b10.md", "Ten.\n", "/k/b2.md", "Two.\n", "/k/C.md", "See.\n")
	in(t, 100, 12, "First.\n", files, func(x *world) {
		is := func(chosen string, tabs ...string) {
			x.t.Helper()
			if got := x.tabs(); x.chosen() != chosen || !slices.Equal(got, tabs) {
				x.t.Errorf("the tabs are %q with %q, want %q with %q", got, x.chosen(), tabs, chosen)
			}
		}
		is("a.md", "a.md", "b10.md", "b2.md", "C.md")
		x.keys("tab")
		x.has("Ten.")
		x.keys("s")
		is("b10.md", "a.md", "b2.md", "b10.md", "C.md")
		x.has("Tabs sorted by name", "Ten.")
		x.keys("tab")
		x.has("See.")
		x.keys("tab")
		x.has("First.")
		x.keys("s")
		is("a.md", "a.md", "b10.md", "b2.md", "C.md")
		x.has("Tabs in the order given")
		// The config file does the same as the key
		x.sets("[tabs]\nsort = \"name\"\n")
		is("a.md", "a.md", "b2.md", "b10.md", "C.md")
		// To move one makes an order of its own of what is seen
		x.keys("{")
		is("a.md", "a.md", "b2.md", "b10.md", "C.md")
		x.keys("}")
		is("a.md", "b2.md", "a.md", "b10.md", "C.md")
		if got := x.m.settings.Tabs.Sort; got != "none" {
			t.Errorf("the order is %q", got)
		}
		x.keys("}", "}", "}")
		is("a.md", "b2.md", "b10.md", "C.md", "a.md")
		x.keys("s")
		is("a.md", "a.md", "b2.md", "b10.md", "C.md")
		x.keys("s")
		is("a.md", "b2.md", "b10.md", "C.md", "a.md")
		x.keys("{")
		is("a.md", "b2.md", "b10.md", "a.md", "C.md")
		// The next one, and at the end the one before
		x.keys("x")
		is("C.md", "b2.md", "b10.md", "C.md")
		x.has("See.")
		x.keys("x")
		is("b10.md", "b2.md", "b10.md")
		x.keys("s", "s")
		is("b10.md", "b2.md", "b10.md")
		x.keys("x")
		x.has("Two.")
		x.keys("x")
		x.has("Two.", "Last tab. Press q to quit")
		if len(x.m.docs) != 1 || x.quit {
			t.Error("the last one was closed")
		}
	})
	in(t, 100, 12, "First.\n", all(with(t, "tabs.sort", "name"), beside("/k/A2.md", "", "/k/A1.md", "")), func(x *world) {
		if got := x.tabs(); !slices.Equal(got, []string{"a.md", "A1.md", "A2.md"}) {
			t.Errorf("at the start they are %q", got)
		}
		x.has("First.")
	})
}

func TestTabClick(t *testing.T) {
	t.Parallel()
	in(t, 100, 12, "First.\n", beside("/k/b.md", "Second.\n", "/k/c.md", "Third.\n"), func(x *world) {
		for _, tt := range [][2]string{{"c.md", "Third."}, {"a.md", "First."}, {"b.md", "Second."}, {"b.md", "Second."}} {
			x.clickOn(tt[0])
			x.has(tt[1])
			if x.chosen() != tt[0] {
				t.Errorf("%s was pressed, and %s is chosen", tt[0], x.chosen())
			}
		}
		// Between the tabs, and where the button goes up on another one
		x.click(0, 0)
		x.send(tea.MouseClickMsg{X: 3, Y: 0, Button: tea.MouseLeft})
		x.send(tea.MouseMotionMsg{X: 20, Y: 0, Button: tea.MouseLeft})
		x.send(tea.MouseReleaseMsg{X: 20, Y: 0, Button: tea.MouseLeft})
		x.has("Second.")
	})
}

// TestTabEdges has the row fade where it goes on, and only there.
func TestTabEdges(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"terminal", "github-dark", "nord"} {
		in(t, 110, 12, "Words of 1.\n", all(ten(), with(t, "theme.dark", name)), func(x *world) {
			r, th := x.m.tabStrip(), &x.m.theme
			styles := func() []draw.Style {
				var out []draw.Style
				from := x.m.tabLead().Lines[0].Width() + r.arrow
				for _, run := range x.m.pen.Cut(x.m.screen().Lines[0], from, from+r.win).Runs() {
					for range x.m.pen.Width(run.Text) {
						out = append(out, run.Style)
					}
				}
				return out
			}
			for _, at := range []struct {
				steps       int
				left, right bool
			}{{-100, false, true}, {3, true, true}, {100, true, false}} {
				x.onRow(max(at.steps, 0), tea.MouseWheelDown, 0)
				x.onRow(max(-at.steps, 0), tea.MouseWheelUp, 0)
				got := styles()
				th.BackKnown = false // as it is without
				plain := styles()
				th.BackKnown = true
				for i := range got {
					want := plain[i]
					share := 0.0
					if at.left && i < len(edges) {
						share = edges[i]
					}
					if n := r.win - 1 - i; at.right && n < len(edges) {
						share = edges[n]
					}
					if share > 0 {
						want.Ink = theme.Mix(th.RGB(want.Ink), th.Back, share)
						if want.Ground != nil {
							want.Ground = theme.Mix(th.RGB(want.Ground), th.Back, share)
						}
					}
					if got[i] != want {
						x.t.Errorf("%s, %+v: cell %d of %d is %+v, want %+v", name, at, i, r.win, got[i], want)
					}
				}
			}
		})
	}
	// Without a known background it is only cut
	in(t, 110, 12, "Words of 1.\n", all(ten(), func(s setup) { s.world.back = nil }), func(x *world) {
		x.pass(time.Second)
		x.onRow(3, tea.MouseWheelDown, 0)
		for _, r := range x.m.screen().Lines[0].Runs() {
			if _, mixed := r.Ink.(color.RGBA); mixed && r.Ink != x.m.theme.Muted && r.Ink != x.m.theme.Tab.Text && r.Ink != x.m.theme.Button.Text && r.Ink != x.m.theme.TabActive.Text {
				t.Errorf("%q is %v", r.Text, r.Ink)
			}
		}
	})
}

// lineBelow is where the line below the chosen tab is, and what the row of it is
// made of.
func (x *world) lineBelow(ink color.Color) (from, to int, row string) {
	at := 0
	from = -1
	for _, r := range x.m.screen().Lines[1].Runs() {
		w := x.m.pen.Width(r.Text)
		if r.Ink == ink {
			if from < 0 {
				from = at
			}
			to = at + w
		}
		at += w
		for _, c := range r.Text.String() {
			if !strings.ContainsRune(row, c) {
				row += string(c)
			}
		}
	}
	return from, to, row
}

// TestTabLook has each way to show which tab is chosen, by itself and with a file
// that is gone.
func TestTabLook(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"none", "active", "row"} {
		for _, style := range []string{"attached", "detached"} {
			for _, fill := range []bool{true, false} {
				name := fmt.Sprintf("%s, %s, %v", line, style, fill)
				change := all(beside("/k/b.md", "Others.\n"), with(t, "tabs.underline", line, "tabs.underline_style", style, "tabs.fill", fill))
				in(t, 100, 20, "Words.\n", change, func(x *world) {
					th, is := &x.m.theme, x.t.Errorf
					ink := th.Accent
					if fill {
						ink = th.TabActive.Ground
					}
					look := func(when string, want draw.Style) {
						x.t.Helper()
						for _, r := range x.m.screen().Lines[0].Runs() {
							if r.Text.String() == "a.md" && r.Style != want {
								is("%s, %s: the tab is %+v, want %+v", name, when, r.Style, want)
							}
						}
						from, to, row := x.lineBelow(ink)
						thin, thick := "▔", "▔"
						if style == "detached" {
							thin, thick = "─", "━"
						}
						marks := map[string]string{"none": " ", "active": " " + thick, "row": thin + thick}[line]
						if marks == "▔▔" {
							marks = "▔"
						}
						if when == "read" && row != marks {
							is("%s: the line is made of %q, want %q", name, row, marks)
						}
						if at := x.m.tabLead().Lines[0].Width(); line != "none" && (from != at || to != at+x.m.shown.tab.size()) || line == "none" && from >= 0 {
							is("%s, %s: the line is at %d to %d, and the tab at %d", name, when, from, to, at)
						}
						if when == "gone" && line == "row" && (!strings.HasPrefix(x.lines()[1], thin) || !strings.Contains(x.lines()[1], " Deleted ")) {
							is("%s: beside the label it is %q", name, x.lines()[1])
						}
						checkScreen(x)
					}
					page := th.Page.Ground
					want := draw.Style{Ink: th.TabActive.Text, Ground: th.TabActive.Ground, Bold: true}
					if !fill {
						want = draw.Style{Ink: th.Accent, Ground: page, Bold: true}
					}
					look("read", want)
					x.disk.lose(&fs.PathError{Op: "open", Path: "/k/a.md", Err: fs.ErrPermission})
					x.pass(lostTime + aSecond)
					if !fill {
						want.Ink = th.Error
					}
					look("unreadable", want)
					x.disk.lose(errGone)
					x.pass(lostTime + 2*aSecond)
					want.Strike = true
					look("gone", want)
				})
			}
		}
	}
}

// TestTabLine has the line below the tab wherever the row is, and give way to
// whatever else is there.
func TestTabLine(t *testing.T) {
	t.Parallel()
	in(t, 110, 20, "Words of 1.\n", ten(), func(x *world) {
		ink := x.m.theme.Accent
		start := x.m.tabLead().Lines[0].Width() + x.m.tabStrip().arrow
		for range 9 {
			x.glides("tab")
			at := start + x.place(x.chosen())
			if from, to, _ := x.lineBelow(ink); from != at || to != at+x.m.shown.tab.size() {
				t.Errorf("the line is at %d to %d, and %s at %d", from, to, x.chosen(), at)
			}
		}
		// Out of sight it is not there, and nothing marks an arrow instead
		x.onRow(100, tea.MouseWheelUp, 0)
		if from, _, _ := x.lineBelow(ink); from >= 0 {
			t.Errorf("the tab is out of sight, and the line at %d", from)
		}
		if l := x.lines()[1]; l != strings.Repeat("─", 110) {
			t.Errorf("the row of it is %q", l)
		}
		x.resize(110, 1) // there is no second row
		x.resize(71, 20)
		if strings.Contains(x.screen(), "─") {
			t.Errorf("a title has a line:\n%s", x.screen())
		}
	})
	in(t, 100, 20, "Words.\n", all(shown, notes(3), with(t, "files.view", "sidebar")), func(x *world) {
		if l := []rune(x.lines()[1]); slices.Index(l, '─') != x.m.geometry().x {
			t.Errorf("beside the files the line is %q", string(l))
		}
	})
	in(t, 100, 20, "Words.\n", nil, func(x *world) { // one file, and no row of tabs
		x.hasNot("─")
	})
}

// TestTabScreen has the row with more tabs than fit, and each kind of line. Their
// colors are in TestTabLook.
func TestTabScreen(t *testing.T) {
	t.Parallel()
	in(t, 110, 6, "Words of 1.\n", ten(), func(x *world) {
		var b strings.Builder
		for range 3 {
			b.WriteString(x.screen())
			x.glides("tab", "tab", "tab")
		}
		for _, change := range [][2]string{{"tabs.underline", "active"}, {"tabs.underline_style", "attached"}, {"tabs.underline", "row"}, {"tabs.underline", "none"}} {
			trying(t, x.m.live, change[0], change[1])
			x.m.apply()
			b.WriteString(x.screen())
		}
		golden(t, "tabs", b.String())
	})
}
