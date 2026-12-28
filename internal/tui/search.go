package tui

import (
	"image"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/field"
)

const (
	// queryLimit is the most that can be looked for, in bytes.
	queryLimit = 1000
	// queryLead is the cells before what is written, and searchSide those that
	// the count and the buttons have at the right.
	queryLead, searchSide = 3, 19
	// searchLeast is the width of the line below which it has only what is
	// written: else that could not be read.
	searchLeast = 30
	// searchFree is what is left free of a line that has room for it.
	searchFree = 7
)

// search is what is looked for in the document on the screen. It is there from
// the key on until it is ended, and has the last row of the screen.
type search struct {
	field  *field.Field
	query  string // what is written there
	typing bool
	// start is where one was when it began. Each time that something else is
	// written, the match gone to is the first from there on.
	start doc.Place
	// from is the same place for the history, and went tells that the text was
	// moved since.
	from *been
	went bool

	of    wanted // of the job, or of found
	job   *job   // or nil
	texts []layout.Text
	found *finds // the last ones, also while the next are looked for

	at    int       // the match gone to, or -1
	place doc.Place // of it, also when it is not there for a while
	has   bool      // place is set
	fresh bool      // something else was written since

	// enter and steps are the keys that came before what they are for was found.
	enter bool
	steps int
}

// wanted is all that the matches depend on.
type wanted struct {
	doc     *doc.Doc
	rows    *layout.Layout // what is drawn in it has no text
	changes int            // of rows
	query   string
	romaji  int // the dictionary
}

type soughtMsg struct {
	job   *job
	found *finds
}

// searchPlace is a part of the line that can be pressed.
type searchPlace struct{ does searchPart }

type searchPart int

const (
	searchLine searchPart = iota // which does nothing
	searchBack
	searchOn
	searchEnd
)

// beginSearch opens the line to write in. The text has a row less by that.
func (m *model) beginSearch(d *document) {
	m.endSearch()
	m.tree.focus = false
	start, _ := d.rows.PlaceAt(d.top)
	d.keepPlace(m, func() {
		m.search = &search{field: field.New(queryLimit), typing: true, start: start, from: d.place(m), at: -1}
	})
}

// endSearch leaves the text where it is.
func (m *model) endSearch() {
	if m.search == nil {
		return
	}
	giveUp(&m.search.job)
	m.doc().keepPlace(m, func() { m.search = nil })
}

// keySearch does what a key does while one types.
func (m *model) keySearch(name, writes string) tea.Cmd {
	s := m.search
	switch {
	case writes != "": // it may be from an input method, and have the name of a key
		s.field.Insert(writes)
	case name == "esc":
		m.endSearch()
		return nil
	case name == "enter":
		if s.query == "" {
			m.endSearch()
			return nil
		}
		s.typing, s.enter = false, true // seek does the rest
		return nil
	default:
		s.field.Key(name)
	}
	s.typed()
	return nil
}

func (s *search) typed() {
	if is := s.field.Text(); is != s.query {
		s.query, s.fresh, s.steps = is, true, 0
	}
}

// stepSearch goes to another match, or once they are found.
func (m *model) stepSearch(by int) {
	s := m.search
	if s.typing {
		s.typing = false
		s.enter = s.query != ""
	}
	s.steps += by
}

// seek has the search follow what is written, the document and what is drawn in
// it, and does what waited for that. It is called after everything.
func (m *model) seek() tea.Cmd {
	s, d := m.search, m.doc()
	if s == nil || d.rows == nil {
		return nil
	}
	if m.tree.focus && s.typing { // the keys are for that
		s.typing = false
		s.enter = s.query != ""
	}
	if s.query == "" && !s.typing {
		m.endSearch()
		return nil
	}
	var cmd, says tea.Cmd
	if s.query != "" {
		cmd = m.wantRomaji()
	}
	want := wanted{d.doc, d.rows, d.rows.Changes(), s.query, m.romaji.version}
	is := s.of
	is.rows, is.changes = want.rows, want.changes
	switch {
	case want == s.of:
	case s.query == "":
		giveUp(&s.job)
		s.of, s.texts, s.found, s.at, s.has, s.fresh = want, nil, nil, -1, false, false
	case s.job != nil && is == want:
		// It is soon there, and pictures can come one after the other
	default:
		cmd = tea.Batch(cmd, m.beginSeek(want))
	}
	if s.found != nil && s.job == nil { // else what is found is not of what is written now
		says = m.takeSteps(d)
	}
	if m.search != nil {
		s.field.Set(m.pen, min(m.pen.Width(text.Code(s.query))+1, max(m.searchRoom()-queryLead, 0)))
	}
	return tea.Batch(cmd, says)
}

func (m *model) beginSeek(want wanted) tea.Cmd {
	s := m.search
	giveUp(&s.job)
	if s.texts == nil || s.of.rows != want.rows || s.of.changes != want.changes {
		s.texts = want.rows.Texts()
	}
	from, off := s.seekFrom(want.rows)
	j, texts, read := m.newJob(), s.texts, m.romaji.matcher(want.query)
	s.job, s.of = j, want
	return m.background(func() tea.Msg {
		found, err := want.find(j.ctx, texts, read, from, off)
		if err != nil {
			return nil // it was given up
		}
		return soughtMsg{j, found}
	})
}

// seekFrom is the text, and the byte in it, that the matches are wanted from when
// they are too many: the one gone to, so that it stays, or where the search began.
func (s *search) seekFrom(rows *layout.Layout) (from, off int) {
	if s.has && !s.fresh {
		if i := slices.IndexFunc(s.texts, func(t layout.Text) bool { return t.Block.Key == s.place.Key }); i >= 0 {
			return i, s.place.Off
		}
	}
	row, _ := rows.RowOf(s.start)
	from = textAt(s.texts, rows, row)
	if from < len(s.texts) && s.texts[from].Block.Key == s.start.Key {
		off = s.start.Off
	}
	return from, off
}

func (m *model) onSought(msg soughtMsg) {
	s, d := m.search, m.doc()
	if s == nil || msg.job != s.job {
		return
	}
	giveUp(&s.job)
	s.found = msg.found
	if s.found.of.doc != d.doc {
		return // seek looks once more
	}
	if !s.fresh && s.has {
		s.at = s.found.at(d.rows, s.place)
	} else {
		row, _ := d.rows.RowOf(s.start)
		s.at = s.found.from(d.rows, row)
		s.has = s.at >= 0
		if s.has && (s.fresh || s.typing) {
			m.seeMatch(d, false)
		}
	}
	s.fresh = false
	if s.at >= 0 {
		s.place = s.found.place(s.at)
	}
}

// takeSteps does what the keys were for.
func (m *model) takeSteps(d *document) tea.Cmd {
	s := m.search
	n := len(s.found.hits)
	if n == 0 {
		if m.romaji.reading != nil {
			return nil // there may be some yet
		}
		s.steps = 0
		if s.enter {
			says := text.Concat(text.Const("No matches: "), text.Code(s.query))
			m.endSearch()
			return m.say(says)
		}
		return nil
	}
	if !s.enter && s.steps == 0 {
		return nil
	}
	s.at = ((s.at+s.steps)%n + n) % n
	agreed := s.enter
	s.enter, s.steps = false, 0
	s.place, s.has = s.found.place(s.at), true
	m.seeMatch(d, true)
	if agreed && s.went {
		m.keepPlaceOf(d, s.from)
	}
	return nil
}

// seeMatch has the match gone to be on the screen, and leaves the text where it
// is when it is there already. One that is folded away is seen when that is
// opened: until it is agreed to, what folds it is there in its place.
func (m *model) seeMatch(d *document, open bool) {
	h := m.search.found.hits[m.search.at]
	m.see(d, m.search.found.place(m.search.at), int(h.to-h.from), open)
}

// see has n bytes at a place be on the screen.
func (m *model) see(d *document, p doc.Place, n int, open bool) {
	row, shown := d.rows.RowOf(p)
	if !shown && open {
		d.fold(m, func() { d.rows.Reveal(p) })
		row, shown = d.rows.RowOf(p)
	}
	if room := m.geometry().room; row < d.top || row >= d.top+room {
		was := d.top
		d.scroll(m, row-room/3)
		if m.search != nil && d.top != was {
			m.search.went = true
		}
	}
	if shown {
		d.code = d.rows.Shift(d.rows.ShiftTo(p, n))
	}
}

// moved has the places be those in the next version of the document. While that
// is empty they stay those in the one before.
func (s *search) moved(v *version) {
	if len(v.doc.Blocks) > 0 {
		s.start, s.place = v.moves.Place(s.start), v.moves.Place(s.place)
	}
}

func (m *model) pressSearch(does searchPart) {
	switch does {
	case searchBack:
		m.stepSearch(-1)
	case searchOn:
		m.stepSearch(1)
	case searchEnd:
		m.endSearch()
	case searchLine:
	}
}

// matches are what was found in the document on the screen.
func (m *model) matches() painted {
	s := m.search
	if s == nil || s.found == nil || s.found.of.doc != m.doc().doc {
		return painted{}
	}
	return painted{s.found, s.at, m.theme.Match, m.theme.MatchCurrent}
}

// searchRoom is how many cells there are for what is written and found.
func (m *model) searchRoom() int {
	room := m.geometry().w - searchSide
	if room < searchLeast-searchSide {
		return room + searchSide
	}
	return max(room-min(max(room-narrow/2, 0), searchFree), 0)
}

// drawSearch draws the line of the search.
func (m *model) drawSearch(v *draw.View) {
	s, g := m.search, m.geometry()
	if s == nil || m.h < g.below || g.w <= 0 {
		return
	}
	t, room, y := &m.theme, m.searchRoom(), m.h-g.below
	style := draw.Style{Ink: t.Popup.Text, Ground: t.Popup.Ground}
	accent, muted := style, style
	accent.Ink, muted.Ink = t.Accent, t.Muted
	lead := accent
	lead.Bold = true
	var words, count text.Line
	if s.found != nil && s.query != "" {
		for _, w := range s.found.words {
			words = text.Concat(words, text.Const(" "), w)
		}
		count = text.Const("0")
		if n := len(s.found.hits); n > 0 {
			count = text.Concat(text.Int(s.at+1), text.Const("/"), text.Int(n))
		}
		if s.found.more {
			count = text.Concat(count, text.Const("+"))
		}
	}
	left := draw.Join(m.pen.Line(draw.Run{Text: text.Const(" / "), Style: lead}), s.field.View(style))
	if words.String() != "" {
		left = draw.Join(left, m.pen.Line(draw.Run{Text: text.Concat(text.Const(" "), words), Style: muted}))
	}
	right, at := m.pen.Labels(
		draw.Label{Text: text.Concat(text.Const(" ").Repeat(8-m.pen.Width(count)), count, text.Const(" ")), Style: style},
		draw.Label{Text: text.Const(" ‹ "), Style: accent, Target: searchPlace{searchBack}},
		draw.Label{Text: text.Const(" › "), Style: accent, Target: searchPlace{searchOn}},
		draw.Label{Text: text.Const("  × "), Style: muted, Target: searchPlace{searchEnd}},
	)
	v.Lines[y] = m.pen.Over(v.Lines[y], g.x, m.pen.Fit(draw.Join(m.pen.Fit(left, room, style.Ground), right), g.w, style.Ground))
	v.Places = append(v.Places, draw.Place{X: g.x, Y: y, W: g.w, H: 1, Target: searchPlace{}})
	if room < g.w {
		v.Places = append(v.Places, at.Move(g.x+room, y)...)
	}
	v.Cover(image.Rect(g.x, y, g.x+g.w, y+1))
}

// searchCursor is where the terminal's cursor is to be while one types.
func (m *model) searchCursor() (x, y int, ok bool) {
	s, g := m.search, m.geometry()
	if s == nil || !s.typing || m.over != nil || g.w <= queryLead || m.h < g.below {
		return 0, 0, false
	}
	return min(g.x+queryLead+s.field.Cursor(), m.w-1), m.h - g.below, true
}
