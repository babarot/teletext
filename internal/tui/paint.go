package tui

import (
	"image/color"
	"slices"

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
	of     *document     // whose rows they are
	on     layout.Stop   // the link or toggle that is chosen, if any
	chosen layout.Chosen // the text that is
	choice color.Color   // its ground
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
	p.choice = theme.Mix(t.Back, accent, 0.4)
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
	from, to := 0, 0
	if r.Block != nil {
		from, to = p.chosen.Of(r.Block)
	}
	for _, s := range r.Segs {
		before := len(runs)
		st := p.style(s)
		if s.Link >= 0 {
			st.Link, st.Group = p.of.urlOf(s.Link), int32(s.Link)+1 //nolint:gosec // a document has no more than fit
		}
		if on := p.on; on.Block != nil && on.Block == r.Block && (on.Link >= 0 && on.Link == s.Link || on.Link < 0 && r.Fold != layout.NoFold) {
			st.Ink, st.Ground = p.theme.TabActive.Text, p.theme.TabActive.Ground
		}
		runs = p.found.add(runs, p.pen, r.Block, s, st)
		if from < to {
			a, z := chosenOf(s, from, to)
			runs = p.choose(runs, before, a, z)
		}
	}
	return p.pen.Line(runs...)
}

// chosenOf are the bytes of a part of a row that are chosen, when those from one up
// to another of the text of its block are.
func chosenOf(s layout.Seg, from, to int) (a, z int) {
	if s.Cut[0] < to && from < s.Cut[1] || s.Pic != nil && s.Pic.Span < 0 {
		return 0, len(s.Text.String())
	}
	return s.Part(from, to)
}

// choose has the bytes from a up to z of the runs from one on be on the ground of
// what is chosen.
func (p painter) choose(runs []draw.Run, first, a, z int) []draw.Run {
	if a >= z {
		return runs
	}
	was := slices.Clone(runs[first:])
	runs = runs[:first]
	at := 0
	for _, r := range was {
		n := len(r.Text.String())
		from, to := min(max(a-at, 0), n), min(max(z-at, 0), n)
		at += n
		for _, part := range [][2]int{{0, from}, {from, to}, {to, n}} {
			if part[0] >= part[1] {
				continue
			}
			is := draw.Run{Text: r.Text.Slice(part[0], part[1]), Style: r.Style}
			if part[0] == from && from < to {
				is.Ground = p.choice
			}
			runs = append(runs, is)
		}
	}
	return runs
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
