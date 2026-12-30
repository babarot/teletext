package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/formula"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
)

// plan is all that the rows of a document depend on, other than the document.
// Two that are equal have the same rows.
type plan struct {
	width        int
	pen          draw.Pen
	lead         int
	spacing      layout.Spacing
	headings     layout.Headings
	headingRules bool
	urls         bool
	frame        layout.Frame
	numbers, cut bool
	table        layout.TableFrame
	details      layout.Start
	front        layout.Front
}

// plan is what the settings and the screen ask for now.
func (m *model) plan() plan {
	s := m.settings
	p := plan{
		width:        m.textWidth(),
		pen:          m.pen,
		lead:         m.lead(),
		spacing:      map[string]layout.Spacing{"compact": layout.Compact, "relaxed": layout.Relaxed}[s.Text.Spacing],
		headings:     map[string]layout.Headings{"band": layout.Banded, "hashes": layout.Hashed, "plain": layout.Bare}[s.Text.Headings],
		headingRules: m.theme.HeadingRules,
		urls:         s.Text.URLs,
		frame:        map[string]layout.Frame{"box": layout.Box, "fill": layout.Fill, "none": layout.NoFrame}[s.Code.Frame],
		numbers:      s.Code.Numbers,
		cut:          !s.Code.Wrap,
		table:        map[string]layout.TableFrame{"lines": layout.Rules, "none": layout.NoRules}[s.Table.Frame],
		details:      map[string]layout.Start{"open": layout.AllOpen, "closed": layout.AllClosed}[s.Details.Start],
		front:        map[string]layout.Front{"shown": layout.Shown, "hidden": layout.Hidden}[s.FrontMatter],
	}
	if p.frame == layout.Bar && m.theme.CodeFilled {
		p.frame = layout.Fill
	}
	return p
}

// options are for a layout by the plan, without pictures. They are used in the
// background, so nothing in them changes.
func (p plan) options() layout.Options {
	return layout.Options{
		Width: p.width, Pen: p.pen, Lead: p.lead, Spacing: p.spacing, Headings: p.headings, HeadingRules: p.headingRules, URLs: p.urls,
		Frame: p.frame, Numbers: p.numbers, Cut: p.cut, Table: p.table, Details: p.details, Front: p.front,
		Formula: func(src string) (string, layout.Form) {
			s, form := formula.Inline(src)
			return s, layout.Form(form)
		},
	}
}

// configMsg tells that the config file changed.
type configMsg struct{ file config.File }

// rereadMsg is the file once its editor has ended.
type rereadMsg struct{ file config.File }

// follow waits for the next change of the config file.
func (m *model) follow() tea.Cmd {
	if m.config == nil {
		return nil
	}
	return m.background(func() tea.Msg {
		f, err := m.config.Next(m.ctx)
		if err != nil {
			return nil // the program ends
		}
		return configMsg{f}
	})
}

func (m *model) onConfig(f config.File) tea.Cmd {
	m.live.Update(f)
	if m.learn(f) {
		m.warn(aboutConfig, mistakes(f.Problems))
	}
	return m.apply()
}

// learn takes in what is wrong in the config file, and reports false when a later
// one was faster.
func (m *model) learn(f config.File) bool {
	if f.Reading < m.reading {
		return false
	}
	m.reading, m.problems, m.news.fileSays = f.Reading, f.Problems, f.Settings.Release.Check
	return true
}

// try uses a value for a setting, without saving it.
func (m *model) try(name string, v any) tea.Cmd {
	s, ok := config.Find(name)
	if !ok {
		return nil
	}
	if err := m.live.Try(s, v); err != nil {
		m.log.Warn("cannot use a setting", logging.KeyError, err)
		return nil
	}
	return m.apply()
}

// apply has the screen follow the settings as they are now.
func (m *model) apply() tea.Cmd {
	was := m.settings.Files.View
	m.doc().keepPlace(m, func() { m.settings = m.live.Settings() })
	cmd := m.retheme()
	if is := m.settings.Files.View; is == "overlay" && is != was && m.over == nil {
		return tea.Batch(cmd, m.openPopup(treePopup)) // or it would seem to do nothing
	}
	return cmd
}

// mistakes tells of those in the config file, and is empty without any.
func mistakes(ps []config.Problem) text.Line {
	switch n := len(ps); n {
	case 0:
		return text.Line{}
	case 1:
		return text.Const("config.toml has 1 mistake (teletext config check lists them)")
	default:
		return text.Concat(text.Const("config.toml has "), text.Int(n), text.Const(" mistakes (teletext config check lists them)"))
	}
}
