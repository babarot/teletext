package tui

import (
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// nameCells is the most that the name on a tab takes, and tabCells what a tab
	// has around it: two on each side, the first of them for a mark, and one
	// between it and the next.
	nameCells = 28
	tabCells  = 5
	// arrowCells is the width of each arrow without the number in it.
	arrowCells = 4
	// leastTabs is what the buttons before the tabs have to leave for them.
	leastTabs = 24
)

// How the row feels is all here.
const (
	// wheelCells is how far a step of the wheel moves the row, and sideWheelCells
	// one sideways, of which a trackpad makes more.
	wheelCells, sideWheelCells = 4, 2
	// glideTime is how long the row takes to get to where another tab or an arrow
	// has it go.
	glideTime = 120 * time.Millisecond
	// peekCells is how much of the tabs beside the chosen one is seen, for one to
	// know that they are there.
	peekCells = 10
	// dragCells is how far the mouse goes with the button down until that is no
	// press any more. A finger on a trackpad seldom stays in one cell.
	dragCells = 2
)

// tabs is the row of tabs, one for each document. When they do not all fit, a part
// of them is seen, as through a window that can stand at any cell of them.
type tabs struct {
	given []*document // in the order they were given, or moved to
	sort  string      // the setting that the documents are in the order of
	pen   draw.Pen    // that the names were measured with

	to  int // the cell of all the tabs that the window begins at
	off int // and the one that it is drawn at, which is on its way there
	// by is the tab that stays where it is on the screen when others come, go or
	// change their width, and in how far after its start the window begins.
	by *document
	in int
	// free tells that the row was moved by itself, so that the chosen tab need
	// not be seen.
	free bool
	// asks is where the user wants the window, if asked is set. Only placeRow
	// moves it.
	asks  int
	asked bool
	// slides has the row glide to where it goes next, and not jump.
	slides bool
	glide  glide
	grip   tabGrip
}

// glide is the way of the row to another place. How far it is follows the clock, so
// that a slow terminal sees fewer steps of it, and no longer ones.
type glide struct {
	from  int
	began time.Time
	next  timer
}

// tabGrip is the left button held down on the row.
type tabGrip struct {
	held bool
	went bool // far enough to move the row, and so it is no press
	x    int  // where it went down
	from int  // where the window was then
}

// tab is what a document is called on its tab.
type tab struct {
	whole text.Line // and name is as much of it as a tab has room for
	name  text.Line
	cells int
}

// tabPlace is a tab, stripPlace what is between them, arrowPlace what moves the row
// of them, and menuPlace and filesPlace the buttons before them.
type (
	menuPlace  struct{}
	filesPlace struct{}
	stripPlace struct{}
	tabPlace   struct{ of *document }
	arrowPlace struct{ by int }
)

// hasTabs reports whether the row is on the screen. A narrow one always has it, as
// the title that it is there is the way to the files.
func (m *model) hasTabs() bool {
	return m.w < narrow || m.settings.Tabs.Show == "always" || len(m.docs) > 1
}

func (m *model) beginTabs() {
	m.tabs.given, m.tabs.sort = slices.Clone(m.docs), "none"
	m.arrange()
	m.nameTabs()
}

// setTabs has the row be as the settings, the terminal and the screen ask for,
// whatever changed them.
func (m *model) setTabs() tea.Cmd {
	m.arrange()
	if m.tabs.pen != m.pen {
		m.nameTabs()
	}
	return m.placeRow()
}

// placeRow finds where the window on the tabs is, whatever changed: they, the
// screen, which one is chosen, or that the user moves the row. Nothing else says
// where it is to be.
func (m *model) placeRow() tea.Cmd {
	t := &m.tabs
	at := slices.Index(m.docs, t.by)
	if at < 0 {
		t.by = nil
	}
	if m.w < narrow { // it is as it was once there are tabs again
		m.stopRow()
		t.asked, t.slides, t.grip = false, false, tabGrip{}
		return nil
	}
	r, was := m.tabStrip(), t.to
	switch {
	case t.asked:
		if t.to = r.within(t.asks); t.to != was {
			t.free = true
		}
	case at >= 0:
		t.to = m.tabStart(at) + t.in
	}
	shown := m.tabAt()
	start := m.tabStart(shown)
	end := start + m.shown.tab.size()
	if !t.free {
		// The chosen one is seen, and some of those beside it, as near as can be to
		// where the window was
		peek := max(min(peekCells, (r.win-m.shown.tab.size())/2), 0)
		from, to := start, end
		if shown > 0 {
			from -= peek
		}
		if shown < len(m.docs)-1 {
			to += peek
		}
		t.to = min(max(t.to, to-r.win), from)
	}
	t.to = r.within(t.to)
	if t.by = m.shown; end <= t.to || start >= t.to+r.win {
		start = 0
		for _, d := range m.docs {
			if start > t.to {
				break
			}
			t.by = d
			start += d.tab.cells + tabCells
		}
		start -= t.by.tab.cells + tabCells
	}
	t.in = t.to - start
	if t.to != was && !t.asked {
		t.grip = tabGrip{} // it would jump back under the mouse
	}
	slides := t.slides
	t.asked, t.slides = false, false
	switch {
	case t.off != r.within(t.off): // there is nothing any more where it is
		m.stopRow()
	case t.to == was:
	case slides:
		t.glide.from, t.glide.began = t.off, time.Now()
		return t.glide.next.after(frameTime, m.glideRow)
	default:
		m.stopRow()
	}
	return nil
}

// stopRow has the row be where it was to go.
func (m *model) stopRow() {
	m.tabs.glide.next.stop()
	m.tabs.off = m.tabs.to
}

// glideRow takes the row further on its way, by less and less.
func (m *model) glideRow() tea.Cmd {
	t := &m.tabs
	left := 1 - float64(time.Since(t.glide.began))/float64(glideTime)
	if left <= 0 {
		t.off = t.to
		return nil
	}
	t.off = t.to - int(math.Round(float64(t.to-t.glide.from)*left*left*left))
	if t.off == t.to {
		return nil
	}
	return t.glide.next.after(frameTime, m.glideRow)
}

// size is the width of a tab, without what is between it and the next.
func (t tab) size() int { return t.cells + tabCells - 1 }

// strip is all the tabs in one row, and the window that shows a part of them.
type strip struct {
	all, win int
	arrow    int // the width of each arrow, or 0 when all fit
}

func (m *model) tabStrip() strip {
	r := strip{all: m.tabStart(len(m.docs)) - 1}
	if r.win = m.tabRoom(); r.all <= r.win {
		r.win = r.all
		return r
	}
	r.arrow = arrowCells + len(strconv.Itoa(len(m.docs)))
	r.win = max(r.win-2*r.arrow, 0)
	return r
}

// within is the place nearest to one that the window can stand at.
func (r strip) within(at int) int { return min(max(at, 0), r.all-r.win) }

// tabStart is the cell that a tab starts at.
func (m *model) tabStart(n int) int {
	at := 0
	for _, d := range m.docs[:n] {
		at += d.tab.cells + tabCells
	}
	return at
}

// arrange puts the documents in the order that the settings ask for.
func (m *model) arrange() {
	by := m.settings.Tabs.Sort
	if by == m.tabs.sort {
		return
	}
	m.tabs.sort, m.tabs.free = by, false
	m.docs = slices.Clone(m.tabs.given)
	if by == "name" {
		slices.SortStableFunc(m.docs, func(a, b *document) int { return files.ByName(a.path(), b.path()) })
	}
}

// path is where the document is, or the name of one that is no file.
func (d *document) path() string {
	if d.src.Path == "" {
		return d.src.Name.String()
	}
	return d.src.Path
}

// nameTabs finds what each document is called: by the name of its file, and where
// others have the same, by as many of its directories as tell it from them.
func (m *model) nameTabs() {
	m.tabs.pen = m.pen
	m.tellTabs()
	names := map[*document]string{}
	same := slices.Clone(m.docs)
	for depth := 1; len(same) > 0; depth++ {
		by := map[string][]*document{}
		for _, d := range same {
			names[d] = lastOf(d.src.Path, depth)
			by[names[d]] = append(by[names[d]], d)
		}
		same = nil
		for name, ds := range by {
			for _, d := range ds {
				if len(ds) > 1 && name != d.src.Path {
					same = append(same, d)
				}
			}
		}
	}
	for d, name := range names {
		l := text.Name(name)
		if d.src.Path == "" {
			l = d.src.Name
		}
		whole := l
		if m.pen.Width(l) > nameCells {
			l = text.Concat(l.Slice(0, m.pen.Part(l, 0, nameCells-1).End), text.Const("…"))
		}
		d.tab = tab{whole, l, m.pen.Width(l)}
	}
}

// lastOf is the last n names of a path, or all of it when it has no more.
func lastOf(path string, n int) string {
	at := len(path)
	for range n {
		if at = strings.LastIndexByte(path[:at], filepath.Separator); at < 0 {
			return path
		}
	}
	return path[at+1:]
}

// stepTab goes to the next document or the one before, around the ends.
func (m *model) stepTab(by int) tea.Cmd {
	n := len(m.docs)
	return m.choose(m.docs[(m.tabAt()+by+n)%n])
}

// tabAt is where the document on the screen is among all.
func (m *model) tabAt() int { return slices.Index(m.docs, m.shown) }

// closeTab closes the document on the screen, and goes to the one after it or, at
// the end, to the one before.
func (m *model) closeTab() tea.Cmd {
	if len(m.docs) == 1 {
		return m.say(text.Const("Last tab. Press q to quit"))
	}
	d, at := m.shown, m.tabAt()
	is := func(o *document) bool { return o == d }
	m.docs = slices.DeleteFunc(m.docs, is)
	m.tabs.given = slices.DeleteFunc(m.tabs.given, is)
	m.nameTabs()
	m.closes(d)
	return m.choose(m.docs[min(at, len(m.docs)-1)])
}

// sortTabs goes from one order to the other.
func (m *model) sortTabs() tea.Cmd {
	to, says := "name", text.Const("Tabs sorted by name")
	if m.settings.Tabs.Sort == "name" {
		to, says = "none", text.Const("Tabs in the order given")
	}
	return tea.Batch(m.try("tabs.sort", to), m.say(says))
}

// moveTab moves the tab of the document on the screen. From then on the order is
// the one that is seen.
func (m *model) moveTab(by int) tea.Cmd {
	at := m.tabAt()
	to := at + by
	if to < 0 || to >= len(m.docs) {
		return nil
	}
	m.docs[at], m.docs[to] = m.docs[to], m.docs[at]
	m.tabs.given, m.tabs.sort, m.tabs.free = slices.Clone(m.docs), "none", false
	m.tabs.by = nil // the row stays, and the tab goes along it
	return m.try("tabs.sort", "none")
}

// moveRow moves the row by some cells from where it is seen, and leaves the document
// on the screen.
func (m *model) moveRow(by int) {
	m.tabs.asks, m.tabs.asked = m.tabs.off+by, true
	m.tabs.grip = tabGrip{}
}

// gripRow is for a press on the row, unless that is on what does something else. It
// stops there, for the tab that was pressed to be there still when the button is up.
func (m *model) gripRow(x int, on any) {
	switch on.(type) {
	case tabPlace, stripPlace:
		m.tabs.grip = tabGrip{held: true, x: x, from: m.tabs.off}
		m.tabs.asks, m.tabs.asked = m.tabs.off, true
	}
}

// dragRow has the row follow the mouse, which is at column x now, also when it left
// the row.
func (m *model) dragRow(x int) {
	grip := &m.tabs.grip
	by := x - grip.x
	if !grip.went && max(by, -by) < dragCells {
		return
	}
	grip.went, m.press = true, press{}
	m.tabs.asks, m.tabs.asked = grip.from-by, true
}

// pageRow moves the row to one side by what is seen of it: the first tab there that
// is not seen whole comes to the other end. Of a tab longer than that, no part is
// left out. It goes from where the row is to be, for several in a row to go as far
// as each alone.
func (m *model) pageRow(by int) {
	r, now := m.tabStrip(), m.tabs.to
	to, start := now, 0
	for _, d := range m.docs {
		end := start + d.tab.size()
		if by < 0 && start < now {
			if to = end + peekCells - r.win; to >= now {
				to = start
			}
			to = max(to, now-r.win)
		}
		if by > 0 && end > now+r.win {
			if to = start - peekCells; to <= now {
				to = end - r.win
			}
			to = min(to, now+r.win)
			break
		}
		start = end + 1
	}
	m.tabs.asks, m.tabs.asked, m.tabs.slides = to, true, true
}

// tabLead is what stands before the tabs.
func (m *model) tabLead() draw.View {
	g, ground := m.geometry(), m.theme.Page.Ground
	labels := []draw.Label{draw.Button(text.Const("≡"), m.theme.Button, menuPlace{})}
	if g.x == 0 { // else the files are there already
		labels = append(labels, draw.Label{Text: text.Const(" "), Ground: ground},
			draw.Button(text.Concat(text.Const("Files "), text.Int(len(m.docs))), m.theme.Button, filesPlace{}))
	}
	for ; len(labels) > 0; labels = labels[:len(labels)-min(len(labels), 2)] { // the last button, and what is before it
		if buttons, at := m.pen.Labels(labels...); g.w-buttons.Width()-4 >= leastTabs {
			return draw.View{Lines: []draw.Line{draw.Join(draw.Blank(1, ground), buttons, draw.Blank(2, ground))}, Places: at.Move(1, 0)}
		}
	}
	return draw.View{Lines: []draw.Line{draw.Blank(1, ground)}}
}

// tabRoom is how many cells there are for the tabs. The last one of the screen is
// not for them.
func (m *model) tabRoom() int { return max(m.geometry().w-m.tabLead().Lines[0].Width()-1, 0) }

// drawTabs draws the row of tabs. One at the edge of the window is cut wherever that
// is.
func (m *model) drawTabs(v *draw.View) {
	if !m.hasTabs() || m.h == 0 {
		return
	}
	if m.w < narrow {
		m.drawTitle(v)
		return
	}
	g, ground := m.geometry(), m.theme.Page.Ground
	lead, r := m.tabLead(), m.tabStrip()
	x := lead.Lines[0].Width() + r.arrow
	places := append(lead.Places, draw.Place{X: x, W: r.win, H: 1, Target: stripPlace{}})
	before, after := 0, 0 // how many are not seen whole
	var labels []draw.Label
	from, until := m.tabs.off, m.tabs.off+r.win
	skipped, start := 0, 0
	for _, d := range m.docs {
		end := start + d.tab.size()
		if start < from {
			before++
		}
		if end > until {
			after++
		}
		switch a, b := max(start, from), min(end, until); {
		case a < b:
			labels = append(labels, m.tabLabels(d)...)
			places = append(places, draw.Place{X: x + a - from, W: b - a, H: 1, Target: tabPlace{d}})
		case len(labels) == 0:
			skipped = end + 1
		}
		start = end + 1
	}
	seen, _ := m.pen.Labels(labels...)
	left, at := m.pen.Labels(m.arrow(-1, r, before)...)
	places = append(places, at.Move(x-r.arrow, 0)...)
	right, at := m.pen.Labels(m.arrow(1, r, after)...)
	places = append(places, at.Move(x+r.win, 0)...)

	seen = m.fadeEdges(m.pen.Cut(seen, from-skipped, until-skipped), from > 0, until < r.all)
	l := draw.Join(lead.Lines[0], left, seen, right)
	v.Lines[0] = draw.Join(draw.Blank(g.x, ground), m.pen.Fit(l, g.w, ground))
	for _, p := range places.Move(g.x, 0) {
		if p.W = min(p.W, m.w-p.X); p.W > 0 {
			v.Places = append(v.Places, p)
		}
	}
}

// drawUnderline draws the line below the tabs, in the row that is blank without it.
// It is drawn before all that may stand there.
func (m *model) drawUnderline(v *draw.View) {
	is := m.settings.Tabs
	if is.Underline == "none" || !m.hasTabs() || m.w < narrow || m.h < 2 {
		return
	}
	g, page := m.geometry(), m.theme.Page.Ground
	thin, thick := text.Const("▔"), text.Const("▔")
	if is.UnderlineStyle == "detached" {
		thin, thick = text.Const("─"), text.Const("━")
	}
	l := draw.Blank(g.w, page)
	if is.Underline == "row" {
		l = m.pen.Line(draw.Run{Text: thin.Repeat(g.w), Ink: m.theme.Faint, Ground: page})
	}
	r, off := m.tabStrip(), m.tabs.off
	start := m.tabStart(m.tabAt()) - off
	if from, to := max(start, 0), min(start+m.shown.tab.size(), r.win); from < to {
		ink := m.theme.Accent
		if is.Fill {
			ink = m.theme.TabActive.Ground
		}
		on := m.pen.Line(draw.Run{Text: thick.Repeat(r.win), Ink: ink, Ground: page})
		on = m.fadeEdges(on, off > 0, off < r.all-r.win)
		l = m.pen.Over(l, m.tabLead().Lines[0].Width()+r.arrow+from, m.pen.Cut(on, from, to))
	}
	v.Lines[1] = m.pen.Over(v.Lines[1], g.x, l)
}

// edges are how much of the page is in the colors of the cells at an edge of the
// window that more tabs are beyond, from the outermost inward.
var edges = [...]float64{0.75, 0.55, 0.35, 0.18}

// fadeEdges has what goes on beyond the window fade toward there. Where the
// background is not known there is nothing to fade into, and it is only cut.
func (m *model) fadeEdges(l draw.Line, left, right bool) draw.Line {
	t, w := &m.theme, l.Width()
	if !t.BackKnown {
		return l
	}
	fade := func(of int, s draw.Style) draw.Style {
		s.Ink = theme.Mix(t.RGB(s.Ink), t.Back, edges[of])
		if s.Ground != nil {
			s.Ground = theme.Mix(t.RGB(s.Ground), t.Back, edges[of])
		}
		return s
	}
	if left {
		l = m.pen.Restyle(l, 0, len(edges), func(at int, s draw.Style) draw.Style { return fade(at, s) })
	}
	if right {
		l = m.pen.Restyle(l, w-len(edges), w, func(at int, s draw.Style) draw.Style { return fade(w-1-at, s) })
	}
	return l
}

// tabLabels are a tab: its name and before that the room for a mark, which is there
// without one too, so that a mark moves nothing. It is inside the tab, for one to
// see which of two it belongs to.
func (m *model) tabLabels(d *document) []draw.Label {
	page, fill, marked := m.theme.Page.Ground, m.theme.Tab, m.marked(d)
	if fill.Ground == nil {
		fill.Ground = page
	}
	if d.err != nil && !marked {
		fill.Text = m.theme.Error
	}
	switch {
	case d != m.shown:
	case m.settings.Tabs.Fill:
		fill = m.theme.TabActive
	case d.err == nil:
		fill.Text = m.theme.Accent
	}
	mark := draw.Label{Text: text.Const("  "), Ground: fill.Ground}
	if marked {
		mark.Text, mark.Ink = text.Const("● "), m.theme.Changed
	}
	return []draw.Label{
		mark,
		{Text: d.tab.name, Ink: fill.Text, Ground: fill.Ground, Bold: d == m.shown, Strike: d.gone() && !marked},
		{Text: text.Const("  "), Ground: fill.Ground},
		{Text: text.Const(" "), Ground: page},
	}
}

// arrow is what moves the row to one side, with how many tabs there are not seen
// whole. That one of them changed is told by its tab alone. Where there are none,
// only the room of the arrow is left, so that nothing moves.
func (m *model) arrow(by int, r strip, hidden int) []draw.Label {
	page, at := m.theme.Page.Ground, arrowPlace{by}
	if hidden == 0 {
		return []draw.Label{{Text: text.Const(" ").Repeat(r.arrow), Ground: page}}
	}
	number := text.Int(hidden)
	room := text.Const(" ").Repeat(r.arrow - arrowCells - len(number.String()))
	head := draw.Label{Ink: m.theme.Accent, Ground: page, Bold: true, Target: at}
	rest := draw.Label{Ink: m.theme.Muted, Ground: page, Target: at}
	if by < 0 {
		head.Text = text.Const(" ‹")
		rest.Text = text.Concat(text.Const(" "), number, room, text.Const(" "))
		return []draw.Label{head, rest}
	}
	head.Text = text.Const("› ")
	rest.Text = text.Concat(text.Const(" "), room, number, text.Const(" "))
	return []draw.Label{rest, head}
}
