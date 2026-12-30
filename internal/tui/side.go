package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/popup"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// sideCells is the width of the column at first, and sideLeast the least it
	// can be dragged to.
	sideCells, sideLeast = 30, 18
	// sideTop is how many rows it has before those of the tree.
	sideTop = 2
)

// side is the tree as a column at the left of the text, without its edge.
type side struct {
	w     int  // as it was dragged to; the screen may have less
	held  bool // the edge is dragged
	focus bool // the keys are for the tree
	list  popup.Choice
}

// What can be pressed in the column: a row, the way to the list, the edge, and
// where nothing is.
type (
	treePlace struct{ id treeID }
	findPlace struct{}
	edgePlace struct{}
	sidePlace struct{}
)

// side is the width of the column, or 0 when there is none.
func (m *model) side() int {
	if m.settings.Files.View != "sidebar" || m.w < narrow {
		return 0
	}
	return min(max(m.tree.w, sideLeast), m.w/2)
}

// sideRoom is how many rows of the tree there are in the column. The last one
// tells how many more there are.
func (m *model) sideRoom() int {
	room := max(m.h-sideTop, 0)
	if len(m.tree.rows) > room {
		room = max(room-1, 0)
	}
	return room
}

// dragEdge has the edge of the column be at column x.
func (m *model) dragEdge(x int) tea.Cmd {
	m.doc().keepPlace(m, func() { m.tree.w = min(max(x, sideLeast), max(m.w/2, sideLeast)) })
	return m.doc().layOut(m)
}

// goTree has the keys be for the tree, or for the text again. Without the column
// it shows the tree.
func (m *model) goTree() tea.Cmd {
	if m.side() == 0 {
		return m.openPopup(treePopup)
	}
	m.tree.focus = !m.tree.focus
	if m.tree.focus {
		return m.listAgain()
	}
	return nil
}

// showTree is for the popup.
func (m *model) showTree() tea.Cmd {
	m.reveal()
	return m.listAgain()
}

// keyTree does what a key does in the column, and reports whether that is
// anything. The others do what they always do.
func (m *model) keyTree(a keymap.Action, name string) (tea.Cmd, bool) {
	t := &m.tree
	rows := &treeList{m: m}
	at := t.list.Row()
	if open, ok := sideways(a, name); ok {
		if at < 0 {
			return nil, true
		}
		return m.foldTree(t.rows[at], open, &t.list), true
	}
	switch a {
	case keymap.Down, keymap.Up:
		t.want = ""
		by := 1
		if a == keymap.Up {
			by = -1
		}
		t.list.Move(rows, by)
	case keymap.Open:
		if at >= 0 {
			return m.useTree(t.rows[at]), true
		}
	case keymap.Escape, keymap.FileTree:
		t.focus = false
	default:
		return nil, false
	}
	return nil, true
}

func (m *model) pressTree(id treeID) tea.Cmd {
	t := &m.tree
	t.focus = true
	t.list.Choose(id)
	t.list.Keep(&treeList{m: m}, m.sideRoom())
	if at := t.list.Row(); at >= 0 && t.rows[at].treeID == id {
		return m.useTree(t.rows[at])
	}
	return nil
}

// leaveTree has the keys be for the text again when that is pressed, and for the
// tree when the column is.
func (m *model) leaveTree(target any, x int) {
	if side := m.geometry().x; side > 0 && m.over == nil {
		_, edge := target.(edgePlace)
		if x >= side {
			m.tree.focus = false
		} else if !edge {
			m.tree.focus = true
		}
	}
}

// wheelTree scrolls the column, and leaves what is chosen.
func (m *model) wheelTree(rows int) {
	t := &m.tree
	if rows != 0 {
		t.want = ""
		t.list.Sight.Move(len(t.rows), m.sideRoom(), t.list.Sight.Top+rows*wheelRows)
	}
}

// drawSide draws the column.
func (m *model) drawSide(v *draw.View) {
	w := m.side()
	if w == 0 {
		return
	}
	t := &m.theme
	ground := theme.Mix(t.Back, t.RGB(t.Page.Text), 0.025)
	fill := theme.Fill{Ground: ground, Text: t.Page.Text}
	edge := draw.Style{Ink: t.Faint, Ground: t.Page.Ground}
	if m.tree.held {
		edge.Ink = t.Accent
	}
	bar := m.pen.Line(draw.Run{Text: text.Const("│"), Style: edge})
	v.Places = append(v.Places, draw.Place{W: w, H: m.h, Target: sidePlace{}}, draw.Place{X: w, W: 1, H: m.h, Target: edgePlace{}})
	put := func(y int, l draw.Line) {
		if y < m.h {
			v.Lines[y] = m.pen.Over(v.Lines[y], 0, draw.Join(m.pen.Fit(l, w, ground), bar))
		}
	}
	for y := range m.h {
		put(y, draw.Line{})
	}

	var find draw.Line
	if key := m.keyOf(keymap.FileList); key != "" && m.h > 0 {
		var at draw.Places
		find, at = m.pen.Labels(draw.Label{Text: text.Concat(text.Name(key), text.Const(" find ")), Ink: t.Muted, Ground: ground, Target: findPlace{}})
		v.Places = append(v.Places, at.Move(w-find.Width(), 0)...)
	}
	name := m.pen.Line(draw.Run{Text: text.Concat(text.Const(" "), m.rootName()), Ink: fill.Text, Ground: ground, Bold: true})
	put(0, draw.Join(m.pen.Fit(name, w-find.Width(), ground), find))

	rows, room, top := m.tree.rows, m.sideRoom(), m.tree.list.Sight.Top
	for i := top; i < min(top+room, len(rows)); i++ {
		r, on := rows[i], fill
		if m.tree.focus && i == m.tree.list.Row() || !m.tree.focus && r.doc == m.shown {
			on = t.Selected
		}
		y := sideTop + i - top
		if r.kind != treeNote {
			v.Places = append(v.Places, draw.Place{Y: y, W: w, H: 1, Target: treePlace{r.treeID}})
		}
		put(y, m.drawTreeRow(r, w, on))
	}
	if more := len(rows) - top - room; more > 0 && m.h > sideTop {
		put(m.h-1, m.pen.Line(draw.Run{Text: text.Concat(text.Const("   ↓ "), text.Int(more), text.Const(" more")), Ink: t.Muted, Ground: ground}))
	}
}
