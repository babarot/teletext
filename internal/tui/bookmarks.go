package tui

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/state"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/popup"
)

const (
	bookCells = 60
	// bookName is the most that the name of a file takes in the list, and
	// bookHeading where the headings begin.
	bookName, bookHeading = 20, 23
	// headTime is how long the list waits for one file, to tell the headings.
	headTime = time.Second
)

// bookmark is a place that the user wants to find again.
type bookmark struct {
	id   string
	made int64 // in milliseconds
	at   doc.Place
	// mine tells that it was added or moved here, so that it is to be written.
	mine bool
}

func (m *model) notKept(why text.Line) {
	m.warn(aboutBookmarks, text.Concat(text.Const("Bookmark not kept: "), why))
}

// addBookmark is for the first row on the screen.
func (m *model) addBookmark(d *document) tea.Cmd {
	refuse := func(why text.Line) tea.Cmd {
		m.warn(aboutBookmarks, why)
		return nil
	}
	switch {
	case d.src.Path == "":
		return refuse(text.Const("Cannot bookmark standard input"))
	case d.src.Look == nil:
		return refuse(text.Const("Cannot bookmark, this can be read only once"))
	}
	first := d.rows.Rows(d.top, d.top+1)
	if len(first) == 0 || d.before != nil {
		return m.say(text.Const("Nothing to bookmark"))
	}
	at, _ := d.rows.PlaceAt(d.top)
	if frontSummary(first[0]) {
		at = doc.Place{Key: first[0].Block.Key}
	}
	row, _ := d.rows.RowOf(at)
	for _, b := range d.marks {
		if is, shown := d.rows.RowOf(b.at); b.at == at || shown && is == row {
			return m.say(text.Const("Already bookmarked (' lists them)"))
		}
	}
	d.marks = append(d.marks, bookmark{id: rand.Text(), made: time.Now().UnixMilli(), at: at, mine: true})
	if !m.keeps(d) {
		m.notKept(text.Const("the directory of the file cannot be found"))
		return nil
	}
	return tea.Batch(m.say(text.Const("Bookmarked (' lists them)")), m.keepDoc(d, nil, true))
}

// moveMarks has the bookmarks be in the next version. Most were moved in the
// background, and the rest came while that went on. It is called before the
// document is that version.
func (d *document) moveMarks(v *version) {
	if len(d.marks) == 0 || d.before != nil { // they stay in the one before it was empty
		return
	}
	var late []int
	var places []doc.Place
	d.marks = slices.Clone(d.marks)
	for i, b := range d.marks {
		if at, ok := v.marks[b.id]; ok {
			d.marks[i].at = at
		} else {
			late, places = append(late, i), append(places, b.at)
		}
		d.marks[i].mine = true
	}
	for i, at := range v.moves.Places(places) {
		d.marks[late[i]].at = at
	}
}

// movedMarks is where bookmarks are in the next version.
func movedMarks(marks []bookmark, moves *doc.Moves) map[string]doc.Place {
	places := make([]doc.Place, len(marks))
	for i, b := range marks {
		places[i] = b.at
	}
	out := make(map[string]doc.Place, len(marks))
	for i, at := range moves.Places(places) {
		out[marks[i].id] = at
	}
	return out
}

// book is what is known of the bookmarks of documents that are not open. It is
// read each time that the list is opened: another teletext may have added some.
type book struct {
	reading *job // or nil
	late    timer
	rest    []state.Record
	changes int // how often what is here has changed
	// removed are those that were taken away here, by their IDs. A read that began
	// before may still bring one.
	removed map[string]bool

	// heads tells of files that are not open. asking is the one that is read, and
	// hung are those that did not answer yet.
	heads  map[string]headings
	asking string
	hung   map[string]bool
}

// headings are what a file has above its bookmarks, by their IDs.
type headings struct {
	gone  bool // there is no such file
	names map[string]text.Line
}

type markedMsg struct {
	job  *job
	rest []state.Record
	// now are the bookmarks of documents that are open, as they are in the file.
	now map[*document]found
	err error
}

// found are bookmarks in a version of a document, and those that it had when one
// began to look.
type found struct {
	in    *doc.Doc // or nil when its tree was let go of
	seed  doc.Seed // of the tree
	marks []bookmark
	heads map[string]text.Line // of those that are new, when there was no tree
	had   map[string]bool
}

type aboveMsg struct {
	path string
	is   headings
	hung bool
}

// answeredMsg tells that a file that did not answer has done so.
type answeredMsg struct{ path string }

// showBookmarks opens the list, once it is known that there are some.
func (m *model) showBookmarks() tea.Cmd {
	return tea.Batch(m.readBookmarks(), m.book.late.after(patience, func() tea.Cmd { return m.openPopup(bookmarksPopup) }))
}

// readBookmarks reads what is kept of all documents.
func (m *model) readBookmarks() tea.Cmd {
	m.stopBook()
	j, k := m.newJob(), m.keeping.keeper
	m.book.reading = j
	open := map[string]*document{}
	now := map[*document]found{}
	for _, d := range m.docs {
		if d.learned && m.keeps(d) {
			had := map[string]bool{}
			for _, b := range d.marks {
				had[b.id] = true
			}
			is := found{in: d.full(), seed: d.seed(), had: had}
			open[d.src.Path], now[d] = d, is
		}
	}
	return m.background(func() tea.Msg {
		all, err := k.marked(j.ctx)
		msg := markedMsg{job: j, now: map[*document]found{}, err: err}
		if err == nil {
			msg.now = now
		}
		for _, r := range all {
			d := open[r.Path]
			if d == nil {
				msg.rest = append(msg.rest, r)
				continue
			}
			is := now[d]
			var fresh []state.Bookmark
			for _, b := range r.Bookmarks {
				if !is.had[b.ID] {
					fresh = append(fresh, b)
				}
			}
			at := map[string]doc.Place{}
			if len(fresh) > 0 && is.in == nil {
				if is.in, err = is.seed.Parse(j.ctx); err != nil {
					return nil
				}
				is.heads = map[string]text.Line{}
			}
			if len(fresh) > 0 {
				k.know(state.Record{Path: r.Path, Bookmarks: fresh}) // and leave the others: this one may be behind
				for i, p := range findMarks(fresh, is.in, k.sumOf(is.in)) {
					at[fresh[i].ID] = p
					if is.heads != nil {
						is.heads[fresh[i].ID] = headingAbove(is.in, p)
					}
				}
				is.in = nil // which may be large, and is not needed any more
			}
			for _, b := range r.Bookmarks {
				is.marks = append(is.marks, bookmark{id: b.ID, made: b.Made, at: at[b.ID]})
			}
			msg.now[d] = is
		}
		return msg
	})
}

// marked are the records with bookmarks, with what is not written yet.
func (k *keeper) marked(ctx context.Context) ([]state.Record, error) {
	if k.store == nil {
		return nil, errNoStore
	}
	k.mu.Lock()
	var paths []string
	for path := range k.desks {
		paths = append(paths, path)
	}
	k.mu.Unlock()
	pending := map[string][]state.Change{}
	for _, path := range paths {
		if of := k.pending(path); len(of) > 0 {
			pending[path] = of
		}
	}
	all, err := k.store.Marked(ctx)
	for i, r := range all {
		for _, c := range pending[r.Path] {
			r = r.With(c)
		}
		all[i] = r
		delete(pending, r.Path)
	}
	for path, of := range pending {
		r := state.Record{Path: path}
		for _, c := range of {
			r = r.With(c)
		}
		all = append(all, r)
	}
	return slices.DeleteFunc(all, func(r state.Record) bool { return len(r.Bookmarks) == 0 }), err
}

var errNoStore = errors.New("nothing is kept")

// stopBook gives up what goes on for a list that is not to come any more.
func (m *model) stopBook() {
	giveUp(&m.book.reading)
	m.book.late.stop()
}

func (m *model) onMarked(msg markedMsg) tea.Cmd {
	is := &m.book
	if msg.job != is.reading {
		return nil
	}
	m.stopBook()
	if msg.err != nil && !errors.Is(msg.err, errNoStore) { // some may be missing
		m.log.Warn("cannot read all bookmarks", logging.KeyError, msg.err)
	}
	is.rest = nil
	for _, r := range msg.rest {
		r.Bookmarks = slices.DeleteFunc(slices.Clone(r.Bookmarks), func(b state.Bookmark) bool { return is.removed[b.ID] })
		is.rest = append(is.rest, r)
	}
	is.heads = map[string]headings{}
	is.changes++
	for d, f := range msg.now {
		if d.seed() == f.seed { // else the next time
			if d.away != nil {
				maps.Copy(d.away.heads, f.heads)
			}
			d.takeMarks(f, is.removed)
		}
	}
	any := len(m.bookmarks()) > 0
	open := m.over != nil && m.over.kind == bookmarksPopup
	switch {
	case any && !open:
		return m.openPopup(bookmarksPopup)
	case !any:
		if open {
			m.closePopup()
		}
		return m.say(text.Const("No bookmarks yet (m adds one)"))
	}
	return nil
}

// takeMarks takes in what other teletext did to the bookmarks of the document.
func (d *document) takeMarks(f found, removed map[string]bool) {
	there := map[string]bookmark{}
	for _, b := range f.marks {
		there[b.id] = b
	}
	var out []bookmark
	is := map[string]bool{}
	for _, b := range d.marks {
		if _, ok := there[b.id]; ok || !f.had[b.id] {
			out, is[b.id] = append(out, b), true
		}
	}
	for _, b := range f.marks {
		if !is[b.id] && !removed[b.id] {
			out = append(out, b)
		}
	}
	d.marks = out
}

// bookRow is a bookmark in the list.
type bookRow struct {
	id, path string
	made     int64
	of       *document // or nil, when it is not open or was not read yet
	at       doc.Place // in of
	kept     state.Bookmark
}

// bookmarks are all there are, the newest first.
func (m *model) bookmarks() []bookRow {
	var out []bookRow
	read := map[string]bool{}
	for _, d := range m.docs {
		if !d.learned && len(d.marks) == 0 {
			continue
		}
		read[d.src.Path] = true
		for _, b := range d.marks {
			out = append(out, bookRow{id: b.id, path: d.src.Path, made: b.made, of: d, at: b.at})
		}
	}
	for _, r := range m.book.rest {
		if read[r.Path] {
			continue
		}
		for _, b := range r.Bookmarks {
			out = append(out, bookRow{id: b.ID, path: r.Path, made: b.Made, kept: b})
		}
	}
	slices.SortFunc(out, func(a, b bookRow) int {
		return cmp.Or(cmp.Compare(b.made, a.made), cmp.Compare(a.path, b.path), cmp.Compare(a.id, b.id))
	})
	return out
}

// headingAbove is the last heading up to a place.
func headingAbove(d *doc.Doc, p doc.Place) text.Line {
	line := d.LineOf(p)
	if i := sort.Search(len(d.Headings), func(i int) bool { return d.Line(d.Headings[i].From) > line }); i > 0 {
		return nameOfHeading(d.Headings[i-1])
	}
	return text.Line{}
}

// bookList is the list of the bookmarks.
type bookList struct {
	m     *model
	rows  []bookRow
	heads []text.Line // of each row
	made  []bookKey   // what the rows are for
}

// bookNote is the row that tells that there may be more.
type bookNote struct{}

// bookKey tells whether the bookmarks of a document are the same as before.
type bookKey struct {
	of      *document
	doc     *doc.Doc
	marks   *bookmark
	n       int
	learned bool
	changes int
}

func (l *bookList) Title() text.Line { return text.Const("Bookmarks") }
func (l *bookList) Widest() int      { return bookCells }
func (l *bookList) Need() int        { return l.Len() }
func (l *bookList) Head(i int) bool  { return i == len(l.rows) }

func (l *bookList) Len() int {
	if l.m.book.reading != nil {
		return len(l.rows) + 1 // and that there may be more
	}
	return len(l.rows)
}

func (l *bookList) ID(i int) any {
	if l.Head(i) {
		return bookNote{}
	}
	return l.rows[i].id
}

func (l *bookList) Hints() []popup.Hint {
	return []popup.Hint{
		{Key: "enter", Says: text.Const("⏎"), Does: text.Const("go")},
		{Key: "x", Says: text.Const("x"), Does: text.Const("remove")},
	}
}

// update has the list be of the bookmarks as they are now.
func (l *bookList) update() tea.Cmd {
	m := l.m
	var key []bookKey
	for _, d := range m.docs {
		k := bookKey{of: d, doc: d.full(), n: len(d.marks), learned: d.learned, changes: m.book.changes}
		if k.n > 0 {
			k.marks = &d.marks[0]
		}
		key = append(key, k)
	}
	if !slices.Equal(key, l.made) {
		l.made, l.rows = key, m.bookmarks()
		l.heads = make([]text.Line, len(l.rows))
		for i, r := range l.rows {
			switch {
			case r.of == nil:
			case r.of.away != nil:
				l.heads[i] = r.of.away.heads[r.id]
			default:
				l.heads[i] = headingAbove(r.of.full(), r.at)
			}
		}
	}
	if m.book.reading != nil {
		return nil
	}
	return m.askHeadings(l.rows)
}

// askHeadings reads the next file that the list has a bookmark of and that is not
// open, one at a time.
func (m *model) askHeadings(rows []bookRow) tea.Cmd {
	b := &m.book
	if b.asking != "" || m.disk == nil {
		return nil
	}
	i := slices.IndexFunc(rows, func(r bookRow) bool {
		_, known := b.heads[r.path]
		return r.of == nil && !known && !b.hung[r.path]
	})
	if i < 0 {
		return nil
	}
	path := rows[i].path
	var marks []state.Bookmark
	for _, r := range rows {
		if r.path == path {
			marks = append(marks, r.kept)
		}
	}
	b.asking = path
	d, j := newDocument(m.disk.Source(path)), m.newJob()
	answer := make(chan headings, 1)
	return tea.Batch(
		m.background(func() tea.Msg {
			defer j.end()
			answer <- d.above(j.ctx, marks)
			return answeredMsg{path}
		}),
		m.background(func() tea.Msg {
			limit := time.NewTimer(headTime)
			defer limit.Stop()
			select {
			case is := <-answer:
				return aboveMsg{path: path, is: is}
			case <-limit.C:
				return aboveMsg{path: path, hung: true}
			}
		}),
	)
}

// above reads a file for the headings that bookmarks are below.
func (d *document) above(ctx context.Context, marks []state.Bookmark) headings {
	if found := d.lookAt(ctx)(); found.Err != nil {
		return headings{gone: errors.Is(found.Err, fs.ErrNotExist)}
	}
	src, _, err := d.readFile(ctx)
	if err != nil {
		return headings{gone: errors.Is(err, fs.ErrNotExist)}
	}
	now, err := doc.Parse(ctx, src)
	if err != nil {
		return headings{}
	}
	out := headings{names: map[string]text.Line{}}
	for i, p := range findMarks(marks, now, state.Sum(src)) {
		out.names[marks[i].ID] = headingAbove(now, p)
	}
	return out
}

func (m *model) onAbove(msg aboveMsg) {
	b := &m.book
	b.asking = ""
	b.heads[msg.path] = msg.is
	if msg.hung {
		b.hung[msg.path] = true
	}
}

func (l *bookList) Row(i int, look popup.Look) draw.View {
	m, t := l.m, &l.m.theme
	muted := draw.Style{Ink: t.Muted, Ground: look.Fill.Ground}
	if l.Head(i) {
		return draw.View{Lines: []draw.Line{m.pen.Line(draw.Run{Text: text.Const(" Reading the bookmarks…"), Style: muted})}}
	}
	r, says := l.rows[i], l.heads[i]
	ink := look.Fill.Text
	if r.of == nil {
		is := m.book.heads[r.path]
		if says = is.names[r.id]; is.gone {
			ink, says = t.Error, text.Const("File not found")
		}
	} else if r.of.gone() {
		ink = t.Error
	}
	name := text.Name(filepath.Base(r.path))
	if m.pen.Width(name) > bookName {
		name = text.Concat(name.Slice(0, m.pen.Part(name, 0, bookName-1).End), text.Const("…"))
	}
	line := m.pen.Fit(m.pen.Line(draw.Run{Text: text.Const(" "), Style: muted}, draw.Run{Text: name, Ink: ink, Ground: look.Fill.Ground}), bookHeading, look.Fill.Ground)
	return draw.View{Lines: []draw.Line{draw.Join(line, m.pen.Line(draw.Run{Text: says, Style: muted}))}}
}

func (l *bookList) Key(name string, i int) (tea.Cmd, bool) {
	if name != "x" {
		return nil, false
	}
	if i < 0 || l.Head(i) {
		return nil, true
	}
	return l.remove(l.rows[i]), true
}

// remove takes a bookmark away, and has the next one be chosen.
func (l *bookList) remove(r bookRow) tea.Cmd {
	m := l.m
	m.book.removed[r.id] = true
	var cmd tea.Cmd
	if d := r.of; d != nil {
		d.marks = slices.DeleteFunc(slices.Clone(d.marks), func(b bookmark) bool { return b.id == r.id })
		cmd = m.keepDoc(d, []string{r.id}, true)
	} else {
		for i, is := range m.book.rest {
			if is.Path == r.path {
				m.book.rest[i] = is.With(state.Change{Remove: []string{r.id}})
			}
		}
		cmd = m.keepPage(page{path: r.path, gone: []string{r.id}, asked: true})
	}
	m.book.changes++
	if len(m.bookmarks()) == 0 && m.book.reading == nil {
		m.closePopup()
	}
	return tea.Batch(cmd, m.say(text.Const("Bookmark removed")))
}

// Enter goes to a bookmark, and opens its document if it is not open.
func (l *bookList) Enter(i int) tea.Cmd {
	if l.Head(i) {
		return nil
	}
	m, r := l.m, l.rows[i]
	m.closePopup()
	if d := m.tabOf(r.path); d != nil {
		return m.goBookmark(d, r)
	}
	if m.disk == nil {
		return nil
	}
	m.stopFollowing()
	d, j := newDocument(m.disk.Source(r.path)), m.newJob()
	m.following.job = j
	return tea.Batch(
		m.background(func() tea.Msg { return thereMsg{j, r, d.lookAt(j.ctx)().Err} }),
		m.following.late.after(findTime, func() tea.Cmd {
			m.stopFollowing()
			m.warn(aboutLink, text.Const("Cannot open, the disk does not answer"))
			return nil
		}),
	)
}

// thereMsg tells whether the file of a bookmark can be opened.
type thereMsg struct {
	job *job
	row bookRow
	err error
}

func (m *model) onThere(msg thereMsg) tea.Cmd {
	if msg.job != m.following.job {
		return nil
	}
	m.stopFollowing()
	if msg.err != nil {
		m.warn(aboutLink, WhyNot(m.disk.Source(msg.row.path).Name, msg.err))
		return nil
	}
	if d := m.tabOf(msg.row.path); d != nil {
		return m.goBookmark(d, msg.row)
	}
	cmd := m.openNew(msg.row.path, true)
	if d := m.tabOf(msg.row.path); d != nil {
		return tea.Batch(cmd, m.goBookmark(d, msg.row))
	}
	return cmd
}

// goBookmark goes to a bookmark in a document that is open.
func (m *model) goBookmark(d *document, r bookRow) tea.Cmd {
	if d == m.doc() && d.rows != nil && !d.coming {
		if p, ok := d.markAt(r); ok {
			m.remember(d)
			d.goToMark(m, p)
		}
		return nil
	}
	var from *been
	if d != m.doc() {
		from = m.comeTo(d, true)
	}
	d.aims(aim{mark: &r}, from)
	return m.choose(d)
}

// markAt is where a bookmark is in the version on the screen. One that the
// document does not know is looked for by what the list has.
func (d *document) markAt(r bookRow) (doc.Place, bool) {
	if i := slices.IndexFunc(d.marks, func(b bookmark) bool { return b.id == r.id }); i >= 0 {
		return d.marks[i].at, true
	}
	if r.kept.ID == "" {
		return doc.Place{}, false // it was taken away meanwhile
	}
	return d.doc.Find([]doc.Trace{r.kept.Trace}, false)[0], true
}

// goToMark has the row of a bookmark be the first.
func (d *document) goToMark(m *model, p doc.Place) {
	if b := d.doc.Block(p.Key); b != nil && b.Kind == doc.Front && p.Off == 0 {
		d.scroll(m, 0) // the summary, which is there without the rest
		return
	}
	d.goTo(m, p)
}
