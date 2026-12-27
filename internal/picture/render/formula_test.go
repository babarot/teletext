package render

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"
)

func newFormulas(t *testing.T) *formulas {
	t.Helper()
	return &formulas{fonts: testFonts(t)}
}

func askFormula(kind string) Request {
	return Request{Kind: kind, Scale: 1.5, Max: image.Pt(1600, 1600), Cell: image.Pt(17, 34), Colors: darkColors()}
}

// blank reports whether nothing was drawn.
func blank(p Picture) bool {
	return !slices.ContainsFunc(p.Image.Pix, func(b uint8) bool { return b > 0 })
}

func TestDisplayFormulas(t *testing.T) {
	t.Parallel()
	d := newFormulas(t)
	for name, source := range map[string]string{
		"sum":      `\sum_{i=1}^{n} x_i = \frac{n(n+1)}{2}`,
		"matrix":   `A = \begin{pmatrix} a & b \\ c & d \end{pmatrix}, \quad \sqrt{x^2 + y^2}`,
		"japanese": `漢字 = \frac{\text{漢 a}}{\mathbf{字}} + x^漢`,
	} {
		p, err := d.display(askFormula(KindMath), []byte(source))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		like(t, "math-"+name+"-dark", p, darkColors().Back)
		r := askFormula(KindMath)
		r.Colors = lightColors()
		if p, err = d.display(r, []byte(source)); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		like(t, "math-"+name+"-light", p, lightColors().Back)
	}
}

func TestInlineFormulas(t *testing.T) {
	t.Parallel()
	d := newFormulas(t)
	for name, source := range map[string]string{
		"sum":      `\sum_{i=1}^{n} x_i`,
		"root":     `\sqrt{x^2+y^2}`, // about as small as it may get
		"japanese": `\hat{x}_漢`,
	} {
		p, err := d.inline(askFormula(KindInlineMath), []byte(source))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		like(t, "inline-"+name, p, darkColors().Back)
	}
}

// TestInlineSize checks that a formula takes whole characters, in all sizes
// of them, and that nothing of it is cut off.
func TestInlineSize(t *testing.T) {
	t.Parallel()
	d := newFormulas(t)
	for _, cell := range []image.Point{{17, 34}, {8, 16}, {1, 2}, {40, 90}} {
		for _, source := range []string{`x`, `\hat{\theta}`, `\int_0^1 f(x)\,dx`, `\smash{\sum_i}`, `\llap{x}y`, `x_{y_z}`, `\mathcal{L}`} {
			r := askFormula(KindInlineMath)
			r.Cell = cell
			p, err := d.inline(r, []byte(source))
			if err != nil {
				t.Errorf("%s at %v: %v", source, cell, err)
				continue
			}
			if p.Size.Y != cell.Y || p.Size.X%cell.X != 0 || p.Size.X == 0 || p.Image.Rect.Size() != p.Size {
				t.Errorf("%s at %v: %v", source, cell, p.Size)
			}
			if blank(p) {
				t.Errorf("%s at %v: nothing was drawn", source, cell)
			}
		}
	}
}

func TestFormulaMistakes(t *testing.T) {
	t.Parallel()
	d := newFormulas(t)
	doubling := `\def\a{xx}`
	for c := 'a'; c < 'z'; c++ {
		doubling += fmt.Sprintf(`\def\%c{\%c\%c}`, c+1, c, c)
	}
	doubling += `\z`
	for _, tt := range []struct {
		draw   Draw
		source string
		want   Failure
	}{
		{d.display, ``, noFormula},
		{d.display, `\phantom{x}`, noFormula},
		{d.display, `\frac{secret}`, formulaMistake},
		{d.display, `{x`, formulaMistake},
		{d.display, `\secret`, unknownCommand},
		{d.display, strings.Repeat("{", 10_000), formulaSize},
		{d.display, strings.Repeat(`\scalebox{100}{`, 30) + "x" + strings.Repeat("}", 30), formulaSize},
		{d.inline, `\frac{a}{\frac{b}{c}}`, tooTall},
		{d.inline, `\begin{pmatrix} a \\ b \\ c \end{pmatrix}`, tooTall},
		{d.inline, strings.Repeat("x", 500), tooWide},
	} {
		if _, err := tt.draw(askFormula(""), []byte(tt.source)); !errors.Is(err, tt.want) {
			t.Errorf("%.40s: got %v, want %v", tt.source, err, tt.want)
		}
	}
	if _, err := d.display(askFormula(""), []byte(doubling)); err == nil {
		t.Error("macros made 2^26 letters")
	}
	for _, r := range []Request{{Max: image.Pt(9, 9)}, {Max: image.Pt(9, 9), Cell: image.Pt(5, 10)}} {
		if _, err := d.inline(r, []byte("x")); err == nil {
			t.Errorf("%+v: it was drawn", r)
		}
	}
	if p, err := d.display(askFormula(KindMath), []byte(`\rule{16384em}{1em}`)); err != nil || p.Size.X > 1600 {
		t.Errorf("one that is very wide: %v, %v", p.Size, err)
	}
}

// TestJapaneseInFormulas checks that Japanese is drawn wherever it is in a
// formula, by comparing with the same formula without it: each character is a
// box of the font of the tests. This tells when a new version of the library
// has nodes that are not looked into.
func TestJapaneseInFormulas(t *testing.T) {
	t.Parallel()
	d := newFormulas(t)
	count := func(source string) int {
		f, err := d.lay(askFormula(KindMath), []byte(source), 100, 0)
		if err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		n := 0
		for i := range f.box.Items {
			item := &f.box.Items[i]
			if (item.Text == "漢" || item.Text == "字") && f.box.ItemPath(i) != nil && item.Face.Upem() == 1000 {
				if _, ok := item.Face.NominalGlyph('漢'); ok {
					n++
				}
			}
		}
		return n
	}
	for _, tt := range []struct {
		source string
		want   int
	}{
		{`漢`, 1},
		{`漢字 = 漢`, 3},
		{`\text{漢 a 字}`, 2},
		{`\mathrm{漢字}`, 2},
		{`\mathbf{漢}`, 1},
		{`\textbf{漢}`, 1},
		{`\operatorname{漢字}`, 2},
		{`x^漢_字`, 2},
		{`\frac漢字x`, 2},
		{`\sqrt[漢]{字}`, 2},
		{`\left( 漢 \right)`, 1},
		{`\hat{漢}`, 1},
		{`\overline{漢}`, 1},
		{`\overset{漢}{字}`, 2},
		{`\underbrace{漢}_{字}`, 2},
		{`\begin{cases} 漢 & 字 \\ 字 & 漢 \end{cases}`, 4},
		{`\color{red} 漢`, 1},
		{`{\large 漢}`, 1},
		{`\displaystyle 漢`, 1},
		{`\boxed{漢}`, 1},
		{`\cancel{漢}`, 1},
		{`\xrightarrow[漢]{字}`, 2},
		{`\overrightarrow{漢}`, 1},
		{`漢 \tag{字}`, 2},
		{`\raisebox{1em}{漢}`, 1},
		{`\binom{漢}{字}`, 2},
		{`\sum_{漢}^{字}`, 2},
	} {
		if got := count(tt.source); got != tt.want {
			t.Errorf("%s: %d of %d Japanese characters", tt.source, got, tt.want)
		}
	}
}

// The numerator is one character, as it was written: fonts do not change what
// a formula says.
func TestJapaneseKeepsArguments(t *testing.T) {
	t.Parallel()
	d := newFormulas(t)
	of := func(source string) image.Point {
		p, err := d.display(askFormula(KindMath), []byte(source))
		if err != nil {
			t.Fatal(err)
		}
		return p.Size
	}
	if got, want := of(`\frac漢字x`), of(`\frac{漢}{字}x`); got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func FuzzFormula(f *testing.F) {
	for _, s := range []string{`\frac漢字x`, `\sqrt[3]{x}`, `\begin{array}{c|c} a & b \\ \hline c & d \end{array}`, `\scalebox{100}{x}`, `\rule{1em}{2em}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, source string) {
		if len(source) > 200 || strings.ContainsFunc(source, func(r rune) bool { return r > 0x7f && !strings.ContainsRune("漢字", r) }) {
			t.Skip() // it would read every font
		}
		d := newFormulas(t)
		_, _ = d.display(askFormula(KindMath), []byte(source))
		_, _ = d.inline(askFormula(KindInlineMath), []byte(source))
	})
}
