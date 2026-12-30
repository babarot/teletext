package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/release"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/popup"
	"github.com/babarot/teletext/internal/tui/theme"
	"github.com/babarot/teletext/internal/tui/whatsnew"
)

// whatsNew is the release notes. There is nothing to choose in them. They have
// the frame of the list of keys, so that nothing moves between the two.
type whatsNew struct {
	m    *model
	rows []whatsnew.Row
	// from is the list of keys they were opened from, or nil.
	from *over
	made madeOf // the rows
}

// madeOf is all that the rows depend on.
type madeOf struct {
	w       int
	pen     draw.Pen
	theme   theme.Theme
	out     release.Version
	state   whatsnew.State
	how     string
	key     string
	updated release.Version
}

// openWhatsNew shows them in the place of the list of keys, which stays as it is
// for the way back.
func (k *keyList) openWhatsNew() tea.Cmd {
	m := k.m
	from := m.over
	cmd := m.openPopup(whatsNewPopup)
	if n, ok := m.over.box.Popup().(*whatsNew); ok {
		n.from = from
		m.over.box.Like(from.box)
	}
	return cmd
}

// Back goes to the list of keys.
func (n *whatsNew) Back() bool {
	if n.from == nil {
		return false
	}
	n.from.box.Like(n.m.over.box)
	n.m.over = n.from
	return true
}

// update has the rows follow what is known, and the screen.
func (n *whatsNew) update() tea.Cmd {
	m := n.m
	cmd := m.readNewer()
	if !m.news.hasNotes {
		return cmd // for a moment
	}
	w := max(m.over.box.RowWidth(m.popupScreen())-1, 1) // a column is left before the edge
	is := m.tellNotes()
	now := madeOf{w, m.pen, m.theme, is.Out, is.State, is.How.String(), is.Key.String(), is.Updated.To}
	if n.rows != nil && now == n.made {
		return cmd
	}
	n.made = now
	if c := &m.over.box.Choice; c.Sight.Top == 0 {
		c.First() // one who has read nothing yet is to see what comes in above
	}
	n.rows = is.Rows(whatsnew.Look{W: w, Pen: m.pen, Theme: &m.theme})
	return cmd
}

// Packed has the rows stand close, as none is chosen.
func (n *whatsNew) Packed() {}

func (n *whatsNew) Title() text.Line  { return text.Const("What's new") }
func (n *whatsNew) Widest() int       { return keyListCells }
func (n *whatsNew) Need() int         { return popup.Every }
func (n *whatsNew) Len() int          { return len(n.rows) }
func (n *whatsNew) Head(int) bool     { return true }
func (n *whatsNew) ID(i int) any      { return n.rows[i].ID }
func (n *whatsNew) Enter(int) tea.Cmd { return nil }

func (n *whatsNew) Near(id any) int {
	is, _ := id.(whatsnew.ID)
	return whatsnew.Near(n.rows, is)
}

func (n *whatsNew) Hints() []popup.Hint {
	esc := text.Const("close")
	if n.from != nil {
		esc = text.Const("back to keys")
	}
	return []popup.Hint{
		{Key: "o", Says: text.Const("o"), Does: text.Const("open on GitHub")},
		{Key: "esc", Says: text.Const("Esc"), Does: esc},
	}
}

func (n *whatsNew) Key(name string, _ int) (tea.Cmd, bool) {
	if name == "o" {
		return n.m.browse(release.Page), true
	}
	return nil, false
}

func (n *whatsNew) Press(target any) tea.Cmd {
	if t, ok := target.(whatsnew.Link); ok {
		return n.m.browse(t.URL)
	}
	return nil
}

func (n *whatsNew) Row(i int, _ popup.Look) draw.View { return n.rows[i].View }

// tellNotes is all that there is to tell of the releases.
func (m *model) tellNotes() whatsnew.News {
	is := &m.news
	out := whatsnew.News{
		Running: is.running, Notes: is.notes, Out: m.newer(), How: is.how, Updated: is.updated,
		Key: text.Code(keymap.Show(m.keyOf(keymap.Settings))),
		Panel: func(name string) bool {
			items, _ := panelItems()
			return slices.ContainsFunc(items, func(d *config.Setting) bool { return d != nil && d.Name == name })
		},
	}
	if out.Out.IsZero() {
		return out
	}
	switch of := &is.read; {
	case of.at == out.Out && of.failed:
		out.State = whatsnew.Failed
	case of.at == out.Out && of.releases != nil:
		out.Newer = of.releases
	default:
		out.State = whatsnew.Reading
	}
	return out
}
