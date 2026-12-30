package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keyhelp"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/popup"
)

const keyListCells = 72

// keyList is the list of every key. There is nothing to choose in it.
type keyList struct {
	m    *model
	rows []keyhelp.Row
}

// keysPlace is the heading of a section, which a press folds.
type keysPlace struct{ section string }

// newsPlace is what the list of keys says of the releases, and leads to the notes.
type newsPlace struct{}

func (k *keyList) about() keyhelp.Keys {
	m := k.m
	is := keyhelp.Keys{
		Map: m.settings.Keys, Version: m.version, Narrow: m.w < narrow,
		Does:       func(a keymap.Action) bool { return m.actions[a] != nil },
		FromSource: m.news.from != nil && m.news.running.IsZero(),
	}
	if out := m.newer(); !out.IsZero() {
		is.Out, is.How = text.Concat(out.Line(), text.Const(" is out")), m.news.how
	}
	for _, p := range m.problems {
		if p.Setting != keymap.Table && !strings.HasPrefix(p.Setting, keymap.Table+".") {
			continue
		}
		mistake := keyhelp.Mistake{Says: text.Clean(p.Message()).Line()}
		for _, d := range keymap.Defs() {
			if d.Name() == p.Setting { // it stands beside the name
				mistake = keyhelp.Mistake{Of: d.Action, Says: text.Clean(strings.TrimPrefix(p.Message(), p.Setting+": ")).Line()}
			}
		}
		is.Mistakes = append(is.Mistakes, mistake)
	}
	return is
}

// update has the rows follow the keys and the screen.
func (k *keyList) update() tea.Cmd {
	m := k.m
	w := m.over.box.RowWidth(m.popupScreen()) - 1 // a column is left before the edge
	k.rows = k.about().Rows(m.keyFolds, keyhelp.Look{W: max(w, 1), Pen: m.pen, Theme: &m.theme})
	return nil
}

// Packed has the rows stand close, as there are many and none is chosen.
func (k *keyList) Packed() {}

func (k *keyList) Title() text.Line  { return text.Const("Keys") }
func (k *keyList) Widest() int       { return keyListCells }
func (k *keyList) Need() int         { return popup.Every }
func (k *keyList) Len() int          { return len(k.rows) }
func (k *keyList) Head(int) bool     { return true }
func (k *keyList) ID(i int) any      { return k.rows[i].ID }
func (k *keyList) Enter(int) tea.Cmd { return nil }

func (k *keyList) Near(id any) int {
	is, _ := id.(keyhelp.ID)
	return keyhelp.Near(k.rows, is)
}

func (k *keyList) Hints() []popup.Hint {
	all := text.Const("fold all")
	if k.m.keyFolds.AnyShut(k.about()) {
		all = text.Const("unfold all")
	}
	return []popup.Hint{
		{Key: "w", Says: text.Const("w"), Does: text.Const("what's new")},
		{Key: "z", Says: text.Const("z"), Does: all},
		{Key: "esc", Says: text.Const("Esc"), Does: text.Const("close")},
	}
}

func (k *keyList) Key(name string, _ int) (tea.Cmd, bool) {
	action, _ := k.m.settings.Keys.Lookup(name)
	switch {
	case name == "w":
		return k.openWhatsNew(), true
	case name == "z":
		k.m.keyFolds.Turn(k.about())
		k.m.over.box.Choice.First()
	case action == keymap.Keys:
		k.m.closePopup()
	default:
		return nil, false
	}
	return nil, true
}

func (k *keyList) Press(target any) tea.Cmd {
	switch t := target.(type) {
	case keysPlace:
		k.m.keyFolds.Press(t.section, k.m.w < narrow)
	case newsPlace:
		return k.openWhatsNew()
	}
	return nil
}

func (k *keyList) Row(i int, l popup.Look) draw.View {
	r := k.rows[i]
	v := draw.View{Lines: []draw.Line{r.Line}}
	if r.Folds != "" {
		v.Places = draw.Places{{W: l.W, H: 1, Target: keysPlace{r.Folds}}}
	}
	if r.News {
		v.Places = draw.Places{{W: l.W, H: 1, Target: newsPlace{}}}
	}
	return v
}
