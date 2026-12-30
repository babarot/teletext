package tui

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
	"weak"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/state"
	"github.com/babarot/teletext/internal/text"
)

const (
	// keepAfter is how long after a change the place is written, also while one
	// goes on scrolling. So much is lost when the program is killed.
	keepAfter = 3 * time.Second
	// recallTime is how long a document waits for what is known of it.
	recallTime = time.Second
	// keepWait is how long the end of the program waits for all to be written.
	keepWait = 2 * time.Second
	// tidyAfter is how long after the first document is on the screen old ones are
	// forgotten. It is not to slow the start down.
	tidyAfter = 200 * time.Millisecond
	// mostFolds is how many blocks that were folded by hand are kept.
	mostFolds = 5000
)

// Keeper is a *state.Store.
type Keeper interface {
	Load(path string) (state.Record, error)
	Save(ctx context.Context, path string, c state.Change) (made bool, err error)
	Marked(ctx context.Context) ([]state.Record, error)
	Tidy(ctx context.Context) error
}

// remembered is what a document has for the next time it is opened.
type remembered struct {
	// learned tells that what was known of it was used, and came is that until
	// then. An empty file does not count: one may be writing it.
	learned bool
	came    *known
	// blind tells that nobody could look what was known. Then neither the place
	// nor the folds are written before the user changes them: what is there would
	// be lost to a document that was only opened.
	blind   bool
	touched bool             // it was scrolled
	folds   map[doc.Key]bool // as they were at first
	marks   []bookmark       // in full
}

// known is what is known of a document from another time, in the version that is
// there now.
type known struct {
	place *been // or nil
	folds map[doc.Key]bool
	marks []bookmark
	blind bool
}

// page is what is to be written of a document, as it is at one moment. Nothing in
// it changes any more, so that the rest can be done in the background.
type page struct {
	path    string
	doc     *doc.Doc
	reading *reading         // or nil, to leave what is there
	folds   map[doc.Key]bool // the same
	marks   []bookmark       // those that were added or moved here
	gone    []string         // the bookmarks that were taken away
	again   bool             // to write once more where it was read and what was folded, as given last
	asked   bool             // the user has asked for it, and is to know if it fails
}

type reading struct {
	at   spot
	shut bool
	code int
}

// keeper writes in the background, one document after the other, and knows what
// is not written yet.
type keeper struct {
	store Keeper // or nil

	mu    sync.Mutex
	desks map[string]*desk // by path
	busy  chan struct{}    // closed once nobody writes, or nil
	late  int              // how many reads did not come back in time
	sum   string           // of the document that was written last
	of    weak.Pointer[doc.Doc]
}

// desk has what is still to be written of a document. Only given is for the
// screen, which must not wait for the rest.
type desk struct {
	// These are under the mutex of the keeper. again tells that there is a change
	// to be written besides what is given.
	given        []page
	asked, again bool

	mu     sync.Mutex
	asks   bool // the user waits to be told if the change is not written
	change state.Change
	saving state.Change // on its way, and to be tried again if it fails
	failed error        // why change was not written the last time
	// known are the bookmarks as this teletext has seen or written them last.
	known map[string]state.Bookmark
	// last is where it was read and what was folded, if the page that was given last
	// had it. One of a document that was only opened has neither.
	last state.Change
	in   weak.Pointer[doc.Doc] // the version whose bookmarks were looked at last
}

func newKeeper(s Keeper) *keeper { return &keeper{store: s, desks: map[string]*desk{}} }

func (k *keeper) desk(path string) *desk {
	d := k.desks[path]
	if d == nil {
		d = &desk{known: map[string]state.Bookmark{}}
		k.desks[path] = d
	}
	return d
}

// put has a page be written the next time that work runs.
func (k *keeper) put(p page) {
	k.mu.Lock()
	defer k.mu.Unlock()
	d := k.desk(p.path)
	whole := func(p page) bool { return p.doc != nil && p.reading != nil && p.folds != nil }
	// The document may have been closed since, and opened without what is known
	has := func(last page) bool {
		ids := map[string]bool{}
		for _, b := range p.marks {
			ids[b.id] = true
		}
		for _, id := range p.gone {
			ids[id] = true
		}
		return !slices.ContainsFunc(last.marks, func(b bookmark) bool { return !ids[b.id] })
	}
	// What a later one says as well need not be written before
	for n := len(d.given); n > 0; n = len(d.given) {
		last := d.given[n-1]
		if p.doc == nil || !whole(p) && (last.reading != nil || last.folds != nil) || !has(last) {
			break
		}
		p.gone = slices.Concat(last.gone, p.gone)
		d.given = d.given[:n-1]
	}
	d.given, d.asked = append(d.given, p), d.asked || p.asked
}

func (k *keeper) sumOf(d *doc.Doc) string {
	is := weak.Make(d)
	k.mu.Lock()
	sum, same := k.sum, k.of == is
	k.mu.Unlock()
	if same {
		return sum
	}
	sum = state.Sum(d.Source())
	k.mu.Lock()
	defer k.mu.Unlock()
	k.sum, k.of = sum, is
	return sum
}

// digest has the pages that were given be changes. It is called with the mutex of
// the desk.
func (k *keeper) digest(d *desk) {
	k.mu.Lock()
	given := d.given
	d.asks = d.asks || d.asked
	d.given, d.asked, d.again = nil, false, d.again || len(d.given) > 0
	k.mu.Unlock()
	for _, p := range given {
		c := state.Change{Remove: p.gone}
		if p.again {
			c.Reading, c.Folds = d.last.Reading, d.last.Folds
		}
		if p.doc != nil {
			c = d.changeOf(p, k.sumOf(p.doc))
			d.last = state.Change{Reading: c.Reading, Folds: c.Folds}
		}
		for _, id := range p.gone {
			delete(d.known, id)
		}
		d.change = d.change.Then(c)
	}
}

func (d *desk) changeOf(p page, sum string) state.Change {
	c := state.Change{Remove: p.gone}
	var places []doc.Place
	if p.reading != nil {
		places = append(places, p.reading.at.at)
	}
	var marks []bookmark
	if len(p.marks) > 0 {
		d.in = weak.Make(p.doc)
	}
	for _, b := range p.marks {
		if was, ok := d.known[b.id]; !ok || was.Sum != sum || was.Trace.Place != b.at {
			marks, places = append(marks, b), append(places, b.at)
		}
	}
	traces := p.doc.Traces(places)
	if r := p.reading; r != nil {
		c.Reading = &state.Reading{Sum: sum, Trace: traces[0], Below: r.at.below, Head: r.at.head, End: r.at.end, Shut: r.shut, Code: r.code}
		traces = traces[1:]
	}
	for i, b := range marks {
		now := state.Bookmark{ID: b.id, Made: b.made, Sum: sum, Trace: traces[i]}
		if was, ok := d.known[b.id]; ok {
			c.Move = append(c.Move, state.Move{Was: was, Now: now})
		} else {
			c.Add = append(c.Add, now)
		}
		d.known[b.id] = now
	}
	if p.folds != nil {
		c.Folds = &state.Folds{Sum: sum}
		for b := range p.doc.All() {
			if open, ok := p.folds[b.Key]; ok && len(c.Folds.Blocks) < mostFolds {
				c.Folds.Blocks = append(c.Folds.Blocks, state.Fold{Key: b.Key, Open: open})
			}
		}
	}
	return c
}

// written tells what became of what was given.
type written struct {
	made bool  // something is known now of a document that nothing was of
	err  error // the last one
	lost error // why something is not kept that was asked for
}

// work writes all there is, unless someone does already, who goes on then. Until
// when is told by other.
func (k *keeper) work(ctx context.Context) (out written, other <-chan struct{}) {
	k.mu.Lock()
	if is := k.busy; is != nil {
		k.mu.Unlock()
		return out, is
	}
	busy := make(chan struct{})
	k.busy = busy
	defer close(busy)
	for {
		var path string
		var d *desk
		for p, is := range k.desks {
			if len(is.given) > 0 || is.again {
				path, d = p, is
				break
			}
		}
		if d == nil {
			k.busy = nil
			k.mu.Unlock()
			return out, nil
		}
		k.mu.Unlock()
		made, asked, err := k.write(ctx, path, d)
		out.made = out.made || made
		if err != nil {
			out.err = err
			if asked {
				out.lost = err
			}
		}
		k.mu.Lock()
	}
}

func (k *keeper) write(ctx context.Context, path string, d *desk) (made, asked bool, err error) {
	d.mu.Lock()
	k.digest(d)
	k.mu.Lock()
	d.again = false
	k.mu.Unlock()
	asked, d.asks = d.asks, false
	d.saving, d.change = d.change, state.Change{}
	c := d.saving
	d.mu.Unlock()
	if !c.Empty() {
		made, err = k.store.Save(ctx, path, c)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failed = err; err != nil {
		d.change = d.saving.Then(d.change)
	}
	d.saving = state.Change{}
	return made, asked, err
}

// finish writes all there is, and what has failed before, and waits for it.
func (k *keeper) finish(ctx context.Context) written {
	k.mu.Lock()
	for _, d := range k.desks {
		d.again = true
	}
	k.mu.Unlock()
	for {
		is, other := k.work(ctx)
		if other == nil {
			return is
		}
		<-other
	}
}

// unkept is why bookmarks that were added, moved or taken away are not written, or
// nil when they are. slow is for those that nobody could write so far. The end of
// the program waits for it, so no document is looked through.
func (k *keeper) unkept(slow error) error {
	k.mu.Lock()
	paths := slices.Sorted(maps.Keys(k.desks))
	k.mu.Unlock()
	for _, path := range paths {
		k.mu.Lock()
		d := k.desk(path)
		k.mu.Unlock()
		d.mu.Lock()
		k.mu.Lock()
		given := d.given
		k.mu.Unlock()
		lost, why := d.hasMarks(given), cmp.Or(d.failed, slow)
		d.mu.Unlock()
		if lost {
			return why
		}
	}
	return nil
}

// hasMarks reports whether bookmarks are to be written, with what was given and is
// no change yet. It is called with the mutex of the desk.
func (d *desk) hasMarks(given []page) bool {
	for _, c := range []state.Change{d.saving, d.change} {
		if len(c.Add)+len(c.Move)+len(c.Remove) > 0 {
			return true
		}
	}
	return slices.ContainsFunc(given, func(p page) bool {
		return len(p.gone) > 0 || slices.ContainsFunc(p.marks, func(b bookmark) bool {
			was, ok := d.known[b.id]
			return !ok || was.Trace.Place != b.at || d.in != weak.Make(p.doc)
		})
	})
}

// pending is what is not written yet of a document.
func (k *keeper) pending(path string) (out []state.Change) {
	k.mu.Lock()
	d := k.desk(path)
	k.mu.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	k.digest(d)
	for _, c := range []state.Change{d.saving, d.change} {
		if !c.Empty() {
			out = append(out, c)
		}
	}
	return out
}

// load is the record of a document with what is not written yet.
func (k *keeper) load(path string) (state.Record, error) {
	pending := k.pending(path)
	r, err := k.store.Load(path)
	for _, c := range pending {
		r = r.With(c)
	}
	k.know(r)
	return r, err
}

// know takes down the bookmarks of a record, to tell later what became of them.
func (k *keeper) know(r state.Record) {
	if len(r.Bookmarks) == 0 {
		return
	}
	k.mu.Lock()
	d := k.desk(r.Path)
	k.mu.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, b := range r.Bookmarks {
		d.known[b.ID] = b
	}
}

// recall finds what is known of a document in the version that was just read. It
// does not wait long for that, nor at all while there is a read that never came
// back.
func (k *keeper) recall(ctx context.Context, path string, now *doc.Doc) *known {
	k.mu.Lock()
	stuck := k.late > 0
	k.mu.Unlock()
	if stuck {
		return &known{blind: true}
	}
	type result struct {
		r   state.Record
		err error
	}
	done := make(chan result, 1)
	over, gaveUp := false, false // under the mutex
	go func() {
		r, err := k.load(path)
		done <- result{r, err}
		k.mu.Lock()
		defer k.mu.Unlock()
		if over = true; gaveUp {
			k.late--
		}
	}()
	limit := time.NewTimer(recallTime)
	defer limit.Stop()
	select {
	case got := <-done:
		out := k.find(got.r, now)
		out.blind = got.err != nil
		return out
	case <-limit.C:
	case <-ctx.Done():
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if !over {
		gaveUp = true
		k.late++
	}
	return &known{blind: true}
}

// find has a record be of the version that is there now.
func (k *keeper) find(r state.Record, now *doc.Doc) *known {
	out := &known{folds: map[doc.Key]bool{}}
	if r.Reading == nil && r.Folds == nil && len(r.Bookmarks) == 0 {
		return out
	}
	sum := k.sumOf(now)
	if r.Folds != nil {
		keys := make([]doc.Key, len(r.Folds.Blocks))
		for i, f := range r.Folds.Blocks {
			keys[i] = f.Key
		}
		for i, b := range now.Alike(keys) {
			if b != nil {
				out.folds[b.Key] = r.Folds.Blocks[i].Open
			}
		}
	}
	marks := r.Bookmarks
	if r.Reading != nil { // which is looked for in the same go
		marks = append(slices.Clip(marks), state.Bookmark{Sum: r.Reading.Sum, Trace: r.Reading.Trace})
	}
	places := findMarks(marks, now, sum)
	for i, b := range r.Bookmarks {
		out.marks = append(out.marks, bookmark{id: b.ID, made: b.Made, at: places[i]})
	}
	if is := r.Reading; is != nil {
		p, same := places[len(places)-1], is.Sum == sum
		held := spot{at: p, below: is.Below, head: is.Head, end: is.End && same}
		if b := now.Block(p.Key); !same && !is.Head && (b == nil || b.Key.Hash != is.Trace.Key.Hash || b.Kind != is.Trace.Key.Kind) {
			held.below = 0 // what was between is another now
		}
		out.place = &been{text: now.Source(), slow: now.Seed().Slow, whole: true, held: held, shut: is.Shut, folds: out.folds, code: is.Code}
	}
	return out
}

// findMarks is where bookmarks are in a version of their document.
func findMarks(marks []state.Bookmark, now *doc.Doc, sum string) []doc.Place {
	out := make([]doc.Place, len(marks))
	for _, same := range []bool{true, false} {
		var at []int
		var traces []doc.Trace
		for i, b := range marks {
			if (b.Sum == sum) == same {
				at, traces = append(at, i), append(traces, b.Trace)
			}
		}
		if len(at) == 0 {
			continue
		}
		for i, p := range now.Find(traces, same) {
			out[at[i]] = p
		}
	}
	return out
}

// keeping is what the screen knows of what is kept.
type keeping struct {
	*keeper
	due    timer
	last   glance // when that was started
	tidies bool
	first  timer
	failed string // what was logged last
}

// glance tells cheaply whether something may have changed that is to be kept.
type glance struct {
	of              *document
	doc             *doc.Doc
	top, code, rows int
}

type writtenMsg struct{ written }

type tidiedMsg struct{ err error }

// keeps reports whether anything is to be kept of the document. What can be read
// only once is another one the next time.
func (m *model) keeps(d *document) bool {
	return m.keeping.store != nil && d.src.Path != "" && d.src.Look != nil && !d.src.Vague
}

// recall is that of the keeper, for a document that has not learned yet.
func (d *document) recall(ctx context.Context, m *model, now *doc.Doc) *known {
	if !m.keeps(d) {
		return nil
	}
	return m.keeping.recall(ctx, d.src.Path, now)
}

// learn takes in what was known of the document, and gives where it was read, or
// nil. The rows are there by now.
func (d *document) learn(m *model) *been {
	is := d.came
	if d.learned || is == nil || len(d.doc.Blocks) == 0 {
		return nil
	}
	d.learned, d.came = true, nil
	d.blind = is.blind
	d.marks = slices.DeleteFunc(is.marks, func(b bookmark) bool { return m.book.removed[b.id] })
	if len(is.folds) > 0 {
		state := d.rows.State()
		state.Folds = maps.Clone(is.folds)
		d.rows.Adopt(state)
	}
	d.folds = d.rows.State().Folds
	return is.place
}

// keepSoon has what changed on the screen be written a while later. It is called
// after everything.
func (m *model) keepSoon() tea.Cmd {
	d, k := m.doc(), &m.keeping
	if d.coming || d.rows == nil || !m.keeps(d) {
		return nil
	}
	now := glance{d, d.doc, d.top, d.code, d.rows.Len()}
	if k.last.of != d { // the one before was written when it was left
		k.last = now
		k.due.stop()
	}
	if now == k.last || k.due.runs() {
		return nil
	}
	k.last = now
	return k.due.after(keepAfter, func() tea.Cmd { return m.keepDoc(m.doc(), nil, false) })
}

// keepDoc writes what there is to keep of a document, and that some bookmarks are
// gone.
func (m *model) keepDoc(d *document, gone []string, asked bool) tea.Cmd {
	if p, ok := d.page(m); ok {
		p.gone, p.asked = gone, asked
		return m.keepPage(p)
	}
	return nil
}

func (m *model) keepPage(p page) tea.Cmd {
	m.keeping.put(p)
	ctx := context.WithoutCancel(m.ctx) // the end of the program waits for it
	return m.background(func() tea.Msg {
		is, _ := m.keeping.work(ctx)
		return writtenMsg{is}
	})
}

// page is what is to be kept of the document now, if it was on the screen.
func (d *document) page(m *model) (page, bool) {
	if !m.keeps(d) || d.rows == nil && d.away == nil || !d.learned {
		return page{}, false
	}
	if d.away != nil { // it was given when the document was left
		return page{path: d.src.Path, again: true}, true
	}
	p := page{path: d.src.Path, doc: d.full()}
	for _, b := range d.marks {
		if b.mine {
			p.marks = append(p.marks, b)
		}
	}
	r := reading{code: d.code}
	folds := d.rows.State().Folds
	if e := d.before; e != nil {
		r.at, r.code, folds = e.held, e.code, maps.Clone(e.state.Folds)
	} else {
		r.at = d.reads(m)
		_, shown := d.row(&r.at)
		r.shut = !shown
	}
	if d.reviving == nil && (!d.blind || d.touched) { // else one is on the way to another place
		p.reading = &r
	}
	if !d.blind || !maps.Equal(folds, d.folds) {
		if folds == nil {
			folds = map[doc.Key]bool{}
		}
		p.folds = folds
	}
	return p, true
}

// reads is the spot that is read now. One that is at the end reads something else
// as that grows, but not while all is on the screen, or in the back.
func (d *document) reads(m *model) spot {
	if d.held != nil && (!d.held.end || d != m.doc() || d.coming || d.maxTop(m) <= d.rows.First()) {
		return *d.held
	}
	return *d.read(m)
}

func (m *model) onWritten(msg writtenMsg) tea.Cmd {
	k := &m.keeping
	if msg.lost != nil {
		m.notKept(text.Clean(reason(msg.lost).Error()).Line())
	}
	switch {
	case msg.err == nil:
		k.failed = ""
	case msg.err.Error() != k.failed: // else the log would be full of it
		k.failed = msg.err.Error()
		m.log.Warn("cannot keep what is known of a document", logging.KeyError, msg.err)
	}
	if !msg.made {
		return nil
	}
	return m.tidy()
}

// tidy has the documents be forgotten that were not read for long, when there are
// too many. That is looked at once at the start too: one who reads only for a
// moment adds each document at the end, when nothing is to be waited for.
func (m *model) tidy() tea.Cmd {
	k := &m.keeping
	if k.store == nil || k.tidies {
		return nil
	}
	k.tidies = true
	return m.background(func() tea.Msg { return tidiedMsg{k.store.Tidy(m.ctx)} })
}

func (m *model) onTidied(msg tidiedMsg) {
	m.keeping.tidies = false
	if msg.err != nil && m.ctx.Err() == nil {
		m.log.Warn("cannot forget old documents", logging.KeyError, msg.err)
	}
}

// finishKeeping writes where all documents are read that were on the screen,
// also those that nobody moved: the last one to close a document has the say. The
// error is for the user, who has asked for the bookmarks. Of the rest the log tells.
func (m *model) finishKeeping() error {
	if m.keeping.store == nil {
		return nil
	}
	for _, d := range m.docs {
		if p, ok := d.page(m); ok {
			m.keeping.put(p)
		}
	}
	done := make(chan written, 1)
	go func() { done <- m.keeping.finish(context.WithoutCancel(m.ctx)) }()
	select {
	case is := <-done:
		if is.err != nil {
			m.log.Warn("cannot keep what is known of a document", logging.KeyError, is.err)
		}
	case <-time.After(keepWait):
		m.log.Warn("cannot keep what is known of a document", logging.KeyError, errSlowDisk)
	}
	if why := m.keeping.unkept(errSlowDisk); why != nil {
		return fmt.Errorf("Bookmark not kept: %w", reason(why)) //nolint:revive,staticcheck // as it is on the screen
	}
	return nil
}
