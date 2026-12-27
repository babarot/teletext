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
// cell. One that moves meanwhile is the start of something else. The scrollbar
// follows at once, wherever the mouse goes until the button is up.
func (m *model) onMouse(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		m.press = press{}
		m.dropBar()
		if msg.Button != tea.MouseLeft {
			break
		}
		hit := m.screen().Places.At(msg.X, msg.Y)
		if _, ok := hit.Target.(barPlace); ok {
			m.pressBar(hit.Y)
			break
		}
		m.press = press{down: true, x: msg.X, y: msg.Y, target: hit.Target}
	case tea.MouseMotionMsg:
		if m.bar.grip.Held() {
			if msg.Button == tea.MouseNone { // the release was out of sight
				m.dropBar()
				break
			}
			m.pressBar(msg.Y - m.geometry().above)
			break
		}
		if msg.X != m.press.x || msg.Y != m.press.y {
			m.press = press{}
		}
	case tea.MouseReleaseMsg:
		m.dropBar()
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
	case tabPlace:
		return m.choose(t.of)
	case lostPlace:
		return m.pressLost(t.does)
	case arrowPlace:
		m.moveRow(t.by)
	}
	return nil
}

// onWheel scrolls, or on the row of tabs, moves that. Sideways, or with shift, it
// moves code that is not wrapped.
func (m *model) onWheel(e tea.Mouse) tea.Cmd {
	d := m.doc()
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
	if rows != 0 && e.Y == 0 && e.X >= m.geometry().x && m.hasTabs() {
		m.moveRow(rows)
		return nil
	}
	if d.rows == nil || d.coming {
		return nil
	}
	if code != 0 && !m.settings.Code.Wrap {
		return m.moveCode(d, code)
	}
	if rows != 0 {
		d.scroll(m, d.top+rows*wheelRows)
	}
	return nil
}
