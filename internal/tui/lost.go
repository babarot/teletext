package tui

import (
	"errors"
	"image"
	"io/fs"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// lostTime is how long the box stays that tells that a file cannot be read any
	// more. A label takes its place.
	lostTime = 5 * time.Second
	// lostCells and lostRows are the size of it.
	lostCells, lostRows = 40, 6
)

// lost is what tells that the file of the document on the screen is gone, or
// cannot be read, while what was read of it is still there.
type lost struct {
	of   *document // or nil
	why  string
	box  bool // else the label
	over timer
}

// lostPlace is the box and the label. The box covers what is below it, and does
// nothing itself.
type lostPlace struct{ does lostPart }

type lostPart int

const (
	lostBox lostPart = iota
	lostLabel
	lostHide
	lostClose
)

// lostIt reports whether there is a document whose file cannot be read now.
func (d *document) lostIt() bool { return d.doc != nil && d.err != nil }

// showLost begins with the box when there is news to tell, and has nothing be
// told when there is none any more.
func (m *model) showLost() tea.Cmd {
	d := m.doc()
	if d.coming || !d.lostIt() {
		m.lost.of = nil
		m.lost.over.stop()
		return nil
	}
	if why := reason(d.err).Error(); m.lost.of != d || m.lost.why != why {
		m.lost.of, m.lost.why = d, why
		return m.openLost()
	}
	return nil
}

func (m *model) openLost() tea.Cmd {
	m.lost.box = true
	return m.lost.over.after(lostTime, func() tea.Cmd {
		m.lost.box = false
		return nil
	})
}

func (m *model) pressLost(what lostPart) tea.Cmd {
	switch what {
	case lostLabel:
		return m.openLost()
	case lostHide:
		m.lost.box = false
		m.lost.over.stop()
	case lostClose:
		return m.closeTab()
	case lostBox:
	}
	return nil
}

// drawLost draws the box over the text or, also where there is no room for that,
// the label above it.
func (m *model) drawLost(v *draw.View) {
	if m.lost.of != m.doc() {
		return
	}
	part, x, y := m.lostLabel(), 0, 0
	g := m.geometry()
	if m.lost.box && g.room >= lostRows && g.w >= lostCells+2 {
		part = m.lostBox()
		if x, y = m.w-lostCells-3, g.above; m.w < narrow {
			x, y = m.w-lostCells-1, m.h-g.below-lostRows
		}
	} else {
		x, y = max(m.w-part.Lines[0].Width()-2, g.x), g.above-1
	}
	for i, l := range part.Lines {
		if y+i < m.h {
			v.Lines[y+i] = m.pen.Over(v.Lines[y+i], x, l)
		}
	}
	v.Cover(image.Rect(x, y, m.w, y+len(part.Lines)))
	for _, p := range part.Places.Move(x, y) {
		if p.W = min(p.W, m.w-p.X); p.W > 0 && p.Y < m.h {
			v.Places = append(v.Places, p)
		}
	}
}

func (m *model) lostLabel() draw.View {
	says := text.Const("Unreadable")
	if m.doc().gone() {
		says = text.Const("Deleted")
	}
	l, at := m.pen.Labels(draw.Button(says, m.theme.Alarm, lostPlace{lostLabel}))
	return draw.View{Lines: []draw.Line{l}, Places: at}
}

func (m *model) lostBox() draw.View {
	t, inside := &m.theme, lostCells-2
	red := t.RGB(t.Error)
	ground := theme.Mix(t.RGB(t.Popup.Ground), red, 0.06)
	says, more := text.Const("File deleted"), text.Const("Showing the last version read")
	if !m.doc().gone() {
		says, more = text.Const("Cannot read the file"), text.Clean(m.lost.why).Line()
	}
	var places draw.Places
	line := func(y int, labels ...draw.Label) draw.Line {
		l, at := m.pen.Labels(labels...)
		places = append(places, at.Move(1, 1+y)...)
		return l
	}
	pad := draw.Label{Text: text.Const(" ").Repeat(5), Ground: ground}
	hide := line(0, draw.Label{Text: text.Const(" × "), Ink: t.Muted, Ground: ground, Target: lostPlace{lostHide}})
	places = places.Move(inside-hide.Width(), 0)
	head := m.pen.Line(
		draw.Run{Text: text.Const(" "), Ground: ground},
		draw.Run{Text: text.Const(" ! "), Ink: t.Alarm.Text, Ground: t.Alarm.Ground, Bold: true},
		draw.Run{Text: text.Concat(text.Const(" "), says), Ink: t.Popup.Text, Ground: ground, Bold: true},
	)
	rest := draw.Join(m.pen.Line(pad.Run), m.pen.Line(draw.Run{Text: more, Ink: theme.Mix(ground, t.RGB(t.Popup.Text), 0.7), Ground: ground}))
	lines := []draw.Line{
		draw.Join(m.pen.Fit(head, inside-hide.Width(), ground), hide),
		m.pen.Fit(rest, min(rest.Width(), inside-1), ground), {}, {},
	}
	if len(m.docs) > 1 {
		lines[3] = line(3, pad, draw.Button(text.Const("Close tab"), t.Button, lostPlace{lostClose}))
	}
	box, _ := m.pen.Frame(draw.Frame{Edge: draw.Style{Ink: theme.Mix(t.Back, red, 0.75), Ground: ground}}, lostCells, lostRows, lines)
	all := draw.Place{W: lostCells, H: lostRows, Target: lostPlace{lostBox}}
	return draw.View{Lines: box, Places: append(draw.Places{all}, places...)}
}

// marked reports whether there is something new to read when the tab is chosen.
// A version that could not be read is none.
func (m *model) marked(d *document) bool {
	return d != m.shown && (d.due() && d.there.Stamp != d.failed || d.fresh && d.doc == nil && d.err == nil)
}

// reason is err without the path, which is that of the document.
func reason(err error) error {
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		return e.Err
	}
	return err
}
