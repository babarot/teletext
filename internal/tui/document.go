package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/highlight"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/text"
)

// document is one document and where it is read, with all that goes on in the
// background for it.
type document struct {
	src Source
	doc *doc.Doc // nil until it was read
	err error    // why it could not be read

	rows *layout.Layout // nil until it was laid out
	plan plan           // what rows was made for
	top  int            // the first row on the screen
	held *spot          // what is read there, while the rows change
	code int            // by how much code is moved to the left

	loading *job
	laying  *laying
	finding *job             // of the syntax of one piece of code
	found   map[doc.Key]bool // the code whose syntax was looked for
}

// laying is a layout on its way. There is one at a time: it can go on for a
// while after its end, and those of a window that is dragged would pile up.
type laying struct {
	*job
	plan plan
}

type loadedMsg struct {
	of  *document
	job *job
	doc *doc.Doc
	err error
}

type laidMsg struct {
	of   *document
	job  *laying
	rows *layout.Layout
	err  error
}

type syntaxMsg struct {
	of    *document
	job   *job
	block *doc.Block
	code  highlight.Code
}

func newDocument(s Source) *document { return &document{src: s, found: map[doc.Key]bool{}} }

// open reads the document. Nothing but the end of the program stops that: what
// comes from a pipe can be read once.
func (d *document) open(m *model) tea.Cmd {
	j := m.newJob()
	d.loading = j
	return m.background(func() tea.Msg {
		src, err := d.src.Read(j.ctx)
		if err != nil {
			return loadedMsg{of: d, job: j, err: err}
		}
		parsed, err := doc.Parse(j.ctx, src)
		return loadedMsg{of: d, job: j, doc: parsed, err: err}
	})
}

func (d *document) onLoaded(m *model, msg loadedMsg) tea.Cmd {
	if msg.job != d.loading {
		return nil
	}
	d.loading = nil
	if d.doc, d.err = msg.doc, msg.err; d.err != nil {
		m.log.Warn("cannot read a document", logging.KeyError, d.err)
		return nil
	}
	return d.layOut(m)
}

// layOut makes the rows again when they are not what the settings and the size
// of the screen ask for. Those that are there stay until the new ones come.
func (d *document) layOut(m *model) tea.Cmd {
	if d.doc == nil || m.w == 0 || m.h == 0 {
		return nil
	}
	want := m.plan()
	if d.laying != nil {
		if d.laying.plan != want {
			d.laying.end() // onLaid begins the next
		}
		return nil
	}
	if d.rows != nil && d.plan == want {
		return nil
	}
	j, of := &laying{m.newJob(), want}, d.doc
	d.laying = j
	return m.background(func() tea.Msg {
		rows, err := layout.New(j.ctx, of, want.options())
		return laidMsg{of: d, job: j, rows: rows, err: err}
	})
}

func (d *document) onLaid(m *model, msg laidMsg) tea.Cmd {
	if msg.job != d.laying {
		return nil
	}
	d.laying = nil
	if msg.err == nil && msg.job.plan == m.plan() {
		d.show(m, msg.rows, msg.job.plan)
	}
	return d.layOut(m)
}

// show has rows take the place of those on the screen. What was folded, colored
// or moved while they were made is not lost.
func (d *document) show(m *model, rows *layout.Layout, p plan) {
	if d.rows == nil {
		rows.Refresh()
		d.rows, d.plan = rows, p
		m.patient.stop()
		m.slow = false
		d.begin(m)
		return
	}
	keep := m.keepPlace
	if p.details != d.plan.details || p.front != d.plan.front {
		keep = func(change func()) { d.fold(m, change) }
	}
	keep(func() {
		rows.Adopt(d.rows.State())
		rows.Refresh()
		d.rows, d.plan = rows, p
		d.code = rows.Shift(d.code)
	})
}

// begin goes to where the document is to be read from.
func (d *document) begin(m *model) {
	if d.src.Heading == "" {
		return
	}
	p, ok := d.doc.Target(d.src.Heading)
	if !ok {
		m.warn(aboutHeading, text.Concat(text.Const("Heading not found: #"), text.Name(d.src.Heading)))
		return
	}
	d.rows.Reveal(p)
	d.held = &spot{at: p}
	d.settle(m)
}

// findSyntax looks for the syntax of the code that is on the screen, or soon will
// be. It is for one piece at a time, so that a long way through a document does
// not leave all of its code to be read.
func (d *document) findSyntax(m *model) tea.Cmd {
	if d.rows == nil || d.finding != nil {
		return nil
	}
	for _, r := range d.rows.Rows(d.top, d.top+2*m.geometry().room) {
		if r.Block == nil || d.found[r.Block.Key] {
			continue
		}
		info, src, ok := layout.Code(r.Block)
		if !ok {
			continue
		}
		j, b := m.newJob(), r.Block
		d.finding, d.found[b.Key] = j, true
		return m.background(func() tea.Msg {
			// What was found before an error is right, and all there will be
			code, _ := m.colors.Code(j.ctx, info, src)
			return syntaxMsg{d, j, b, code}
		})
	}
	return nil
}

func (d *document) onSyntax(msg syntaxMsg) {
	if msg.job != d.finding {
		return
	}
	d.finding = nil
	d.rows.Color(msg.block, msg.code)
}

// foldAll opens or closes all that folds.
func (d *document) foldAll(open bool) {
	var each func(blocks []*doc.Block)
	each = func(blocks []*doc.Block) {
		for _, b := range blocks {
			d.rows.Fold(b, open)
			each(b.Kids)
		}
	}
	each(d.doc.Blocks)
}
