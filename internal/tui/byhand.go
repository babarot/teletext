package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/popup"
)

// cannotSave has the panel tell why the settings cannot be saved, and what to put in
// the file by hand. A panel that is closed does when it is opened.
func (m *model) cannotSave(why error) tea.Cmd {
	if len(m.live.Unsaved()) == 0 {
		return nil
	}
	m.refused = why
	m.warn(aboutSaving, text.Const("Cannot write config.toml. Add the lines yourself"))
	return nil
}

// byHand is what there is to read then, in rows of w cells.
func (p *panel) byHand(w int) []panelRow {
	m := p.m
	t := &m.theme
	plain, muted := draw.Style{Ink: t.Popup.Text}, draw.Style{Ink: t.Muted}
	lead, none := p.lead(), panelRow{}
	why := text.Clean(m.refused.Error()).Line()
	rows := wrapped(m.pen, w, lead, text.Concat(text.Const("Not saved: "), why), draw.Style{Ink: t.Error})
	if u, ok := errors.AsType[*config.Unwritable](m.refused); ok {
		rows = append(rows, wrapped(m.pen, w, lead, text.Name(u.Path), muted)...)
	}
	do := text.Const("Add these lines to it yourself:")
	if errors.Is(m.refused, config.ErrNix) {
		do = text.Const("Put these in your Nix config:")
	}
	rows = append(append(rows, none), wrapped(m.pen, w, lead, do, plain)...)
	for l := range strings.Lines(p.lines()) {
		rows = append(rows, wrapped(m.pen, w, text.Concat(lead, text.Const("  ")), text.Clean(strings.TrimSuffix(l, "\n")).Line(), draw.Style{Ink: t.Heading})...)
	}
	return rows
}

// lines are what to put in the file.
func (p *panel) lines() string {
	return strings.TrimSpace(config.Fragment(p.m.live.Unsaved())) + "\n"
}

func (p *panel) copyLines() tea.Cmd {
	s := p.lines()
	says := text.Const("Copied 1 line")
	if n := strings.Count(s, "\n"); n > 1 {
		says = text.Concat(text.Const("Copied "), text.Int(n), text.Const(" lines"))
	}
	return p.m.copy(s, says)
}

func byHandHints() []popup.Hint {
	return []popup.Hint{
		{Key: "y", Says: text.Const("y"), Does: text.Const("copy")},
		{Key: "esc", Says: text.Const("Esc"), Does: text.Const("back")},
	}
}

// Back goes from there to the settings.
func (p *panel) Back() bool {
	if p.m.refused == nil {
		return false
	}
	p.m.refused = nil
	return true
}
