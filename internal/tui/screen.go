package tui

import (
	"errors"
	"io/fs"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
)

const (
	// narrow is the width below which a screen has none to spare.
	narrow = 72
	// minText is the narrowest that text is laid out. On a screen that has
	// less, it is cut.
	minText = 10
	// barCells are kept free at the right, for the scrollbar.
	barCells = 1
)

// geometry is where the parts of the screen are.
type geometry struct {
	above  int // rows before the text
	room   int // rows of the text
	margin int // cells kept free on each side of it
}

func (m *model) geometry() geometry {
	g := geometry{above: 1, margin: 4}
	if m.w < narrow {
		g.margin = 2
	}
	g.room = max(m.h-g.above, 0)
	return g
}

// textWidth is how many cells a row of text has.
func (m *model) textWidth() int {
	w := m.w - 2*m.geometry().margin
	if most := m.settings.Text.Width; most != config.FullWidth {
		w = min(w, most)
	}
	return max(w, minText)
}

// left is where text of a width starts.
func (m *model) left(width int) int {
	g := m.geometry()
	if m.settings.Text.Align == "left" {
		return g.margin
	}
	return max(g.margin, (m.w-width)/2)
}

// screen draws the screen as it is now, and changes nothing.
func (m *model) screen() draw.View {
	v := draw.View{Lines: make([]draw.Line, m.h)}
	if m.terminal.waits {
		for y := range v.Lines {
			v.Lines[y] = draw.Blank(m.w, nil)
		}
		return v
	}
	ground, g := m.theme.Page.Ground, m.geometry()
	for y := range v.Lines {
		v.Lines[y] = draw.Blank(m.w, ground)
	}
	d := m.doc()
	put := func(y, x int, l draw.Line) {
		l = m.pen.Fit(l, min(l.Width(), max(m.w-barCells-x, 0)), ground)
		v.Lines[y] = m.pen.Fit(draw.Join(draw.Blank(min(x, m.w), ground), l), m.w, ground)
	}
	switch {
	case d.doc == nil && d.err != nil:
		w := m.textWidth()
		for i, l := range m.pen.WrapWords(WhyNot(d.src.Name, d.err), w) {
			if i < g.room {
				put(g.above+i, m.left(w), m.pen.Line(draw.Run{Text: l, Ink: m.theme.Error, Ground: ground}))
			}
		}
	case d.rows == nil && m.slow && g.room > 0:
		put(g.above, m.left(m.textWidth()), m.pen.Line(draw.Run{Text: text.Const("Loading…"), Ink: m.theme.Muted, Ground: ground}))
	case d.rows != nil:
		x, p := m.left(d.plan.width), m.painter()
		for i, r := range d.rows.Rows(d.top, d.top+g.room) {
			l := p.row(r)
			put(g.above+i, x, l)
			if r.Fold != layout.NoFold {
				v.Places = append(v.Places, draw.Place{X: x, Y: g.above + i, W: l.Width(), H: 1, Target: foldPlace{r.Block}})
			}
		}
	}
	m.drawBar(&v)
	m.drawMessage(&v)
	return v
}

// drawMessage lays what there is to say over the last row.
func (m *model) drawMessage(v *draw.View) {
	says, wrong := m.message.line()
	if says.String() == "" || m.h == 0 {
		return
	}
	run := draw.Run{Text: text.Concat(text.Const(" "), says, text.Const(" ")), Ink: m.theme.Button.Text, Ground: m.theme.Button.Ground}
	if wrong {
		run.Ink = m.theme.Error
	}
	l, y := m.pen.Line(run), m.h-1
	l = m.pen.Fit(l, min(l.Width(), m.w), run.Ground)
	x := min(max(m.left(m.textWidth())-1, 0), m.w-l.Width())
	v.Lines[y] = m.pen.Over(v.Lines[y], x, l)
	v.Places = append(v.Places, draw.Place{X: x, Y: y, W: l.Width(), H: 1, Target: messagePlace{}})
}

// WhyNot tells why a document cannot be shown.
func WhyNot(name text.Line, err error) text.Line {
	if errors.Is(err, fs.ErrNotExist) {
		return text.Concat(text.Const("File not found: "), name)
	}
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		err = e.Err // the path is that of the name
	}
	return text.Concat(text.Const("Cannot read "), name, text.Const(": "), text.Clean(err.Error()).Line())
}
