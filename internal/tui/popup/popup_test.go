package popup

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/theme"
)

// list is a popup of names. One that begins with # is a heading.
type list struct {
	names   []string
	need    int
	did     []string
	steps   int // back
	pressed any
}

func (l *list) Title() text.Line { return text.Const("Names") }
func (l *list) Widest() int      { return 40 }
func (l *list) Need() int        { return l.need }
func (l *list) Len() int         { return len(l.names) }
func (l *list) Head(i int) bool  { return strings.HasPrefix(l.names[i], "#") }
func (l *list) ID(i int) any     { return l.names[i] }
func (l *list) Hints() []Hint {
	return []Hint{{Key: "enter", Says: text.Const("⏎"), Does: text.Const("open")}, {Key: "ctrl+o", Says: text.Const("^O"), Does: text.Const("open all")}}
}

func (l *list) Row(i int, k Look) draw.View {
	line, at := draw.Pen{}.Labels(
		draw.Label{Text: text.Name(l.names[i]), Ink: k.Fill.Text, Ground: k.Fill.Ground},
		draw.Label{Text: text.Const(" more"), Target: "more of " + l.names[i]})
	return draw.View{Lines: []draw.Line{line}, Places: at}
}

func (l *list) Enter(i int) tea.Cmd {
	l.did = append(l.did, l.names[i])
	return nil
}

func (l *list) Key(name string, i int) (tea.Cmd, bool) {
	if name == "ctrl+o" {
		l.did = append(l.did, fmt.Sprint(name, " at ", i))
		return nil, true
	}
	return nil, false
}

func (l *list) Press(target any) tea.Cmd { l.pressed = target; return nil }
func (l *list) Back() bool               { l.steps--; return l.steps >= 0 }

// filter is one that is filtered.
type filter struct {
	*list
	words []string
	off   bool
}

func (f *filter) Input() (hint, count text.Line, ok bool) {
	return text.Const("Filter"), text.Const("3/9"), !f.off
}

func (f *filter) Typed(s string) { f.words = append(f.words, s) }

// noted is one that has something to tell, and whose rows are only chosen when
// they are pressed.
type noted struct {
	*list
	note text.Line
}

func (n *noted) Note() text.Line { return n.note }
func (n *noted) PressRow(i int) tea.Cmd {
	n.did = append(n.did, "press "+n.names[i])
	return nil
}

// told is one that tells of the chosen row.
type told struct {
	*noted
	about []string
	none  bool
}

func (o *told) Explains() bool { return !o.none }
func (o *told) Explain(i, w int) []draw.Line {
	lines := []draw.Line{draw.Pen{}.Line(draw.Run{Text: text.Name(fmt.Sprint(" ", o.names[i], " in ", w))})}
	for _, l := range o.about {
		lines = append(lines, draw.Pen{}.Line(draw.Run{Text: text.Name(" " + l)}))
	}
	return lines
}

func screen(t *testing.T, w, h int) Screen {
	t.Helper()
	th, err := theme.Choose(theme.Dark, "github-dark", "github-light", nil, theme.Terminal{})
	if err != nil {
		t.Fatal(err)
	}
	return Screen{W: w, H: h, Theme: &th, Keys: keymap.Default()}
}

func drawn(b *Box, s Screen) draw.View {
	v := draw.View{Lines: make([]draw.Line, s.H)}
	for i := range v.Lines {
		v.Lines[i] = draw.Blank(s.W, nil)
	}
	b.Keep(s)
	b.Draw(s, &v)
	return v
}

func seen(v draw.View) string {
	var b strings.Builder
	for _, l := range v.Lines {
		b.WriteString(strings.TrimRight(l.Plain(), " ") + "\n")
	}
	return b.String()
}

func many(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprint("name ", i)
	}
	return out
}

func TestDraw(t *testing.T) {
	names := []string{"# Some", "one", "two", "# Others", "three"}
	for _, tt := range []struct {
		name string
		w, h int
		of   Popup
		want string
	}{
		{"a list", 80, 14, &list{names: names, need: 5}, `


                   ╭─ Names ────────────────────────────────╮
                   │ # Some more                            │
                   │ one more                               │
                   │ two more                               │
                   │ # Others more                          │
                   │ three more                             │
                   │  ⏎ open   ^O open all                  │
                   ╰────────────────────────────────────────╯
`},
		{"with something to tell", 80, 12, &noted{&list{names: names, need: 5}, text.Const("2 are new")}, `

                   ╭─ Names  2 are new ─────────────────────╮
                   │ # Some more                            │
                   │ one more                               │
                   │ two more                               │
                   │ # Others more                          │
                   │ three more                             │
                   │  ⏎ open   ^O open all                  │
                   ╰────────────────────────────────────────╯
`},
		{"with something to tell and room for one row", 80, 5, &noted{&list{names: names, need: 5}, text.Const("2 are new")}, `
                   ╭─ Names  2 are new ─────────────────────╮
                   │ one more                               ┃
                   │  ⏎ open   ^O open all                  │
                   ╰────────────────────────────────────────╯
`},
		{"one that is filtered, and has more", 80, 12, &filter{list: &list{names: many(20), need: 20}}, `
                   ╭─ Names ────────────────────────────────╮
                   │  ›  Filter                        3/9  │
                   │                                        │
                   │ name 0 more                            ┃
                   │ name 1 more                            ┃
                   │ name 2 more                            │
                   │ name 3 more                            │
                   │ name 4 more                            │
                   │  ⏎ open   ^O open all                  │
                   ╰────────────────────────────────────────╯
`},
		{"nothing found, and the room stays", 80, 12, &filter{list: &list{need: 3}}, `

                   ╭─ Names ────────────────────────────────╮
                   │  ›  Filter                        3/9  │
                   │                                        │
                   │   No matches                           │
                   │                                        │
                   │                                        │
                   │  ⏎ open   ^O open all                  │
                   ╰────────────────────────────────────────╯
`},
		{"a list with room", 80, 16, &list{names: names, need: 5}, `


                   ╭─ Names ────────────────────────────────╮
                   │ # Some more                            │
                   │ one more                               │
                   │ two more                               │
                   │ # Others more                          │
                   │ three more                             │
                   │                                        │
                   │  ⏎ open   ^O open all                  │
                   ╰────────────────────────────────────────╯
`},
		{"a list with more", 80, 30, &list{names: names, need: 5}, `








                   ╭─ Names ────────────────────────────────╮
                   │                                        │
                   │ # Some more                            │
                   │ one more                               │
                   │ two more                               │
                   │ # Others more                          │
                   │ three more                             │
                   │                                        │
                   │  ⏎ open   ^O open all                  │
                   │                                        │
                   ╰────────────────────────────────────────╯
`},
		{"one that is filtered, with more", 80, 30, &filter{list: &list{names: names, need: 5}}, `







                   ╭─ Names ────────────────────────────────╮
                   │                                        │
                   │  ›  Filter                        3/9  │
                   │                                        │
                   │ # Some more                            │
                   │ one more                               │
                   │ two more                               │
                   │ # Others more                          │
                   │ three more                             │
                   │                                        │
                   │  ⏎ open   ^O open all                  │
                   │                                        │
                   ╰────────────────────────────────────────╯
`},
		{"a sheet", 30, 16, &filter{list: &list{names: names, need: 5}}, `






╭─ Names ───━━━━━──────── × ─╮
│ ›  Filter              3/9 │
├────────────────────────────┤
│# Some more                 ┃
│                            ┃
│one more                    │
│                            │
│ ⏎ open   ^O open all       │
╰────────────────────────────╯
`},
	} {
		v := drawn(New(tt.of), screen(t, tt.w, tt.h))
		if got := seen(v); strings.TrimRight(got, "\n") != strings.TrimRight(tt.want, "\n") {
			t.Errorf("%s:\n%s\nwant\n%s", tt.name, got, tt.want)
		}
	}
}

// TestDrawAnywhere has every size of the screen, and nothing past its edges.
func TestDrawAnywhere(t *testing.T) {
	for w := 1; w < 100; w += 3 {
		for h := range 20 {
			s := screen(t, w, h)
			for _, of := range []Popup{&list{names: many(9), need: 9}, &filter{list: &list{names: many(9), need: 9}}} {
				b := New(of)
				v := drawn(b, s)
				for y, l := range v.Lines {
					if l.Width() != w {
						t.Fatalf("%d by %d: row %d is %d wide", w, h, y, l.Width())
					}
				}
				for _, p := range v.Places {
					if p.X < 0 || p.Y < 0 || p.W <= 0 || p.X+p.W > w || p.Y+p.H > h {
						t.Fatalf("%d by %d: %+v is not on the screen", w, h, p)
					}
				}
				if x, y, ok := b.Cursor(s); ok && (x >= w || y >= h) {
					t.Fatalf("%d by %d: the cursor is at %d, %d", w, h, x, y)
				}
			}
		}
	}
}

// TestBeside has the text end before the frame, and not what is in a column at the
// left.
func TestBeside(t *testing.T) {
	for _, tt := range []struct {
		w, side int
		want    string // the row of the first name, with x for the text
	}{
		{80, 0, strings.Repeat("x", 17) + "  │ one more" + strings.Repeat(" ", 31) + "│  " + strings.Repeat("x", 17)},
		{80, 18, strings.Repeat("x", 18) + " │ one more" + strings.Repeat(" ", 31) + "│  " + strings.Repeat("x", 17)},
		{80, 30, strings.Repeat("x", 19) + "│ one more" + strings.Repeat(" ", 31) + "│  " + strings.Repeat("x", 17)},
		{71, 0, "│one more" + strings.Repeat(" ", 61) + "│"},
	} {
		s := screen(t, tt.w, 14)
		s.Side = tt.side
		b := New(&list{names: []string{"one", "two"}, need: 2})
		v := draw.View{Lines: make([]draw.Line, s.H)}
		for i := range v.Lines {
			v.Lines[i] = s.Pen.Line(draw.Run{Text: text.Const("x").Repeat(s.W)})
		}
		b.Keep(s)
		b.Draw(s, &v)
		r := b.Rect(s)
		if got := v.Lines[r.Y+1].Plain(); got != tt.want {
			t.Errorf("%d wide, with %d at the left:\n%s\nwant\n%s", tt.w, tt.side, got, tt.want)
		}
		if above := v.Lines[r.Y-1].Plain(); strings.Contains(above, " ") {
			t.Errorf("%d wide: the text above it is %q", tt.w, above)
		}
		if tt.w < Narrow {
			continue
		}
		if below := v.Lines[r.Y+r.H].Plain(); !strings.HasPrefix(below[max(r.X-2, tt.side):], " ") || !strings.HasPrefix(below[r.X+r.W:], "  x") {
			t.Errorf("%d wide, with %d at the left, there is %q below it", tt.w, tt.side, below)
		}
	}
}

// TestNoRoom has nothing be done with a row that is not seen.
func TestNoRoom(t *testing.T) {
	for _, tt := range []struct {
		w, h int
		does bool
	}{{80, 4, false}, {80, 14, true}, {71, 5, false}, {71, 30, true}} {
		l := &list{names: many(3), need: 3}
		b, s := New(l), screen(t, tt.w, tt.h)
		sees := strings.Contains(seen(drawn(b, s)), "name 0")
		if b.Key(s, "enter", ""); len(l.did) > 0 != tt.does || sees != tt.does {
			t.Errorf("on %d by %d enter does %v, and the row is seen: %v", tt.w, tt.h, l.did, sees)
		}
	}
}

func TestKeys(t *testing.T) {
	names := append([]string{"# Some"}, many(30)...)
	l := &list{names: names, need: 31, steps: 1}
	b, s := New(l), screen(t, 80, 24)
	b.Keep(s)
	row := func(want int, keys ...string) {
		t.Helper()
		for _, k := range keys {
			if _, closes := b.Key(s, k, ""); closes {
				t.Errorf("%s closes it", k)
			}
		}
		b.Keep(s)
		if b.Choice.Row() != want {
			t.Errorf("after %v row %d is chosen, want %d", keys, b.Choice.Row(), want)
		}
	}
	row(1, "up")
	row(3, "down", "tab")
	row(5, "ctrl+n", "j")
	row(2, "ctrl+p", "shift+tab", "k")
	row(12, "pgdown")
	row(22, "space")
	row(2, "pgup", "b")
	row(30, "G", "down")
	row(1, "g")
	row(1, "enter", "ctrl+o", "x")
	if want := []string{"name 0", "ctrl+o at 1"}; !slices.Equal(l.did, want) {
		t.Errorf("it did %q, want %q", l.did, want)
	}
	row(1, "esc") // which goes a step back
	for _, k := range []string{"esc", "q"} {
		if _, closes := b.Key(s, k, ""); !closes {
			t.Errorf("%s does not close it", k)
		}
	}
}

func TestWriting(t *testing.T) {
	f := &filter{list: &list{names: many(30), need: 30}}
	b, s := New(f), screen(t, 80, 24)
	b.Keep(s)
	b.Key(s, "down", "")
	b.Key(s, "q", "q")
	b.Keep(s)
	if b.Choice.Row() != 0 {
		t.Errorf("after a letter row %d is chosen", b.Choice.Row())
	}
	b.Key(s, "enter", "確定") // what an input method writes
	b.Key(s, "left", "")
	b.Key(s, "backspace", "")
	b.Insert("\x1b[31m\nx")
	b.Key(s, "home", "")
	if want := []string{"q", "q確定", "q定", "q[31m x定"}; !slices.Equal(f.words, want) {
		t.Errorf("what was written is %q, want %q", f.words, want)
	}
	if x, y, ok := b.Cursor(s); x != 24 || y != b.Rect(s).Y+1 || !ok {
		t.Errorf("the cursor is at %d, %d, %v", x, y, ok)
	}
	// Without a line there is nothing to write into
	f.off = true
	b.Key(s, "j", "j")
	b.Insert("a")
	if b.Choice.Row() != 1 || len(f.words) != 4 {
		t.Errorf("row %d, %q", b.Choice.Row(), f.words)
	}
	if _, _, ok := b.Cursor(s); ok {
		t.Error("there is a cursor")
	}
}

// TestSheet has no cursor on a narrow screen until one is to write, as it brings
// up a keyboard over half of the screen.
func TestSheet(t *testing.T) {
	f := &filter{list: &list{names: many(30), need: 30}}
	b, s := New(f), screen(t, 40, 30)
	press := func(what part) bool {
		t.Helper()
		v := drawn(b, s)
		for _, p := range v.Places {
			if a, _ := p.Target.(At); a.part == what {
				_, closes := b.Press(s, a, p.X+inputLead)
				return closes
			}
		}
		t.Fatalf("there is no %d:\n%s", what, seen(v))
		return false
	}
	is := func(high int, cursor bool, what string) {
		t.Helper()
		b.Keep(s)
		if _, _, ok := b.Cursor(s); b.Rect(s).H != high || ok != cursor {
			t.Errorf("%s: it is %d high, with a cursor: %v", what, b.Rect(s).H, ok)
		}
	}
	is(17, false, "opened")
	press(input)
	is(28, true, "the line was pressed")
	if _, closes := b.Key(s, "esc", ""); closes {
		t.Error("esc closes it while one writes")
	}
	is(17, false, "after that")
	press(handle)
	is(28, false, "the edge was pressed")
	press(handle)
	is(17, false, "once more")
	b.Key(s, "a", "a")
	is(28, true, "a letter")
	press(handle)
	is(17, false, "the edge was pressed while writing")
	if !press(closer) {
		t.Error("× does not close it")
	}
}

func TestPress(t *testing.T) {
	l := &list{names: []string{"# Some", "one", "two"}, need: 3}
	b, s := New(l), screen(t, 80, 14)
	places := drawn(b, s).Places
	r := b.Rect(s)
	press := func(x, y int) {
		t.Helper()
		a, ok := places.At(r.X+x, r.Y+y).Target.(At)
		if !ok {
			t.Fatalf("nothing of it is at %d, %d", x, y)
		}
		if _, closes := b.Press(s, a, r.X+x); closes {
			t.Errorf("a press at %d, %d closes it", x, y)
		}
	}
	press(1, 3)
	press(0, 0)
	press(1, 1)
	if want := []string{"two"}; !slices.Equal(l.did, want) || b.Choice.Row() != 2 {
		t.Errorf("it did %q, and row %d is chosen", l.did, b.Choice.Row())
	}
	press(8, 1)
	if l.pressed != "more of # Some" {
		t.Errorf("pressed is %v", l.pressed)
	}
	press(12, 4)
	if len(l.did) != 2 || l.did[1] != "ctrl+o at 2" {
		t.Errorf("it did %q", l.did)
	}
}

// TestChoice has the same be chosen whatever row it comes to.
func TestChoice(t *testing.T) {
	l := &list{names: []string{"#", "a", "b", "c", "d"}}
	var c Choice
	is := func(want int, what string, names ...string) {
		t.Helper()
		if len(names) > 0 {
			l.names = names
		}
		if c.Keep(l, 2); c.Row() != want {
			t.Errorf("%s: row %d is chosen, want %d", what, c.Row(), want)
		}
	}
	is(1, "at first")
	c.Choose("c")
	is(3, "chosen")
	is(4, "one more before it", "#", "x", "a", "b", "c", "d")
	is(4, "gone", "#", "x", "a", "b", "d")
	is(2, "with all after it", "#", "x", "a")
	is(-1, "nothing to choose", "#")
	is(1, "something again", "#", "z")
	l.names = nil
	is(-1, "nothing at all")
	c.Move(l, 1)
	is(-1, "moved in nothing")
}

// TestRead scrolls through rows of which none can be chosen, and shows what there
// is above the first one that can.
func TestRead(t *testing.T) {
	s := screen(t, 80, 12)
	var names []string
	for i := range 30 {
		names = append(names, fmt.Sprintf("# %d.", i))
	}
	l := &list{names: names, need: 30}
	b := New(l)
	first := func(want string) {
		t.Helper()
		if got := seen(drawn(b, s)); !strings.Contains(strings.Split(got, "\n")[2], want) {
			t.Errorf("%s is not the first:\n%s", want, got)
		}
	}
	first("# 0.")
	for _, step := range []struct{ key, first string }{
		{"down", "# 1."}, {"j", "# 2."}, {"up", "# 1."}, {"pgdown", "# 6."}, {"space", "# 11."}, {"b", "# 6."}, {"G", "# 23."}, {"down", "# 23."}, {"g", "# 0."}, {"up", "# 0."}, {"enter", "# 0."},
	} {
		b.Key(s, step.key, "")
		first(step.first)
	}
	b.Wheel(1)
	first("# 1.")
	if len(l.did) > 0 {
		t.Errorf("it did %v", l.did)
	}

	l.names = append(slices.Clone(names[:4]), many(20)...)
	b = New(l)
	first("# 0.")
	b.Key(s, "pgdown", "")
	first("name 4")
	b.Key(s, "g", "")
	first("# 0.")
	l.names = append(slices.Clone(names[:9]), many(20)...) // more than there is room for
	b = New(l)
	drawn(b, s)
	if got := seen(drawn(b, s)); !strings.Contains(got, "name 0") {
		t.Errorf("the chosen one is not in sight:\n%s", got)
	}
}

func TestPressRow(t *testing.T) {
	s := screen(t, 80, 12)
	n := &noted{list: &list{names: many(3), need: 3}}
	b := New(n)
	b.Keep(s)
	if _, closes := b.Press(s, At{part: row, of: "name 2"}, 30); closes || b.Choice.Row() != 2 || fmt.Sprint(n.did) != "[press name 2]" {
		t.Errorf("row %d is chosen, and it did %v", b.Choice.Row(), n.did)
	}
}

// packed is one whose rows stand close on every screen.
type packed struct{ *list }

func (packed) Packed() {}

// TestSpace has the rows of a sheet stand apart, where a finger finds them, and
// has what is between them be pressed as well.
func TestSpace(t *testing.T) {
	names := append([]string{"# Some"}, many(5)...)
	l := &list{names: names, need: 6}
	b, s := New(l), screen(t, 40, 30)
	v := drawn(b, s)
	r := b.Rect(s)
	for i, n := range names {
		if y := r.Y + 1 + 2*i; !strings.Contains(v.Lines[y].Plain(), n) || strings.Trim(v.Lines[y+1].Plain(), "│┃ ") != "" {
			t.Fatalf("%s is not on row %d with nothing below it:\n%s", n, y, seen(v))
		}
	}
	for y, want := range map[int]any{3: "name 0", 4: "name 0", 5: "name 1", 6: "name 1"} {
		if a, _ := v.Places.At(r.X+20, r.Y+y).Target.(At); a.part != row || a.of != want {
			t.Errorf("on row %d of it is %+v, want %v", y, a, want)
		}
	}
	if a, _ := v.Places.At(r.X+9, r.Y+4).Target.(At); a.of != "more of name 0" {
		t.Errorf("below what is in a row is %+v", a)
	}
	b.Key(s, "down", "")
	v = drawn(b, s)
	if on := v.Lines[r.Y+6].Runs()[1].Ground; on != s.Theme.Selected.Ground {
		t.Errorf("the space of the chosen row has the ground %v", on)
	}
	v = drawn(New(packed{l}), s)
	for i, n := range names {
		if !strings.Contains(v.Lines[r.Y+1+i].Plain(), n) {
			t.Errorf("the rows are not close:\n%s", seen(v))
		}
	}
	// The last one can be gone to and is seen
	l.names = many(40)
	b = New(l)
	drawn(b, s)
	b.Key(s, "G", "")
	if got := seen(drawn(b, s)); !strings.Contains(got, "name 39") {
		t.Errorf("the last one is not in sight:\n%s", got)
	}
}

// hinted has more hints than there is room for on a line.
type hinted struct{ *list }

func (hinted) Hints() []Hint {
	var out []Hint
	for _, k := range []string{"s", "r", "p", "e"} {
		out = append(out, Hint{Key: k, Says: text.Code(k), Does: text.Const("something")})
	}
	return out
}

// TestHints has all hints be there on a narrow screen, as there is no other way
// to do with a finger what they are for.
func TestHints(t *testing.T) {
	for w := 16; w < Narrow; w++ {
		s := screen(t, w, 40)
		v := drawn(New(hinted{&list{names: many(9), need: 9}}), s)
		is := map[any]bool{}
		for _, p := range v.Places {
			if a, _ := p.Target.(At); a.part == hint {
				is[a.of] = true
			}
		}
		if len(is) != 4 || !strings.Contains(seen(v), "name 0") {
			t.Fatalf("on %d columns there are %v:\n%s", w, is, seen(v))
		}
	}
	// They leave room for the rows
	if v := drawn(New(hinted{&list{names: many(9), need: 9}}), screen(t, 16, 10)); !strings.Contains(seen(v), "name 0") {
		t.Errorf("no row is seen:\n%s", seen(v))
	}
}

// read is one that is only read, and that has other rows on another screen.
type read struct{ *list }

func (r read) Near(id any) int {
	name, _ := id.(string)
	return max(slices.Index(r.names, name), 0)
}

// TestNear has the first row in sight stay when the rows around it change, and
// be there again when they are as they were.
func TestNear(t *testing.T) {
	var short, long []string
	for i := range 30 {
		short = append(short, fmt.Sprintf("# %d.", i))
		long = append(long, fmt.Sprintf("# %d.", i), fmt.Sprintf("# more of %d", i))
	}
	l := read{&list{names: short, need: 30}}
	b, s := New(l), screen(t, 80, 12)
	first := func(what, want string) {
		t.Helper()
		if got := strings.Split(seen(drawn(b, s)), "\n")[2]; !strings.Contains(got, want) {
			t.Errorf("%s: the first is %q, want %q", what, got, want)
		}
	}
	first("at first", "# 0.")
	b.Wheel(7)
	first("scrolled", "# 7.")
	l.names = long
	first("with more rows", "# 7.")
	l.names = short[:9]
	drawn(b, s)
	l.names = short
	first("after there were too few", "# 7.")
	b.Wheel(1)
	first("scrolled again", "# 8.")
	l.names = long
	first("with more rows again", "# 8.")
}

// TestPressesWhatIsSeen has nothing be pressed on the edge of a small one, where
// what does not fit would be.
func TestPressesWhatIsSeen(t *testing.T) {
	for _, w := range []int{20, 48, 71, 100} {
		for h := range 20 {
			for _, of := range []Popup{&list{names: many(9)}, &filter{list: &list{names: many(9)}}} {
				b, s := New(of), screen(t, w, h)
				v, r := drawn(b, s), b.Rect(s)
				for _, p := range v.Places {
					at, ok := p.Target.(At)
					if !ok || at.part == handle || at.part == closer || at == (At{}) {
						continue
					}
					if p.Y <= r.Y || p.Y+p.H > r.Y+r.H-1 {
						t.Errorf("%d by %d: %+v can be pressed on the edge of %v", w, h, p, r)
					}
				}
			}
		}
	}
}

// later is one whose line comes when it is asked for.
type later struct{ *filter }

func (later) Taken() []string { return []string{"ctrl+o", "P"} }

func (l later) Key(name string, i int) (tea.Cmd, bool) {
	if name == "P" {
		l.did = append(l.did, "closes")
		return nil, true
	}
	return l.filter.Key(name, i)
}

func (l later) Typed(s string) {
	l.filter.Typed(s)
	l.names = nil
	for _, n := range many(30) {
		if strings.Contains(n, s) {
			l.names = append(l.names, n)
		}
	}
}

func newLater() later { return later{&filter{list: &list{names: many(30), need: 30}}} }

// TestFiltererKeys has letters be keys until the line is asked for, and then be
// written.
func TestFiltererKeys(t *testing.T) {
	type press struct{ name, writes string }
	is := func(k string) press { // as a terminal tells of it
		if len([]rune(k)) == 1 {
			return press{k, k}
		}
		return press{name: k}
	}
	for _, tt := range []struct {
		key string
		// Where row 5 is chosen: the row that is then, what is written and whether
		// the line is there. A row of -1 has it be closed.
		row   int
		text  string
		there bool
		// And the same with a line, where nothing is written.
		openRow   int
		openText  string
		openThere bool
	}{
		{"j", 6, "", false, 0, "j", true},
		{"k", 4, "", false, 0, "k", true},
		{"down", 6, "", false, 6, "", true},
		{"up", 4, "", false, 4, "", true},
		{"tab", 6, "", false, 6, "", true},
		{"shift+tab", 4, "", false, 4, "", true},
		{"ctrl+n", 6, "", false, 6, "", true},
		{"ctrl+p", 4, "", false, 4, "", true},
		{"pgdown", 15, "", false, 15, "", true},
		{"pgup", 0, "", false, 0, "", true},
		{"b", 0, "", false, 0, "b", true},
		{"g", 0, "", false, 0, "g", true},
		{"G", 29, "", false, 0, "G", true},
		{"home", 0, "", false, 5, "", true},
		{"/", 5, "", true, 0, "/", true},
		{"q", -1, "", false, 0, "q", true},
		{"esc", -1, "", false, 5, "", false},
		{"enter", 5, "", false, 5, "", true},
		{"P", 5, "", false, 0, "P", true},
		{"ctrl+o", 5, "", false, 5, "", true},
		{"backspace", 5, "", false, 5, "", true},
		{"x", 5, "", false, 0, "x", true},
	} {
		for _, open := range []bool{false, true} {
			l := newLater()
			b, s := New(l), screen(t, 80, 24)
			b.Keep(s)
			b.Choice.Choose("name 5")
			row, text, there := tt.row, tt.text, tt.there
			if open {
				b.Write()
				row, text, there = tt.openRow, tt.openText, tt.openThere
			}
			b.Keep(s)
			p := is(tt.key)
			_, closes := b.Key(s, p.name, p.writes)
			b.Keep(s)
			if closes != (row < 0) {
				t.Errorf("%s, with the line %v: it closes: %v", tt.key, open, closes)
			}
			if text != "" && len(l.names) == 0 {
				row = -1 // nothing has such a letter
			}
			if got := b.Choice.Row(); row >= 0 && got != row {
				t.Errorf("%s, with the line %v: row %d is chosen, not %d", tt.key, open, got, row)
			}
			if b.field.Text() != text || b.Writes(s) != there {
				t.Errorf("%s, with the line %v: it has %q, and is there: %v", tt.key, open, b.field.Text(), b.Writes(s))
			}
		}
	}
}

// TestFiltererLine has the line take the place of the hints, and nothing move.
func TestFiltererLine(t *testing.T) {
	l := newLater()
	b, s := New(l), screen(t, 80, 24)
	before := strings.Split(seen(drawn(b, s)), "\n")
	b.Key(s, "/", "/")
	after := strings.Split(seen(drawn(b, s)), "\n")
	r := b.Rect(s)
	for y, was := range before {
		if at := y == r.Y+r.H-2; (after[y] != was) != at {
			t.Errorf("row %d was\n%s\nand is\n%s", y, was, after[y])
		}
	}
	if got, want := strings.TrimSpace(before[r.Y+r.H-2]), "│  ⏎ open   / filter   ^O open all       │"; got != want {
		t.Errorf("the hints are\n%s\nwant\n%s", got, want)
	}
	if x, y, ok := b.Cursor(s); !ok || y != r.Y+r.H-2 || x != r.X+2+inputLead {
		t.Errorf("the cursor is at %d, %d, %v", x, y, ok)
	}
	b.Insert("name 1")
	// There is room for one of the two hints beside what is written
	if got, want := strings.TrimSpace(strings.Split(seen(drawn(b, s)), "\n")[r.Y+r.H-2]), "│  / name 1                3/9   ⏎ open  │"; got != want {
		t.Errorf("the line is\n%s\nwant\n%s", got, want)
	}
	b.Insert(" is none")
	if got := seen(drawn(b, s)); !strings.Contains(got, "No matches") {
		t.Errorf("nothing tells that there are none:\n%s", got)
	}
	if b.Key(s, "enter", ""); len(l.did) > 0 || !b.Writes(s) {
		t.Errorf("without a match enter does %v, and the line is there: %v", l.did, b.Writes(s))
	}
}

// TestFiltererEscape leaves the choice at what it is when the line goes.
func TestFiltererEscape(t *testing.T) {
	l := newLater()
	b, s := New(l), screen(t, 80, 24)
	b.Keep(s)
	b.Key(s, "/", "/")
	b.Insert("9")
	b.Keep(s)
	b.Key(s, "down", "")
	b.Keep(s)
	if _, closes := b.Key(s, "esc", ""); closes {
		t.Error("esc closes it while the line is there")
	}
	got := seen(drawn(b, s))
	if b.Choice.Row() != 19 || b.field.Text() != "" || b.Writes(s) || !strings.Contains(got, "name 19 more") {
		t.Errorf("row %d is chosen, and %q is written:\n%s", b.Choice.Row(), b.field.Text(), got)
	}
	b.Insert("none") // as a paste does, which has the line come
	b.Keep(s)
	b.Key(s, "esc", "")
	if b.Keep(s); b.Choice.Row() != 0 {
		t.Errorf("after nothing was found row %d is chosen", b.Choice.Row())
	}
	if _, closes := b.Key(s, "esc", ""); !closes {
		t.Error("esc does not close it")
	}
}

// TestFiltererTurns goes from a narrow screen to a wide one: what is written is
// seen there, and its line stays until esc.
func TestFiltererTurns(t *testing.T) {
	slim, wide := screen(t, 50, 30), screen(t, 80, 30)
	for _, leaves := range []string{"esc", "enter"} {
		for _, keys := range [][]string{{"backspace"}, {"ctrl+u"}, {"left", "delete"}, {"home", "ctrl+k"}} {
			b := New(newLater())
			b.Keep(slim)
			b.Key(slim, "9", "9")
			b.Key(slim, leaves, "")
			b.Keep(slim)
			was := seen(drawn(b, slim))
			if b.Keep(wide); !b.Writes(wide) {
				t.Fatalf("after %s what is written is not seen", leaves)
			}
			if b.Keep(slim); seen(drawn(b, slim)) != was {
				t.Errorf("after %s the narrow screen is another", leaves)
			}
			b.Keep(wide)
			for _, k := range keys {
				b.Key(wide, k, "")
			}
			if b.field.Text() != "" || !b.Writes(wide) {
				t.Errorf("after %s and %v %q is written, and the line is there: %v", leaves, keys, b.field.Text(), b.Writes(wide))
			}
		}
	}
}

// TestFiltererPress presses the hint, which needs no key.
func TestFiltererPress(t *testing.T) {
	bind := func(name string, keys ...string) keymap.Binding { return keymap.Binding{Name: name, Keys: keys} }
	for _, tt := range []struct {
		want string
		keys []keymap.Binding
	}{
		{"open   / filter   ^O", nil},
		{"open   filter   ^O", []keymap.Binding{bind("search")}},
		{"open   filter   ^O", []keymap.Binding{bind("search", "down"), bind("down", "f5")}},
		{"open   ^f filter   ^O", []keymap.Binding{bind("search", "P", "ctrl+f"), bind("file_list", "f6")}},
	} {
		want, keys := tt.want, tt.keys
		m, problems := keymap.Bind(keys)
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		b, s := New(newLater()), screen(t, 80, 24)
		s.Keys = m
		v := drawn(b, s)
		if !strings.Contains(seen(v), want) {
			t.Errorf("%v: no %q:\n%s", keys, want, seen(v))
		}
		for _, p := range v.Places {
			if a, _ := p.Target.(At); a.part == input {
				b.Press(s, a, p.X)
				break
			}
		}
		if !b.Writes(s) {
			t.Errorf("%v: a press on the hint does nothing", keys)
		}
	}
}

// TestExplain has as many rows tell of the chosen one, whatever it is and however
// much there is to tell, and none of them on a screen that is low or narrow.
func TestExplain(t *testing.T) {
	for _, tt := range []struct {
		w, h int
		none bool
		rows int // of the frame besides the list
	}{
		{80, 30, false, 2 + 2 + 1 + 1 + 1 + 4}, {80, 29, false, 2 + 1 + 1 + 4}, {80, 20, false, 2 + 1 + 1 + 4},
		{80, 19, false, 2 + 1 + 1}, {80, 15, false, 2 + 1}, {71, 40, false, 2 + 1 + 1}, {80, 30, true, 2 + 2 + 1 + 1},
	} {
		s := screen(t, tt.w, tt.h)
		o := &told{noted: &noted{list: &list{names: many(3), need: 3}}, none: tt.none}
		b := New(o)
		if got := b.around(s); got != tt.rows {
			t.Errorf("%d by %d, none %v: %d rows besides the list, not %d", tt.w, tt.h, tt.none, got, tt.rows)
		}
		b.Keep(s)
		r := b.Rect(s)
		for i, about := range [][]string{nil, {"one"}, {"one", "two", "three", "four"}} {
			o.about = about
			v := drawn(b, s)
			if is := b.Rect(s); is != r {
				t.Errorf("%d by %d: it is at %v, and was at %v", tt.w, tt.h, is, r)
			}
			all := seen(v)
			tells := !tt.none && tt.h >= tellingRows && tt.w >= Narrow
			if has := strings.Contains(all, fmt.Sprintf(" name %d in 38 ", i)); has != tells {
				t.Errorf("%d by %d: it tells of row %d %v:\n%s", tt.w, tt.h, i, has, all)
			}
			if strings.Contains(all, "three") || strings.Contains(all, "two") != (tells && i == 2) || !strings.Contains(all, "⏎ open") {
				t.Errorf("%d by %d: more or less than there is room for:\n%s", tt.w, tt.h, all)
			}
			b.Key(s, "down", "")
		}
	}
	s := screen(t, 80, 24)
	b := New(&told{noted: &noted{list: &list{names: many(3), need: 3}}})
	want := `
                   ╭─ Names ────────────────────────────────╮
                   │ name 0 more                            │
                   │ name 1 more                            │
                   │ name 2 more                            │
                   │  ────────────────────────────────────  │
                   │  name 0 in 38                          │
                   │                                        │
                   │                                        │
                   │                                        │
                   │  ⏎ open   ^O open all                  │
                   ╰────────────────────────────────────────╯
`
	v := drawn(b, s)
	if got := "\n" + strings.Trim(seen(v), "\n") + "\n"; got != want {
		t.Errorf("it is%s", got)
	}
	r := b.Rect(s)
	for y := r.Y + 4; y < r.Y+9; y++ { // nothing there is to be pressed
		if a, _ := v.Places.At(r.X+5, y).Target.(At); a != (At{}) {
			t.Errorf("on row %d is %+v", y, a)
		}
	}
}
