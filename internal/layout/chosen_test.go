package layout

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
)

func copied(l *Layout, a, b Char) string {
	s, _ := l.Chosen(a, b).Copy(1 << 20)
	return s
}

// drag is what is copied from where one text is first on the screen to the end of
// where another is.
func drag(t *testing.T, l *Layout, from, to string) string {
	t.Helper()
	at := func(s string, end bool) Char {
		for i, r := range l.Rows(0, l.Len()) {
			before, _, ok := strings.Cut(r.String(), s)
			if !ok {
				continue
			}
			col := widthOf(text.Code(before), l.o.Pen)
			if end {
				col += widthOf(text.Code(s), l.o.Pen) - 1
			}
			return l.CharAt(i, col)
		}
		t.Fatalf("no %q in\n%s", s, screen(l))
		return Char{}
	}
	there, back := copied(l, at(from, false), at(to, true)), copied(l, at(to, true), at(from, false))
	if there != back {
		t.Errorf("%q one way, and %q the other", there, back)
	}
	return there
}

func all(l *Layout) string { return copied(l, l.CharAt(-1, 0), l.CharAt(l.Len(), 0)) }

// TestCopied has what is copied of everything that a document can have.
func TestCopied(t *testing.T) {
	ready := func(a Ask) Drawn { return Drawn{Stage: Ready, Cols: 5, Rows: 1} }
	failed := func(a Ask) Drawn { return Drawn{Stage: Failed, Why: text.Const("No")} }
	for _, tt := range []struct {
		name, src, want string
		o               Options
	}{
		{"text", "日本語の文を\n折り返す、 English と\nwords in\nrows.\n\nnext<br>line", "日本語の文を折り返す、 English と words in rows.\n\nnext\nline", Options{Width: 12}},
		{"headings", "# One\n\n## Two\n\ntext", "One\n\nTwo\n\ntext", Options{Headings: Hashed}},
		{"compact", "# One\n\ntext\n\ntext", "One\n\ntext\n\ntext", Options{Spacing: Compact}},
		{"relaxed", "one\n\ntwo", "one\n\ntwo", Options{Spacing: Relaxed}},
		{"items", "- one\n- [x] two\n  1. three\n  2. four\n\nend", "one\ntwo\nthree\nfour\n\nend", Options{}},
		{"loose items", "- one\n\n  more\n\n- two", "one\n\nmore\n\ntwo", Options{}},
		{"quote", "> [!NOTE]\n> one\n> two\n>\n> > three\n\nend", "one two\n\nthree\n\nend", Options{}},
		{"table", "|a|b|\n|-|-|\n|1 日本|2|\n|3||", "a\tb\n1 日本\t2\n3\t", Options{}},
		{"loose table", "|name|other|\n|-|-|\n|1|2|\n|3|4|", "name\tother\n1\t2\n3\t4", Options{Width: 8}},
		{"front", "---\na: 1\n---\n\ntext", "text", Options{}},
		{"open front", "---\na: 1\n---\n\ntext", "a: 1\n\ntext", Options{Front: Shown}},
		{"folded", "<details>\n<summary>sum</summary>\n\nin\n\n</details>\n\nend", "sum\n\nend", Options{}},
		{"unfolded", "<details open>\n<summary>sum</summary>\n\nin\n\n</details>\n\nend", "sum\n\nin\n\nend", Options{}},
		{"notes", "あ[^n]い[^m]\n\n[^n]: one\n[^m]: two", "あ⁽¹⁾い⁽²⁾\n\none\ntwo", Options{}},
		{"notes side by side", "5 m²[^n][^m]\n\n|a[^m]|\n|-|\n\n[^n]: one\n[^m]: two", "5 m²⁽¹⁾⁽²⁾\n\na⁽²⁾\n\none\ntwo", Options{}},
		{"small", "10<sup>2</sup> H<sub>2</sub>O x<sup>a**b**-Q</sup>.", "10² H₂O x^(ab-Q).", Options{}},
		{"keys", "<kbd>Ctrl</kbd>+<kbd>C</kbd> [a](http://b)", "Ctrl+C a", Options{URLs: true}},
		{"math in text", "a $x$ b $5x1$ c", "a x b 5x1 c", Options{Formula: formula, Picture: ready}},
		{"image in text", "a ![alt](b) c", "a alt c", Options{Picture: ready}},
		{"pictures", "a\n\n```mermaid\ngraph TD\nA-->B\n```\n\n$$\nx^2\n$$\n\nb", "a\n\ngraph TD\nA-->B\n\nx^2\n\nb", Options{Picture: ready}},
		{"waiting", "a\n\n```mermaid\ngraph TD\n```\n\nb", "a\n\ngraph TD\n\nb", Options{}},
		{"failed", "a\n\n```mermaid\ngraph TD\n```\n\nb", "a\n\ngraph TD\n\nb", Options{Picture: failed}},
		{"nothing to read", "a\n\n---\n\n![alt](b)\n\nb", "a\n\nb", Options{Picture: ready}},
		{"definitions", "T\n: d1\n\nU\n: d2\n", "T\nd1\n\nU\nd2", Options{}},
		{"empty", "", "", Options{}},
	} {
		if tt.o.Width == 0 {
			tt.o.Width = 40
		}
		if got := all(lay(t, parse(t, tt.src), tt.o)); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// TestCopiedCode has code be what was written, however it is shown.
func TestCopiedCode(t *testing.T) {
	code := "func a() {\t// \n\n\tif x {  \n\t\t日本語 := \"" + strings.Repeat("long ", 30) + "\"   \n\t}\n}\n\n  "
	d := parse(t, "before\n\n```go\n"+code+"\n```\n\n> - ```\n"+"> "+strings.ReplaceAll("  a\tb  \n  \tc", "\n", "\n> ")+"\n>   ```\n\nafter")
	for frame := range NoFrame + 1 {
		for _, numbers := range []bool{false, true} {
			for _, cut := range []bool{false, true} {
				for _, shift := range []int{0, 24} {
					o := Options{Width: 34, Frame: frame, Numbers: numbers, Cut: cut}
					l := lay(t, d, o)
					l.Shift(shift)
					if got, want := all(l), "before\n\n"+code+"\n\na\tb  \n\tc\n\nafter"; got != want {
						t.Errorf("%+v: %q, want %q", o, got, want)
					}
					// From the left edge of its first row to the right of its last
					top, _ := l.RowOf(doc.Place{Key: d.Blocks[1].Key})
					end, _ := l.RowOf(doc.Place{Key: d.Blocks[1].Key, Off: len(code)})
					if got := copied(l, l.CharAt(top, 0), l.CharAt(end, 33)); got != code {
						t.Errorf("%+v: by itself %q", o, got)
					}
				}
			}
		}
	}
}

// TestCopiedCut takes what is cut off at an edge with the sign that is there for
// it, which is one with it.
func TestCopiedCut(t *testing.T) {
	d := parse(t, "```\n0123456789012345678901234567890123456789\n```")
	l := lay(t, d, Options{Width: 20, Cut: true, Frame: NoFrame})
	l.Shift(8)
	r := l.Rows(0, 1)[0]
	if s := strings.TrimSpace(r.String()); !strings.HasPrefix(s, "‹") || !strings.HasSuffix(s, "›") {
		t.Fatalf("%q", s)
	}
	last := widthOf(text.Code(r.String()), l.o.Pen) - 1
	whole := d.Blocks[0].Text
	for _, tt := range []struct {
		from, to int
		want     string
	}{
		{0, 30, whole}, {2, last, whole}, {3, 5, whole[9:12]}, {5, last, whole[11:]}, {2, 4, whole[:11]}, {5, last - 1, whole[11:25]},
	} {
		if got := copied(l, l.CharAt(0, tt.from), l.CharAt(0, tt.to)); got != tt.want {
			t.Errorf("from %d to %d: %q, want %q", tt.from, tt.to, got, tt.want)
		}
	}
}

func TestDragged(t *testing.T) {
	d := parse(t, "one 日本語 e\u0301x\n\n|ab cd ef|12|\n|-|-|\n|w|y|\n\n10<sup>2</sup>\n\n```\np\tq\n```\n\n```mermaid\ngraph TD\n```\n\n![6x2](1.png)")
	l := lay(t, d, Options{Width: 24, Picture: func(a Ask) Drawn { return Drawn{Stage: Ready, Cols: 6, Rows: 2} }})
	for _, tt := range [][3]string{
		{"one", "日", "one 日"}, {"本", "本", "本"}, {"e\u0301", "e\u0301", "e\u0301"},
		{"12", "w", "12\nw"}, {"cd", "12", "cd ef\t12"}, {"²", "²", "²"}, {"p", "q", "p\tq"},
	} {
		if got := drag(t, l, tt[0], tt[1]); got != tt[2] {
			t.Errorf("from %q to %q: %q, want %q in\n%s", tt[0], tt[1], got, tt[2], screen(l))
		}
	}
	// A picture is one character
	row, _ := l.RowOf(doc.Place{Key: d.Blocks[4].Key})
	if got := copied(l, l.CharAt(row, 1), l.CharAt(row, 2)); got != "graph TD" {
		t.Errorf("of a picture %q", got)
	}
}

// TestCharBeside is where there is no text: a choice from above ends with the text
// before, and one from below begins with the text after.
func TestCharBeside(t *testing.T) {
	l := lay(t, parse(t, "one\n\ntwo\n\n```\nlast\n```"), Options{Width: 20, Frame: Box})
	for _, tt := range []struct {
		row, col int
		want     string
	}{
		{0, 19, ""}, {1, 5, ""}, {2, -3, ""}, {2, 0, "t"}, {2, 19, "two"}, {3, 0, "two"}, {4, 0, "two"}, {5, 4, "two\n\nlas"}, {6, 0, "two\n\nlast"}, {99, 0, "two\n\nlast"},
	} {
		if got := copied(l, l.CharAt(1, 0), l.CharAt(tt.row, tt.col)); got != tt.want {
			t.Errorf("down to %d,%d: %q, want %q", tt.row, tt.col, got, tt.want)
		}
	}
	if got := copied(l, l.CharAt(3, 0), l.CharAt(0, 2)); got != "e\n\ntwo" {
		t.Errorf("up: %q", got)
	}
}

// TestChosenWhole has a choice go to the ends of what is drawn as one, also when
// it was made before that was so.
func TestChosenWhole(t *testing.T) {
	d := parse(t, "a $xy$ ABe\u0301 ![alt](b)\n\n```mermaid\ngraph TD\n```")
	drawn := Drawn{Stage: Ready, Cols: 3, Rows: 1}
	l := lay(t, d, Options{Width: 40, Picture: func(Ask) Drawn { return drawn }, Formula: func(string) (string, Form) { return "z", AsText }})
	in := func(b *doc.Block, from, to int) string {
		at := func(off int) Char { return Char{doc.Place{Key: b.Key, Off: off}, off} }
		return copied(l, at(from), at(to))
	}
	b := d.Blocks[0]
	alt := strings.Index(b.Text, "alt")
	for _, tt := range []struct {
		from, to int
		want     string
	}{{0, 3, "a xy"}, {3, 6, "xy A"}, {5, 8, "ABe\u0301"}, {alt - 1, alt, " "}, {alt + 1, alt + 2, "alt"}, {3, 3, ""}, {3, 2, "xy"}} {
		if got := in(b, tt.from, tt.to); got != tt.want {
			t.Errorf("%d to %d of %q: %q, want %q", tt.from, tt.to, b.Text, got, tt.want)
		}
	}
	if got := in(d.Blocks[1], 2, 4); got != "graph TD" {
		t.Errorf("of a picture %q", got)
	}
	drawn = Drawn{Stage: Failed}
	l.Refresh()
	if got := in(d.Blocks[1], 2, 4); got != "ap" {
		t.Errorf("of its source %q", got)
	}
}

func TestCopyLimit(t *testing.T) {
	l := lay(t, parse(t, "one[^n]\n\ntwo\n\n[^n]: x"), Options{Width: 40})
	c := l.Chosen(l.CharAt(-1, 0), l.CharAt(99, 0))
	for most := range 20 {
		s, ok := c.Copy(most)
		if want := "one⁽¹⁾\n\ntwo\n\nx"; ok != (most >= len(want)) || ok && s != want {
			t.Errorf("up to %d: %q, %v", most, s, ok)
		}
	}
}

// TestChosenShown has all that is chosen be told of on the screen, and no more.
func TestChosenShown(t *testing.T) {
	docs := map[string]string{"blocks": read(t, "testdata/blocks.md")}
	maps.Copy(docs, texts)
	for name, src := range docs {
		d := parse(t, src)
		for how, o := range options {
			for _, width := range []int{9, 24, 60} {
				o.Width, o.Picture, o.Formula = width, drawnAs, formula
				t.Run(fmt.Sprint(name, " ", how, " ", width), func(t *testing.T) {
					l := lay(t, d, o)
					checkChosen(t, l, 1)
					l.Shift(16)
					checkChosen(t, l, 2)
				})
			}
		}
	}
}

func checkChosen(t testing.TB, l *Layout, seed uint64) {
	t.Helper()
	if l.Len() == 0 {
		return
	}
	r := rand.New(rand.NewPCG(seed, 1))
	rows := l.Rows(0, l.Len())
	for range 6 {
		x, y := r.IntN(l.o.Width+1), r.IntN(l.Len())
		x2, y2 := r.IntN(l.o.Width+1), min(max(y+r.IntN(12)-6, 0), l.Len()-1)
		a, b := l.CharAt(y, x), l.CharAt(y2, x2)
		c := l.Chosen(a, b)
		if s, back := copied(l, a, b), copied(l, b, a); s != back {
			t.Fatalf("%q one way and %q the other", s, back)
		}
		if n := l.doc.Block(a.Key); n != nil && l.doc.Block(b.Key) == n && c.l != nil { // a word of one is a part of its text
			if from, to := c.Of(n); from > min(a.Off, b.Off) || to < max(a.To, b.To) && !l.boxes[n].shut() && n.Kind != doc.Source {
				t.Fatalf("%d to %d of %q is without %+v or %+v", from, to, n.Text, a, b)
			}
		}
		for i, row := range rows {
			if row.Block == nil {
				continue
			}
			from, to := c.Of(row.Block)
			if from < 0 || to > len(row.Block.Text) || from > to {
				t.Fatalf("%d to %d of %d", from, to, len(row.Block.Text))
			}
			for _, s := range row.Segs {
				p, q := s.Part(from, to)
				if s.Off < 0 || p == q {
					continue
				}
				if s.Whole && (from > s.Off || to < s.Off+s.Len) {
					t.Fatalf("row %d: all of %q is shown to be chosen, and %d to %d is, not %d to %d", i, s.Text, from, to, s.Off, s.Off+s.Len)
				}
				if !s.Whole && (!edge(l, s, p) || !edge(l, s, q)) {
					t.Fatalf("row %d: a part of a character of %q is chosen", i, s.Text)
				}
			}
		}
		if s, ok := c.Copy(1 << 20); !ok || strings.Contains(s, "\n\n\n\n") && !slices.ContainsFunc(rows, func(r Row) bool { return r.Block != nil && strings.Contains(r.Block.Text, "\n\n") }) {
			t.Fatalf("%q", s)
		}
	}
}

func edge(l *Layout, s Seg, at int) bool {
	for i := 0; i < at; {
		n, _ := l.o.Pen.Next(s.Text, i)
		if i += n; i > at {
			return false
		}
	}
	return true
}
