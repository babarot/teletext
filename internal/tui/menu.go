package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/popup"
)

const menuCells = 32

// menu is what the button at the top left opens: a few actions for whoever does
// not know their keys, which it tells.
type menu struct {
	m    *model
	rows []menuRow
}

// menuRow is an action, or without a name the space after one.
type menuRow struct {
	action keymap.Action
	name   text.Line
	right  text.Line // its key, or what else there is to tell
}

// menuGap tells the spaces apart, by the action before them.
type menuGap struct{ after keymap.Action }

func (l *menu) set() {
	m := l.m
	news, version := text.Const("What's new"), m.version
	if out := m.newer(); !out.IsZero() {
		news, version = text.Const("Update available"), out.Line()
	}
	l.rows = l.rows[:0]
	for _, part := range [][]menuRow{
		{{keymap.WhatsNew, news, version}, {action: keymap.Settings, name: text.Const("Settings")}},
		{{action: keymap.Outline, name: text.Const("Outline")}, {action: keymap.Search, name: text.Const("Search")}, {action: keymap.Bookmarks, name: text.Const("Bookmarks")}},
		{{action: keymap.Commands, name: text.Const("All commands")}, {action: keymap.Keys, name: text.Const("Keys")}},
		{{action: keymap.Quit, name: text.Const("Quit")}},
	} {
		part = slices.DeleteFunc(part, func(r menuRow) bool { return m.actions[r.action] == nil })
		if len(part) > 0 && len(l.rows) > 0 {
			l.rows = append(l.rows, menuRow{action: l.rows[len(l.rows)-1].action})
		}
		for _, r := range part {
			if r.action != keymap.WhatsNew {
				r.right = text.Clean(l.keyOf(r.action)).Line()
			}
			l.rows = append(l.rows, r)
		}
	}
}

// keyOf is the first key of an action that does it here, as it is shown.
func (l *menu) keyOf(a keymap.Action) string {
	for _, key := range l.m.settings.Keys.Bound(a) {
		if !popup.Moves(key) {
			return keymap.Show(key)
		}
	}
	return ""
}

func (l *menu) update() tea.Cmd {
	l.set() // the keys may be others, and a version may be out
	return nil
}

func (l *menu) Title() text.Line { return text.Const("Menu") }
func (l *menu) Widest() int      { return menuCells }
func (l *menu) Need() int        { return len(l.rows) }
func (l *menu) Len() int         { return len(l.rows) }
func (l *menu) Head(i int) bool  { return l.rows[i].name.String() == "" }
func (l *menu) Spot() popup.Spot { return popup.UnderButton }

func (l *menu) ID(i int) any {
	if l.Head(i) {
		return menuGap{l.rows[i].action}
	}
	return l.rows[i].action
}

func (l *menu) Hints() []popup.Hint {
	return []popup.Hint{
		{Key: "enter", Says: text.Const("⏎"), Does: text.Const("open")},
		{Key: "esc", Says: text.Const("Esc"), Does: text.Const("close")},
	}
}

// Key does what the row with a key is for. That of Quit quits, as it says, and
// does not only close the menu.
func (l *menu) Key(name string, _ int) (tea.Cmd, bool) {
	action, ok := l.m.settings.Keys.Lookup(name)
	if !ok || popup.Moves(name) || !slices.ContainsFunc(l.rows, func(r menuRow) bool { return r.action == action }) {
		return nil, false
	}
	return l.run(action), true
}

func (l *menu) Enter(i int) tea.Cmd { return l.run(l.rows[i].action) }

// run closes the menu first, as an action may open another popup.
func (l *menu) run(a keymap.Action) tea.Cmd {
	do := l.m.actions[a]
	l.m.closePopup()
	return do(l.m)
}

func (l *menu) Row(i int, k popup.Look) draw.View {
	r, pen, t := l.rows[i], l.m.pen, &l.m.theme
	ground := k.Fill.Ground
	right := pen.Line(draw.Run{Text: text.Concat(r.right, text.Const(" ")), Ink: t.Muted, Ground: ground})
	name := pen.Line(draw.Run{Text: text.Concat(text.Const(" "), r.name), Ink: k.Fill.Text, Ground: ground, Bold: k.On})
	return draw.View{Lines: []draw.Line{draw.Join(pen.Fit(name, max(k.W-right.Width(), 0), ground), right)}}
}
