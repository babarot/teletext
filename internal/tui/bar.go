package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/tui/draw"
)

const (
	// barTime is how long the scrollbar stays after the text moved.
	barTime = time.Second
	// fadeStep is how long each step of its way out takes, and fadeSteps how
	// many there are.
	fadeStep  = 33 * time.Millisecond
	fadeSteps = 10
)

// barPlace is the column of the scrollbar, also while nothing is seen there.
type barPlace struct{}

// bar is the scrollbar of the document on the screen. What is here is for the
// setting auto: with always and never it is there or not, whatever happens.
type bar struct {
	left  int  // the steps until it is gone, or 0 when it is
	moved bool // the text has, or the bar was pressed
	next  timer
	grip  draw.Grip
}

// bar is how the scrollbar stands now. The rows past the end count as well.
func (d *document) bar(m *model) draw.Bar {
	last := d.maxTop(m)
	if last == 0 {
		return draw.Bar{}
	}
	room := m.geometry().room
	return draw.Bar{Top: d.top, Room: room, Total: last + room}
}

// drawBar draws the scrollbar into its column, and makes that a place to press
// also when nothing is seen of it.
func (m *model) drawBar(v *draw.View) {
	g, b := m.geometry(), m.doc().bar(m)
	if m.settings.Scrollbar == "never" || !b.Shown() || m.w < 1 {
		return
	}
	x := m.w - barCells
	v.Places = append(v.Places, draw.Place{X: x, Y: g.above, W: barCells, H: g.room, Target: barPlace{}})
	left := m.bar.left
	if m.settings.Scrollbar == "always" {
		left = fadeSteps
	}
	if left == 0 {
		return
	}
	for y := range g.room {
		v.Lines[g.above+y] = m.pen.Over(v.Lines[g.above+y], x, b.Cell(y, &m.theme, 1-float64(left)/fadeSteps))
	}
}

// showBar has the scrollbar be there for a while, if the text moved or the bar
// was pressed.
func (m *model) showBar() tea.Cmd {
	switch m.settings.Scrollbar {
	case "never":
		m.bar.grip = draw.Grip{}
		fallthrough
	case "always":
		m.bar.left, m.bar.moved = 0, false
	}
	if !m.bar.moved {
		return nil
	}
	m.bar.moved = false
	m.bar.left = fadeSteps
	if m.bar.grip.Held() {
		m.bar.next.stop() // it is not to go away under the mouse
		return nil
	}
	return m.bar.next.after(barTime, m.fadeBar)
}

// fadeBar begins the way out of the scrollbar. Without the background there is
// nothing to fade into.
func (m *model) fadeBar() tea.Cmd {
	if !m.theme.BackKnown {
		m.bar.left = 0
		return nil
	}
	return m.bar.next.after(fadeStep, func() tea.Cmd {
		if m.bar.left--; m.bar.left <= 0 {
			m.bar.left = 0
			return nil
		}
		return m.fadeBar()
	})
}

// pressBar goes to where the scrollbar is pressed or dragged to. y is a row of
// the bar, or one past its ends.
func (m *model) pressBar(y int) {
	d := m.doc()
	if to := d.bar(m).Press(y, &m.bar.grip); to != d.top {
		d.scroll(m, to)
	}
	m.bar.moved = true
}

// dropBar lets the scrollbar go.
func (m *model) dropBar() {
	if m.bar.grip.Held() {
		m.bar.grip = draw.Grip{}
		m.bar.moved = true
	}
}
