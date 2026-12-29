package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/remote"
	"github.com/babarot/teletext/internal/text"
)

// Requests is a *remote.Server.
type Requests interface {
	// Next waits for files that another process asks to open, and gives them in
	// their order.
	Next(ctx context.Context) ([]remote.Ask, error)
	// Shows is told which files have a tab, each time that this changes.
	Shows(paths []string)
	// Stop takes no more from then on, and does not wait. Close ends it, once the
	// screen is gone.
	Stop()
	Close()
}

// asking is about the files that another process asks to open.
type asking struct {
	from Requests // or nil
	wait []remote.Ask
	news timer // runs for a while after each that came
}

type askedMsg struct{ asks []remote.Ask }

// awaitAsked waits for what is asked for next.
func (m *model) awaitAsked() tea.Cmd {
	if m.asked.from == nil {
		return nil
	}
	return m.background(func() tea.Msg {
		asks, err := m.asked.from.Next(m.ctx)
		if err != nil {
			return nil // it ends
		}
		return askedMsg{asks}
	})
}

func (m *model) onAsked(msg askedMsg) tea.Cmd {
	m.asked.wait = append(m.asked.wait, msg.asks...)
	return tea.Batch(m.awaitAsked(), m.asked.news.after(messageTime, func() tea.Cmd { return nil }))
}

// engaged reports whether the user is in the middle of something that another
// document on the screen would break off.
func (m *model) engaged() bool {
	switch {
	case m.w == 0, m.over != nil, m.writing(), m.inEditor(), m.following.job != nil:
		return true
	case m.news.away: // the button may be up, and nobody tells of it
		return false
	}
	return m.holds()
}

// holds reports whether a button of the mouse is held on something.
func (m *model) holds() bool {
	return m.press.down || m.selecting() || m.bar.grip.Held() || m.tree.held || m.tabs.grip.held
}

// dropMouse has the button of the mouse be up, whatever it is held on.
func (m *model) dropMouse() {
	m.press = press{}
	m.endDrag()
	m.dropBar()
	m.tree.held = false
	m.tabs.grip = tabGrip{}
}

// openAsked is called after everything, and opens what is asked for as soon as
// the user is not in the middle of something. The last one comes to the screen.
// Each has a tab, whatever the settings say of links: the document that is read
// is not to go for one that somebody else opens.
func (m *model) openAsked() tea.Cmd {
	asks := m.asked.wait
	if len(asks) == 0 || m.engaged() {
		return nil
	}
	m.asked.wait = nil
	m.asked.news.stop()
	if m.selecting() {
		m.unpick()
	}
	m.dropMouse()

	was := m.shown
	var last *document
	var added []*document
	docs, headings := map[string]*document{}, map[*document]string{}
	for _, a := range asks {
		d := docs[a.Path]
		if d == nil {
			d = m.tabOf(a.Path)
		}
		made := d == nil
		if made {
			d = newDocument(m.disk.Source(a.Path))
			d.closed = a.Closed
			added = append(added, d)
			// Only those that get a tab, of which there is an end
			m.log.Info("opened for another process", logging.KeyPath, a.Path)
		}
		a.Opened(made)
		docs[a.Path], last = d, d
		if a.Heading != "" {
			headings[d] = a.Heading
		}
	}
	if len(added) > 0 {
		m.addLast(added)
	}
	var from *been
	if last != was {
		from = m.comeTo(last, false)
	}
	cmds := []tea.Cmd{m.choose(last)}
	for d, heading := range headings {
		by := from
		if d != last { // one goes there oneself, and later
			by = nil
		}
		m.aimAt(d, aim{name: heading, sure: true}, by)
		if d.aim != nil && d == was && d == last { // nothing else looks at its file now
			cmds = append(cmds, d.check(m))
		}
	}
	return tea.Batch(cmds...)
}

// tellTabs tells which files are open.
func (m *model) tellTabs() {
	if m.asked.from == nil {
		return
	}
	paths := make([]string, len(m.docs))
	for i, d := range m.docs {
		paths[i] = d.src.Path
	}
	m.asked.from.Shows(paths)
}

// addLast puts documents after all others, or where their names have them.
func (m *model) addLast(docs []*document) {
	m.shown.keepPlace(m, func() { // the row of tabs may come
		m.docs = append(m.docs, docs...)
		m.tabs.given = append(m.tabs.given, docs...)
		m.sortDocs()
	})
	m.nameTabs()
}

// waiting tells what is to be opened later. On a sheet that lies over what can be
// pressed there, so it is told for a while only.
func (m *model) waiting() text.Line {
	switch n := len(m.asked.wait); {
	case n == 0, m.over != nil && m.w < narrow && !m.asked.news.runs():
		return text.Line{}
	case n == 1:
		return text.Concat(text.Const("Waiting to open "), m.disk.Source(m.asked.wait[0].Path).Name)
	default:
		return text.Concat(text.Const("Waiting to open "), fileCount(n))
	}
}
