package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// markTime is how long what changed is marked. In the last part of it the
	// mark fades, in so many steps.
	markTime  = 3 * time.Second
	markStep  = 100 * time.Millisecond
	markSteps = 12
	// markGap is how far to the left of the text the mark is.
	markGap = 2
)

// mark stands in the margin beside what changed, for a while.
type mark struct {
	in   *doc.Doc // the version that what is about
	what change
	left int // the steps until it is gone, or 0 when it is
	next timer
}

// markChange marks what changed in the version of the document that has just come
// to the screen.
func (m *model) markChange(d *document, what change) tea.Cmd {
	m.mark.in, m.mark.what, m.mark.left = d.doc, what, markSteps
	fades := markSteps * markStep
	if !m.theme.BackKnown { // there is nothing to fade into
		fades = 0
	}
	return m.mark.next.after(markTime-fades, m.fadeMark)
}

func (m *model) fadeMark() tea.Cmd {
	if m.mark.left--; m.mark.left <= 0 || !m.theme.BackKnown {
		m.mark.in, m.mark.left = nil, 0
		return nil
	}
	return m.mark.next.after(markStep, m.fadeMark)
}

// drawMark draws the mark beside row y, which shows r, if that is of what
// changed.
func (m *model) drawMark(v *draw.View, d *document, r layout.Row, y int) {
	x := m.left(d.plan.width) - markGap
	if m.mark.left == 0 || m.mark.in != d.doc || x >= m.w || !m.mark.what.on(d.doc, r) {
		return
	}
	t := &m.theme
	ink := t.Added
	if m.mark.left < markSteps {
		ink = theme.Mix(t.Back, t.RGB(t.Added), float64(m.mark.left)/markSteps)
	}
	v.Lines[y] = m.pen.Over(v.Lines[y], x, m.pen.Line(draw.Run{Text: text.Const("▎"), Ink: ink, Ground: t.Page.Ground}))
}

// on reports whether a row is of what changed. Of code and tables that is so for
// the lines themselves, and of anything else for the whole block: a sentence is
// not on the same rows any more when a word before it has changed.
func (c change) on(in *doc.Doc, r layout.Row) bool {
	b := r.Block
	if b == nil || r.Gap {
		return false
	}
	meets := func(from, to int) bool { return in.Line(from) <= c.last && in.Line(max(to, from)) >= c.first }
	all := meets(b.From, b.To-1)
	if !all || r.Fold == layout.Closed {
		return all // which may be of what is hidden in it
	}
	last := len(b.Text)
	inText := meets(b.SourceOf(0), b.SourceOf(last))
	switch b.Kind {
	case doc.Code, doc.Table, doc.Front, doc.Source:
		if !inText { // such as the name of the language
			return true
		}
		if r.Off < 0 { // a frame
			return c.first <= in.Line(b.From) && c.last >= in.Line(max(b.To-1, b.From))
		}
		end := r.Off
		for _, s := range r.Segs {
			if s.Off >= 0 {
				end = max(end, s.Off+s.Len)
			}
		}
		return meets(b.SourceOf(r.Off), b.SourceOf(end))
	}
	if len(b.Kids) == 0 {
		return true
	}
	// What it holds has rows of its own
	if r.Off < 0 {
		return meets(b.From, b.From)
	}
	return inText
}
