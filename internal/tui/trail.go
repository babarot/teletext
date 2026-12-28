package tui

import (
	"maps"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
)

const (
	// mostPlaces is how many places a tab remembers.
	mostPlaces = 100
	// mostText is how much text of documents that are not open is kept for them,
	// in bytes and for all tabs.
	mostText = 32 << 20
)

// trail is where one was in a tab, and can go back to.
type trail struct{ back, next []*been }

// sides are the places that one goes back to and those ahead, or with forward the
// other way round.
func (t *trail) sides(forward bool) (from, to *[]*been) {
	if forward {
		return &t.next, &t.back
	}
	return &t.back, &t.next
}

// pop takes the last place from a list. None of it stays behind there, where its
// text would not be counted.
func pop(list *[]*been) *been {
	n := len(*list) - 1
	b := (*list)[n]
	(*list)[n], *list = nil, (*list)[:n]
	return b
}

// been is a place in a document, as it was when one left it.
type been struct {
	src Source
	// across tells that one went from it to another tab, and aim what it was to go
	// to then, or nil.
	across bool
	aim    *aim
	// none is for a document without rows. There was no place in it yet, and it
	// is to begin as if it had not been chosen.
	none bool
	// text is the version that the place is in. When it is not whole that was
	// not read, or given up, and there are the key of the place and its line.
	text  string
	slow  int // as in its doc.Seed
	whole bool
	held  spot
	shut  bool // the place was folded away
	line  int
	folds map[doc.Key]bool
	code  int

	// What was known of the file.
	stamp, failed files.Stamp
	there         files.Found
	tried         bool
	err           error

	at int // which one it is of all

	// last is a later version, when it would not be kept otherwise, or nil. The
	// file may be gone since. It has none itself.
	last *been
}

// newest is the last version of the file of b that is kept, to begin with when
// one comes back. It is nil when there is none.
func (m *model) newest(b *been) *been {
	in := b.newer(nil)
	for _, d := range m.all() {
		for _, list := range [][]*been{d.trail.back, d.trail.next} {
			for _, o := range list {
				if o.src.Path == b.src.Path {
					in = o.newer(in)
				}
			}
		}
	}
	return in
}

// newer is the later one of a version, or nil, and those that b keeps.
func (b *been) newer(than *been) *been {
	for ; b != nil; b = b.last {
		if b.whole && (than == nil || b.at > than.at) {
			than = b
		}
	}
	return than
}

// keep has b know of a later version.
func (b *been) keep(last *been) {
	alone := *last
	alone.last = nil
	b.last = &alone
}

// place is where one is in the document, or on the way to.
func (d *document) place(m *model) *been {
	b := d.reviving
	if b == nil {
		return d.here(m)
	}
	now := d.basis
	if d.rows != nil {
		now = d.here(m)
	}
	if d.away != nil {
		now = d.fileOf(now)
		if b.whole && b.text == now.text {
			return d.fileOf(b)
		}
	}
	if now == nil || now == b || b.whole && b.text == now.text {
		return b
	}
	out := *b
	out.keep(now)
	return &out
}

func (d *document) here(m *model) *been {
	m.places++
	b := &been{src: d.src, at: m.places, err: d.err, there: d.there, tried: d.tried, failed: d.failed, stamp: d.stamp}
	if d.doc == nil || d.rows == nil {
		b.none = true
		b.err, b.there, b.tried, b.stamp, b.failed = nil, files.Found{}, false, files.Stamp{}, files.Stamp{}
		return b
	}
	b.src.Heading, b.whole = "", true
	if v := d.next; v != nil { // it is not on the screen yet
		b.stamp = v.stamp
		if b.err == nil {
			b.err = v.err
		}
	}
	if e := d.before; e != nil { // the file is being written anew
		b.text, b.slow, b.held, b.folds, b.code = e.doc.Source(), e.doc.Seed().Slow, e.held, maps.Clone(e.state.Folds), e.code
		b.stamp, b.there, b.tried = files.Stamp{}, files.Found{}, false
		b.line = e.doc.LineOf(e.held.at)
		return b
	}
	b.text, b.slow, b.folds, b.code, b.line = d.doc.Source(), d.doc.Seed().Slow, d.rows.State().Folds, d.code, d.lineRead()
	if d.held != nil {
		b.held = *d.held
	} else {
		b.held = *d.read(m)
	}
	_, shown := d.row(&b.held)
	b.shut = !shown
	return b
}

// remember keeps the place where one is, before one goes to another.
func (m *model) remember(d *document) { m.keepPlaceOf(d, d.place(m)) }

func (m *model) keepPlaceOf(d *document, b *been) {
	t := &d.trail
	given := t.next
	t.next = nil
	t.back = capped(append(t.back, b))
	m.handOn(given)
	trimTexts(m.all(), mostText)
}

// handOn has the places that are left, in any tab, know the last versions of
// those that are given up.
func (m *model) handOn(given []*been) {
	for _, old := range given {
		last := old.newer(nil)
		if last == nil {
			continue
		}
		for _, d := range m.all() {
			for _, list := range [][]*been{d.trail.back, d.trail.next} {
				for _, b := range list {
					if b.src.Path == old.src.Path && b.newer(last) == last {
						b.keep(last)
					}
				}
			}
		}
	}
}

// replace has another document take the place of the one of the tab, which goes
// on in its history.
func (m *model) replace(d *document) tea.Cmd {
	was := m.shown
	d.trail, was.trail = was.trail, trail{}
	for _, in := range [][]*document{m.docs, m.tabs.given} {
		in[slices.Index(in, was)] = d
	}
	m.sortDocs()
	m.nameTabs()
	trimTexts(m.all(), mostText)
	return m.choose(d)
}

// goBack goes to where one was before, or with forward to where one was when one
// went back.
func (m *model) goBack(forward bool) tea.Cmd {
	d := m.doc()
	from, to := d.trail.sides(forward)
	for n := len(*from); n > 0 && (*from)[n-1].none && (*from)[n-1].src.Path == d.src.Path; n-- {
		pop(from) // it leads nowhere
	}
	switch {
	case len(*from) > 0:
	case forward:
		return m.say(text.Const("Nothing to go forward to"))
	default:
		return m.say(text.Const("Nothing to go back to"))
	}
	b := (*from)[len(*from)-1]
	same := b.src.Path == d.src.Path
	if !same && (b.across || d.onlyHere() || m.tabFor(b.src) != nil) { // there are no two tabs of one document
		return m.goAcross(forward)
	}
	m.stopFollowing()
	now := d.place(m).alone()
	pop(from)
	*to = capped(append(*to, now))
	if same {
		d.focus.on, d.aim = layout.Stop{}, nil // one is on the way elsewhere now
		if d.reviving = b.alone(); d.doc == nil && d.basis == nil {
			d.basis = m.newest(b)
		}
		cmd := d.resume(m)
		trimTexts(m.all(), mostText)
		return cmd
	}
	return m.replace(m.again(b))
}

type recalledMsg struct {
	of    *document
	job   *job
	old   *doc.Doc
	now   *doc.Doc // the version that moves lead to, or nil
	moves *doc.Moves
	known *known // or nil
	err   error
}

// resume goes on to the place that the document is on its way to. Without rows it
// brings the document first, and show comes back here. When the place is in
// another version, that is read too.
func (d *document) resume(m *model) tea.Cmd {
	b, now := d.reviving, d.full()
	switch {
	case d.rows != nil:
		giveUp(&d.recalling)
		if !b.whole || b.seed() == now.Seed() {
			d.arriveAt(m, b)
			return nil
		}
	case d.doc != nil || d.recalling != nil || d.basis == nil && d.loading != nil:
		return nil // it comes
	case d.basis == nil:
		return d.open(m)
	default:
		b = d.basis
		giveUp(&d.loading) // the file is looked at after that
		giveUp(&d.looking)
	}
	j, seed, learns := m.newJob(), b.seed(), !d.learned
	d.recalling = j
	return m.background(func() tea.Msg {
		old, err := seed.Parse(j.ctx)
		msg := recalledMsg{of: d, job: j, old: old, now: now, err: err}
		if err == nil && now != nil {
			msg.moves = doc.Match(old, now)
		}
		if err == nil && now == nil && learns {
			msg.known = d.recall(j.ctx, m, old)
		}
		return msg
	})
}

// full is the version that a place can be in: while the file is empty, the one
// before that.
func (d *document) full() *doc.Doc {
	if d.before != nil {
		return d.before.doc
	}
	return d.doc
}

func (d *document) onRecalled(m *model, msg recalledMsg) tea.Cmd {
	if msg.job != d.recalling {
		return nil
	}
	giveUp(&d.recalling)
	b := d.reviving
	switch {
	case msg.err != nil && msg.now == nil:
		d.basis = nil
		return d.resume(m)
	case msg.err != nil:
		b.giveUp()
		return d.resume(m)
	case msg.now != d.full(): // it was read again meanwhile
		return d.resume(m)
	case msg.now == nil:
		b = d.basis
		d.doc, d.recalled = msg.old, true
		if d.away == nil {
			d.stamp, d.there, d.tried, d.failed, d.err = b.stamp, b.there, b.tried, b.failed, b.err
			d.came = msg.known
		}
		return d.layOut(m)
	}
	moved := *b
	moved.held.moved(msg.old, msg.moves)
	moved.folds = layout.State{Folds: b.folds}.Moved(msg.old, msg.moves).Folds
	moved.text, moved.slow = msg.now.Source(), msg.now.Seed().Slow
	d.arriveAt(m, &moved)
	return nil
}

// arriveAt has the rows that are there be as they were at a place.
func (d *document) arriveAt(m *model, b *been) {
	d.reviving, d.touched = nil, true
	held := b.in(d.full())
	if e := d.before; e != nil { // which has it be so once there is text again
		if b.folds != nil {
			e.state.Folds = b.folds
		}
		e.held, e.code, e.state.Shift = held, b.code, b.code
		return
	}
	was := d.top
	state := d.rows.State()
	if b.folds != nil {
		state.Folds = b.folds
	}
	state.Shift = b.code
	d.rows.Adopt(state)
	d.code = d.rows.Shift(b.code)
	d.held = &held
	if _, shown := d.row(d.held); !shown && !b.shut {
		d.rows.Reveal(d.held.at)
	}
	d.settle(m)
	if d.top != was {
		m.bar.moved = true
	}
}

// seed is what the version of the place is made of. The keys in one are those in
// another only if this is the same: the same text can have been given less time.
func (b *been) seed() doc.Seed { return doc.Seed{Source: b.text, Slow: b.slow} }

// in is where the place is in a version of its document, which is its own unless
// it was moved or its text is not kept.
func (b *been) in(now *doc.Doc) spot {
	switch h := b.held; {
	case h == spot{}: // it was never read
		return spot{head: true}
	case h.head, h.end, b.whole && b.seed() == now.Seed(), now.Block(h.at.Key) != nil:
		return h
	default:
		return spot{at: placeOn(now, b.line)}
	}
}

// placeOn is the last block that begins on a line of the source, or before it.
func placeOn(in *doc.Doc, line int) (p doc.Place) {
	for b := range in.All() {
		if in.Line(b.From) > line {
			break
		}
		if b.Holds() {
			p.Key = b.Key
		}
	}
	return p
}

// giveUp has the place be without its text.
func (b *been) giveUp() {
	b.text, b.whole = "", false
	b.stamp, b.failed, b.there, b.tried, b.err = files.Stamp{}, files.Stamp{}, files.Found{}, false, nil
}

// says is a text as the document has it, if that is what it says or will say.
func (d *document) says(src string) (its string, ok bool) {
	switch {
	case d.doc != nil && d.doc.Source() == src:
		return d.doc.Source(), true
	case d.basis != nil && d.basis.text == src:
		return d.basis.text, true
	}
	return "", false
}

// trimTexts gives up the texts of the oldest places until those of all tabs are
// no more than most bytes. What an open document says is there anyway. The text
// of a file that is gone, or can be read only once, goes last.
func trimTexts(docs []*document, most int) {
	type version struct {
		by   []*been
		size int
		last int // the newest place in it
		lost bool
	}
	sum := 0
	var all []*been
	for _, d := range docs {
		for _, list := range [][]*been{d.trail.back, d.trail.next, {d.reviving}} { // which it may have left on its way
			for _, b := range list {
				for ; b != nil; b = b.last {
					if b.whole {
						all, sum = append(all, b), sum+len(b.text)
					}
				}
			}
		}
	}
	if sum <= most {
		return
	}
	byPath := map[string][]*version{}
	var versions []*version
	sum = 0
	for _, b := range all {
		path, src := b.src.Path, b.text
		open := slices.IndexFunc(docs, func(d *document) bool {
			_, ok := d.says(src)
			return ok && d.src.Path == path
		})
		if open >= 0 {
			b.text, _ = docs[open].says(src) // the same bytes, also when it was read again
			continue
		}
		i := slices.IndexFunc(byPath[path], func(v *version) bool { return v.by[0].text == src })
		if i < 0 {
			v := &version{size: len(src)}
			byPath[path], versions = append(byPath[path], v), append(versions, v)
			i, sum = len(byPath[path])-1, sum+len(src)
		}
		v := byPath[path][i]
		if len(v.by) > 0 {
			b.text = v.by[0].text // the same bytes once
		}
		v.by, v.last, v.lost = append(v.by, b), max(v.last, b.at), v.lost || b.err != nil || b.src.Look == nil
	}
	slices.SortFunc(versions, func(a, b *version) int {
		if a.lost != b.lost {
			if a.lost {
				return 1
			}
			return -1
		}
		return a.last - b.last
	})
	for _, v := range versions {
		if sum <= most {
			return
		}
		sum -= v.size
		for _, b := range v.by {
			b.giveUp()
		}
	}
}
