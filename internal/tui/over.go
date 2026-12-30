package tui

import (
	"image"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/popup"
)

// popupKind is a screen that is laid over the document. To add one, add it here
// and to newPopup: what has to be true of all of them is tested for each.
type popupKind int

const (
	filesPopup popupKind = iota
	treePopup
	settingsPopup
	outlinePopup
	commandsPopup
	whatsNewPopup
	bookmarksPopup
	keysPopup
	popupKinds // how many there are
)

func (m *model) newPopup(k popupKind) popup.Popup {
	switch k {
	case filesPopup:
		return &fileList{m: m, looked: map[string]bool{}}
	case treePopup:
		return &treeList{m: m}
	case settingsPopup:
		return &panel{m: m}
	case outlinePopup:
		return &outline{m: m}
	case commandsPopup:
		return newCommandList(m)
	case whatsNewPopup:
		return &whatsNew{m: m}
	case keysPopup:
		return &keyList{m: m}
	case bookmarksPopup:
		return &bookList{m: m}
	case popupKinds:
	}
	return nil
}

// over is the popup on the screen.
type over struct {
	kind popupKind
	box  *popup.Box
}

// updated is a popup that follows what changes elsewhere.
type updated interface{ update() tea.Cmd }

// outside is the target of a press beside a popup, which closes it and does
// nothing to what is there.
type outside struct{}

// openPopup shows a screen, in the place of one that is there. Nothing else does.
func (m *model) openPopup(k popupKind) tea.Cmd {
	m.closePopup()
	m.endSearch()
	m.press = press{}
	m.endDrag()
	if k != bookmarksPopup {
		m.stopBook()
	}
	if k != commandsPopup { // which has the copying of it
		m.unpick()
	}
	m.dropBar()
	m.tabs.grip = tabGrip{}
	m.over = &over{k, popup.New(m.newPopup(k))}
	switch k {
	case filesPopup:
		return m.lookAround()
	case treePopup:
		return m.showTree()
	case whatsNewPopup:
		return m.readNotes()
	case keysPopup:
		return m.readKnown()
	case settingsPopup, outlinePopup, commandsPopup, bookmarksPopup, popupKinds: // that is shown once it was read
	}
	return nil
}

func (m *model) closePopup() {
	if m.over == nil {
		return
	}
	if m.over.kind == bookmarksPopup {
		m.stopBook()
	}
	m.over = nil
	m.shelf.starts.stop()
	if m.side() == 0 {
		m.shelf.leaveUnread("")
	}
}

// popupScreen is the screen as a popup sees it.
func (m *model) popupScreen() popup.Screen {
	g := m.geometry()
	return popup.Screen{W: m.w, H: m.h, Side: g.x, Hang: image.Pt(g.x+1, g.above), Pen: m.pen, Theme: &m.theme, Keys: m.settings.Keys}
}

// setLists has the lists of files follow what changed, whatever that is.
func (m *model) setLists() tea.Cmd {
	cmds := []tea.Cmd{m.setTree()}
	if m.over != nil {
		if p, ok := m.over.box.Popup().(updated); ok {
			cmds = append(cmds, p.update())
		}
	}
	if m.over != nil { // it may have been closed by that
		m.over.box.Keep(m.popupScreen())
	}
	return tea.Batch(cmds...)
}

// opener reports whether a key is one that opened the popup, and is to close it. On
// a narrow screen keys are for the line, and those that move move here too.
func (m *model) opener(opens keymap.Action, name string) bool {
	action, _ := m.settings.Keys.Lookup(name)
	return m.w >= narrow && action == opens && !popup.Moves(name)
}

// keyPopup gives a key to the popup.
func (m *model) keyPopup(name, writes string) tea.Cmd {
	return m.donePopup(m.over.box.Key(m.popupScreen(), name, writes))
}

func (m *model) donePopup(cmd tea.Cmd, closes bool) tea.Cmd {
	if closes {
		m.closePopup()
	}
	return cmd
}

// hit is what is at a cell. While there is a popup, nothing beside it can be
// pressed but what the screen has to say.
func (m *model) hit(x, y int) draw.Hit {
	h := m.screen().Places.At(x, y)
	if m.over == nil {
		return h
	}
	switch h.Target.(type) {
	case popup.At, messagePlace:
		return h
	}
	return draw.Hit{Target: outside{}}
}

// pressFiles is for the button: it opens the list or the tree.
func (m *model) pressFiles() tea.Cmd {
	if m.settings.Files.View == "overlay" {
		return m.openPopup(treePopup)
	}
	return m.openPopup(filesPopup)
}

// keyOf is the first key of an action, or nothing.
func (m *model) keyOf(a keymap.Action) string {
	if keys := m.settings.Keys.Bound(a); len(keys) > 0 {
		return keys[0]
	}
	return ""
}
