package tui

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/theme"
)

// marks are the rows that have the mark, by what is on them, and its color.
func marks(x *world) (rows []string, ink color.Color) {
	margin := strings.Repeat(" ", x.m.left(x.m.doc().plan.width)-markGap)
	for _, l := range x.m.screen().Lines {
		if s, ok := strings.CutPrefix(l.Plain(), margin+"▎"); ok {
			i := slices.IndexFunc(l.Runs(), func(r draw.Run) bool { return strings.Contains(r.Text.String(), "▎") })
			rows, ink = append(rows, strings.TrimSpace(s)), l.Runs()[i].Ink
		}
	}
	return rows, ink
}

// unmarked is the screen without the marks.
func (x *world) unmarked() []string {
	margin := strings.Repeat(" ", x.m.left(x.m.doc().plan.width)-markGap)
	lines := x.lines()
	for i, l := range lines {
		if s, ok := strings.CutPrefix(l, margin+"▎"); ok {
			lines[i] = margin + " " + s
		}
	}
	return lines
}

// TestMark has what changed be marked: whole paragraphs, and of code and tables
// the lines.
func TestMark(t *testing.T) {
	t.Parallel()
	const src = "# Start\n\nOne two three four five six seven eight nine ten.\nEleven.\n\n- a\n- b\n  - c\n\n" +
		"```go\nx := 1\ny := 2\nz := 3\n```\n\n| k | v |\n|---|---|\n| p | q |\n| r | s |\n\n" +
		"<details><summary>More</summary>\n\nHidden.\n\n</details>\n\n> [!NOTE]\n> Noted.\n\nEnd.\n"
	for _, tt := range []struct {
		name, from, to string
		want           []string
	}{
		{"a paragraph", "Eleven", "Twelve", []string{"One two three four five six seven eight nine", "ten. Twelve."}},
		{"a heading", "# Start", "# Begin", []string{"Begin", "━━━━━"}},
		{"an item", "- b", "- bb", []string{"• bb"}},
		{"an item in another", "  - c", "  - cc", []string{"• cc"}},
		{"a line of code", "y := 2", "y := 20", []string{"│ y := 20"}},
		{"the language", "```go", "```diff", []string{"│ x := 1", "│ y := 2", "│ z := 3"}},
		{"a row of a table", "| p | q |", "| p | qq |", []string{"│ p   │ qq  │"}},
		{"what is folded", "Hidden", "Still hidden", []string{"▸ More"}},
		{"the summary", "More", "Less", []string{"▸ Less"}},
		{"in an alert", "Noted", "Well noted", []string{"▎ Well noted."}},
		{"the alert", "[!NOTE]", "[!TIP]", []string{"▎ Tip"}},
		{"new ones", "End.", "New.\n\nEnd, new.", []string{"New.", "End, new."}},
		{"one is gone", "- a\n", "", []string{"• b"}},
		{"what is not seen", "End.", "End.\n\n<!-- a -->", nil},
	} {
		in(t, 48, 40, src, with(t, "text.spacing", "normal"), func(x *world) {
			if got, _ := marks(x); got != nil {
				t.Errorf("%s: at first %q is marked", tt.name, got)
			}
			x.changes(strings.Replace(src, tt.from, tt.to, 1))
			if got, _ := marks(x); !slices.Equal(got, tt.want) {
				t.Errorf("%s: %q is marked, want %q:\n%s", tt.name, got, tt.want, x.screen())
			}
			before := x.unmarked()
			x.pass(markTime)
			for i, l := range x.lines() {
				if i == len(before)-1-x.m.geometry().below { // it had the message
					continue
				}
				if before[i] != l {
					t.Errorf("%s: the text moved: %q was %q", tt.name, l, before[i])
				}
			}
			if got, _ := marks(x); got != nil {
				t.Errorf("%s: later %q is marked", tt.name, got)
			}
		})
	}
}

// TestMarkOfSeveral has several places change at once: what is between them is not
// marked, and the message tells from where to where it is.
func TestMarkOfSeveral(t *testing.T) {
	t.Parallel()
	const src = "# Start\n\nOne.\n\nTwo.\n\n- a\n- b\n- c\n\n" +
		"```go\nx := 1\ny := 2\nz := 3\n```\n\n| k | v |\n|---|---|\n| p | q |\n| r | s |\n\n> Said.\n>\n> More.\n\nEnd.\n"
	for _, tt := range []struct {
		name, says string
		changes    []string // from one to the next
		want       []string
	}{
		{"the start and the end", "lines 1-26", []string{"# Start", "# Begin", "End.", "Over."}, []string{"Begin", "━━━━━", "Over."}},
		{"every kind", "lines 5-24", []string{"Two", "Three", "- b", "- bb", "x := 1", "x := 7", "z := 3", "z := 9", "| p | q |", "| p | qq |", "More", "Less"},
			[]string{"Three.", "• bb", "│ x := 7", "│ z := 9", "│ p   │ qq  │", "▎ Less."}},
		{"the language and a line", "lines 11-13", []string{"```go", "```diff", "y := 2", "y := 5"}, []string{"│ x := 1", "│ y := 5", "│ z := 3"}},
		{"one is gone and one is new", "lines 3-24", []string{"One.\n\n", "", "End.", "New.\n\nEnd."}, []string{"Two.", "New."}},
		{"one is moved", "lines 3-26", []string{"One.\n\n", "", "End.", "End.\n\nOne."}, []string{"Two.", "One."}},
	} {
		in(t, 48, 50, src, with(t, "text.spacing", "normal"), func(x *world) {
			x.changes(strings.NewReplacer(tt.changes...).Replace(src))
			if got, _ := marks(x); !slices.Equal(got, tt.want) {
				t.Errorf("%s: %q is marked, want %q:\n%s", tt.name, got, tt.want, x.screen())
			}
			x.has("File changed, reloaded (" + tt.says + ")")
		})
	}
}

// TestMarkOfCodeInParts has the settings at the top of a file and a frame around
// the code, and the text folded open.
func TestMarkOfCodeInParts(t *testing.T) {
	t.Parallel()
	const src = "---\na: 1\nb: 2\n---\n\n```go\nx := 1\n```\n\n<details open><summary>More</summary>\n\nHidden.\n\n</details>\n"
	in(t, 60, 40, src, with(t, "code.frame", "box", "front_matter", "shown"), func(x *world) {
		x.changes(strings.Replace(src, "b: 2", "b: 3", 1))
		if got, _ := marks(x); len(got) != 1 || !strings.Contains(got[0], "b: 3") {
			t.Errorf("%q is marked", got)
		}
		now := strings.Replace(src, "```go\nx := 1\n```", "```go\nx := 2\n```", 1)
		x.changes(src)
		x.changes(now)
		if got, _ := marks(x); len(got) != 1 || !strings.Contains(got[0], "x := 2") {
			t.Errorf("%q is marked", got)
		}
		x.changes(strings.Replace(now, "```go\nx := 2\n```", "Words.\n\n```go\ny := 2\n```", 1))
		if got, _ := marks(x); len(got) != 2 { // the frame is not new
			t.Errorf("%q is marked", got)
		}
		x.changes(strings.Replace(src, "Hidden.", "Shown.", 1))
		x.changes(strings.Replace(src, "Hidden.", "Shown now.", 1))
		if got, _ := marks(x); !slices.Equal(got, []string{"│ Shown now."}) {
			t.Errorf("%q is marked", got)
		}
	})
}

// TestMarkFades has the mark go into the background, if that is known.
func TestMarkFades(t *testing.T) {
	t.Parallel()
	const src, now = "One.\n\nTwo.\n", "One.\n\nThree.\n"
	for name, g := range map[string]*ground{"night": &night, "day": &day, "unknown": nil} {
		wearing := func(s setup) {
			if g == nil {
				s.world.back = nil
				return
			}
			s.world.wears(*g)
		}
		in(t, 60, 20, src, wearing, func(x *world) {
			x.pass(2 * silence)
			x.disk.write(now)
			for len(x.lines()) > 0 && x.m.mark.left == 0 {
				x.pass(10 * time.Millisecond)
			}
			_, full := marks(x)
			if full != x.m.theme.Added {
				t.Errorf("%s: it is %v", name, full)
			}
			x.pass(markTime - markSteps*markStep - 50*time.Millisecond)
			if _, ink := marks(x); ink != full {
				t.Errorf("%s: it fades too early", name)
			}
			x.pass(600 * time.Millisecond)
			_, ink := marks(x)
			if g == nil {
				if ink != full {
					t.Errorf("%s: it fades", name)
				}
			} else if back, green := x.m.theme.Back, x.m.theme.RGB(full); ink == full || ink == theme.Mix(back, green, 0) {
				t.Errorf("%s: it does not fade: %v", name, ink)
			}
			x.pass(markSteps * markStep)
			if got, _ := marks(x); got != nil {
				t.Errorf("%s: %q is still marked", name, got)
			}
		})
	}
}

// TestMarkIsOfOneVersion has another change take the place of the mark, and
// another tab have none.
func TestMarkIsOfOneVersion(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, "One.\n\nTwo.\n", beside("/k/b.md", "Other.\n"), func(x *world) {
		x.changes("One, new.\n\nTwo.\n")
		x.changes("One, new.\n\nTwo, new.\n")
		if got, _ := marks(x); !slices.Equal(got, []string{"Two, new."}) {
			t.Errorf("%q is marked", got)
		}
		x.keys("tab")
		if got, _ := marks(x); got != nil {
			t.Errorf("in another document %q is marked", got)
		}
		x.disk.write("One, newer.\n\nTwo, new.\n")
		x.pass(2 * markTime)
		x.keys("tab") // it changed in the back, and that is news now
		if got, _ := marks(x); !slices.Equal(got, []string{"One, newer."}) {
			t.Errorf("%q is marked", got)
		}
	})
}
