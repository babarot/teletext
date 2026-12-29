package draw

import (
	"image/color"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/theme"
)

var red = color.RGBA{0xff, 0, 0, 0xff}

func plain(lines []Line) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Plain() + "\n")
	}
	return b.String()
}

func TestWidth(t *testing.T) {
	for _, tt := range []struct {
		s             string
		apart, joined int // by character, and by what is seen as one
	}{
		{"", 0, 0},
		{"abc", 3, 3},
		{"日本語", 6, 6},
		{"e\u0301x", 2, 2},
		{"\u0301", 0, 0},
		{"👩\u200d💻", 4, 2},
	} {
		if got := (Pen{}).Width(text.Code(tt.s)); got != tt.apart {
			t.Errorf("Width(%q) = %d, want %d", tt.s, got, tt.apart)
		}
		if got := (Pen{ansi.GraphemeWidth}).Width(text.Code(tt.s)); got != tt.joined {
			t.Errorf("Width(%q) by graphemes = %d, want %d", tt.s, got, tt.joined)
		}
	}
}

func TestPart(t *testing.T) {
	for _, tt := range []struct {
		s        string
		from, to int
		want     string
		lead     int
	}{
		{"abcdef", 0, 3, "abc", 0},
		{"abcdef", 2, 4, "cd", 0},
		{"abcdef", 4, 20, "ef", 0},
		{"abcdef", 9, 20, "", 0},
		{"abcdef", 3, 3, "", 0},
		{"日本語", 0, 3, "日", 0},              // the second is cut in half, so left out
		{"日本語", 1, 4, "本", 1},              // the first is
		{"日本語", 1, 2, "", 1},               // half of one, and nothing else
		{"日本語", 3, 5, "", 1},               // two halves
		{"ae\u0301b", 0, 2, "ae\u0301", 0}, // an accent stays with its letter
	} {
		p := Pen{}.Part(text.Code(tt.s), tt.from, tt.to)
		got := text.Code(tt.s).Slice(p.Start, p.End)
		if got.String() != tt.want || p.Lead != tt.lead || p.Width != (Pen{}).Width(got) {
			t.Errorf("Part(%q, %d, %d) = %q %+v, want %q after %d", tt.s, tt.from, tt.to, got, p, tt.want, tt.lead)
		}
	}
}

func TestWrapWords(t *testing.T) {
	for _, tt := range []struct {
		s    string
		w    int
		want []string
	}{
		{"", 5, []string{""}},
		{"hello world", 5, []string{"hello", "world"}},
		{"hello  world", 6, []string{"hello", "world"}},
		{"up to 50,000 lines", 9, []string{"up to", "50,000", "lines"}},
		{"abcdefgh ij", 4, []string{"abcd", "efgh", "ij"}},
		{"長い文です", 4, []string{"長い", "文で", "す"}},
	} {
		var got []string
		for _, l := range (Pen{}).WrapWords(text.Code(tt.s), tt.w) {
			got = append(got, l.String())
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("WrapWords(%q, %d) = %q, want %q", tt.s, tt.w, got, tt.want)
		}
	}
}

func TestFit(t *testing.T) {
	line := Pen{}.Line(Run{Text: text.Code("ab"), Style: Style{}}, Run{Text: text.Code("日本"), Ink: red, Bold: true})
	for w, want := range []string{"", "…", "a…", "ab…", "ab… ", "ab日…", "ab日本", "ab日本 "} {
		got := Pen{}.Fit(line, w, nil)
		if got.Plain() != want || got.Width() != w {
			t.Errorf("Fit to %d = %q, %d wide, want %q", w, got.Plain(), got.Width(), want)
		}
	}
	// The mark of a cut is in the color of what is cut.
	runs := Pen{}.Fit(line, 5, nil).Runs()
	if last := runs[len(runs)-1]; last.Text.String() != "…" || last.Ink != red {
		t.Errorf("the cut ends with %+v", last)
	}
}

func TestOver(t *testing.T) {
	under := Pen{}.Line(Run{Text: text.Code("ab日本cd"), Ground: red})
	for _, tt := range []struct {
		x    int
		over string
		want string
	}{
		{0, "xy", "xy日本cd"},
		{2, "xy", "abxy本cd"},
		{3, "xy", "ab xy cd"}, // half of each
		{7, "xyz", "ab日本cx"},
		{8, "x", "ab日本cd"},
		{-2, "x", "xb日本cd"},
		{0, "123456789", "12345678"},
	} {
		got := Pen{}.Over(under, tt.x, Pen{}.Line(Run{Text: text.Code(tt.over)}))
		if got.Plain() != tt.want || got.Width() != 8 {
			t.Errorf("%q at %d is %q, %d wide, want %q", tt.over, tt.x, got.Plain(), got.Width(), tt.want)
		}
	}
	// What is left of a wide character keeps its ground.
	if r := (Pen{}).Over(under, 3, Pen{}.Line(Run{Text: text.Code("x")})).Runs()[1]; r.Text.String() != " " || r.Ground != red {
		t.Errorf("beside it is %+v", r)
	}
}

func TestCut(t *testing.T) {
	l := Pen{}.Line(Run{Text: text.Code("ab日")}, Run{Text: text.Code("本cd"), Ground: red})
	for _, tt := range []struct {
		from, to int
		want     string
	}{
		{0, 8, "ab日本cd"},
		{1, 4, "b日"},
		{3, 6, " 本"}, // half of the first
		{2, 5, "日 "},
		{3, 5, "  "},
		{7, 10, "d  "}, // past the end
		{9, 11, "  "},
		{4, 4, ""},
	} {
		if got := (Pen{}).Cut(l, tt.from, tt.to); got.Plain() != tt.want || got.Width() != tt.to-tt.from {
			t.Errorf("from %d to %d it is %q, %d wide, want %q", tt.from, tt.to, got.Plain(), got.Width(), tt.want)
		}
	}
}

func TestRestyle(t *testing.T) {
	p := Pen{ansi.GraphemeWidth}
	l := p.Line(Run{Text: text.Code("ab日"), Ink: red}, Run{Text: text.Code("e\u0301f"), Bold: true})
	var at []int
	got := p.Restyle(l, 1, 5, func(i int, s Style) Style {
		at = append(at, i)
		s.Ground = red
		return s
	})
	if got.Plain() != l.Plain() || got.Width() != l.Width() || !slices.Equal(at, []int{1, 2, 4}) {
		t.Errorf("it is %q, %d wide, at %v", got.Plain(), got.Width(), at)
	}
	want := []Run{
		{Text: text.Code("a"), Ink: red}, {Text: text.Code("b"), Ink: red, Ground: red}, {Text: text.Code("日"), Ink: red, Ground: red},
		{Text: text.Code("e\u0301"), Bold: true, Ground: red}, {Text: text.Code("f"), Bold: true},
	}
	if !slices.Equal(got.Runs(), want) {
		t.Errorf("the runs are %+v", got.Runs())
	}
}

func TestLineString(t *testing.T) {
	l := Pen{}.Line(
		Run{Text: text.Code("a"), Style: Style{}},
		Run{Text: text.Code("b"), Ink: ansi.Red, Ground: red, Bold: true, Italic: true},
		Run{Text: text.Code("c"), Ink: red, Underline: true, Strike: true},
		Run{Text: text.Code(""), Ink: red},
		Run{Text: text.Code("d"), Style: Style{}},
	)
	want := "a\x1b[1;3;31;48;2;255;0;0mb\x1b[m\x1b[4;9;38;2;255;0;0mc\x1b[md"
	if got := l.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestFrame(t *testing.T) {
	title := []Run{{Text: text.Code("docs/read.md")}, {Text: text.Code("  +14")}}
	right := []Label{{Run{Text: text.Code("edit")}, 1}, {Run{Text: text.Code(" · ")}, nil}, {Run{Text: text.Code("delete")}, 2}}
	inside := []Line{Pen{}.Line(Run{Text: text.Code("日本語日本語日本語日本語日本語日本語日本語日本語")}), {}, {}, Pen{}.Line(Run{Text: text.Code("not seen")})}
	for _, tt := range []struct {
		name string
		f    Frame
		w    int
		want string
	}{
		{"title", Frame{Title: title}, 24, `
╭ docs/read.md  +14 ───╮
│日本語日本語日本語日… │
│                      │
╰──────────────────────╯
`},
		{"square, no title", Frame{Shape: Square}, 8, `
┌──────┐
│日本… │
│      │
└──────┘
`},
		{"buttons", Frame{Title: title, Right: right}, 40, `
╭ docs/read.md  +14 ─── edit · delete ─╮
`},
		{"the title is cut first", Frame{Title: title, Right: right}, 26, `
╭ docs/…─ edit · delete ─╮
`},
		{"no room for buttons", Frame{Title: title, Right: right}, 16, `
╭ docs/read.m…─╮
`},
	} {
		h := strings.Count(tt.want, "\n") - 1
		lines, at := Pen{}.Frame(tt.f, tt.w, max(h, 2), inside)
		got := "\n" + plain(lines[:h])
		if got != tt.want {
			t.Errorf("%s:%s\nwant:%s", tt.name, got, tt.want)
		}
		for _, p := range at {
			word := map[any]string{1: "edit", 2: "delete"}[p.Target]
			if s := cells(lines[0], p.X, p.W); s != word {
				t.Errorf("%s: the place of %s is on %q", tt.name, word, s)
			}
		}
		if want := strings.Contains(tt.want, "edit"); want != (len(at) == 2) {
			t.Errorf("%s: %d places", tt.name, len(at))
		}
	}
	for w := range 12 {
		for h := range 5 {
			lines, _ := Pen{}.Frame(Frame{Title: title, Right: right}, w, h, inside)
			if w > 0 && len(lines) != h {
				t.Errorf("%dx%d has %d lines", w, h, len(lines))
			}
			for _, l := range lines {
				if l.Width() != w {
					t.Errorf("%dx%d has a line %d wide: %q", w, h, l.Width(), l.Plain())
				}
			}
		}
	}
}

func cells(l Line, x, w int) string {
	t := text.Code(l.Plain())
	p := Pen{}.Part(t, x, x+w)
	return t.Slice(p.Start, p.End).String()
}

func TestPlaces(t *testing.T) {
	inner := Places{{X: 1, Y: 0, W: 2, H: 1, Target: "button"}}
	ps := append(Places{{W: 10, H: 5, Target: "box"}}, inner.Move(3, 2)...)
	for _, tt := range []struct {
		x, y int
		want Hit
	}{
		{0, 0, Hit{Target: "box", X: 0, Y: 0}},
		{4, 2, Hit{Target: "button", X: 0, Y: 0}},
		{5, 2, Hit{Target: "button", X: 1, Y: 0}},
		{6, 2, Hit{Target: "box", X: 6, Y: 2}},
		{4, 3, Hit{Target: "box", X: 4, Y: 3}},
		{10, 0, Hit{}},
		{0, -1, Hit{}},
	} {
		if got := ps.At(tt.x, tt.y); got != tt.want {
			t.Errorf("At(%d, %d) = %v, want %v", tt.x, tt.y, got, tt.want)
		}
	}
	if inner[0].X != 1 {
		t.Error("Move changed what it was given")
	}
}

func TestButton(t *testing.T) {
	loud, faint := theme.Fill{Ground: red, Text: ansi.Black}, theme.Fill{Text: red}
	l, at := Pen{}.Labels(Button(text.Const("+ comment"), loud, "add"), Label{Text: text.Const("  ")},
		Button(text.Const("clear"), faint, "drop"))
	if got := l.Plain(); got != " + comment    clear " {
		t.Errorf("drawn as %q", got)
	}
	if want := (Places{{0, 0, 11, 1, "add"}, {13, 0, 7, 1, "drop"}}); !slices.Equal(at, want) {
		t.Errorf("places = %v, want %v", at, want)
	}
	if got := l.Runs()[0]; got.Ink != loud.Text || got.Ground != loud.Ground {
		t.Errorf("the button is %+v", got)
	}
}

// TestRandomText cuts and wraps made-up text of odd characters, and measures
// the result as the terminal would.
func TestRandomText(t *testing.T) {
	odd := []string{"a", " ", "(", ",", "\t", "日", "e\u0301", "\u0301", "\u200d", "\ufe0f", "👩\u200d💻", "👨\u200d👩\u200d👧\u200d👦",
		"🇯🇵", "🇯", "\u202e", "\x1b[31m", "\xff", "\u0e33", "स्ते", "\u0d4e", "각", "#\ufe0f\u20e3", "\u00ad", "\ufdfd"}
	r := rand.New(rand.NewSource(1))
	for range 2000 {
		p := Pen{ansi.Method(r.Intn(2))}
		var runs []Run
		for range r.Intn(4) {
			var s strings.Builder
			for range r.Intn(8) {
				s.WriteString(odd[r.Intn(len(odd))])
			}
			style := Style{}
			if r.Intn(2) == 0 {
				style.Ink = red
			}
			runs = append(runs, Run{Text: text.Code(s.String()), Style: style})
		}
		l := p.Line(runs...)
		w := r.Intn(14)
		fit := p.Fit(l, w, nil)
		if got := p.Widths.StringWidth(fit.String()); got != w || fit.Width() != w {
			t.Fatalf("%q fit to %d is %d wide and says %d: %q", l.Plain(), w, got, fit.Width(), fit.String())
		}
		from := r.Intn(14)
		over := p.Line(Run{Text: text.Code(odd[r.Intn(len(odd))] + "日本")})
		if got := p.Over(l, from, over); got.Width() != l.Width() || p.Widths.StringWidth(got.String()) != l.Width() {
			t.Fatalf("%q over %q at %d is %q, %d wide", over.Plain(), l.Plain(), from, got.Plain(), got.Width())
		}
		if got := p.Cut(l, from, from+w); got.Width() != w || p.Widths.StringWidth(got.String()) != w {
			t.Fatalf("%q from %d, %d wide, is %q, %d wide", l.Plain(), from, w, got.Plain(), got.Width())
		}
		inked := p.Restyle(l, from, from+w, func(_ int, s Style) Style { s.Ink = red; return s })
		if inked.Plain() != l.Plain() || inked.Width() != l.Width() || p.Widths.StringWidth(inked.String()) != l.Width() {
			t.Fatalf("%q with another color is %q, %d wide", l.Plain(), inked.Plain(), inked.Width())
		}
		for _, run := range runs {
			w := max(w, 1)
			for _, row := range p.WrapWords(run.Text, w) {
				if n, _ := p.next(row.String() + " "); p.Width(row) > w && n < len(row.String()) {
					t.Fatalf("WrapWords(%q, %d) has the row %q", run.Text, w, row)
				}
			}
		}
	}
}

func TestLineLink(t *testing.T) {
	u, _ := text.NewURL("https://example.com/;a")
	l := Pen{}.Line(Run{Text: text.Code("ab"), Link: u, Group: 7, Bold: true}, Run{Text: text.Code("cd"), Link: u, Group: 7}, Run{Text: text.Code("e")})
	want := "\x1b[1m\x1b]8;id=7;https://example.com/;a\aab\x1b]8;;\a\x1b[m" + "\x1b[m\x1b]8;id=7;https://example.com/;a\acd\x1b]8;;\a\x1b[m" + "e"
	if got := l.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	if got := (Pen{}).Fit(l, 2, nil).Runs()[0].Link; got != u {
		t.Errorf("cut, it leads to %q", got)
	}
}
