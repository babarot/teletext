package tui

import (
	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
)

// spot is what is read: what the first row of the screen shows. It stays the
// same while the rows change around it, until one scrolls. Taken anew after each
// change, it would drift to the start of its row, a little each time.
type spot struct {
	at    doc.Place
	below int // the first row is that far below that of at
	// head is for the blank rows at the start of the document, and the summary of
	// the settings there. Neither has a place that tells it from what is after it
	// or in it. From 0 down, below is how many of the blank rows are scrolled away,
	// so 0 is the start whether there are any or not. Above 0, it is the row of the
	// summary, counted from its first.
	head bool
	// end tells that the end of the document was on the screen. It stays there
	// whatever changes the rows, unless that is a fold.
	end bool
}

// moved has the spot be in the next version of a document.
func (s *spot) moved(old *doc.Doc, moves *doc.Moves) {
	if s.head {
		return
	}
	if b := old.Block(s.at.Key); sameIn(moves, b) == nil {
		// The rows that were between may be gone as well
		s.below = min(s.below, 0)
		if moves.Block(b) == nil {
			s.below = 0
		}
	}
	s.at = moves.Place(s.at)
}

// sameIn is a block in the next version of its document, if it says the same
// there.
func sameIn(moves *doc.Moves, b *doc.Block) *doc.Block {
	if b == nil {
		return nil
	}
	if n := moves.Block(b); n != nil && n.Text == b.Text && n.Info == b.Info {
		return n
	}
	return nil
}

// maxTop is the last row that can be the first on the screen.
func (d *document) maxTop(m *model) int {
	if d.rows == nil {
		return 0
	}
	n, room := d.rows.Len(), m.geometry().room
	switch {
	case n <= room:
		return 0
	case m.settings.EndSpace:
		return min(n-(room+1)/2, n-1)
	}
	return min(n-room, n-1)
}

// scroll has row be the first on the screen, as near as there is one.
func (d *document) scroll(m *model, row int) {
	was := d.top
	d.top = min(max(row, 0), d.maxTop(m))
	d.held, d.aim, d.reviving = nil, nil, nil // one is on the way elsewhere now
	d.touched = true
	giveUp(&d.recalling)
	if d.top != was {
		m.bar.moved = true
	}
}

// toRow goes to a row for what is on it. The first one is the start of the
// document, with the blank rows before it.
func (d *document) toRow(m *model, row int) {
	if row == d.rows.First() {
		row = 0
	}
	d.scroll(m, row)
}

// read is the spot of the first row now.
func (d *document) read(m *model) *spot {
	lead := d.rows.First()
	// Where only the blank rows make it scroll, the start is as near as the end, and
	// what is added later is not to be gone to
	s := &spot{end: d.top > lead && d.top == d.maxTop(m)}
	first := d.rows.Rows(d.top, d.top+1)
	if d.top == 0 || d.top < lead || len(first) == 0 || frontSummary(first[0]) {
		s.head, s.below = true, d.top-lead
		if d.top <= lead {
			s.below = -d.top
		}
		return s
	}
	s.at, s.below = d.rows.PlaceAt(d.top)
	return s
}

// row is the first row for a spot, and whether the spot can be seen there.
func (d *document) row(s *spot) (row int, shown bool) {
	if s.head {
		lead := d.rows.First()
		if s.below <= 0 {
			return min(-s.below, lead), true
		}
		// The summary can have fewer rows now, and must not be passed
		for i, r := range d.rows.Rows(lead, lead+s.below+1) {
			if frontSummary(r) {
				row = i
			}
		}
		return lead + row, true
	}
	if row, shown = d.rows.RowOf(s.at); !shown {
		return row, false
	}
	if s.below >= 0 {
		return row + s.below, true
	}
	// What was above the text was a frame or blank rows. There can be fewer of
	// them now, and the text before those was not on the screen.
	above := d.rows.Rows(row+s.below, row)
	first := 0
	for i, r := range above {
		if hasText(r) {
			first = i + 1
		}
	}
	return row - len(above) + first, true
}

// hasText tells the rows that have a place of their own from frames and blank
// ones. The summary of the settings at the top of a file has none.
func hasText(r layout.Row) bool {
	return r.Off >= 0 && !r.Gap && !frontSummary(r)
}

func frontSummary(r layout.Row) bool {
	return r.Fold != layout.NoFold && r.Block.Kind == doc.Front
}

// settle goes back to what was held.
func (d *document) settle(m *model) {
	last := d.maxTop(m)
	if d.held.end {
		d.top = last
		return
	}
	row, _ := d.row(d.held)
	d.top = min(max(row, 0), last)
}

// keepPlace has change change the rows, or how many there is room for, and stays
// at what is read.
func (d *document) keepPlace(m *model, change func()) {
	if d.rows == nil {
		change()
		return
	}
	if d.held == nil {
		d.held = d.read(m)
	}
	change()
	d.settle(m)
}

// fold has change fold or unfold something. That moves the end of the document,
// and staying there would move what was pressed.
func (d *document) fold(m *model, change func()) {
	if d.held == nil || d.held.end {
		d.held = d.read(m)
		d.held.end = false
	}
	change()
	d.settle(m)
}

// foldOne folds or unfolds what was pressed. One looks at the screen then, so
// what is there stays, and not what was there before something else folded.
func (d *document) foldOne(m *model, b *doc.Block) {
	if d.held != nil {
		if row, shown := d.row(d.held); !shown || row != d.top {
			d.held = nil
		}
	}
	d.fold(m, func() { d.rows.Fold(b, !d.rows.Open(b)) })
}

// heading goes to the next heading, or with by below 0 to the one before.
func (d *document) heading(m *model, by int) {
	to := -1
	for _, h := range d.doc.Headings {
		row, shown := d.rows.RowOf(doc.Place{Key: h.Key})
		switch {
		case !shown:
		case by < 0 && row < d.top:
			to = row
		case by > 0 && row > max(d.top, d.rows.First()):
			d.scroll(m, row)
			return
		}
	}
	if to >= 0 {
		d.toRow(m, to)
	}
}
