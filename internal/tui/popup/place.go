package popup

import (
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
)

// Screen is what a popup is laid over.
type Screen struct {
	W, H  int
	Side  int // the cells that a column at the left takes, with its edge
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
	// UnderButton hangs from the button at the top left.
	UnderButton
	// LeftEdge takes the place of a column at the left.
	LeftEdge
	// RightEdge leaves the text in sight.
	RightEdge
)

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
		r.X, r.Y = min(s.Side+1, s.W-w-1), min(1, s.H)
		r.H = max(min(need, max(s.H-1-free, least), s.H-2), 0)
	case LeftEdge:
		r.X, r.Y = 0, min(1, s.H)
		r.H = s.H - r.Y
	case RightEdge:
		r.X, r.Y = s.W-w-2, min(2, s.H)
		r.H = max(min(need, s.H-3), 0)
	}
	return r
}
