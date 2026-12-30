package tui

import (
	"errors"
	"io/fs"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/highlight"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/pick"
)

// document is one document and where it is read, with all that goes on in the
// background for it.
type document struct {
	src  Source
	gate gate // of the calls to src
	tab  tab
	doc  *doc.Doc // what is on the screen, or nil until it was read
	// err is why the file cannot be read now: it is not there (fs.ErrNotExist)
	// or another reason. doc stays what it was.
	err error

	edited  *edited     // nil, or it was, and is to be read again
	there   files.Found // the file, as it was found last
	stamp   files.Stamp // which version of it doc is, or next
	looking *job        // for a change of it
	next    *version    // what is to take the place of doc
	before  *emptied    // what doc was before it was empty

	rows *layout.Layout // nil until it was laid out
	plan plan           // what rows was made for
	top  int            // the first row on the screen
	held *spot          // what is read there, while the rows change
	code int            // by how much code is moved to the left

	unread unread // for the rounds
	fresh  bool   // it changed since it was opened, and was not on the screen yet

	choosing
	pics  inView
	focus focus
	aim   *aim        // or nil
	pick  pick.Choice // the text that is chosen

	closed func() // called once its tab is, or nil

	remembered
	trail trail
	// reviving is the place in the history that the document is on its way to, or
	// nil. Until there are rows, basis is the version to begin with, if that is
	// kept: the last one read, which the place need not be in. recalling reads a
	// kept version, and recalled tells that the document has it, and that it is
	// not known to be that of the file.
	reviving  *been
	basis     *been
	recalling *job
	recalled  bool
	away      *away // nil unless its tree and rows were let go of
	left      int   // when it went to the back, by a count of that

	loading *job
	laying  *laying
	finding *finding
	found   map[doc.Key]bool // the code whose syntax was looked for
}

// laying is a layout on its way. There is one at a time: it can go on for a
// while after its end, and those of a window that is dragged would pile up.
type laying struct {
	*job
	plan plan
	of   *doc.Doc
}

// finding is the search for the syntax of one piece of code.
type finding struct {
	*job
	block *doc.Block // in doc, also when that has changed since
}

type loadedMsg struct {
	of    *document
	job   *job
	stamp files.Stamp // with an error, the one there was before
	doc   *doc.Doc
	known *known   // or nil
	next  *version // when there was one before that is not the same
	err   error
}

type laidMsg struct {
	of   *document
	job  *laying
	rows *layout.Layout
	err  error
}

type syntaxMsg struct {
	of   *document
	job  *finding
	code highlight.Code
}

func newDocument(s Source) *document {
	return &document{src: s, gate: newGate(), found: map[doc.Key]bool{}}
}

// open reads the document, for the first time or once more. What comes from a
// pipe can be read once, so nothing but the end of the program and of its tab
// stops that.
func (d *document) open(m *model) tea.Cmd {
	if d.looking != nil {
		d.looking.end()
		d.looking = nil
	}
	j, was, shown := m.newJob(), d.doc, d.doc
	if d.before != nil {
		was = d.before.doc
	}
	d.loading = j
	learns, marks := !d.learned, d.marks
	return m.background(func() tea.Msg {
		var is files.Found
		if d.src.Look != nil {
			is = d.lookAt(j.ctx)()
		}
		src, stamp, err := d.readFile(j.ctx)
		if err != nil {
			return loadedMsg{of: d, job: j, stamp: is.Stamp, err: err}
		}
		now, err := doc.Parse(j.ctx, src)
		msg := loadedMsg{of: d, job: j, stamp: stamp, doc: now, err: err}
		if err == nil && learns {
			msg.known = d.recall(j.ctx, m, now)
		}
		if err == nil && shown != nil && shown.Source() != now.Source() {
			moves := doc.Match(was, now)
			msg.next = &version{doc: now, moves: moves, marks: movedMarks(marks, moves), what: changed(shown.Source(), now.Source())}
		}
		return msg
	})
}

func (d *document) onLoaded(m *model, msg loadedMsg) tea.Cmd {
	if msg.job != d.loading {
		return nil
	}
	giveUp(&d.loading)
	switch {
	case msg.err != nil:
		d.failed = msg.stamp
		// One look that finds no file is not enough to call it gone
		if d.doc == nil || !errors.Is(msg.err, fs.ErrNotExist) {
			d.fails(m, msg.err)
			d.tried = true
			return d.follow(m, files.Found{})
		}
		return d.cannotTell(m)
	case d.there.Stamp != (files.Stamp{}) && d.there.Stamp != msg.stamp, d.edited != nil && msg.stamp == (files.Stamp{}):
		return d.cannotTell(m) // it is still being written
	}
	back, was, err := d.gone(), d.stamp, d.err
	d.err, d.stamp, d.there = nil, msg.stamp, files.Found{Stamp: msg.stamp}
	d.failed = files.Stamp{}
	look := d.follow(m, d.there)
	if msg.known != nil && !d.learned {
		d.came = msg.known
	}
	switch {
	case d.rows == nil:
		d.doc, d.unsure = msg.doc, false
	case msg.next != nil:
		d.next = msg.next
		d.next.back, d.next.stamp, d.next.err = back, was, err
	default:
		d.unsure = false
		if d.edited != nil {
			look = tea.Batch(look, d.layOut(m), d.tellEdited(m, text.Const("No changes")))
			if d.stamp == was {
				return look
			}
		}
		d.readAgain(m)
		if back && d == m.doc() {
			return tea.Batch(look, m.say(text.Const("File is back, reloaded")))
		}
		return look
	}
	return tea.Batch(look, d.layOut(m))
}

// latest is the last version that was read.
func (d *document) latest() *doc.Doc {
	if d.next != nil {
		return d.next.doc
	}
	return d.doc
}

// layOut makes the rows again when they are not those of the last version, or not
// what the settings and the size of the screen ask for. Those that are there stay until the new ones come.
func (d *document) layOut(m *model) tea.Cmd {
	if d.doc == nil || m.w == 0 || m.h == 0 {
		return nil
	}
	want, of := m.plan(), d.latest()
	if d.laying != nil {
		if d.laying.plan != want || d.laying.of != of {
			d.laying.end() // onLaid begins the next
		}
		return nil
	}
	if d.rows != nil && d.plan == want && d.next == nil {
		return nil
	}
	j := &laying{m.newJob(), want, of}
	d.laying = j
	o := want.options()
	o.Picture = d.source(m, of).drawn
	return m.background(func() tea.Msg {
		rows, err := layout.New(j.ctx, of, o)
		return laidMsg{of: d, job: j, rows: rows, err: err}
	})
}

func (d *document) onLaid(m *model, msg laidMsg) tea.Cmd {
	if msg.job != d.laying {
		return nil
	}
	d.laying.end()
	d.laying = nil
	var says tea.Cmd
	if msg.err == nil && msg.job.plan == m.plan() && msg.job.of == d.latest() {
		says = d.show(m, msg.rows, msg.job.plan)
		m.arrive() // before what is due by now
	}
	return tea.Batch(says, d.layOut(m), d.catchUp(m))
}

// show has rows take the place of those on the screen. What was folded, colored
// or moved while they were made is not lost. The document need not be the one on
// the screen.
func (d *document) show(m *model, rows *layout.Layout, p plan) tea.Cmd {
	if d.rows == nil {
		rows.Refresh()
		d.rows, d.plan = rows, p
		left := d.basis
		d.basis = nil
		touched := d.away != nil && !d.away.touched && d.away.at == d.reviving
		d.isBack(left)
		at := d.learn(m)
		if d.reviving == nil {
			d.begin(m, at)
			return nil
		}
		goes := d.resume(m)
		if touched {
			d.touched = false
		}
		if d.recalled {
			d.recalled = false
			return tea.Batch(goes, d.check(m))
		}
		return goes
	}
	keep := d.keepPlace
	if p.details != d.plan.details || p.front != d.plan.front {
		keep = d.fold
	}
	v := d.next
	keep(m, func() {
		state := d.rows.State()
		if v != nil {
			state = d.fill(v, state)
			state = state.Moved(d.doc, v.moves)
			m.movePick(d, v, rows)
			d.turn(v)
			if m.search != nil && d == m.doc() {
				m.search.moved(v)
			}
		}
		rows.Adopt(state)
		rows.Refresh()
		d.rows, d.plan = rows, p
		d.code = rows.Shift(d.code)
	})
	if v != nil {
		trimTexts(m.all(), mostText)     // it does not say any more what it did
		if at := d.learn(m); at != nil { // it was empty until now
			d.arriveAt(m, at)
		}
		d.unsure = false
		if d == m.doc() {
			return tea.Batch(m.markChange(d, v.what), d.tell(m, v))
		}
	}
	return nil
}

// begin goes to where the document is to be read from: at is where it was read the
// last time, or nil.
func (d *document) begin(m *model, at *been) {
	if d.src.Heading == "" {
		if at != nil {
			d.arriveAt(m, at)
		}
		d.touched = false
		return
	}
	p, ok := d.doc.Target(d.src.Heading)
	if !ok {
		d.unfound = noHeading(d.src.Heading)
		if d == m.doc() {
			d.warn(m)
		}
		return
	}
	d.rows.Reveal(p)
	d.held = &spot{at: p}
	// As toRow has it. Without blank rows, the heading is followed when text comes
	// before it
	if row, _ := d.rows.RowOf(p); row > 0 && row == d.rows.First() {
		d.held = &spot{head: true}
	}
	d.settle(m)
	d.folds = d.rows.State().Folds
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
		j := &finding{m.newJob(), r.Block}
		d.finding, d.found[r.Block.Key] = j, true
		return m.background(func() tea.Msg {
			// What was found before an error is right, and all there will be
			code, _ := m.colors.Code(j.ctx, info, src)
			return syntaxMsg{d, j, code}
		})
	}
	return nil
}

func (d *document) onSyntax(msg syntaxMsg) {
	if msg.job != d.finding {
		return
	}
	d.finding.end()
	d.finding = nil
	d.rows.Color(msg.job.block, msg.code)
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
