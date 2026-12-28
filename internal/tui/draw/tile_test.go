package draw

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/babarot/teletext/internal/text"
)

// TestTiles reads a line as the terminal does, cell by cell.
func TestTiles(t *testing.T) {
	t.Parallel()
	link, _ := text.NewURL("https://example.com")
	red := color.RGBA{0xff, 0, 0, 0xff}
	for _, widths := range []ansi.Method{ansi.WcWidth, ansi.GraphemeWidth} {
		p := Pen{Widths: widths}
		if !p.Tileable() {
			t.Fatal("a tile is not one cell wide")
		}
		l := p.Line(
			Run{Text: text.Code("日本")},
			Run{Text: text.Code("ab "), Ground: red, Underline: true, Bold: true, Link: link, Group: 3},
			Run{Text: text.Code("  end")},
		)
		got := p.Tiles(l, 3, 5, Tile{ID: 7<<24 | 200, Row: 2, Col: 10})
		if want := "日" + strings.Repeat(" ", 7) + "end"; got.Width() != l.Width() || got.Plain() != want {
			t.Errorf("it is %d wide, and says %q, want %q", got.Width(), got.Plain(), want)
		}
		if strings.Contains(got.String(), "example.com") {
			t.Error("the image is a link")
		}
		screen := uv.NewScreenBuffer(l.Width(), 1)
		screen.Method = widths
		uv.NewStyledString(got.String()).Draw(screen, screen.Bounds())
		for x := range l.Width() {
			c := screen.CellAt(x, 0)
			if in := x >= 3 && x < 8; !in {
				if strings.ContainsRune(c.Content, kitty.Placeholder) {
					t.Errorf("there is a tile at %d", x)
				}
				continue
			}
			want := string([]rune{kitty.Placeholder, kitty.Diacritic(2), kitty.Diacritic(10 + x - 3), kitty.Diacritic(7)})
			var ground color.Color
			if x >= 4 && x < 7 {
				ground = red
			}
			if c.Content != want || c.Width != 1 || c.Style.Fg != ansi.IndexedColor(200) || !same(c.Style.Bg, ground) || c.Style.Attrs != 0 || c.Style.Underline != 0 {
				t.Errorf("at %d there is %+q, %d wide, as %+v", x, c.Content, c.Width, c.Style)
			}
		}
	}
}

// TestTilesCut has several images in a line that is cut and laid over.
func TestTilesCut(t *testing.T) {
	t.Parallel()
	p := Pen{}
	l := p.Tiles(p.Tiles(Blank(20, nil), 2, 5, Tile{ID: 1<<24 | 20, Col: 3}), 9, 5, Tile{ID: 1<<24 | 30})
	l = p.Over(l, 4, p.Line(Run{Text: text.Code("x")}))
	l = p.Fit(l, 12, nil)
	var got []string
	at := 0
	for _, r := range l.Runs() {
		if r.Tile != nil {
			got = append(got, fmt.Sprintf("%d+%d: %d from %d", at, p.Width(r.Text), r.Tile.ID&0xff, r.Tile.Col))
		}
		at += p.Width(r.Text)
	}
	if want := "[2+2: 20 from 3 5+2: 20 from 6 9+2: 30 from 0]"; fmt.Sprint(got) != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func same(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == b
	}
	return color.RGBAModel.Convert(a) == color.RGBAModel.Convert(b)
}
