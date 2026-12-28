package tui

import (
	"slices"
	"sort"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
)

// focus is which link or toggle of a document the keys are for.
type focus struct {
	on layout.Stop // without a block there is none
	// stops are all of those in rows.
	stops []layout.Stop
	rows  *layout.Layout
	// urls are the links of a version, as far as they were drawn.
	urls map[int]text.URL
	of   *doc.Doc
}

// linkPlace is a link. After the document was read again it is another one.
type linkPlace struct {
	of   *doc.Doc
	link int
}

// stops are the links and toggles, in the order of the screen.
func (d *document) stops() []layout.Stop {
	if d.focus.rows != d.rows {
		d.focus.rows, d.focus.stops = d.rows, d.rows.Stops()
	}
	return d.focus.stops
}

// chosen is what the keys are for, if that is on the screen. One that cannot be
// seen is not opened: the document says where a link leads.
func (d *document) chosen(m *model) (s layout.Stop, ok bool) {
	if s = d.focus.on; s.Block == nil || d.rows == nil {
		return s, false
	}
	row, seen := d.rows.StopAt(s)
	return s, seen && row >= d.top && row < d.top+m.geometry().room
}

// stepLink goes to the next link or toggle, around the ends, or while there is a
// search to the next match.
func (m *model) stepLink(d *document, by int) tea.Cmd {
	m.tree.focus = false
	if m.search != nil {
		m.stepSearch(by)
		return nil
	}
	stops := d.stops()
	n := len(stops)
	var at int
	if on, ok := d.chosen(m); ok {
		at = slices.Index(stops, on) + by
	} else if at = d.firstStop(); by < 0 {
		at--
	}
	for range n {
		at = (at%n + n) % n
		if row, seen := d.rows.StopAt(stops[at]); seen {
			d.focus.on = stops[at]
			if room := m.geometry().room; row < d.top || row >= d.top+room {
				d.scroll(m, row-room/3)
			}
			return nil
		}
		at += by
	}
	return m.say(text.Const("No links or toggles here"))
}

// firstStop is the first of the stops that is on the first row of the screen or
// below it, or how many there are.
func (d *document) firstStop() int {
	stops := d.stops()
	start := func(i int) int {
		row, _ := d.rows.RowOf(doc.Place{Key: stops[i].Block.Key})
		return row
	}
	i := sort.Search(len(stops), func(i int) bool { return start(i) >= d.top })
	if i > 0 { // the block that begins above may go on
		for b := stops[i-1].Block; i > 0 && stops[i-1].Block == b; {
			i--
		}
	}
	for ; i < len(stops); i++ {
		if row, seen := d.rows.StopAt(stops[i]); seen && row >= d.top {
			break
		}
	}
	return i
}

// openChosen opens the link that is chosen, or folds or unfolds what is.
func (m *model) openChosen(d *document) tea.Cmd {
	s, ok := d.chosen(m)
	switch {
	case !ok:
		return nil
	case s.Link < 0:
		d.foldOne(m, s.Block)
		return nil
	}
	return m.openLink(d, s.Link, false)
}

func (m *model) openInTab(d *document) tea.Cmd {
	s, ok := d.chosen(m)
	if !ok || s.Link < 0 {
		return m.say(text.Const("No link selected (n selects one)"))
	}
	return m.openLink(d, s.Link, true)
}

// moved has the choice be the same link or toggle in the next version, or none
// when it is not there.
func (f *focus) moved(old *doc.Doc, v *version) {
	was := f.on
	f.on = layout.Stop{}
	if was.Block == nil {
		return
	}
	if was.Link < 0 {
		if b := v.moves.Block(was.Block); b != nil && b.Kind == was.Block.Kind {
			f.on = layout.Stop{Block: b, Link: -1}
		}
		return
	}
	k := &old.Links[was.Link]
	p := v.moves.Place(doc.Place{Key: was.Block.Key, Off: int(k.From)})
	b := v.doc.Block(p.Key)
	for i := range v.doc.Links {
		if n := &v.doc.Links[i]; n.Block == b && int(n.From) == p.Off && n.Dest == k.Dest && n.Wiki == k.Wiki && n.Note == k.Note {
			f.on = layout.Stop{Block: b, Link: i}
			return
		}
	}
}

// urlOf is where the terminal itself may lead one from a link, which is nowhere
// for a file: that would not go through what is checked here.
func (d *document) urlOf(link int) text.URL {
	f := &d.focus
	if f.of != d.doc {
		f.of, f.urls = d.doc, map[int]text.URL{}
	}
	u, ok := f.urls[link]
	if !ok {
		if k := &d.doc.Links[link]; k.Note == "" && !k.Wiki {
			u, _ = text.NewURL(k.Dest)
		}
		f.urls[link] = u
	}
	return u
}
