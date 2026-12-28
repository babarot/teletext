package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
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
			out = append(out, strings.TrimRight(strings.TrimSpace(cut(x, p)), " ●"))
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
	for _, r := range x.m.screen().Lines[0].Runs() {
		if r.Bold && r.Ground == x.m.theme.TabActive.Ground {
			return strings.TrimSpace(r.Text.String())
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
		if !strings.Contains(x.lines()[1], "Words.") {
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
		if x.chosen() != "a.md" || !strings.Contains(x.lines()[2], "Words.") {
			t.Errorf("no row:\n%s", x.screen())
		}
	})
}

// TestTabRowMoves has more tabs than the row has room for.
func TestTabRowMoves(t *testing.T) {
	t.Parallel()
	in(t, 110, 20, "Words of 1.\n", ten(), func(x *world) {
		row := x.tabRow
		x.keys("shift+tab") // around the end
		if x.chosen() != "file-number-10.md" || slices.Contains(x.tabs(), "a.md") {
			t.Errorf("the chosen one is not seen, or all are: %q", row())
		}
		x.has("Words of 10.")
		if !strings.HasPrefix(row(), "  ‹ …") || !strings.HasSuffix(strings.TrimRight(row(), " "), "›") || strings.HasSuffix(strings.TrimRight(row(), " "), "… ›") {
			t.Errorf("the arrows are not as they should be: %q", row())
		}
		was := x.tabs()
		x.clickOn("‹")
		if slices.Equal(x.tabs(), was) || x.chosen() == "file-number-10.md" {
			t.Errorf("the arrow moved nothing: %q", row())
		}
		x.has("Words of 10.") // and only the row
		at := func(b tea.MouseButton, mod tea.KeyMod) {
			x.send(tea.MouseWheelMsg{X: 60, Y: 0, Button: b, Mod: mod})
			x.settle()
		}
		for range 20 {
			at(tea.MouseWheelUp, 0)
		}
		if x.tabs()[0] != "a.md" || strings.Contains(row()[:6], "…") {
			t.Errorf("the wheel does not get to the first: %q", row())
		}
		at(tea.MouseWheelDown, 0)
		at(tea.MouseWheelDown, 0)
		if x.tabs()[0] != "file-number-3.md" {
			t.Errorf("two steps of the wheel are %q", row())
		}
		was = x.tabs()
		x.pass(aSecond) // it stays where it was moved to
		if !slices.Equal(x.tabs(), was) {
			t.Errorf("it went back: %q", row())
		}
		// Another tab, from what is chosen and not from what is seen
		x.keys("tab")
		x.has("Words of 1.")
		if x.chosen() != "a.md" {
			t.Errorf("the chosen one is not seen: %q", row())
		}
		for range 9 {
			if x.keys("tab"); x.chosen() == "" {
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
	})
}

// TestTabRowWidths has every place be on a screen of any width, and seen.
func TestTabRowWidths(t *testing.T) {
	t.Parallel()
	in(t, 1, 8, "words", all(ten(), beside("/k/"+strings.Repeat("設定", 9), "words")), func(x *world) {
		for w := 1; w <= 330; w++ {
			x.resize(w, 8)
			for range 2 {
				x.keys("shift+tab")
				checkScreen(x)
				for _, p := range x.m.screen().Places {
					if p.X < 0 || p.Y < 0 || p.W < 1 || p.X+p.W > w || p.Y+p.H > 8 {
						t.Fatalf("on %d columns %+v is a place", w, p)
					}
				}
				if w >= narrow && x.chosen() == "" {
					t.Fatalf("on %d columns the chosen one is not seen: %q", w, x.lines()[0])
				}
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

// TestTabScreen has the row with more tabs than fit, with all of its colors.
func TestTabScreen(t *testing.T) {
	t.Parallel()
	in(t, 110, 6, "Words of 1.\n", ten(), func(x *world) {
		var b strings.Builder
		for range 3 {
			b.WriteString(x.screen())
			x.keys("tab", "tab", "tab")
		}
		golden(t, "tabs", b.String())
	})
}
