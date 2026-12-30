package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/popup"
)

const (
	outlineCells = 52
	// levelCells is how far a heading is to the right of the one it is below.
	levelCells = 2
)

// outline is the list of the headings of the document on the screen.
type outline struct {
	m     *model
	words string
	rows  []headRow

	// made is what the rows are for, and all are the headings of its document.
	made outlineKey
	all  []headRow
}

type outlineKey struct {
	doc    *doc.Doc
	words  string
	romaji int // the dictionary
}

type headRow struct {
	block *doc.Block
	name  text.Line
	in    []span // what was found in it
}

func (o *outline) Title() text.Line { return text.Const("Outline") }
func (o *outline) Widest() int      { return outlineCells }
func (o *outline) Need() int        { return max(len(o.all), 1) } // or a word that there are none
func (o *outline) Len() int         { return len(o.rows) }
func (o *outline) Head(int) bool    { return false }
func (o *outline) ID(i int) any     { return o.rows[i].block.Key }

func (o *outline) Hints() []popup.Hint {
	return []popup.Hint{{Key: "enter", Says: text.Const("⏎"), Does: text.Const("go")}}
}

func (o *outline) Input() (hint, count text.Line, ok bool) {
	return text.Const("Filter headings"), text.Line{}, true
}

func (o *outline) Taken() []string { return o.m.settings.Keys.Bound(keymap.Outline) }

func (o *outline) Key(name string, _ int) (tea.Cmd, bool) {
	if !o.m.opener(keymap.Outline, name) {
		return nil, false
	}
	o.m.closePopup()
	return nil, true
}

func (o *outline) Typed(s string) {
	o.words = s
	o.set()
}

// openOutline begins with the heading that is read.
func (m *model) openOutline(d *document) tea.Cmd {
	line := d.lineRead()
	cmd := m.openPopup(outlinePopup)
	at := slices.IndexFunc(d.doc.Headings, func(b *doc.Block) bool { return d.doc.Line(b.From) > line })
	if at < 0 {
		at = len(d.doc.Headings)
	}
	if at > 0 {
		m.over.box.Choice.Choose(d.doc.Headings[at-1].Key)
	}
	return cmd
}

// update has the list be that of the version on the screen.
func (o *outline) update() tea.Cmd {
	var cmd tea.Cmd
	if o.words != "" {
		cmd = o.m.wantRomaji()
	}
	o.set()
	return cmd
}

func (o *outline) set() {
	d := o.m.doc().doc
	key := outlineKey{d, o.words, o.m.romaji.version}
	if key == o.made {
		return
	}
	if d != o.made.doc {
		o.all = nil
		if d != nil {
			o.all = make([]headRow, len(d.Headings))
			for i, b := range d.Headings {
				o.all[i] = headRow{block: b, name: nameOfHeading(b)}
			}
		}
	}
	o.made, o.rows = key, nil
	for _, r := range o.all {
		if at, ok := o.m.find(o.words, r.name); ok {
			r.in = at
			o.rows = append(o.rows, r)
		}
	}
}

func (o *outline) Row(i int, l popup.Look) draw.View {
	r, m, t := o.rows[i], o.m, &o.m.theme
	plain := draw.Style{Ink: l.Fill.Text, Ground: l.Fill.Ground}
	if r.block.Level == 1 {
		plain.Ink, plain.Bold = t.Heading, true
	}
	mark := draw.Style{Ink: t.Accent, Ground: l.Fill.Ground, Bold: true, Underline: true}
	line := draw.Join(draw.Blank(1+levelCells*(r.block.Level-1), l.Fill.Ground), m.pen.Line(marked(m.pen, r.name, r.in, plain, mark)...))
	return draw.View{Lines: []draw.Line{line}}
}

// Enter has the heading be the first row, and what it is in be open.
func (o *outline) Enter(i int) tea.Cmd {
	m, d, b := o.m, o.m.doc(), o.rows[i].block
	m.closePopup()
	if d.rows != nil && !d.coming && d.doc.Block(b.Key) == b {
		m.remember(d)
		d.goTo(m, doc.Place{Key: b.Key})
	}
	return nil
}

// goTo has a place be on the first row, and opens what it is folded away in.
func (d *document) goTo(m *model, p doc.Place) {
	if _, shown := d.rows.RowOf(p); !shown {
		d.fold(m, func() { d.rows.Reveal(p) })
	}
	row, _ := d.rows.RowOf(p)
	d.scroll(m, row)
}
