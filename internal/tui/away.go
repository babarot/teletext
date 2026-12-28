package tui

import (
	"maps"
	"runtime/debug"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
)

const (
	// mostAway is how much memory the trees and the rows of the documents in the
	// back may take, in bytes and about. Those of a few hundred usual files fit, and
	// of a few of the largest.
	mostAway = 32 << 20
	// mostLoose is how much is let go before it is given back to the system. Left to
	// itself, Go would first let as much again come together.
	mostLoose = 32 << 20
)

// away is what stays of a document whose tree and rows were let go of, besides its
// text and the place in it: those are its basis and reviving, as with one that is
// opened again from the history. What is known of the file goes on to be kept in
// the document itself.
type away struct {
	heading text.Line            // its first
	heads   map[string]text.Line // those that its bookmarks are below, by their IDs
	// at is the place it was left at, with what the keys were for there. That is
	// forgotten when one comes back to another place.
	at      *been
	key     doc.Key
	link    int
	on      bool
	touched bool
}

// had reports whether there is something that was read of the document.
func (d *document) had() bool { return d.doc != nil || d.away != nil }

// seed is what the document can be made of again, or nothing when it was not read.
func (d *document) seed() doc.Seed {
	switch {
	case d.full() != nil:
		return d.full().Seed()
	case d.basis != nil:
		return d.basis.seed()
	}
	return doc.Seed{}
}

// weight is about how much memory the tree and the rows take. The rows need about
// half as much as the tree, and more where the text is long.
func (d *document) weight() int { return d.doc.Size()*3/2 + len(d.doc.Source())/2 }

// rests reports whether nothing goes on for a document in the back that needs its
// tree. An empty file is most often one that is being written.
func (m *model) rests(d *document) bool {
	return d != m.shown && d != m.doc() && d.rows != nil && d.before == nil && d.next == nil &&
		d.loading == nil && d.laying == nil && d.recalling == nil && d.checking == nil && m.mark.in != d.doc
}

// lighten has the documents that were not on the screen for the longest time be
// without their trees and rows, when those of all in the back are too many. It is
// called after everything.
func (m *model) lighten() tea.Cmd {
	if m.doc().coming {
		return nil // which may need the memory, but one goes on to the next first
	}
	sum := 0
	var rest []*document
	for _, d := range m.docs {
		if m.rests(d) {
			sum, rest = sum+d.weight(), append(rest, d)
		}
	}
	if sum <= m.spare {
		return nil
	}
	slices.SortFunc(rest, func(a, b *document) int { return a.left - b.left })
	for _, d := range rest {
		if sum <= m.spare {
			break
		}
		sum, m.loose = sum-d.weight(), m.loose+d.weight()
		d.goAway(m)
	}
	if m.loose < mostLoose {
		return nil
	}
	m.loose = 0
	return m.background(func() tea.Msg {
		debug.FreeOSMemory()
		return nil
	})
}

func (d *document) goAway(m *model) {
	b := d.here(m)
	if d.reviving == nil {
		d.reviving = b.alone()
	}
	a := &away{heading: headingOf(d.doc), heads: map[string]text.Line{}, at: d.reviving, touched: d.touched}
	for _, k := range d.marks {
		a.heads[k.id] = headingAbove(d.doc, k.at)
	}
	if on := d.focus.on; on.Block != nil {
		a.key, a.link, a.on = on.Block.Key, on.Link, true
	}
	d.away, d.basis = a, b
	if m.keeping.last.of == d { // it has the tree too
		m.keeping.last = glance{}
	}
	d.empty()
}

// empty has nothing be left of the tree and the rows.
func (d *document) empty() {
	if d.finding != nil {
		d.finding.end()
		d.finding = nil
	}
	d.doc, d.rows, d.held, d.recalled = nil, nil, nil, false
	d.pics, d.focus, d.found = inView{}, focus{}, map[doc.Key]bool{}
}

// isBack is called once the rows are there again, before the document goes to its
// place. That can take a while, and what is folded is kept meanwhile.
func (d *document) isBack(left *been) {
	a := d.away
	if d.away = nil; a == nil {
		return
	}
	if left != nil { // else it was read from the file
		state := d.rows.State()
		state.Folds = maps.Clone(left.folds)
		d.rows.Adopt(state)
	}
	if a.at != d.reviving || !a.on {
		return
	}
	if b := d.doc.Block(a.key); b != nil {
		d.focus.on = layout.Stop{Block: b, Link: a.link}
	}
}

// fileOf has a place know what is known of the file now.
func (d *document) fileOf(b *been) *been {
	out := *b
	out.stamp, out.failed, out.there, out.tried, out.err = d.stamp, d.failed, d.there, d.tried, d.err
	return &out
}
