package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/popup"
)

const commandCells = 56

// commandList has every action that does something, to be found by its name.
type commandList struct {
	m     *model
	all   int
	words string
	rows  []command
}

type command struct {
	action keymap.Action
	does   text.Line
	found  []span
	keys   text.Line
}

func newCommandList(m *model) *commandList {
	c := &commandList{m: m}
	c.set()
	return c
}

func (c *commandList) set() {
	c.all, c.rows = 0, nil
	for _, d := range keymap.CommandDefs() {
		if c.m.actions[d.Action] == nil || d.Action == keymap.Commands || // which is this
			d.Action == keymap.Copy && c.m.w < narrow { // no text is chosen there
			continue
		}
		c.all++
		does := text.Code(d.Does)
		if found, ok := c.m.find(c.words, does); ok {
			c.rows = append(c.rows, command{d.Action, does, found, shownKeys(c.m.settings.Keys.KeysOf(d.Action))})
		}
	}
}

func shownKeys(keys []string) text.Line {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = keymap.Show(k)
	}
	return text.Clean(strings.Join(out, " ")).Line()
}

func (c *commandList) update() tea.Cmd {
	var cmd tea.Cmd
	if c.words != "" {
		cmd = c.m.wantRomaji()
	}
	c.set() // the keys may be others
	return cmd
}

func (c *commandList) Title() text.Line { return text.Const("Commands") }
func (c *commandList) Widest() int      { return commandCells }
func (c *commandList) Need() int        { return c.all }
func (c *commandList) Len() int         { return len(c.rows) }
func (c *commandList) Head(int) bool    { return false }
func (c *commandList) ID(i int) any     { return c.rows[i].action }

func (c *commandList) Hints() []popup.Hint {
	return []popup.Hint{{Key: "enter", Says: text.Const("⏎"), Does: text.Const("run")}}
}

func (c *commandList) Input() (hint, count text.Line, ok bool) {
	return text.Const("Type to find a command"), text.Line{}, true
}

func (c *commandList) Typed(s string) {
	c.words = s
	c.set()
}

// Enter closes the list first, as what it runs may open another.
func (c *commandList) Enter(i int) tea.Cmd {
	do := c.m.actions[c.rows[i].action]
	c.m.closePopup()
	return do(c.m)
}

func (c *commandList) Row(i int, l popup.Look) draw.View {
	r, pen, t := c.rows[i], c.m.pen, &c.m.theme
	plain := draw.Style{Ink: l.Fill.Text, Ground: l.Fill.Ground, Bold: l.On}
	mark := plain
	mark.Ink, mark.Bold, mark.Underline = t.Accent, true, true
	name := pen.Line(append([]draw.Run{{Text: text.Const(" "), Style: plain}}, marked(pen, r.does, r.found, plain, mark)...)...)
	keys := pen.Line(draw.Run{Text: text.Concat(r.keys, text.Const(" ")), Ink: t.Muted, Ground: l.Fill.Ground})
	if name.Width()+2+keys.Width() > l.W { // the name is what one looks for
		return draw.View{Lines: []draw.Line{name}}
	}
	return draw.View{Lines: []draw.Line{draw.Join(pen.Fit(name, l.W-keys.Width(), l.Fill.Ground), keys)}}
}
