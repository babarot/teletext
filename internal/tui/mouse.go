package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
)

// wheelRows is how far a step of the wheel scrolls.
const wheelRows = 3

// foldPlace is what folds and unfolds when it is pressed.
type foldPlace struct{ block *doc.Block }

// messagePlace is what the screen has to say.
type messagePlace struct{}

// press is a button of the mouse that is down.
type press struct {
	down   bool
	x, y   int
	target any
}

// onMouse does what a press asks for once the button is up again at the same
// cell. One that moves meanwhile is the start of something else.
func (m *model) onMouse(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		m.press = press{}
		if msg.Button == tea.MouseLeft {
			m.press = press{down: true, x: msg.X, y: msg.Y, target: m.screen().Places.At(msg.X, msg.Y).Target}
		}
	case tea.MouseMotionMsg:
		if msg.X != m.press.x || msg.Y != m.press.y {
			m.press = press{}
		}
	case tea.MouseReleaseMsg:
		p := m.press
		m.press = press{}
		if p.down && p.target != nil && p.x == msg.X && p.y == msg.Y && m.screen().Places.At(p.x, p.y).Target == p.target {
			return m.pressed(p.target)
		}
	}
	return nil
}

func (m *model) pressed(target any) tea.Cmd {
	switch t := target.(type) {
	case foldPlace:
		m.doc().foldOne(m, t.block)
	case messagePlace:
		m.message.clear()
	}
	return nil
}

// onWheel scrolls. Sideways, or with shift, it moves code that is not wrapped.
func (m *model) onWheel(e tea.Mouse) tea.Cmd {
	d := m.doc()
	if d.rows == nil {
		return nil
	}
	rows, code := 0, 0
	switch e.Button {
	case tea.MouseWheelUp:
		rows = -1
	case tea.MouseWheelDown:
		rows = 1
	case tea.MouseWheelLeft:
		code = -1
	case tea.MouseWheelRight:
		code = 1
	}
	if e.Mod.Contains(tea.ModShift) && rows != 0 {
		rows, code = 0, rows
	}
	if code != 0 && !m.settings.Code.Wrap {
		return m.moveCode(d, code)
	}
	if rows != 0 {
		d.scroll(m, d.top+rows*wheelRows)
	}
	return nil
}
