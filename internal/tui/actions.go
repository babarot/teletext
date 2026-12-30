package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/keymap"
)

const (
	// overlap is how many rows of a page are on the next one too.
	overlap = 2
	// codeStep is by how many cells code is moved sideways.
	codeStep = 8
)

// actions are what the actions do. One that is not here does nothing.
func actions() map[keymap.Action]func(*model) tea.Cmd {
	quit := func(m *model) tea.Cmd { return m.quit() }
	// about is for what needs a document to do it to.
	about := func(do func(m *model, d *document) tea.Cmd) func(*model) tea.Cmd {
		return func(m *model) tea.Cmd {
			if d := m.doc(); d.rows != nil && !d.coming {
				return do(m, d)
			}
			return nil
		}
	}
	quiet := func(do func(m *model, d *document)) func(*model) tea.Cmd {
		return about(func(m *model, d *document) tea.Cmd {
			do(m, d)
			return nil
		})
	}
	page := func(m *model) int { return max(m.geometry().room-overlap, 1) }
	return map[keymap.Action]func(*model) tea.Cmd{
		keymap.Down:         quiet(func(m *model, d *document) { d.scroll(m, d.top+1) }),
		keymap.Up:           quiet(func(m *model, d *document) { d.scroll(m, d.top-1) }),
		keymap.PageDown:     quiet(func(m *model, d *document) { d.scroll(m, d.top+page(m)) }),
		keymap.PageUp:       quiet(func(m *model, d *document) { d.scroll(m, d.top-page(m)) }),
		keymap.Top:          quiet(func(m *model, d *document) { d.scroll(m, 0) }),
		keymap.End:          quiet(func(m *model, d *document) { d.scroll(m, d.maxTop(m)) }),
		keymap.NextHeading:  quiet(func(m *model, d *document) { d.heading(m, 1) }),
		keymap.PrevHeading:  quiet(func(m *model, d *document) { d.heading(m, -1) }),
		keymap.ExpandAll:    quiet(func(m *model, d *document) { d.fold(m, func() { d.foldAll(true) }) }),
		keymap.CollapseAll:  quiet(func(m *model, d *document) { d.fold(m, func() { d.foldAll(false) }) }),
		keymap.CodeLeft:     about(func(m *model, d *document) tea.Cmd { return m.moveCode(d, -1) }),
		keymap.CodeRight:    about(func(m *model, d *document) tea.Cmd { return m.moveCode(d, 1) }),
		keymap.Search:       quiet(func(m *model, d *document) { m.beginSearch(d) }),
		keymap.Outline:      about(func(m *model, d *document) tea.Cmd { return m.openOutline(d) }),
		keymap.NextLink:     about(func(m *model, d *document) tea.Cmd { return m.stepLink(d, 1) }),
		keymap.PrevLink:     about(func(m *model, d *document) tea.Cmd { return m.stepLink(d, -1) }),
		keymap.Escape:       quiet(func(m *model, d *document) { m.escape(d) }),
		keymap.Open:         about(func(m *model, d *document) tea.Cmd { return m.openChosen(d) }),
		keymap.OpenInNewTab: about(func(m *model, d *document) tea.Cmd { return m.openInTab(d) }),
		keymap.Back:         func(m *model) tea.Cmd { return m.goBack(false) },
		keymap.Forward:      func(m *model) tea.Cmd { return m.goBack(true) },
		keymap.AddBookmark:  about(func(m *model, d *document) tea.Cmd { return m.addBookmark(d) }),
		keymap.Bookmarks:    func(m *model) tea.Cmd { return m.showBookmarks() },
		keymap.Copy:         about(func(m *model, d *document) tea.Cmd { return m.copyChosen(d) }),
		keymap.Edit:         func(m *model) tea.Cmd { return m.editHere() },
		keymap.Narrower:     func(m *model) tea.Cmd { return m.stepWidth(-1) },
		keymap.Wider:        func(m *model) tea.Cmd { return m.stepWidth(1) },
		keymap.NextTab:      func(m *model) tea.Cmd { return m.stepTab(1) },
		keymap.PrevTab:      func(m *model) tea.Cmd { return m.stepTab(-1) },
		keymap.CloseTab:     func(m *model) tea.Cmd { return m.closeTab() },
		keymap.SortTabs:     func(m *model) tea.Cmd { return m.sortTabs() },
		keymap.MoveTabLeft:  func(m *model) tea.Cmd { return m.moveTab(-1) },
		keymap.MoveTabRight: func(m *model) tea.Cmd { return m.moveTab(1) },
		keymap.FileList:     func(m *model) tea.Cmd { return m.openPopup(filesPopup) },
		keymap.FindFile:     func(m *model) tea.Cmd { return m.openPopup(filesPopup) },
		keymap.FileTree:     func(m *model) tea.Cmd { return m.goTree() },
		keymap.OpenAll:      func(m *model) tea.Cmd { return m.openAllBeside() },
		keymap.CloseOthers:  func(m *model) tea.Cmd { return m.closeMany() },
		keymap.Settings:     func(m *model) tea.Cmd { return m.openPopup(settingsPopup) },
		keymap.Commands:     func(m *model) tea.Cmd { return m.openPopup(commandsPopup) },
		keymap.Keys:         func(m *model) tea.Cmd { return m.openPopup(keysPopup) },
		keymap.WhatsNew:     func(m *model) tea.Cmd { return m.openPopup(whatsNewPopup) },
		keymap.Quit:         quit,
		keymap.Interrupt:    quit,
	}
}

// escape ends the search, or else has no text be chosen, or else no link.
func (m *model) escape(d *document) {
	if m.search != nil {
		m.endSearch()
		return
	}
	if d.pick.On() {
		m.unpick()
		return
	}
	d.focus.on = layout.Stop{}
}

// moveCode moves the code that is cut at the edge.
func (m *model) moveCode(d *document, by int) tea.Cmd {
	if m.settings.Code.Wrap {
		return m.say(text.Const("Code is wrapped (code.wrap)"))
	}
	was := d.code
	if d.code = d.rows.Shift(was + by*codeStep); d.code == was && by > 0 {
		return m.say(text.Const("End of the code"))
	}
	return nil
}

// stepWidth has the text be the next width that is offered.
func (m *model) stepWidth(by int) tea.Cmd {
	widths := []int{60, 80, 100, 120, config.FullWidth}
	size := func(w int) int { // full is wider than any
		if w == config.FullWidth {
			return int(^uint(0) >> 1)
		}
		return w
	}
	now := m.settings.Text.Width
	to := now
	for _, w := range widths {
		if by < 0 && size(w) < size(now) {
			to = w
		}
		if by > 0 && size(w) > size(now) {
			to = w
			break
		}
	}
	says := text.Const("full")
	if to != config.FullWidth {
		says = text.Int(to)
	}
	var cmd tea.Cmd
	if to != now {
		cmd = m.try("text.width", to)
	}
	return tea.Batch(cmd, m.say(text.Concat(text.Const("Text width: "), says)))
}
