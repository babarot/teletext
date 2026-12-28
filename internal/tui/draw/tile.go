package draw

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/babarot/teletext/internal/text"
)

// Tile is a cell of an image that the terminal has, for one that puts images in
// the place of characters. ID names the image, by its highest and its lowest byte
// alone, and Row and Col are the cell of it.
type Tile struct{ ID, Row, Col int }

// Tiles is l with an image in w of its cells from x on: its row from the cell t on.
// The text there is blank, and the ground stays.
func (p Pen) Tiles(l Line, x, w int, t Tile) Line {
	x = min(max(x, 0), l.width)
	w = min(w, l.width-x)
	in := p.cells(l, x, x+w)
	runs := make([]Run, 0, len(in.runs))
	at := 0
	for _, r := range in.runs {
		wide := p.Width(r.Text)
		for _, blank := range Blank(wide, r.Ground).runs {
			blank.Tile = &Tile{t.ID, t.Row, t.Col + at}
			runs = append(runs, blank)
		}
		at += wide
	}
	in.runs = runs
	return Join(p.cells(l, 0, x), in, p.cells(l, x+w, l.width))
}

// write gives n tiles from t on to the terminal. The color of the text is the lowest
// byte of the ID, and the marks on each character say the rest.
func (t Tile) write(b *strings.Builder, n int, s Style) {
	b.WriteString(Style{Ink: ansi.IndexedColor(t.ID & 0xff), Ground: s.Ground}.sgr()) //nolint:gosec // it fits
	for i := range n {
		b.WriteRune(kitty.Placeholder)
		b.WriteRune(kitty.Diacritic(t.Row))
		b.WriteRune(kitty.Diacritic(t.Col + i))
		b.WriteRune(kitty.Diacritic(t.ID >> 24))
	}
	b.WriteString(ansi.ResetStyle)
}

// Tileable reports whether a tile is as wide as a cell, going by how the pen measures.
func (p Pen) Tileable() bool {
	return p.Width(text.Code(string(kitty.Placeholder))) == 1
}
