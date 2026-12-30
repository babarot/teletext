package tui

import (
	"errors"
	"image"
	"image/color"
	"io/fs"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/popup"
)

const (
	// narrow is the width below which a screen has none to spare.
	narrow = popup.Narrow
	// minText is the narrowest that text is laid out. On a screen that has
	// less, it is cut.
	minText = 10
	// barCells are kept free at the right, for the scrollbar.
	barCells = 1
	// leadRows are blank before a document, on a screen of at least leadHeight.
	leadRows, leadHeight = 2, 10
)

// geometry is where the parts of the screen are.
type geometry struct {
	x, w  int // the columns of the document, with its tabs and the scrollbar
	above int // rows before the text, with that of the tabs
	room  int // rows of the text
	below int // rows after it, the first of them that of a search and the last those of the buttons
	// buttons is how many rows those are, or 0.
	buttons int
	margin  int // cells kept free on each side of it
}

func (m *model) geometry() geometry {
	g := geometry{w: m.w, above: 1, margin: 4}
	if side := m.side(); side > 0 {
		g.x = side + 1
		g.w -= g.x
	}
	if m.w < narrow {
		g.margin = 2
	}
	if m.hasTabs() {
		g.above++
	}
	if m.search != nil {
		g.below++
	}
	// The line of a search is always there, as one has to see what one types. The
	// buttons are, when they leave enough of the text beside it
	if m.w < narrow && m.h-g.above-g.below-buttonRows >= leastText {
		g.buttons = buttonRows
		g.below += buttonRows
	}
	g.room = max(m.h-g.above-g.below, 0)
	if g.below == 0 && m.pictures.look.Load().protocol == tea.ImageProtocolSixel {
		g.room = max(g.room-1, 0) // no image is drawn on the last row
	}
	return g
}

// lead is how many blank rows are before the text of a document. They scroll away
// with it. A screen that is narrow or low has none to spare.
func (m *model) lead() int {
	if !m.settings.StartSpace || m.w < narrow || m.h < leadHeight {
		return 0
	}
	return leadRows
}

// textWidth is how many cells a row of text has.
func (m *model) textWidth() int {
	g := m.geometry()
	w := g.w - 2*g.margin
	if most := m.settings.Text.Width; most != config.FullWidth {
		w = min(w, most)
	}
	return max(w, minText)
}

// left is where text of a width starts. It makes room for the settings.
func (m *model) left(width int) int {
	g := m.geometry()
	if m.settings.Text.Align == "left" || m.trying() && m.w >= narrow {
		return g.x + g.margin
	}
	return g.x + max(g.margin, (g.w-width)/2)
}

// screen draws the screen as it is now, and changes nothing.
func (m *model) screen() draw.View {
	if m.terminal.waits {
		return m.blank(nil)
	}
	v := m.blank(m.theme.Page.Ground)
	m.drawUnderline(&v)
	if m.doc().coming {
		m.drawComing(&v)
	} else {
		m.drawText(&v)
		m.drawBar(&v)
		m.drawLost(&v)
	}
	m.drawTabs(&v)
	m.drawSearch(&v)
	m.drawButtons(&v)
	m.drawSide(&v)
	if m.over != nil {
		m.over.box.Draw(m.popupScreen(), &v)
	}
	m.drawMessage(&v)
	return v
}

// blank is a screen without anything on it.
func (m *model) blank(ground color.Color) draw.View {
	v := draw.View{Lines: make([]draw.Line, m.h)}
	for y := range v.Lines {
		v.Lines[y] = draw.Blank(m.w, ground)
	}
	return v
}

// drawText draws the rows of the document that are on the screen, or why there
// are none.
func (m *model) drawText(v *draw.View) {
	ground, g, d := m.theme.Page.Ground, m.geometry(), m.doc()
	switch {
	case !d.had() && d.err != nil:
		w := m.textWidth()
		for i, l := range m.pen.WrapWords(WhyNot(d.src.Name, d.err), w) {
			if m.lead()+i < g.room {
				m.put(v, g.above+m.lead()+i, m.left(w), m.pen.Line(draw.Run{Text: l, Ink: m.theme.Error, Ground: ground}))
			}
		}
	case d.rows != nil:
		x, p, on := m.left(d.plan.width), m.painter(), map[layout.Ref]bool{}
		p.found, p.of, p.on = m.matches(), d, d.focus.on
		p.chosen = d.pick.In(d.rows)
		for i, r := range d.rows.Rows(d.top, d.top+g.room) {
			l := p.row(r)
			m.put(v, g.above+i, x, l)
			m.drawMark(v, d, r, g.above+i)
			m.place(v, d, r, x, g.above+i, on)
			if r.Fold != layout.NoFold {
				v.Places = append(v.Places, draw.Place{X: x, Y: g.above + i, W: l.Width(), H: 1, Target: foldPlace{r.Block}})
			}
			m.placeLinks(v, d, r, x, g.above+i)
		}
	}
}

// placeLinks has the links of a row, which is y, be there to be pressed.
func (m *model) placeLinks(v *draw.View, d *document, r layout.Row, x, y int) {
	n := len(v.Places)
	for _, s := range r.Segs {
		w := m.pen.Width(s.Text)
		if s.Link >= 0 {
			at := linkPlace{d.doc, s.Link}
			if last := len(v.Places) - 1; last >= n && v.Places[last].Target == at && v.Places[last].X+v.Places[last].W == x {
				v.Places[last].W += w
			} else if x < m.w-barCells {
				v.Places = append(v.Places, draw.Place{X: x, Y: y, W: w, H: 1, Target: at})
			}
		}
		x += w
	}
}

// put has l be row y, from column x on.
func (m *model) put(v *draw.View, y, x int, l draw.Line) {
	ground := m.theme.Page.Ground
	l = m.pen.Fit(l, min(l.Width(), max(m.w-barCells-x, 0)), ground)
	v.Lines[y] = m.pen.Fit(draw.Join(draw.Blank(min(x, m.w), ground), l), m.w, ground)
}

// drawMessage lays what there is to say over the last row above the search and the
// buttons, or on a sheet, which is where they are.
func (m *model) drawMessage(v *draw.View) {
	says, wrong := m.message.line()
	if d := m.doc(); says.String() == "" && d.unsure && !d.coming {
		says = text.Const("Showing the last version read, waiting for the file")
	}
	if says.String() == "" {
		says = m.waiting()
	}
	g := m.geometry()
	y := m.h - 1 - g.below
	if m.over != nil && m.w < narrow {
		y = m.h - 1
	}
	if says.String() == "" || y < 0 {
		return
	}
	run := draw.Run{Text: text.Concat(text.Const(" "), says, text.Const(" ")), Ink: m.theme.Button.Text, Ground: m.theme.Button.Ground}
	if wrong {
		run.Ink = m.theme.Error
	}
	l := m.pen.Line(run)
	l = m.pen.Fit(l, min(l.Width(), g.w), run.Ground)
	x := min(max(m.left(m.textWidth())-1, g.x), m.w-l.Width())
	if m.w < narrow {
		x = 0
	}
	v.Lines[y] = m.pen.Over(v.Lines[y], x, l)
	var is messagePlace
	if m.message.tellsNews() {
		is.news = says.String()
	}
	v.Places = append(v.Places, draw.Place{X: x, Y: y, W: l.Width(), H: 1, Target: is})
	v.Cover(image.Rect(x, y, x+l.Width(), y+1))
}

// WhyNot tells why a document cannot be shown.
func WhyNot(name text.Line, err error) text.Line {
	if errors.Is(err, fs.ErrNotExist) {
		return text.Concat(text.Const("File not found: "), name)
	}
	return text.Concat(text.Const("Cannot read "), name, text.Const(": "), text.Clean(reason(err).Error()).Line())
}
