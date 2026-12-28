package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/pick"
)

// edgeTime is how long a drag that waits at an edge of the text takes for a row. A
// terminal tells of the mouse only when it comes to another cell, so the text would
// stop there otherwise.
const edgeTime = 50 * time.Millisecond

// dragging is the left button held down on the text of a document.
type dragging struct {
	of   *document // nil while it is not
	from pick.Choice
	went bool // to another cell, and so it is no press
	x, y int  // where the mouse is
	edge timer
	// halted has the text stay at an edge until the mouse moves.
	halted bool
}

// selecting reports whether text is being chosen. Nothing may take the document
// off the screen then.
func (m *model) selecting() bool { return m.drag.of != nil && m.drag.went }

// beginDrag is for a press. Nothing is chosen until the mouse moves.
func (m *model) beginDrag(x, y int, on any) {
	m.endDrag()
	d, g := m.doc(), m.geometry()
	if m.over != nil || m.w < narrow || d.rows == nil || d.coming || m.terminal.waits ||
		x < g.x || x >= m.w-barCells || y < g.above || y >= g.above+g.room {
		return
	}
	switch on.(type) {
	case nil, linkPlace, foldPlace:
		m.drag.of, m.drag.x, m.drag.y = d, x, y
		m.drag.from = pick.From(m.charAt(d))
	}
}

// charAt is the character under the mouse, or where it is above or below the text,
// that on the row there which is the nearest.
func (m *model) charAt(d *document) layout.Char {
	g := m.geometry()
	row := d.top + min(max(m.drag.y-g.above, 0), max(g.room-1, 0))
	return d.rows.CharAt(row, m.drag.x-m.left(d.plan.width))
}

func (m *model) moveDrag(x, y int) {
	if m.drag.of != nil && (x != m.drag.x || y != m.drag.y) {
		m.drag.x, m.drag.y, m.drag.went, m.drag.halted = x, y, true, false
	}
}

// endDrag has the mouse choose no more. What is chosen stays.
func (m *model) endDrag() {
	m.drag.edge.stop()
	m.drag.of, m.drag.from, m.drag.went = nil, pick.Choice{}, false
}

// haltDrag is for a terminal that lost the focus. The button may go up where nobody
// tells of it, and the text would go on to its end.
func (m *model) haltDrag() {
	m.drag.edge.stop()
	m.drag.halted = true
}

// letGo is for the button that is up again.
func (m *model) letGo() tea.Cmd {
	d := m.drag.of
	m.chooseTo(d)
	m.endDrag()
	return m.copyChosen(d)
}

// chooseTo has all from where the drag began to the mouse be chosen.
func (m *model) chooseTo(d *document) { d.pick = m.drag.from.To(d.rows, m.charAt(d)) }

// unpick has nothing be chosen.
func (m *model) unpick() {
	m.endDrag()
	d := m.doc()
	d.pick = pick.Choice{}
	if d.before != nil {
		d.before.pick = d.pick
	}
}

// movePick has what is chosen be in the next version of a document. The mouse goes
// on only when both ends are still there: it would choose what came to be below it.
func (m *model) movePick(d *document, v *version, rows *layout.Layout) {
	var ok, ok2 bool
	d.pick, ok = d.pick.Moved(d.doc, v.moves, rows)
	if m.drag.of != d {
		return
	}
	m.drag.from, ok2 = m.drag.from.Moved(d.doc, v.moves, rows)
	if !ok2 || m.selecting() && !ok {
		m.unpick()
	}
}

// setDrag is called after everything. Whatever moved the rows, the mouse is where
// it was, and what is chosen goes up to that.
func (m *model) setDrag() tea.Cmd {
	if m.w < narrow {
		m.unpick() // nothing could be done with it
		return nil
	}
	if !m.selecting() {
		return nil
	}
	m.chooseTo(m.drag.of)
	if m.atEdge() == 0 {
		m.drag.edge.stop()
	} else if !m.drag.edge.runs() && !m.drag.halted {
		return m.scrollEdge()
	}
	return nil
}

// atEdge is which way the text goes while the mouse is held at an edge of it.
func (m *model) atEdge() int {
	d, g := m.drag.of, m.geometry()
	switch y := m.drag.y; {
	case y < g.above && d.top > 0:
		return -1
	case (y >= g.above+g.room || y >= m.h-1) && d.top+g.room < d.rows.Len() && d.top < d.maxTop(m):
		return 1
	}
	return 0
}

func (m *model) scrollEdge() tea.Cmd {
	by := m.atEdge()
	if by == 0 {
		return nil
	}
	d := m.drag.of
	d.scroll(m, d.top+by)
	m.chooseTo(d)
	return m.drag.edge.after(edgeTime, m.scrollEdge)
}

// copyChosen copies what is chosen of the document on the screen.
func (m *model) copyChosen(d *document) tea.Cmd {
	if m.w < narrow {
		return nil
	}
	is := d.pick.Take(d.rows)
	switch {
	case is.Long:
		return m.say(text.Concat(text.Const("Not copied, the selection is over "), text.Int(pick.Most/1000), text.Const(" KB")))
	case strings.TrimSpace(is.Text) == "":
		return m.say(text.Const("Nothing selected (drag to select)"))
	}
	says := text.Concat(text.Const("Copied "), text.Int(is.Count), text.Const(" characters"))
	if is.Count == 1 {
		says = text.Const("Copied 1 character")
	}
	if is.Hidden > 0 {
		ones := text.Const(" hidden ones")
		if is.Hidden == 1 {
			ones = text.Const(" hidden one")
		}
		says = text.Concat(says, text.Const(", left out "), text.Int(is.Hidden), ones)
	}
	return m.copy(is.Text, says)
}
