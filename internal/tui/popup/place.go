package popup

import (
	"image"

	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// Narrow is the width below which a screen has none to spare, and a popup
	// is a sheet that comes from below.
	Narrow = 72
	// least is how high a popup may be on any screen that has the rows for it.
	least = 10
	// Every is what a popup needs that is to be as high as there is room for,
	// whatever is in it.
	Every = 1 << 20
	// frameRows are those of the frame, and the others of what is within it.
	frameRows, noteRows, inputRows = 2, 1, 2
	// aboutRows are those that tell of the chosen row, and ruleRows the rule above
	// them.
	aboutRows, ruleRows = 3, 1
	// Below airyRows the blank rows at the ends of a popup go for the list to have
	// more, and below closeRows also the one above the hints.
	airyRows, closeRows = 30, 16
	// Below tellingRows nothing tells of the chosen row. The most rows that tell of
	// mistakes above the settings can be read with the first setting from here on.
	tellingRows = 20
)

// Screen is what a popup is laid over.
type Screen struct {
	W, H int
	Side int // the cells that a column at the left takes, with its edge
	// Hang is where a popup begins that hangs from a button.
	Hang  image.Point
	Pen   draw.Pen
	Theme *theme.Theme
	Keys  keymap.Map
}

func (s Screen) narrow() bool { return s.W < Narrow }

// Rect is a part of the screen.
type Rect struct{ X, Y, W, H int }

// Has reports whether a cell of the screen is in it.
func (r Rect) Has(x, y int) bool { return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H }

// Spot is where on the screen a popup is. The ones besides Middle are for a few
// that have a reason for it.
type Spot uint8

const (
	Middle Spot = iota
	// UnderButton hangs from its button.
	UnderButton
	// RightEdge leaves the text in sight.
	RightEdge
)

// SideCells are the blank cells at each side of a row on a wide screen, by which a
// popup is wider than its Widest.
const SideCells = 1

// air is the blank room that a popup has besides what is in it. A screen that is
// shown in one knows nothing of it: a row draws what it has in the cells it gets.
type air struct {
	side   int // more cells at both sides of a row, which is not filled there
	ends   int // rows below the upper edge and above the lower one
	hints  int // rows above the hints
	about  int // rows for what tells of the chosen row, without the blank ones
	beside int // cells around the frame that the text is kept away by, and a row below it
}

// airOf is what there is room for, which is the same for every popup. On a narrow
// screen that is nothing.
func airOf(s Screen) air {
	if s.narrow() {
		return air{}
	}
	a := air{side: SideCells, beside: 2}
	if s.H >= airyRows {
		a.ends = 1
	}
	if s.H >= closeRows {
		a.hints = 1
	}
	if s.H >= tellingRows {
		a.about = ruleRows + aboutRows
	}
	return a
}

// place is where a popup goes that is at most widest wide and needs some rows,
// with its frame: in the middle, with a sixth of the screen left free above and
// below it however much there is to show. On a narrow screen every one is a
// sheet at the bottom, of about half of it or, when full, of nearly all.
func place(s Screen, spot Spot, widest, need int, full bool) Rect {
	if s.narrow() {
		h := max(s.H-2, 0)
		if !full {
			h = min(h, (s.H*55+99)/100)
		}
		return Rect{0, s.H - h, s.W, h}
	}
	w := min(widest, s.W-8)
	free := (s.H + 3) / 6
	h := max(min(need, max(s.H-2*free, least), s.H-1), 0)
	r := Rect{(s.W - w) / 2, max((s.H-h)/2, min(1, s.H)), w, h}
	switch spot {
	case Middle:
	case UnderButton:
		r.X, r.Y = min(s.Hang.X, s.W-w-1), min(s.Hang.Y, s.H)
		r.H = max(min(need, max(s.H-r.Y-free, least), s.H-r.Y-1), 0)
	case RightEdge:
		r.X, r.Y = s.W-w-2, min(2, s.H)
		r.H = max(min(need, s.H-3), 0)
	}
	return r
}
