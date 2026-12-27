package draw

import (
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/theme"
)

// minThumb is the least height of a thumb. One of a single row looks like a
// speck.
const minThumb = 2

// Bar is a scrollbar, a column of its own at the right of what it scrolls.
type Bar struct {
	Top   int // the first row in sight
	Room  int // the rows in sight, and the height of the bar
	Total int
}

// Shown reports whether there is anything to scroll. When not, the column is
// left blank.
func (b Bar) Shown() bool { return b.Total > b.Room && b.Room > 0 }

// last is the largest Top.
func (b Bar) last() int { return b.Total - b.Room }

// thumb is where the thumb is on the bar. It touches an end only when the text
// is at that end.
func (b Bar) thumb() (from, size int) {
	last := b.last()
	top := min(max(b.Top, 0), last)
	size = min(max((b.Room*b.Room+b.Total/2)/b.Total, minThumb), b.Room)
	span := b.Room - size
	from = (top*span + last/2) / last
	if span > 1 {
		if top > 0 {
			from = max(from, 1)
		}
		if top < last {
			from = min(from, span-1)
		}
	}
	return from, size
}

// Cell is the bar at row y, one cell wide. faded is how far it is gone, from 0
// to 1.
func (b Bar) Cell(y int, t *theme.Theme, faded float64) Line {
	ground := t.Page.Ground
	if !b.Shown() {
		return Blank(1, ground)
	}
	glyph, ink := text.Const("│"), t.Track
	if from, size := b.thumb(); y >= from && y < from+size {
		glyph, ink = text.Const("┃"), t.Thumb
	}
	if faded > 0 {
		ink = theme.Mix(t.RGB(ink), t.Back, faded)
	}
	return Line{}.with(Run{glyph, Style{Ink: ink, Ground: ground}}, 1)
}

// Thumb reports whether the thumb is at row y.
func (b Bar) Thumb(y int) bool {
	if !b.Shown() {
		return false
	}
	from, size := b.thumb()
	return y >= from && y < from+size
}

// to is the Top nearest to top that there can be.
func (b Bar) to(top int) int { return min(max(top, 0), max(b.last(), 0)) }

// at is the Top that has the thumb begin at a row of the bar. The ends of the
// bar are those of the text, also where the thumb has no room to move.
func (b Bar) at(from int) int {
	_, size := b.thumb()
	switch span := b.Room - size; {
	case from <= 0:
		return 0
	case from >= span:
		return b.last()
	default:
		return (from*b.last() + span/2) / span
	}
}

// Grip is the thumb of a scrollbar in the hand of the mouse, from the press to
// the release. The zero value holds nothing yet.
type Grip struct {
	held bool
	y    int // the row that was pressed
	from int // where the thumb began then
	of   Bar // as it was then
}

// Held reports whether the press took hold of the thumb.
func (g Grip) Held() bool { return g.held }

// Press is the Top that a press on row y of the bar asks for: the one that
// brings the middle of the thumb there, and the same on the thumb.
//
// The thumb is held in g from then on by the part of it that was pressed: a
// press with the same Grip is the mouse being dragged to another row, which can
// be past the ends of the bar. Back in the row of the press, the text is where
// it was then. When the bar has become another meanwhile, the text stays, and
// the thumb is held anew.
func (b Bar) Press(y int, g *Grip) int {
	if !b.Shown() {
		return b.Top
	}
	if g.held && g.of.Room == b.Room && g.of.Total == b.Total {
		if y == g.y {
			return g.of.Top
		}
		return b.at(g.from + y - g.y)
	}
	from, size := b.thumb()
	if !g.held && (y < from || y >= from+size) {
		from = min(max(y-size/2, 0), b.Room-size)
		b.Top = b.at(from)
	}
	b.Top = b.to(b.Top)
	*g = Grip{held: true, y: y, from: from, of: b}
	return b.Top
}
