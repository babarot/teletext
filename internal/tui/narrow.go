package tui

import (
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
)

const (
	// buttonRows is how high the buttons at the bottom of a narrow screen are, and
	// leastText how many rows of the text they have to leave.
	buttonRows, leastText = 3, 3
	// buttonGap is what there is at least between the names of two buttons.
	buttonGap = 2
)

// actionPlace does what a key does when it is pressed.
type actionPlace struct{ action keymap.Action }

// drawTitle draws the first row of a narrow screen, in the place of the tabs: the
// document on the screen, the way to those beside it, and which of all it is.
func (m *model) drawTitle(v *draw.View) {
	t, d := &m.theme, m.shown
	page := t.Page.Ground
	number := text.Concat(text.Int(m.tabAt()+1), text.Const("/"), text.Int(len(m.docs)))
	arrow := func(says text.Line, does keymap.Action) draw.Label {
		if len(m.docs) == 1 {
			return draw.Label{Text: says, Ink: t.Faint, Ground: page}
		}
		return draw.Label{Text: says, Ink: t.Accent, Ground: page, Bold: true, Target: actionPlace{does}}
	}
	const arrows, least = 6, 4 // cells of both, and of a name that is worth to be read
	cells := m.pen.Width(number)
	room := m.w - 2*cells - 14
	numbered := room >= least
	if !numbered {
		room = m.w - arrows
	}
	name := draw.Label{Text: beginning(m.pen, d.tab.whole, max(room, 1)), Ink: t.Page.Text, Ground: page, Bold: true, Target: filesPlace{}}
	if d.err != nil {
		name.Ink, name.Strike = t.Error, d.gone()
	}
	labels := []draw.Label{arrow(text.Const(" ‹ "), keymap.PrevTab), name, arrow(text.Const(" › "), keymap.NextTab)}
	if room < 1 {
		labels = labels[1:2]
	}
	l, at := m.pen.Labels(labels...)
	from := max((m.w-m.pen.Width(name.Text)-arrows+2)/2, 0)
	if room < 1 {
		from = 0
	}
	l, at = draw.Join(draw.Blank(from, page), l), at.Move(from, 0)
	if numbered {
		mark := draw.Label{Text: text.Const("  "), Ground: page, Target: filesPlace{}}
		for _, o := range m.docs {
			if m.marked(o) {
				mark.Text, mark.Ink = text.Const("● "), t.Changed
			}
		}
		n, more := m.pen.Labels(mark, draw.Label{Text: number, Ink: t.Muted, Ground: page, Target: filesPlace{}})
		x := m.w - 1 - n.Width()
		l, at = draw.Join(m.pen.Fit(l, x, page), n), append(at, more.Move(x, 0)...)
	}
	v.Lines[0] = m.pen.Fit(l, m.w, page)
	m.addPlaces(v, at)
}

// addPlaces adds as much of some places as is on the screen.
func (m *model) addPlaces(v *draw.View, places draw.Places) {
	for _, p := range places {
		if p.W = min(p.W, m.w-p.X); p.W > 0 {
			v.Places = append(v.Places, p)
		}
	}
}

// button is one of those at the bottom of a narrow screen.
type button struct {
	name   text.Line
	target any
	cells  int
}

// buttons are those that do something and that there is room for. The way to all
// commands is one of them on any screen.
func (m *model) buttons() []button {
	var out []button
	used := 0
	for _, b := range []struct {
		name text.Line
		does keymap.Action
	}{
		{text.Const("‹"), keymap.PrevTab}, {text.Const("≡ Files"), keymap.FindFile}, {text.Const("Outline"), keymap.Outline},
		{text.Const("Search"), keymap.Search}, {text.Const("⋯"), keymap.Commands}, {text.Const("›"), keymap.NextTab},
	} {
		if m.actions[b.does] == nil {
			continue
		}
		is := button{b.name, actionPlace{b.does}, m.pen.Width(b.name)}
		if b.does == keymap.FindFile {
			is.target = filesPlace{}
		}
		out = append(out, is)
		used += is.cells + buttonGap
	}
	drop := []keymap.Action{keymap.Search, keymap.Outline, keymap.FindFile, keymap.PrevTab, keymap.NextTab}
	for _, a := range drop {
		if used <= m.w {
			break
		}
		for i, b := range out {
			if b.target == (actionPlace{a}) || a == keymap.FindFile && b.target == (filesPlace{}) {
				used -= b.cells + buttonGap
				out = append(out[:i:i], out[i+1:]...)
				break
			}
		}
	}
	return out
}

// drawButtons draws what a finger can press below the text of a narrow screen. A
// sheet is in their place.
func (m *model) drawButtons(v *draw.View) {
	g := m.geometry()
	if g.buttons == 0 || m.over != nil {
		return
	}
	fill, all := m.theme.Button, m.buttons()
	rest := m.w
	for _, b := range all {
		rest -= b.cells
	}
	var l draw.Line
	y := m.h - g.buttons
	for i, b := range all {
		// They share what is left, and the last ones get what cannot be shared
		more := rest / (len(all) - i)
		rest -= more
		ink := fill.Text
		if a, ok := b.target.(actionPlace); ok && len(m.docs) == 1 && (a.action == keymap.PrevTab || a.action == keymap.NextTab) {
			ink = m.theme.Faint
		}
		name := m.pen.Line(draw.Run{Text: b.name, Ink: ink, Ground: fill.Ground, Bold: true})
		m.addPlaces(v, draw.Places{{X: l.Width(), Y: y, W: b.cells + more, H: g.buttons, Target: b.target}})
		l = draw.Join(l, draw.Blank(max(more/2, 0), fill.Ground), name, draw.Blank(max(more-more/2, 0), fill.Ground))
	}
	for i := range g.buttons {
		v.Lines[y+i] = draw.Blank(m.w, fill.Ground)
	}
	v.Lines[y+g.buttons/2] = m.pen.Fit(l, m.w, fill.Ground)
}
