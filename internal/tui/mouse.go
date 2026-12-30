package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/tui/popup"
)

// wheelRows is how far a step of the wheel scrolls.
const wheelRows = 3

// foldPlace is what folds and unfolds when it is pressed.
type foldPlace struct{ block *doc.Block }

// messagePlace is what the screen has to say. News of a release leads to the
// release notes.
type messagePlace struct {
	news string // what it says, or empty when it is something else
}

// press is a button of the mouse that is down.
type press struct {
	down   bool
	x, y   int
	ctrl   bool // the key is held too
	target any
}

// onMouse does what a press asks for once the button is up again at the same
// cell. One that moves meanwhile is the start of something else. The scrollbar
// follows at once, wherever the mouse goes until the button is up.
func (m *model) onMouse(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		m.dropMouse()
		if msg.Button != tea.MouseLeft {
			break
		}
		hit := m.hit(msg.X, msg.Y)
		m.leaveTree(hit.Target, msg.X)
		if _, ok := hit.Target.(edgePlace); ok {
			m.tree.held = true
			break
		}
		if _, ok := hit.Target.(barPlace); ok {
			m.pressBar(hit.Y)
			break
		}
		m.gripRow(msg.X, hit.Target)
		m.beginDrag(msg.X, msg.Y, hit.Target)
		m.press = press{down: true, x: msg.X, y: msg.Y, ctrl: msg.Mod.Contains(tea.ModCtrl), target: hit.Target}
	case tea.MouseMotionMsg:
		if m.tree.held {
			if msg.Button == tea.MouseNone {
				m.tree.held = false
				break
			}
			return m.dragEdge(msg.X)
		}
		if m.bar.grip.Held() {
			if msg.Button == tea.MouseNone { // the release was out of sight
				m.dropBar()
				break
			}
			m.pressBar(msg.Y - m.geometry().above)
			break
		}
		if m.tabs.grip.held {
			if msg.Button == tea.MouseNone {
				m.dropMouse()
				break
			}
			m.dragRow(msg.X)
			break
		}
		if msg.X != m.press.x || msg.Y != m.press.y {
			m.press = press{}
		}
		if msg.Button == tea.MouseNone {
			m.endDrag()
			break
		}
		m.moveDrag(msg.X, msg.Y)
	case tea.MouseReleaseMsg:
		m.dropBar()
		m.tree.held = false
		if m.tabs.grip.held {
			return m.letGoRow(msg.X, msg.Y)
		}
		p := m.press
		m.press = press{}
		m.moveDrag(msg.X, msg.Y)
		if m.selecting() {
			return m.letGo()
		}
		m.endDrag()
		if p.down && p.x == msg.X && p.y == msg.Y {
			m.unpick()
		}
		if p.down && p.target != nil && p.x == msg.X && p.y == msg.Y && m.hit(p.x, p.y).Target == p.target {
			return m.pressed(p)
		}
	}
	return nil
}

// letGoRow is for the button that is up again, after it was down on the row of tabs.
// The mouse may have gone to the next cell, if that is of the same tab.
func (m *model) letGoRow(x, y int) tea.Cmd {
	m.dragRow(x)
	went, p := m.tabs.grip.went, m.press
	m.dropMouse()
	if went || m.hit(x, y).Target != p.target {
		return nil
	}
	m.unpick()
	return m.pressed(p)
}

// pressed does what was pressed.
func (m *model) pressed(p press) tea.Cmd {
	switch t := p.target.(type) {
	case popup.At:
		return m.donePopup(m.over.box.Press(m.popupScreen(), t, p.x))
	case outside:
		m.closePopup()
	case menuPlace:
		return m.openPopup(menuPopup)
	case filesPlace:
		return m.pressFiles()
	case findPlace:
		return m.openPopup(filesPopup)
	case treePlace:
		return m.pressTree(t.id)
	case foldPlace:
		m.doc().foldOne(m, t.block)
	case linkPlace:
		if d := m.doc(); d.doc == t.of {
			return m.openLink(d, t.link, p.ctrl)
		}
	case messagePlace:
		m.message.clear()
		if t.news != "" {
			return m.openPopup(whatsNewPopup)
		}
	case tabPlace:
		return m.choose(t.of)
	case searchPlace:
		m.pressSearch(t.does)
	case lostPlace:
		return m.pressLost(t.does)
	case actionPlace:
		if do := m.actions[t.action]; do != nil {
			return do(m)
		}
	case arrowPlace:
		m.pageRow(t.by)
	}
	return nil
}

// onWheel scrolls, or on the row of tabs, moves that, either way. Sideways, or with
// shift, it moves code that is not wrapped.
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
	if m.over != nil {
		// To look for what is there would draw the whole screen for each step
		if m.over.box.Rect(m.popupScreen()).Has(e.X, e.Y) {
			m.over.box.Wheel(rows)
			return nil
		}
	} else if e.X < m.geometry().x {
		m.wheelTree(rows)
		return nil
	}
	if e.Y == 0 && e.X >= m.geometry().x && m.hasTabs() && m.w >= narrow {
		m.moveRow(rows*wheelCells + code*sideWheelCells)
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
