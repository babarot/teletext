package render

import (
	"errors"
	"flag"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xo/okage/svg"
)

var update = flag.Bool("update", false, "write the pictures again that the tests compare with")

func rgb(v uint32) color.RGBA {
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

func darkColors() Colors {
	return Colors{rgb(0x1a1b26), rgb(0xc0caf5), rgb(0x868db0), rgb(0x7aa2f7), rgb(0x6d738e), rgb(0x272937), rgb(0x353747)}
}

func lightColors() Colors {
	return Colors{rgb(0xffffff), rgb(0x1f2328), rgb(0x6d7074), rgb(0x0969da), rgb(0x8f9194), rgb(0xededed), rgb(0xdbdbdc)}
}

// like compares a picture, on the color it is made for, with the one in
// testdata/golden. Processors round a little differently, so edges may differ
// by a shade.
func like(t *testing.T, name string, p Picture, back color.RGBA) {
	t.Helper()
	got := image.NewRGBA(p.Image.Rect)
	draw.Draw(got, got.Rect, image.NewUniform(back), image.Point{}, draw.Src)
	draw.Draw(got, got.Rect, p.Image, image.Point{}, draw.Over)
	path := filepath.Join("testdata", "golden", name+".png")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, pngOf(t, got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	decoded, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds() != got.Rect {
		t.Errorf("%s: %v, want %v", name, got.Rect.Size(), decoded.Bounds().Size())
		return
	}
	want := image.NewRGBA(got.Rect)
	draw.Draw(want, want.Rect, decoded, image.Point{}, draw.Src)
	far := 0
	for i := range want.Pix {
		if d := int(want.Pix[i]) - int(got.Pix[i]); d > 8 || d < -8 {
			far++
		}
	}
	if far > 0 {
		t.Errorf("%s: %d values of %d differ; go test -update writes the picture again", name, far, len(want.Pix))
	}
}

func newMermaid(t *testing.T) *mermaid {
	t.Helper()
	return &mermaid{images: &images{fonts: testFonts(t)}}
}

func askDiagram(c Colors) Request {
	return Request{Kind: KindMermaid, Scale: 1, Max: image.Pt(1600, 1600), Colors: c}
}

const flowchart = `flowchart LR
  a[漢字] --> b{abc}
  b -->|字| c[(漢)]
  subgraph 漢漢
    subgraph 字
      c
    end
  end
`

const sequence = `sequenceDiagram
  participant a as 漢字
  a->>b: 字字
  b-->>a: abc
  Note over a,b: 漢
`

func TestDiagrams(t *testing.T) {
	t.Parallel()
	m := newMermaid(t)
	for name, source := range map[string]string{
		"flowchart": flowchart,
		"sequence":  sequence,
		"gantt":     "gantt\n  dateFormat YYYY-MM-DD\n  axisFormat a\n  section 漢\n  漢字 :a, 2026-01-01, 3d\n  字 :crit, after a, 2d\n",
	} {
		for theme, colors := range map[string]Colors{"dark": darkColors(), "light": lightColors()} {
			p, err := m.draw(askDiagram(colors), []byte(source))
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			like(t, name+"-"+theme, p, colors.Back)
		}
	}
}

// kindsOfDiagrams has one of each kind that the script knows, or nearly.
func kindsOfDiagrams() map[string]string {
	return map[string]string{
		"flowchart":   flowchart,
		"sequence":    sequence,
		"class":       "classDiagram\n class 漢 {\n +a b\n +c()\n }\n 漢 <|-- 字\n",
		"state":       "stateDiagram-v2\n [*] --> 漢\n 漢 --> 字: a\n 字 --> [*]\n",
		"er":          "erDiagram\n a ||--o{ b : 漢\n a {\n b c PK\n }\n",
		"gantt":       "gantt\n title 漢\n section 字\n a: 2026-01-01, 3d\n b: crit, 5d\n",
		"pie":         "pie title 漢\n \"字\" : 40\n \"a\" : 60\n",
		"mindmap":     "mindmap\n  root((漢))\n    a\n    b\n",
		"timeline":    "timeline\n title 漢\n 2026 : a : b\n",
		"journey":     "journey\n title 漢\n section 字\n a: 5: b\n",
		"quadrant":    "quadrantChart\n x-axis a --> b\n 漢: [0.3, 0.6]\n",
		"xychart":     "xychart-beta\n title \"漢\"\n x-axis [a, b]\n bar [1, 2]\n line [2, 1]\n",
		"git":         "gitGraph\n commit\n branch b\n commit\n checkout main\n merge b\n",
		"sankey":      "sankey-beta\na,b,3\n",
		"requirement": "requirementDiagram\n requirement a {\n id: 1\n text: b\n }\n",
		"block":       "block-beta\n columns 2\n a b\n",
		"packet":      "packet-beta\n 0-15: \"a\"\n",
		"kanban":      "kanban\n a[漢]\n  b[字]\n",
		"c4":          "C4Context\n Person(a, \"漢\")\n",
	}
}

// anyFonts are the fonts of the tests with letters that only the computer
// could have left out, not asked for.
func anyFonts(t *testing.T) *fonts {
	t.Helper()
	f := testFonts(t)
	f.readAll = func(*svg.FontDatabase) {}
	return f
}

// TestColors checks that nothing is left for the renderer that it does not
// know: it would draw that in black.
func TestColors(t *testing.T) {
	t.Parallel()
	m := &mermaid{images: &images{fonts: anyFonts(t)}}
	if err := m.start(); err != nil {
		t.Fatal(err)
	}
	for name, source := range kindsOfDiagrams() {
		p, err := m.draw(askDiagram(darkColors()), []byte(source))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		drawn := false
		for i := 3; i < len(p.Image.Pix); i += 4 {
			drawn = drawn || p.Image.Pix[i] > 0
		}
		if !drawn {
			t.Errorf("%s: nothing was drawn", name)
		}
		v, err := m.vm.RunString("(s => pele.render(s).svg)")
		if err != nil {
			t.Fatal(err)
		}
		var script func(string) (string, error)
		if err := m.vm.ExportTo(v, &script); err != nil {
			t.Fatal(err)
		}
		out, err := script(source)
		if err != nil {
			t.Fatal(err)
		}
		painted := paint(out, darkColors())
		// The first tag declares the short names, which nobody reads any more
		_, painted, _ = strings.Cut(painted, ">")
		for _, left := range []string{"var(", "color-mix(", `"none none"`} {
			if strings.Contains(painted, left) {
				t.Errorf("%s: %s is left", name, left)
			}
		}
	}
}

func TestPaint(t *testing.T) {
	t.Parallel()
	c := Colors{Back: rgb(0), Text: rgb(0xffffff), Line: rgb(0x102030)}
	const root = `<svg style="--_l:var(--pele-line,#1f1f1f);--_a:var(--_a);color:red">`
	for _, tt := range []struct{ in, want string }{
		{`<a fill="var(--pele-fg)"/>`, `<a fill="#ffffff"/>`},
		{`<a fill="var( --_l )"/>`, `<a fill="#102030"/>`},
		{`<a fill="var(--unknown,#123456)"/>`, `<a fill="#123456"/>`},
		{`<a fill="var(--unknown,var(--other, var(--_l)))"/>`, `<a fill="#102030"/>`},
		{`<a fill="var(--unknown)"/>`, `<a fill="none"/>`},
		{`<a fill="var(--_a)"/>`, `<a fill="none"/>`}, // it is made of itself
		{`<a fill="color-mix(in srgb,var(--pele-fg) 25%,var(--pele-bg))"/>`, `<a fill="#404040"/>`},
		{`<a fill="color-mix(in lab,red)"/>`, `<a fill="none"/>`},
		{`<a>var(--pele-fg) color-mix(</a>`, `<a>var(--pele-fg) color-mix(</a>`},
		{`<a fill="var(--pele-fg"/>`, `<a fill="var(--pele-fg"/>`},
		{`<a`, `<a`},
	} {
		if got := strings.TrimPrefix(paint(root+tt.in, c), paint(root, c)); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.in, got, tt.want)
		}
	}
	if s := paint(`<a b="`+strings.Repeat("var(--x,", 10_000)+strings.Repeat(")", 10_000)+`">`, c); !strings.Contains(s, "none") {
		t.Errorf("got %.80s", s)
	}
}

func TestDiagramMistakes(t *testing.T) {
	t.Parallel()
	m := newMermaid(t)
	for _, tt := range []struct {
		name, source string
		want         Failure
	}{
		{"empty", "", noDiagram},
		{"another language", "hello\n", noDiagram},
		{"a mistake", "sequenceDiagram\n  a->>b: abc\n  secret words\n  b->>a: abc\n", "The diagram has a mistake in line 3"},
		{"a mistake at the end", "flowchart LR\n  a[ -->\n\n\n", "The diagram has a mistake in line 2"},
		{"a mistake without a line", "pie\n \"a\" : -1\n", diagramMistake},
		{"long", "flowchart LR\n" + strings.Repeat("a-->b\n", 9000), diagramSize},
	} {
		_, err := m.draw(askDiagram(darkColors()), []byte(tt.source))
		if !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, err, tt.want)
		}
	}
	vm := m.vm
	if _, err := m.draw(askDiagram(darkColors()), []byte(flowchart)); err != nil || m.vm != vm {
		t.Errorf("after mistakes: %v, read again: %v", err, m.vm != vm)
	}
}

// The state of a script that was stopped is unknown, so it is read again.
func TestDiagramTooDeep(t *testing.T) {
	t.Parallel()
	m := newMermaid(t)
	if err := m.start(); err != nil {
		t.Fatal(err)
	}
	m.vm.SetMaxCallStackSize(3)
	if _, err := m.draw(askDiagram(darkColors()), []byte(flowchart)); !errors.Is(err, tooDeep) {
		t.Errorf("got %v", err)
	}
	if _, err := m.draw(askDiagram(darkColors()), []byte(flowchart)); err != nil {
		t.Errorf("the next one: %v", err)
	}
}

// A box is as wide as its text is in the font it is drawn with.
func TestDiagramInWideFont(t *testing.T) {
	t.Parallel()
	m := newMermaid(t)
	r := askDiagram(darkColors())
	narrow, err := m.draw(r, []byte("flowchart LR\n a[abcabc]\n"))
	if err != nil {
		t.Fatal(err)
	}
	m.images.fonts.readAll = func(db *svg.FontDatabase) { db.LoadFontsFS(os.DirFS("testdata"), ".") }
	r.Fonts.Latin = "Test Wide"
	wide, err := m.draw(r, []byte("flowchart LR\n a[abcabc]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if d := wide.Size.X - narrow.Size.X; d != 6*16 {
		t.Errorf("%d wider, want the 96 of the text", d)
	}
}

// An image in a diagram leads nowhere either.
func TestDiagramOpensNoFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(path, pngOf(t, quarters(40, 40)), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := newMermaid(t).draw(askDiagram(darkColors()), []byte(`flowchart LR
  a@{ img: "file://`+path+`", w: 60, h: 60 }
`))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(p.Image.Pix); i += 4 {
		if c := p.Image.Pix[i:]; c[0] == 255 && c[1] == 0 && c[2] == 0 {
			t.Fatal("the file is in the picture")
		}
	}
}
