package tui

import (
	"errors"
	"io/fs"
	"maps"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/text"
)

// version is the next one of a document, on its way to the screen. The one
// before stays there until this has rows.
type version struct {
	doc   *doc.Doc
	moves *doc.Moves // from the one on the screen, or the one before it was empty
	what  change
	back  bool // the file had been gone
	// stamp and err are what the document had with the version before.
	stamp files.Stamp
	err   error
}

// emptied is a document as it was when its file became empty. One who writes a
// file anew may leave it so for a while, and what was read is there again after.
type emptied struct {
	doc   *doc.Doc
	state layout.State
	held  spot
	found map[doc.Key]bool
	code  int
}

// foundMsg tells that a file is not as it was.
type foundMsg struct {
	of    *document
	job   *job
	found files.Found
}

// follow waits until the file is not as known. There is one wait at a time, and
// none while the file is read.
func (d *document) follow(m *model, known files.Found) tea.Cmd {
	if d.src.Look == nil {
		return nil
	}
	if d.looking != nil {
		d.looking.end()
	}
	j := m.newJob()
	d.looking = j
	return m.background(func() tea.Msg {
		found, err := files.Next(j.ctx, d.lookAt(j.ctx), known)
		if err != nil {
			return nil
		}
		return foundMsg{d, j, found}
	})
}

func (d *document) onFound(m *model, msg foundMsg) tea.Cmd {
	if msg.job != d.looking {
		return nil
	}
	d.looking = nil
	d.tried = false
	switch d.there = msg.found; {
	case d.there.Err != nil:
		d.fails(m, d.there.Err)
	case !d.due():
		d.unsure = false
	}
	return d.catchUp(m)
}

// due reports whether the file is another version than the one that was read, or
// may be.
func (d *document) due() bool {
	return d.there.Err == nil && d.there.Stamp != (files.Stamp{}) && (d.there.Stamp != d.stamp || d.err != nil || d.edited != nil)
}

// catchUp reads the document again if that is due. One that is not on the screen
// stays as it is until it is, when this is to be called. The version before has
// to be on the screen first, since what is read there is looked for in the next.
// One that could not be read is not tried again until there is news of the file.
func (d *document) catchUp(m *model) tea.Cmd {
	switch {
	case d.loading != nil || d.checking != nil:
		return nil
	case d == m.doc() && d.due() && d.next == nil && !d.tried:
		return d.open(m)
	case d.looking == nil:
		return d.follow(m, d.there)
	}
	return nil
}

// fails keeps why the file cannot be read now. What was read of it stays.
func (d *document) fails(m *model, err error) {
	if d.err == nil || d.err.Error() != err.Error() {
		m.log.Warn("cannot read a document", logging.KeyError, err)
	}
	d.err, d.unsure, d.edited = err, false, nil
}

// gone reports whether the file is not there any more.
func (d *document) gone() bool { return d.doc != nil && errors.Is(d.err, fs.ErrNotExist) }

// fill goes back to what the document was before it was empty, if it is, and
// keeps that when the next version is empty. It gives the state of the rows that
// goes with it. The next version was matched with the same one.
func (d *document) fill(v *version, state layout.State) layout.State {
	if b := d.before; b != nil {
		held := b.held
		d.doc, d.held, d.found, d.code, state = b.doc, &held, b.found, b.code, b.state
	}
	d.before = nil
	if len(v.doc.Blocks) == 0 && len(d.doc.Blocks) > 0 {
		found := maps.Clone(d.found)
		if d.finding != nil {
			delete(found, d.finding.block.Key) // turn gives it up
		}
		d.before = &emptied{d.doc, state, *d.held, found, d.code}
	}
	return state
}

// turn has the next version take the place of the one on the screen, in all that
// names a part of it. The rows are not changed here.
func (d *document) turn(v *version) {
	same := func(b *doc.Block) *doc.Block { // that says the same
		if b == nil {
			return nil
		}
		if n := v.moves.Block(b); n != nil && n.Text == b.Text && n.Info == b.Info {
			return n
		}
		return nil
	}
	if h := d.held; h != nil && !h.head {
		if same(d.doc.Block(h.at.Key)) == nil {
			// The rows that were between may be gone as well
			h.below = min(h.below, 0)
			if v.moves.Block(d.doc.Block(h.at.Key)) == nil {
				h.below = 0
			}
		}
		h.at = v.moves.Place(h.at)
	}
	found := map[doc.Key]bool{}
	for k := range d.found {
		if n := same(d.doc.Block(k)); n != nil {
			found[n.Key] = true
		}
	}
	d.found = found
	if f := d.finding; f != nil {
		if f.block = same(f.block); f.block == nil {
			f.end()
			d.finding = nil
		}
	}
	d.doc, d.next = v.doc, nil
}

// tell says that the document was read again, and where it changed if that is
// not on the screen.
func (d *document) tell(m *model, v *version) tea.Cmd {
	if v.back && d.edited == nil {
		return m.say(text.Const("File is back, reloaded"))
	}
	where := text.Line{}
	if p, ok := v.what.place(d.doc); ok {
		switch row, _ := d.rows.RowOf(p); {
		case row < d.top:
			where = text.Const("  ↑ above")
		case row >= d.top+m.geometry().room:
			where = text.Const("  ↓ below")
		}
	}
	where = text.Concat(text.Const(" ("), v.what.lines(), text.Const(")"), where)
	if d.edited != nil {
		return d.tellEdited(m, text.Concat(text.Const("Changes loaded"), where))
	}
	return m.say(text.Concat(text.Const("File changed, reloaded"), where))
}
