package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
)

// A link, a bookmark or another process can lead from one tab to another. The
// history of the tab that one comes to has then where one was, with across set. It
// names no tab: the document is looked for among those that are open once one goes
// back, and is opened again when it is not there.

// tabFor is the document of a source that is open, or nil. Without a path it is
// the standard input, of which there is one.
func (m *model) tabFor(s Source) *document {
	i := slices.IndexFunc(m.docs, func(d *document) bool { return d.src.Path == s.Path })
	if i < 0 {
		return nil
	}
	return m.docs[i]
}

// leaving is the place that one goes from to another tab, and what the document
// was still to go to there.
func (m *model) leaving(d *document) *been {
	if d.rows != nil {
		at := d.reads(m) // as leave has it, to know the place again
		d.held = &at
	}
	b := d.place(m).alone()
	b.across = true
	if a := d.aim; a != nil && a.in == nil {
		b.aim = &aim{name: a.name, sure: a.sure}
		if a.mark != nil { // without the document, which may be closed
			b.aim.mark = &bookRow{id: a.mark.id, path: a.mark.path, made: a.mark.made, kept: a.mark.kept}
		}
	}
	return b
}

// alone is a copy of a place that is of its own document only.
func (b *been) alone() *been {
	out := *b
	out.across, out.aim = false, nil
	return &out
}

// comeTo has the history of a document that is about to be chosen know where one
// comes from, and gives that place. own tells that it is the reader who goes
// there, and not another process.
func (m *model) comeTo(d *document, own bool) *been {
	was, from := m.doc(), m.leaving(m.doc())
	m.keepPlaceOf(d, from)
	if own {
		given := was.trail.next
		was.trail.next = nil
		m.handOn(given)
	}
	if a := d.aim; a != nil && a.in == nil {
		a.came, a.from = true, from
	}
	return from
}

// aims has a document go to a heading or a bookmark once it is on the screen.
// from is the place that one comes from, or nil.
func (d *document) aims(a aim, from *been) {
	a.leaves, a.came, a.from = d.rows != nil || d.reviving != nil, from != nil, from
	if o := d.aim; o != nil && o.in == nil && from == nil { // it had not gone there
		a.leaves, a.came, a.from = o.leaves, o.came, o.from
	}
	d.aim = &a
}

// leaveFor keeps the place where one is before a document goes to what it aims
// at. One that came from another tab has been here before that.
func (m *model) leaveFor(d *document, a *aim) {
	b := d.place(m)
	switch {
	case b.none:
		return
	case !a.came:
		m.keepPlaceOf(d, b)
		return
	}
	t, at := &d.trail, len(d.trail.back)
	if i := slices.Index(t.back, a.from); i >= 0 {
		at = i
	}
	t.back = capped(slices.Insert(t.back, at, b))
	trimTexts(m.all(), mostText)
}

// capped leaves out the oldest places when there are too many.
func capped(list []*been) []*been {
	return slices.Delete(list, 0, max(len(list)-mostPlaces, 0))
}

// again is a new document for a place in one that has no tab, or nil when that
// can neither be read again nor was kept.
func (m *model) again(b *been) *document {
	n, last := newDocument(b.src), m.newest(b)
	switch once := b.src.Look == nil && b.src.Path != ""; {
	case once && last == nil:
		return nil
	case !b.none:
		n.reviving, n.basis = b.alone(), last
	case once:
		n.reviving, n.basis = last.alone(), last
	}
	return n
}

// goAcross goes back to a place in another tab, or forward. It takes the place
// from the history of the one, and has that of the other lead here again.
func (m *model) goAcross(forward bool) tea.Cmd {
	was := m.doc()
	from, _ := was.trail.sides(forward)
	b := pop(from)
	d := m.tabFor(b.src)
	if d == nil {
		if d = m.again(b); d == nil {
			return m.say(text.Concat(text.Const("Cannot be opened again: "), b.src.Name))
		}
		m.add([]*document{d})
	} else if !b.none {
		d.moveOn(m, b, forward)
		if d.reviving = b.alone(); d.doc == nil && d.basis == nil {
			d.basis = m.newest(b)
		}
	}
	now := m.leaving(was)
	if was.aim != nil {
		was.aim.from = nil // it is not in the history any more, and its text not counted
	}
	ahead, behind := d.trail.sides(forward)
	*behind = capped(append(*behind, now))
	// What it was to go to before that is not what one goes back to
	d.focus.on, d.aim = layout.Stop{}, nil
	if b.aim != nil {
		a := *b.aim
		a.leaves, a.came = !b.none, true
		if a.from = now; !forward {
			a.from = nil
			if n := len(*ahead); n > 0 && (*ahead)[n-1].across {
				a.from = (*ahead)[n-1]
			}
		}
		d.aim = &a
	}
	trimTexts(m.all(), mostText)
	return m.choose(d)
}

// moveOn has the history of a document be as if one had gone in it from where it
// is to b, if that is another place.
func (d *document) moveOn(m *model, b *been, forward bool) {
	now := d.place(m).alone()
	if now.none || now.sameAs(b) {
		return
	}
	ahead, behind := d.trail.sides(forward)
	var given []*been
	if n := len(*ahead); n > 0 && !(*ahead)[n-1].across && (*ahead)[n-1].sameAs(b) {
		given = append(given, pop(ahead))
	}
	*behind = capped(append(*behind, now))
	m.handOn(given)
}

// sameAs reports whether two places are known to be the same.
func (b *been) sameAs(o *been) bool {
	return b.src.Path == o.src.Path && b.whole && o.whole && b.seed() == o.seed() && b.held == o.held
}

// closes is called when a document has lost its tab. What it says may be nowhere
// else, and there may be places in it that one can go back to.
func (m *model) closes(d *document) {
	m.handOn(slices.Concat(d.trail.back, d.trail.next, []*been{d.place(m)}))
	d.trail = trail{}
	trimTexts(m.all(), mostText)
}
