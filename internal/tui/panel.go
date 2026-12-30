package tui

import (
	"math"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/popup"
)

const (
	panelCells = 54
	// mistakeRows is the most rows that tell of the mistakes in the config file,
	// so that they leave room for the settings.
	mistakeRows = 6
)

// panelPart is some of the settings, below a heading.
type panelPart struct {
	title string
	names []string
}

// panelParts has where each setting is that is a choice of a few values. One that
// has no place goes to the end, and a test asks for its place.
func panelParts() []panelPart {
	return []panelPart{
		{"Files", []string{"files.view", "files.open_in"}},
		{"Tabs", []string{"tabs.underline", "tabs.underline_style", "tabs.fill", "tabs.sort", "tabs.show"}},
		{"Theme", []string{"theme.mode", "theme.dark", "theme.light"}},
		{"Text", []string{"text.width", "text.align", "text.spacing", "text.headings", "text.urls", "front_matter", "details.start"}},
		{"Blocks", []string{"code.frame", "code.numbers", "code.wrap", "table.frame", "images.size", "images.remote"}},
		{"Screen", []string{"scrollbar", "start_space", "end_space"}},
		{"Release", []string{"release.check"}},
	}
}

// panel is where the settings are tried and saved. It stands beside the text, for
// one to see there what a value does.
type panel struct {
	m    *model
	rows []panelRow
	// reads tells that the rows are only to be read, as the settings could not be
	// saved. chosen is the setting that was before.
	reads  bool
	chosen any
	sample bool // it is to be shown
}

// panelRow is a setting, or something to read.
type panelRow struct {
	of      *config.Setting // or nil
	value   any
	unsaved bool
	says    draw.Run
}

// stepPlace is where a setting gets its next value, or the one before.
type stepPlace struct {
	name string
	by   int
}

// Packed has the settings stand close, as there are many.
func (p *panel) Packed() {}

func (p *panel) Spot() popup.Spot { return popup.RightEdge }
func (p *panel) Title() text.Line { return text.Const("Settings") }
func (p *panel) Widest() int      { return panelCells }
func (p *panel) Need() int        { return len(p.rows) }
func (p *panel) Len() int         { return len(p.rows) }
func (p *panel) Head(i int) bool  { return p.rows[i].of == nil }

func (p *panel) ID(i int) any {
	if of := p.rows[i].of; of != nil {
		return of.Name
	}
	return i
}

func (p *panel) Hints() []popup.Hint {
	if p.reads {
		return byHandHints()
	}
	other := text.Const("sample")
	if p.sample {
		other = text.Const("document")
	}
	return []popup.Hint{
		{Key: "s", Says: text.Const("s"), Does: text.Const("save")}, {Key: "r", Says: text.Const("r"), Does: text.Const("revert")},
		{Key: "p", Says: text.Const("p"), Does: other}, {Key: "e", Says: text.Const("e"), Does: text.Const("edit file")},
	}
}

func (p *panel) Note() text.Line {
	n := len(p.m.live.Unsaved())
	switch s := p.m.saving; {
	case s != nil && s.slow && !p.reads:
		return text.Const("Saving…")
	case n == 0:
		return text.Line{}
	}
	return text.Concat(settingCount(n), text.Const(" not saved"))
}

func settingCount(n int) text.Line {
	if n == 1 {
		return text.Const("1 setting")
	}
	return text.Concat(text.Int(n), text.Const(" settings"))
}

func (p *panel) Enter(i int) tea.Cmd    { return p.step(p.rows[i].of, 1) }
func (p *panel) PressRow(_ int) tea.Cmd { return nil }

func (p *panel) Press(target any) tea.Cmd {
	t, ok := target.(stepPlace)
	if !ok {
		return nil
	}
	p.m.over.box.Choice.Choose(t.name)
	for _, r := range p.rows {
		if r.of != nil && r.of.Name == t.name {
			return p.step(r.of, t.by)
		}
	}
	return nil
}

func (p *panel) Key(name string, i int) (tea.Cmd, bool) {
	action, _ := p.m.settings.Keys.Lookup(name)
	switch {
	case p.reads && name == "y":
		return p.copyLines(), true
	case p.reads && action != keymap.Settings:
		return nil, false
	case name == "s":
		return p.m.save(), true
	case name == "r":
		p.m.live.Revert()
		return p.m.apply(), true
	case name == "e":
		return p.m.editConfig(), true
	case name == "p" && i >= 0:
		setting, _ := p.ID(i).(string)
		p.toggleSample(setting)
		return nil, true
	case action == keymap.Settings:
		p.m.closePopup()
		return nil, true
	}
	if next, ok := sideways(action, name); ok && i >= 0 {
		by := -1
		if next {
			by = 1
		}
		return p.step(p.rows[i].of, by), true
	}
	return nil, false
}

// step tries the next value of a setting, or with by below 0 the one before.
// After the last one comes the first.
func (p *panel) step(d *config.Setting, by int) tea.Cmd {
	m := p.m
	if d.Name == "scrollbar" {
		m.bar.moved = true // for one to see it
	}
	cmd := m.try(d.Name, stepped(d.Choices(m.settings), d.Get(m.settings), by))
	if p.sample {
		m.sampleAt(d.Name)
	}
	return cmd
}

// stepped is the value after now, or before it. A width that is none of the
// values has its place between them.
func stepped(values []any, now any, by int) any {
	n := len(values)
	if at := slices.Index(values, now); at >= 0 {
		return values[(at+by+n)%n]
	}
	at := slices.IndexFunc(values, func(v any) bool { return columns(v) > columns(now) })
	if at < 0 {
		at = n
	}
	if by > 0 {
		by = 0 // that is the next one already
	}
	return values[(at+by+n)%n]
}

// columns is how wide a value of a width is. All there is is wider than any.
func columns(v any) int {
	w, _ := v.(int)
	if w == config.FullWidth {
		return math.MaxInt
	}
	return w
}

// panelItems are the settings of the panel in their order, and nil where a part
// begins that has a title.
func panelItems() (items []*config.Setting, titles []string) {
	left := slices.DeleteFunc(config.All(), func(d config.Setting) bool { return d.Choices(config.Default()) == nil })
	for _, part := range panelParts() {
		items, titles = append(items, nil), append(titles, part.title)
		for _, name := range part.names {
			if i := slices.IndexFunc(left, func(d config.Setting) bool { return d.Name == name }); i >= 0 {
				d := left[i]
				items, left = append(items, &d), slices.Delete(left, i, i+1)
			}
		}
	}
	for _, d := range left {
		items = append(items, &d)
	}
	return items, titles
}

// update has the rows follow the settings, whatever changed them.
func (p *panel) update() tea.Cmd {
	m, box := p.m, p.m.over.box
	unsaved := map[string]bool{}
	for _, c := range m.live.Unsaved() {
		unsaved[c.Name] = true
	}
	if len(unsaved) == 0 {
		m.refused = nil // there is nothing to put there any more
	}
	if is := m.refused != nil; is != p.reads {
		if p.reads = is; !is {
			box.Choice.Choose(p.chosen)
		} else {
			if i := box.Choice.Row(); i >= 0 && i < len(p.rows) {
				p.chosen = p.ID(i)
			}
			box.Choice.First()
		}
	}
	w := box.RowWidth(m.popupScreen())
	if p.reads {
		p.rows = p.byHand(w)
		return nil
	}
	p.rows = p.mistakes(w)
	items, titles := panelItems()
	for _, d := range items {
		if d == nil {
			head := draw.Run{Text: text.Concat(text.Const("  "), text.Clean(titles[0]).Line()), Ink: m.theme.Muted, Bold: true}
			p.rows, titles = append(p.rows, panelRow{says: head}), titles[1:]
			continue
		}
		p.rows = append(p.rows, panelRow{of: d, value: d.Get(m.settings), unsaved: unsaved[d.Name]})
	}
	return nil
}

// mistakes tells what is wrong in the config file, in rows of w cells.
func (p *panel) mistakes(w int) []panelRow {
	m := p.m
	n := len(m.problems)
	if n == 0 {
		return nil
	}
	head := text.Const("config.toml has 1 mistake")
	if n > 1 {
		head = text.Concat(text.Const("config.toml has "), text.Int(n), text.Const(" mistakes"))
	}
	red := draw.Style{Ink: m.theme.Error}
	bold := red
	bold.Bold = true
	rows := wrapped(m.pen, w, text.Const("  "), head, bold)
	for _, is := range m.problems {
		says := text.Clean(is.Message()).Line()
		if is.Line > 0 {
			says = text.Concat(text.Const("line "), text.Int(is.Line), text.Const(": "), says)
		}
		rows = append(rows, wrapped(m.pen, w, text.Const("  • "), says, red)...)
		if len(rows) > mistakeRows {
			break
		}
	}
	if len(rows) > mistakeRows {
		rows = append(rows[:mistakeRows-1], wrapped(m.pen, w, text.Const("  "), text.Const("… teletext config check lists them all"), red)...)
	}
	return append(rows, panelRow{})
}

// wrapped is l in rows of w cells, after a mark that the rows below the first
// leave room for.
func wrapped(pen draw.Pen, w int, mark, l text.Line, s draw.Style) []panelRow {
	var rows []panelRow
	lead := pen.Width(mark)
	for _, l := range pen.WrapWords(l, max(w-lead-1, 1)) {
		rows = append(rows, panelRow{says: draw.Run{Text: text.Concat(mark, l), Style: s}})
		mark = text.Const(" ").Repeat(lead)
	}
	return rows
}

// valueName is a value as it is shown.
func valueName(v any) text.Line {
	switch v := v.(type) {
	case bool:
		if v {
			return text.Const("on")
		}
		return text.Const("off")
	case int:
		if v == config.FullWidth {
			return text.Const("full")
		}
		return text.Int(v)
	case string:
		return text.Clean(strings.TrimSpace(v)).Line()
	}
	return text.Line{}
}

func (p *panel) Row(i int, l popup.Look) draw.View {
	m, r := p.m, p.rows[i]
	t := &m.theme
	style := func(s draw.Style) draw.Style {
		s.Ground = l.Fill.Ground
		return s
	}
	if r.of == nil {
		r.says.Style = style(r.says.Style)
		return draw.View{Lines: []draw.Line{m.pen.Line(r.says)}}
	}
	dot := text.Const("   ")
	if r.unsaved {
		dot = text.Const(" ● ")
	}
	name, arrow := style(draw.Style{Ink: l.Fill.Text}), style(draw.Style{Ink: t.Muted})
	if l.On {
		name.Ink, name.Bold, arrow.Ink = t.Heading, true, t.Accent
	}
	says := text.Clean(r.of.Name).Line()
	left := m.pen.Line(draw.Run{Text: dot, Style: style(draw.Style{Ink: t.Changed})}, draw.Run{Text: says, Style: name})
	const arrows = 6
	right, at := m.pen.Labels(
		draw.Label{Text: text.Const(" ‹ "), Style: arrow, Target: stepPlace{r.of.Name, -1}},
		draw.Label{Text: beginning(m.pen, valueName(r.value), max(l.W-left.Width()-arrows, 1)), Style: style(draw.Style{Ink: l.Fill.Text})},
		draw.Label{Text: text.Const(" › "), Style: arrow, Target: stepPlace{r.of.Name, 1}},
	)
	left = m.pen.Fit(left, max(l.W-right.Width(), 0), l.Fill.Ground)
	return draw.View{Lines: []draw.Line{draw.Join(left, right)}, Places: at.Move(left.Width(), 0)}
}

// beginning is l, or as much of its start as there is room for.
func beginning(pen draw.Pen, l text.Line, room int) text.Line {
	if pen.Width(l) <= room {
		return l
	}
	part := pen.Part(l, 0, max(room-1, 0))
	return text.Concat(l.Slice(part.Start, part.End), text.Const("…"))
}

// trying reports whether the settings are being tried beside the text.
func (m *model) trying() bool { return m.over != nil && m.over.kind == settingsPopup }
