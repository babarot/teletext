package tui

import (
	"image/color"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/theme"
)

// painter gives the rows of a document their colors.
type painter struct {
	pen    draw.Pen
	theme  *theme.Theme
	inks   [layout.Caution + 1]color.Color
	ground [layout.HeadingBand + 1]color.Color
	found  painted
	of     *document   // whose rows they are
	on     layout.Stop // the link or toggle that is chosen, if any
}

func (m *model) painter() painter {
	t := &m.theme
	p := painter{pen: m.pen, theme: t}
	page := t.Page
	for i := range p.inks {
		p.inks[i] = page.Text
	}
	for role, ink := range map[layout.Role]color.Color{
		layout.Title: t.Heading, layout.Heading: t.Heading, layout.Muted: t.Muted, layout.Bullet: t.Accent,
		layout.Line: t.Line, layout.Faint: t.Faint, layout.Trouble: t.Alert.Warning, layout.URL: t.Muted,
		layout.Keyword: t.Syntax.Keyword, layout.Type: t.Syntax.Function, layout.Constant: t.Syntax.Number,
		layout.Function: t.Syntax.Function, layout.Comment: t.Syntax.Comment, layout.String: t.Syntax.String,
		layout.Added: t.Added, layout.Removed: t.Deleted, layout.DiffHead: t.Muted,
		layout.Note: t.Alert.Note, layout.Tip: t.Alert.Tip, layout.Important: t.Alert.Important,
		layout.Warning: t.Alert.Warning, layout.Caution: t.Alert.Caution,
	} {
		p.inks[role] = ink
	}
	accent := t.RGB(t.Accent)
	p.ground = [...]color.Color{
		layout.NoGround:    page.Ground,
		layout.CodeGround:  t.CodeBlock.Ground,
		layout.TitleBand:   theme.Mix(t.Back, accent, 0.28),
		layout.HeadingBand: theme.Mix(t.Back, accent, 0.15),
	}
	return p
}

func (p painter) row(r layout.Row) draw.Line {
	runs := make([]draw.Run, 0, len(r.Segs))
	for _, s := range r.Segs {
		st := p.style(s)
		if s.Link >= 0 {
			st.Link, st.Group = p.of.urlOf(s.Link), int32(s.Link)+1 //nolint:gosec // a document has no more than fit
		}
		if on := p.on; on.Block != nil && on.Block == r.Block && (on.Link >= 0 && on.Link == s.Link || on.Link < 0 && r.Fold != layout.NoFold) {
			st.Ink, st.Ground = p.theme.TabActive.Text, p.theme.TabActive.Ground
		}
		runs = p.found.add(runs, p.pen, r.Block, s, st)
	}
	return p.pen.Line(runs...)
}

// style is how a part of a row looks. What it is comes first, then what the
// document says of it, and that it is a link goes over both.
func (p painter) style(s layout.Seg) draw.Style {
	t, is := p.theme, func(st doc.Style) bool { return s.Style&st != 0 }
	out := draw.Style{Ink: p.inks[s.Role], Ground: p.ground[s.Ground]}
	if s.Role == layout.CodeText && s.Ground == layout.CodeGround {
		out.Ink = t.CodeBlock.Text
	}
	if is(doc.Strike) {
		out.Ink = t.Muted
	}
	for _, f := range []struct {
		style doc.Style
		fill  theme.Fill
	}{{doc.Mark, t.Mark}, {doc.CodeSpan, t.Code}, {doc.Kbd, t.Kbd}} {
		if is(f.style) {
			out.Ink, out.Ground = f.fill.Text, f.fill.Ground
		}
	}
	if s.Link >= 0 && s.Role != layout.URL {
		out.Ink, out.Underline = t.Link, true
	}
	out.Bold, out.Italic, out.Strike = is(doc.Bold), is(doc.Italic), is(doc.Strike)
	out.Underline = out.Underline || is(doc.Underline)
	return out
}
