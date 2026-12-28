package tui

import (
	"cmp"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/theme"
)

// golden compares what was drawn with a file of testdata.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".txt")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s is not as expected (-update writes it again):\n%s", path, got)
	}
}

// TestScreens has whole screens of the sizes that matter: a window, half of
// one, and a phone.
func TestScreens(t *testing.T) {
	t.Parallel()
	for _, size := range []struct{ w, h int }{{150, 44}, {76, 44}, {48, 50}} {
		for name, path := range map[string]string{"walkthrough": walkthrough, "blocks": blocks} {
			t.Run(fmt.Sprintf("%s-%d", name, size.w), func(t *testing.T) {
				in(t, size.w, size.h, sample(t, path), shown, func(x *world) {
					var b strings.Builder
					for page := range 3 {
						fmt.Fprintf(&b, "=== page %d\n%s", page+1, x.screen())
						x.keys("space")
					}
					golden(t, fmt.Sprintf("%s-%d", name, size.w), b.String())
				})
			})
		}
	}
}

// styled is a line with the style of each part, by names of the colors. Those of
// the page are left out.
func styled(l draw.Line, page theme.Fill, names map[color.Color]string) string {
	var b strings.Builder
	name := func(c color.Color) string {
		if n, ok := names[c]; ok {
			return n
		}
		return fmt.Sprint(c)
	}
	for _, r := range l.Runs() {
		s := r.Style
		if s.Ink == page.Text {
			s.Ink = nil
		}
		if s.Ground == page.Ground {
			s.Ground = nil
		}
		if strings.TrimSpace(r.Text.String()) == "" && s.Ground == nil && !s.Underline {
			b.WriteString(r.Text.String())
			continue
		}
		var is []string
		if s.Ink != nil {
			is = append(is, name(s.Ink))
		}
		if s.Ground != nil {
			is = append(is, "on "+name(s.Ground))
		}
		for _, f := range []struct {
			is   bool
			name string
		}{{s.Bold, "bold"}, {s.Italic, "italic"}, {s.Underline, "underline"}, {s.Strike, "strike"}} {
			if f.is {
				is = append(is, f.name)
			}
		}
		if len(is) == 0 {
			b.WriteString(r.Text.String())
			continue
		}
		fmt.Fprintf(&b, "{%s|%s}", strings.Join(is, " "), r.Text.String())
	}
	return strings.TrimRight(b.String(), " ")
}

// TestStyles has every kind of text in the colors it is drawn with.
func TestStyles(t *testing.T) {
	t.Parallel()
	names := map[color.Color]string{
		ansi.Red: "red", ansi.Green: "green", ansi.Yellow: "yellow", ansi.Blue: "blue", ansi.Magenta: "magenta",
		ansi.Cyan: "cyan", ansi.BrightBlack: "gray",
	}
	src := sample(t, blocks) + `
> [!NOTE]
> A note.

> [!TIP]
> A tip.

> [!IMPORTANT]
> It matters.

> [!CAUTION]
> Do not.

A [link with ` + "`code`" + ` and **bold**](b.md), <u>under</u>, <mark>` + "`both`" + `</mark>.
`
	for _, tt := range []struct {
		name string
		with []any
	}{
		{"terminal", nil},
		{"band", []any{"text.headings", "band", "code.frame", "fill", "text.urls", true}},
		{"github", []any{"theme.dark", "github-dark"}},
	} {
		in(t, 76, 400, src, with(t, append(tt.with, "details.start", "open", "front_matter", "shown")...), func(x *world) {
			th := x.m.theme
			for c, n := range map[color.Color]string{
				th.Code.Ground: "code", th.CodeBlock.Ground: "block", th.Kbd.Ground: "kbd", th.Mark.Ground: "mark",
				th.Line: "line", th.Faint: "faint",
			} {
				if names[c] == "" {
					names[c] = n
				}
			}
			var b strings.Builder
			for _, l := range x.m.screen().Lines {
				b.WriteString(styled(l, th.Page, names) + "\n")
			}
			golden(t, "styles-"+tt.name, strings.TrimRight(b.String(), "\n")+"\n")
		})
	}
}

// TestGeometry has the text stay clear of the column of the scrollbar on every
// screen that has room for it, and nothing go wrong on one that has not.
func TestGeometry(t *testing.T) {
	t.Parallel()
	for _, align := range []string{"center", "left"} {
		for _, width := range []int{config.FullWidth, 20, 60, 100} {
			live := config.NewLive(config.Default())
			trying(t, live, "text.align", align)
			trying(t, live, "text.width", width)
			m := &model{settings: live.Settings(), pictures: newEasel().pictures()}
			for m.w = 0; m.w < 400; m.w++ {
				w := m.textWidth()
				if x := m.left(w); m.w >= 15 && x+w > m.w-barCells {
					t.Fatalf("%s, %d on %d columns: %d cells from %d", align, width, m.w, w, x)
				}
				if m.w >= 200 && width == 100 && align == "center" && m.left(w) != (m.w-100)/2 {
					t.Fatalf("on %d columns the text starts at %d", m.w, m.left(w))
				}
			}
		}
	}
	for _, src := range []string{"", "# a\n\ntext\n", sample(t, blocks)} {
		for w := range 24 {
			for h := range 4 {
				in(t, w, h, src, func(s setup) { s.options.Problems = make([]config.Problem, 1) }, func(x *world) {
					for _, k := range []string{"j", "G", "O", "l", "]", "<", ">", "space", "k"} {
						x.keys(k)
						checkScreen(x)
					}
				})
			}
		}
	}
}

var sgr = regexp.MustCompile("\x1b\\[[0-9;:]*m")

// hyperlink is the start of one, or its end: an address that can be seen.
var hyperlink = regexp.MustCompile("\x1b\\]8;(id=[0-9]+;(https?|mailto):[!-~]+|;)\x07")

// checkScreen looks at what has to be true of every screen.
func checkScreen(x *world) {
	x.t.Helper()
	v := x.m.screen()
	if len(v.Lines) != x.m.h {
		x.t.Fatalf("%d lines on a screen of %d", len(v.Lines), x.m.h)
	}
	for y, l := range v.Lines {
		if n := x.m.pen.Widths.StringWidth(l.String()); n != x.m.w || l.Width() != x.m.w {
			x.t.Fatalf("line %d is %d wide and says %d, on a screen of %d: %q", y, n, l.Width(), x.m.w, l.Plain())
		}
	}
	for _, r := range sgr.ReplaceAllString(hyperlink.ReplaceAllString(x.m.View().Content, ""), "") {
		if r != '\n' && (r < ' ' || r >= 0x7f && r < 0xa0) {
			x.t.Fatalf("%q is on the screen", r)
		}
	}
	if wrong := besideButtons(x); wrong != "" {
		x.t.Fatalf("the buttons of a screen of %d by %d: %s", x.m.w, x.m.h, wrong)
	}
	if d := x.m.doc(); d.rows != nil && (d.top < 0 || d.top > d.maxTop(x.m)) {
		x.t.Fatalf("row %d is the first, of at most %d", d.top, d.maxTop(x.m))
	}
}

// TestHostile puts what does harm to a terminal into every place of a document
// that is shown.
func TestHostile(t *testing.T) {
	t.Parallel()
	bad := "\x1b]0;title\x07\x1b[31m\x1b[2J\u009b31m\u202egnp.exe\u2066\x00\r\x08" + "a" + strings.Repeat("\u0301", 400)
	src := "---\n" + bad + ": 1\n---\n# " + bad + "\n\n" + bad + " `" + bad + "` [" + bad + "](" + bad + ") ![" + bad + "](x)\n\n```" + bad +
		"\n" + bad + "\n```\n\n| " + bad + " | b |\n|--|--|\n| " + bad + " | " + bad + " |\n\n<details><summary>" + bad + "</summary>\n\n" + bad +
		"\n\n</details>\n\n```mermaid\n" + bad + "\n```\n\n$$\n" + bad + "\n$$\n\n$" + bad + "$\n"
	in(t, 90, 60, src, func(s setup) {
		s.options.Sources[0].Heading = bad
		trying(t, s.options.Live, "text.urls", true)
		trying(t, s.options.Live, "front_matter", "shown")
	}, func(x *world) {
		x.has("Heading not found: #")
		for range 4 {
			for _, k := range []string{"O", "space", "l", "C", "O"} {
				x.keys(k)
				checkScreen(x)
			}
		}
	})
	in(t, 90, 20, "", func(s setup) {
		s.options.Sources[0] = Source{Name: s.options.Sources[0].Name, Read: failing(fmt.Errorf("odd: %s", bad))}
	}, func(x *world) {
		x.has("Cannot read a.md: odd: ")
		checkScreen(x)
	})
}

// contrast is the ratio of the brightness of two colors, as WCAG has it.
func contrast(a, b color.RGBA) float64 {
	bright := func(c color.RGBA) float64 {
		lin := func(v uint8) float64 {
			if s := float64(v) / 255; s > 0.04045 {
				return math.Pow((s+0.055)/1.055, 2.4)
			} else {
				return s / 12.92
			}
		}
		return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
	}
	x, y := bright(a), bright(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// TestThemesAreReadable measures the text of each theme on its own background.
func TestThemesAreReadable(t *testing.T) {
	t.Parallel()
	for _, side := range []string{theme.Dark, theme.Light} {
		names := theme.DarkNames()
		if side == theme.Light {
			names = theme.LightNames()
		}
		for _, name := range names {
			in(t, 60, 20, "text\n\n[^1]\n\n[^1]: a\n", with(t, "theme.mode", side, "theme."+side, name), func(x *world) {
				th := x.m.theme
				if th.Name != name {
					x.t.Fatalf("%s is drawn as %s", name, th.Name)
				}
				if c := contrast(th.RGB(th.Page.Text), th.Back); c < 4 {
					t.Errorf("the text of %s has a contrast of %.1f", name, c)
				}
				if c := contrast(th.RGB(th.Muted), th.Back); c < 2.8 {
					t.Errorf("the muted text of %s has a contrast of %.1f", name, c)
				}
			})
		}
	}
}

// grounds are the backgrounds on the screen, the one with the most cells first.
func grounds(x *world) []color.Color {
	cells := map[color.Color]int{}
	for _, l := range x.m.screen().Lines {
		for _, r := range l.Runs() {
			cells[r.Ground] += x.m.pen.Width(r.Text)
		}
	}
	var out []color.Color
	for c := range cells {
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b color.Color) int { return cmp.Compare(cells[b], cells[a]) })
	return out
}

// TestThemes has the colors of a well-known theme as those of the terminal,
// which leaves them to it, and as a theme, which fills the screen.
func TestThemes(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		back color.RGBA
		dark bool
	}{
		{"tokyonight", color.RGBA{0x1a, 0x1b, 0x26, 0xff}, true}, {"tokyonight-day", color.RGBA{0xe1, 0xe2, 0xe7, 0xff}, false},
		{"github-dark", color.RGBA{0x0d, 0x11, 0x17, 0xff}, true}, {"github-light", color.RGBA{0xff, 0xff, 0xff, 0xff}, false},
	} {
		side := map[bool]string{true: "dark", false: "light"}[tt.dark]
		in(t, 80, 30, "# Title\n\ntext\n", func(s setup) { s.world.back = tt.back }, func(x *world) {
			if g := grounds(x); x.m.theme.Name != "terminal" || g[0] != nil || x.m.theme.Dark != tt.dark || x.m.theme.Back != tt.back {
				t.Errorf("a terminal like %s has %s, dark %v, on %v", tt.name, x.m.theme.Name, x.m.theme.Dark, g)
			}
			x.sets("[theme]\n" + side + " = \"" + tt.name + "\"\n")
			if g := grounds(x); x.m.theme.Name != tt.name || len(g) != 1 || g[0] != color.Color(tt.back) {
				t.Errorf("the theme %s is drawn as %s on %v", tt.name, x.m.theme.Name, g)
			}
		})
	}
}
