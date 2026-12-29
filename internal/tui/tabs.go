package tui

import (
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
)

const (
	// nameCells is the most that the name on a tab takes, and tabCells what a tab
	// has around it: two on each side, the first of them for a mark, and one
	// between it and the next.
	nameCells = 28
	tabCells  = 5
	// arrowCells is the width of each arrow.
	arrowCells = 4
	// leastTabs is what the button before the tabs has to leave for them.
	leastTabs = 24
)

// tabs is the row of tabs, one for each document.
type tabs struct {
	given []*document // in the order they were given, or moved to
	sort  string      // the setting that the documents are in the order of
	pen   draw.Pen    // that the names were measured with
	first int         // the first tab that is seen
	// free tells that the row was moved by itself, so that the chosen tab need
	// not be seen.
	free bool
}

// tab is what a document is called on its tab.
type tab struct {
	whole text.Line // and name is as much of it as a tab has room for
	name  text.Line
	cells int
}

// tabPlace is a tab, arrowPlace what moves the row of them, and filesPlace the
// button before them.
type (
	filesPlace struct{}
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
func (m *model) setTabs() {
	m.arrange()
	if m.tabs.pen != m.pen {
		m.nameTabs()
	}
	if m.w >= narrow { // else it is as it was once there are tabs again
		m.tabs.first, _ = m.seenTabs()
	}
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
	return m.try("tabs.sort", "none")
}

// moveRow moves the row, and leaves the document on the screen.
func (m *model) moveRow(by int) {
	m.tabs.first += by
	m.tabs.free = true
}

// tabLead is what stands before the tabs.
func (m *model) tabLead() draw.View {
	g, ground := m.geometry(), m.theme.Page.Ground
	none := draw.View{Lines: []draw.Line{draw.Blank(1, ground)}}
	if g.x > 0 { // the files are there already
		return none
	}
	button, at := m.pen.Labels(draw.Button(text.Concat(text.Const("≡ Files "), text.Int(len(m.docs))), m.theme.Button, filesPlace{}))
	if g.w-button.Width()-4 < leastTabs {
		return none
	}
	return draw.View{Lines: []draw.Line{draw.Join(draw.Blank(1, ground), button, draw.Blank(2, ground))}, Places: at.Move(1, 0)}
}

// tabRoom is how many cells there are for the tabs. The last one of the screen is
// not for them.
func (m *model) tabRoom() int { return max(m.geometry().w-m.tabLead().Lines[0].Width()-1, 0) }

// seenTabs is which tabs are seen, from the first up to the end, and those are all
// when there is room. One of them is there also when it has to be cut.
func (m *model) seenTabs() (first, end int) {
	n, room, all := len(m.docs), m.tabRoom(), 0
	for _, d := range m.docs {
		all += d.tab.cells + tabCells
	}
	if all <= room {
		return 0, n
	}
	room = max(room-2*arrowCells, 0)
	// from is the first of the tabs that end with the one at i, and fit
	from := func(i int) int {
		cells := m.docs[i].tab.cells + tabCells
		for ; i > 0 && cells+m.docs[i-1].tab.cells+tabCells <= room; i-- {
			cells += m.docs[i-1].tab.cells + tabCells
		}
		return i
	}
	first = min(max(m.tabs.first, 0), from(n-1))
	if at := m.tabAt(); !m.tabs.free {
		first = min(max(first, from(at)), at)
	}
	end = first + 1
	for cells := m.docs[first].tab.cells + tabCells; end < n; end++ {
		if cells += m.docs[end].tab.cells + tabCells; cells > room {
			break
		}
	}
	return first, end
}

// drawTabs draws the row of tabs.
func (m *model) drawTabs(v *draw.View) {
	if !m.hasTabs() || m.h == 0 {
		return
	}
	if m.w < narrow {
		m.drawTitle(v)
		return
	}
	lead := m.tabLead()
	l, places := lead.Lines[0], lead.Places
	add := func(labels ...draw.Label) {
		more, at := m.pen.Labels(labels...)
		for _, p := range at.Move(l.Width(), 0) {
			if n := len(places); n > 0 && places[n-1].Target == p.Target {
				places[n-1].W += p.W // the parts of one tab
			} else {
				places = append(places, p)
			}
		}
		l = draw.Join(l, more)
	}
	first, end := m.seenTabs()
	arrows := end-first < len(m.docs)
	if arrows {
		add(m.arrow(-1, m.docs[:first])...)
	}
	ground := m.theme.Page.Ground
	from := l.Width()
	for _, d := range m.docs[first:end] {
		add(m.tabLabels(d)...)
	}
	if arrows {
		// The other arrow stands at the end, however many tabs there are
		wide := max(m.tabRoom()-2*arrowCells, 0)
		l = m.pen.Fit(l, from+wide, ground)
		for i, p := range places {
			places[i].W = min(p.W, from+wide-p.X)
		}
		add(m.arrow(1, m.docs[end:])...)
	}
	g := m.geometry()
	v.Lines[0] = draw.Join(draw.Blank(g.x, ground), m.pen.Fit(l, g.w, ground))
	for _, p := range places.Move(g.x, 0) {
		if p.W = min(p.W, m.w-p.X); p.W > 0 {
			v.Places = append(v.Places, p)
		}
	}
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
	if d == m.shown {
		fill = m.theme.TabActive
	}
	at := tabPlace{d}
	mark := draw.Label{Text: text.Const("  "), Ground: fill.Ground, Target: at}
	if marked {
		mark.Text, mark.Ink = text.Const("● "), m.theme.Changed
	}
	return []draw.Label{
		mark,
		{Text: d.tab.name, Ink: fill.Text, Ground: fill.Ground, Bold: d == m.shown, Strike: d.gone() && !marked, Target: at},
		{Text: text.Const("  "), Ground: fill.Ground, Target: at},
		{Text: text.Const(" "), Ground: page},
	}
}

// arrow is what moves the row to one side, with a sign that there is more there,
// or that some of that changed.
func (m *model) arrow(by int, hidden []*document) []draw.Label {
	page, at := m.theme.Page.Ground, arrowPlace{by}
	head, sign, ink, tells := " ‹", "  ", m.theme.Faint, m.theme.Muted
	if by > 0 {
		head = "› "
	}
	if len(hidden) > 0 {
		ink = m.theme.Accent
		is := "…"
		if slices.ContainsFunc(hidden, m.marked) {
			is, tells = "●", m.theme.Changed
		}
		if sign = " " + is; by > 0 {
			sign = is + " "
		}
	}
	labels := []draw.Label{
		{Text: text.Code(head), Ink: ink, Ground: page, Bold: len(hidden) > 0, Target: at},
		{Text: text.Code(sign), Ink: tells, Ground: page, Target: at},
	}
	if by > 0 {
		slices.Reverse(labels)
	}
	return labels
}
