package tui

import (
	"image/color"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/popup"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// The list takes six tenths of a wide screen, but no less and no more than these.
	leastList, mostList = 74, 100
	// leastNames is the least width of the names, and the one on a narrow screen.
	// On a wide one they have as much as the longest needs, up to so many
	// hundredths of a row.
	leastNames, mostNames = 18, 45
	// sheetCells and sheetAskCells are more than a narrow screen has.
	sheetCells, sheetAskCells = 74, 50
)

// fileList is the list of the files that are open, and of those beside the one on
// the screen that are not.
type fileList struct {
	m     *model
	words string
	rows  []fileRow
	// others are those that are not open, as they were found last, shown how many
	// there are of both, and all how many without the words.
	others othersKey
	found  []fileRow
	// version counts the times that other files were found, so that a press on
	// the button is not for more than it was made for.
	version int
	paths   []string
	shown   int
	all     int
	need    int
	// names is the width of the longest name of all files, whether or not they are
	// found, so that what is written moves no column.
	names    int
	measured namesKey
	// wanted are those whose headings are wanted, and looked all that were looked
	// for since the list was opened. Each is once.
	wanted []string
	looked map[string]bool
	// ask are the files that are opened when that is agreed to. What comes to
	// the list meanwhile is not among them.
	ask   []string
	waits bool // all are to be opened once the directory was read
}

// othersKey is all that the files that are not open depend on.
type othersKey struct {
	dir, words string
	romaji     int // the dictionary
	changes    int
	docs       []*document
}

func (k othersKey) equal(o othersKey) bool {
	return k.dir == o.dir && k.words == o.words && k.romaji == o.romaji && k.changes == o.changes && slices.Equal(k.docs, o.docs)
}

// namesKey is all that the longest name depends on.
type namesKey struct {
	dir     string
	changes int
	pen     draw.Pen
	docs    []*document
}

func (k namesKey) equal(o namesKey) bool {
	return k.dir == o.dir && k.changes == o.changes && k.pen == o.pen && slices.Equal(k.docs, o.docs)
}

type fileKind uint8

const (
	openHead fileKind = iota
	openDoc
	fileGap // between what is open and what is not
	otherHead
	otherFile
	fileNote
	askOpen
	askCancel
)

type fileRow struct {
	kind fileKind
	doc  *document // of openDoc
	path string    // of otherFile
	n    int       // of openHead: how many are below it
	// name is the name of the file, or the note, and heading the first one in it.
	name, heading   text.Line
	inName, inTitle []span // what was found in them
}

// What can be pressed in the row of a heading.
type (
	openAllPlace   struct{ found int } // as of fileList.version
	closeManyPlace struct{}
)

func (f *fileList) Spot() popup.Spot { return popup.UnderButton }

func (f *fileList) Title() text.Line {
	if f.ask != nil {
		return text.Concat(text.Const("Open "), fileCount(len(f.ask)), text.Const("?"))
	}
	return text.Const("Files")
}

// Widest depends on nothing but the screen, so that nothing that comes or is
// written moves the frame.
func (f *fileList) Widest() int {
	switch w := f.m.w; {
	case w >= narrow:
		return min(max(w*6/10, leastList), mostList) - 2*popup.SideCells
	case f.ask != nil:
		return sheetAskCells
	}
	return sheetCells
}

func (f *fileList) Need() int {
	if f.ask != nil {
		return len(f.rows)
	}
	return f.need
}

func (f *fileList) Len() int { return len(f.rows) }

func (f *fileList) Head(i int) bool {
	switch f.rows[i].kind {
	case openHead, fileGap, otherHead, fileNote:
		return true
	}
	return false
}

func (f *fileList) ID(i int) any {
	switch r := f.rows[i]; r.kind {
	case openDoc:
		return r.doc
	case otherFile:
		return r.path
	default:
		return r.kind
	}
}

func (f *fileList) Hints() []popup.Hint {
	enter := func(does text.Line) popup.Hint {
		return popup.Hint{Key: "enter", Says: text.Const("⏎"), Does: does}
	}
	if f.ask != nil {
		return []popup.Hint{enter(text.Const("choose")), {Key: "esc", Says: text.Const("Esc"), Does: text.Const("back")}}
	}
	if f.m.w >= narrow {
		return f.wideHints(enter(text.Const("open")))
	}
	all := text.Const("open all")
	if f.words != "" {
		all = text.Const("open these")
	}
	return []popup.Hint{
		enter(text.Const("open")), {Key: "ctrl+o", Says: text.Const("^O"), Does: all, As: f.version}, {Key: "ctrl+x", Says: text.Const("^X"), Does: text.Const("close others")},
	}
}

// wideHints tells of what there is something to do for, and with how many files.
func (f *fileList) wideHints(enter popup.Hint) []popup.Hint {
	hints := []popup.Hint{enter}
	if n := len(f.found); n > 0 {
		does := text.Const("open all ")
		if f.words != "" {
			does = text.Const("open these ")
		}
		hints = append(hints, popup.Hint{Key: "ctrl+o", Says: text.Const("^O"), Does: text.Concat(does, text.Int(n)), As: f.version})
	}
	n := len(f.m.opened())
	switch does := text.Const("close others"); {
	case n > 0:
		does = text.Concat(text.Const("close the "), text.Int(n), text.Const(" just opened"))
		fallthrough
	case len(f.m.docs) > 1:
		hints = append(hints, popup.Hint{Key: "ctrl+x", Says: text.Const("^X"), Does: does, As: n})
	}
	return hints
}

func (f *fileList) Input() (hint, count text.Line, ok bool) {
	return text.Const("Filter by name or heading"), text.Concat(text.Int(f.shown), text.Const("/"), text.Int(f.all)), f.ask == nil
}

func (f *fileList) Typed(s string) {
	f.words, f.waits = s, false
	f.set()
}

func (f *fileList) Back() bool {
	f.waits = false
	if f.ask == nil {
		return false
	}
	f.ask = nil
	f.set()
	return true
}

// Taken has the keys of Key.
func (f *fileList) Taken() []string {
	return append([]string{"ctrl+o", "ctrl+x"}, f.m.settings.Keys.Bound(keymap.FileList)...)
}

func (f *fileList) Key(name string, _ int) (tea.Cmd, bool) {
	switch {
	case f.ask != nil:
	case f.m.opener(keymap.FileList, name):
		f.m.closePopup()
		return nil, true
	case name == "ctrl+o":
		return f.openAll(), true
	case name == "ctrl+x":
		return f.closeMany(), true
	}
	return nil, false
}

func (f *fileList) Press(target any) tea.Cmd {
	switch target.(type) {
	case openAllPlace:
		return f.openAll()
	case closeManyPlace:
		return f.closeMany()
	}
	return nil
}

func (f *fileList) Enter(i int) tea.Cmd {
	m := f.m
	switch r := f.rows[i]; r.kind {
	case openDoc:
		m.closePopup()
		return m.choose(r.doc)
	case otherFile:
		m.closePopup()
		return m.openFile(r.path)
	case askOpen:
		m.closePopup()
		return m.openAll(f.ask)
	case askCancel:
		f.Back()
		m.over.box.Choice.First()
	}
	return nil
}

// openAll opens the files that are not open and are in the list, after a
// question when there are many.
func (f *fileList) openAll() tea.Cmd {
	f.waits = false
	paths := make([]string, len(f.found))
	for i, r := range f.found {
		paths[i] = r.path
	}
	switch {
	case len(paths) == 0:
		f.waits = f.others.dir != "" && !f.m.shelf.dirs[f.others.dir].known()
		return nil
	case len(paths) > openAsk:
		f.ask = paths
		f.set()
		f.m.over.box.Choice.First()
		return nil
	}
	f.m.closePopup()
	return f.m.openAll(paths)
}

func (f *fileList) closeMany() tea.Cmd {
	f.m.over.box.Choice.First()
	return f.m.closeMany()
}

// findFile opens the list with the line to write in. On a narrow screen a press on
// that has the keyboard come.
func (m *model) findFile() tea.Cmd {
	cmd := m.openPopup(filesPopup)
	if m.w >= narrow {
		m.over.box.Write()
	}
	return cmd
}

// openAllBeside opens the list and all that is in it, once that is known.
func (m *model) openAllBeside() tea.Cmd {
	cmd := m.openPopup(filesPopup)
	if f, ok := m.over.box.Popup().(*fileList); ok {
		f.waits = true
	}
	return cmd
}

// lookAround reads the directory of the document on the screen for the list, and
// has that begin with the document.
func (m *model) lookAround() tea.Cmd {
	m.over.box.Choice.Choose(m.shown)
	if dir := m.dirShown(); dir != "" {
		return m.list(dir, true)
	}
	return nil
}

// dirShown is the directory of the document on the screen, or nothing for one
// that is no file.
func (m *model) dirShown() string {
	if m.shown.src.Path == "" {
		return ""
	}
	return filepath.Dir(m.shown.src.Path)
}

// update has the list follow the documents and what is read of the disk.
func (f *fileList) update() tea.Cmd {
	m := f.m
	var cmds []tea.Cmd
	if f.words != "" {
		cmds = append(cmds, m.wantRomaji())
	}
	if dir := m.dirShown(); dir != "" && m.shelf.dirs[dir] == nil {
		cmds = append(cmds, m.list(dir, false))
	}
	f.set()
	var want []string
	for _, d := range m.docs {
		if !d.had() && d.err == nil && d.src.Look != nil && d != m.shown {
			want = append(want, d.src.Path)
		}
	}
	if want = append(want, f.paths...); !slices.Equal(want, f.wanted) {
		f.wanted = want
		var more []string
		for _, path := range want {
			if !f.looked[path] {
				f.looked[path] = true
				more = append(more, path)
			}
		}
		cmds = append(cmds, m.look(more))
	}
	if f.waits && !m.shelf.busy(m.dirShown()) {
		cmds = append(cmds, f.openAll())
	}
	return tea.Batch(cmds...)
}

// busy reports whether a directory is still to be read.
func (s *shelf) busy(path string) bool {
	return s.reading[path] || slices.Contains(s.first, path) || slices.Contains(s.later, path)
}

// set makes the rows.
func (f *fileList) set() {
	m := f.m
	f.rows = f.rows[:0]
	if f.ask != nil {
		says := text.Const("Open") // the title has how many
		if m.w < narrow {
			says = text.Concat(text.Const("Open "), fileCount(len(f.ask)))
		}
		f.rows = append(f.rows, fileRow{kind: askOpen, name: says}, fileRow{kind: askCancel, name: text.Const("Cancel")})
		return
	}
	f.setOthers()
	f.measure()
	var byName, byHeading []fileRow
	for _, d := range m.docs {
		r := fileRow{kind: openDoc, doc: d, name: d.baseName(), heading: m.headingOf(d)}
		if at, ok := m.find(f.words, r.name); ok {
			r.inName = at
			byName = append(byName, r)
		} else if at, ok := m.find(f.words, r.heading); ok {
			r.inTitle = at
			byHeading = append(byHeading, r)
		}
	}
	f.shown = len(byName) + len(byHeading) + len(f.found)
	f.all, f.need = len(m.docs)+len(f.paths), len(m.docs)+len(f.paths)
	if len(m.docs) > 1 {
		f.need++
		if len(byName)+len(byHeading) > 0 {
			f.rows = append(f.rows, fileRow{kind: openHead, n: len(byName) + len(byHeading)})
		}
	}
	f.rows = append(append(f.rows, byName...), byHeading...)
	note, more := f.note()
	gap := m.w >= narrow
	if len(f.paths) > 0 || note.String() != "" {
		if f.need++; gap {
			f.need++
		}
	}
	if len(f.found) > 0 || note.String() != "" {
		if gap && len(f.rows) > 0 {
			f.rows = append(f.rows, fileRow{kind: fileGap})
		}
		f.rows = append(f.rows, fileRow{kind: otherHead})
	}
	if note.String() != "" {
		f.need++
		if !more {
			f.rows = append(f.rows, fileRow{kind: fileNote, name: note})
		}
	}
	f.rows = append(f.rows, f.found...)
	if more {
		f.rows = append(f.rows, fileRow{kind: fileNote, name: note})
	}
}

// note is what there is to tell of the directory, and whether it goes below the
// files.
func (f *fileList) note() (says text.Line, more bool) {
	return f.m.shelf.dirs[f.others.dir].note()
}

func (d *dir) note() (says text.Line, more bool) {
	switch {
	case d == nil:
	case d.err != nil:
		return text.Concat(text.Const("Cannot read the directory: "), text.Clean(reason(d.err).Error()).Line()), false
	case !d.read && d.slow:
		return text.Const("Loading…"), false
	case d.More:
		return text.Concat(text.Const("Only the first "), text.Int(files.MaxList), text.Const(" are listed")), true
	}
	return text.Line{}, false
}

// setOthers finds the files that are not open, if something changed that they
// depend on. There can be tens of thousands.
func (f *fileList) setOthers() {
	m := f.m
	key := othersKey{m.dirShown(), f.words, m.romaji.version, m.shelf.changes, m.docs}
	if key.equal(f.others) {
		return
	}
	key.docs = slices.Clone(m.docs)
	was := f.found
	defer func() {
		if !slices.EqualFunc(was, f.found, func(a, b fileRow) bool { return a.path == b.path }) {
			f.version++
		}
	}()
	f.others, f.found, f.paths = key, nil, nil
	d := m.shelf.dirs[key.dir]
	if d == nil {
		return
	}
	open := make(map[string]bool, len(m.docs))
	for _, d := range m.docs {
		open[d.src.Path] = true
	}
	var byHeading []fileRow
	for _, name := range d.Files {
		path := filepath.Join(key.dir, name)
		if open[path] {
			continue
		}
		f.paths = append(f.paths, path)
		r := fileRow{kind: otherFile, path: path, name: text.Name(name), heading: m.shelf.heads[path].line}
		if at, ok := m.find(f.words, r.name); ok {
			r.inName = at
			f.found = append(f.found, r)
		} else if at, ok := m.find(f.words, r.heading); ok {
			r.inTitle = at
			byHeading = append(byHeading, r)
		}
	}
	f.found = append(f.found, byHeading...)
}

// measure finds how wide the longest name is, if something changed that it
// depends on.
func (f *fileList) measure() {
	m := f.m
	key := namesKey{f.others.dir, f.others.changes, m.pen, m.docs}
	if m.w < narrow || key.equal(f.measured) {
		return
	}
	key.docs = slices.Clone(m.docs)
	f.measured, f.names = key, 0
	for _, d := range m.docs {
		f.names = max(f.names, m.pen.Width(d.tab.whole))
	}
	for _, path := range f.paths {
		f.names = max(f.names, m.pen.Width(text.Name(filepath.Base(path))))
	}
}

// baseName is the name of the file without its directory.
func (d *document) baseName() text.Line {
	if d.src.Path == "" {
		return d.src.Name
	}
	return text.Name(filepath.Base(d.src.Path))
}

// headingOf is the first heading of a document that is open. Of one that was not
// shown yet it is what the start of the file has.
func (m *model) headingOf(d *document) text.Line {
	if d.doc != nil {
		return headingOf(d.doc)
	}
	if d.away != nil {
		return d.away.heading
	}
	return m.shelf.heads[d.src.Path].line
}

// nameOf is what a directory is called: by the way to it from the one that the
// program was started in, with the name of that.
func (m *model) nameOf(dir string) string {
	if rest, ok := below(m.root, dir); ok {
		dir = filepath.Join(filepath.Base(m.root), rest)
	}
	return strings.TrimSuffix(dir, string(filepath.Separator)) + string(filepath.Separator)
}

// wideRow is a row on a wide screen.
func (f *fileList) wideRow(r fileRow, l popup.Look) draw.View {
	m, t := f.m, &f.m.theme
	style := func(s draw.Style) draw.Style {
		s.Ground = l.Fill.Ground
		return s
	}
	muted := style(draw.Style{Ink: t.Muted})
	head := muted
	head.Bold = true
	one := func(runs ...draw.Run) draw.View { return draw.View{Lines: []draw.Line{m.pen.Line(runs...)}} }
	space := draw.Run{Text: text.Const(" "), Style: style(draw.Style{})}
	switch r.kind {
	case fileGap:
		return draw.View{Lines: []draw.Line{{}}}
	case openHead:
		return one(space, draw.Run{Text: text.Concat(text.Const("Open "), text.Int(r.n)), Style: head})
	case otherHead:
		says := text.Const("Not open  ")
		dir := tail(m.pen, text.Name(m.nameOf(f.others.dir)), l.W-2-m.pen.Width(says))
		return one(space, draw.Run{Text: says, Style: head}, draw.Run{Text: dir, Style: muted})
	case fileNote:
		return one(space, draw.Run{Text: r.name, Style: muted})
	case askOpen, askCancel:
		return one(space, draw.Run{Text: r.name, Style: style(draw.Style{Ink: l.Fill.Text, Bold: l.On})})
	}

	name, mark, shows := style(draw.Style{Ink: l.Fill.Text}), m.signOf(r.doc), r.name
	title, inTitle := r.heading, r.inTitle
	if d := r.doc; d != nil {
		if name = style(m.inkOf(d, l.Fill.Text)); d == m.shown && d.err == nil {
			name.Ink = t.Accent
		}
		if !m.marked(d) {
			mark = draw.Run{Text: text.Const("• "), Ink: t.Accent}
		}
		if d.tab.whole.String() != r.name.String() { // another has the same
			shows, r.inName = d.tab.whole, nil
		}
		switch {
		case d.err == nil:
		case d.gone():
			title, inTitle = text.Const("Deleted"), nil
		default:
			title, inTitle = text.Const("Cannot be read"), nil
		}
	}
	mark.Ground = l.Fill.Ground
	hit := style(draw.Style{Ink: t.Accent, Bold: true, Underline: true})
	inHeading := hit
	hit.Strike = name.Strike
	names := max(min(f.names, l.W*mostNames/100), leastNames)
	const between = 2
	lead := m.pen.Line(space, mark)
	heading := m.pen.Line(marked(m.pen, title, inTitle, muted, inHeading)...)
	return draw.View{Lines: []draw.Line{draw.Join(
		lead,
		m.pen.Fit(m.pen.Line(marked(m.pen, shows, r.inName, name, hit)...), names, l.Fill.Ground),
		draw.Blank(between, l.Fill.Ground),
		m.pen.Fit(heading, min(heading.Width(), max(l.W-lead.Width()-names-between-1, 0)), l.Fill.Ground),
	)}}
}

func (f *fileList) Row(i int, l popup.Look) draw.View {
	m, r := f.m, f.rows[i]
	if m.w >= narrow {
		return f.wideRow(r, l)
	}
	t := &m.theme
	style := func(s draw.Style) draw.Style {
		s.Ground = l.Fill.Ground
		return s
	}
	one := func(s text.Line, st draw.Style) draw.View {
		return draw.View{Lines: []draw.Line{m.pen.Line(draw.Run{Text: text.Concat(text.Const("  "), s), Style: style(st)})}}
	}
	switch r.kind {
	case openHead:
		says := text.Const("Close others")
		if n := len(m.opened()); n > 0 {
			says = text.Concat(text.Const("Close the "), text.Int(n), text.Const(" just opened"))
		}
		button := draw.Button(says, t.Button, closeManyPlace{})
		return m.headRow(l, text.Concat(text.Const("Open "), text.Int(r.n)), text.Line{}, &button)
	case otherHead:
		dir := text.Name(m.nameOf(f.others.dir))
		if len(f.found) == 0 {
			return m.headRow(l, text.Const("Not open  "), dir, nil)
		}
		says := text.Const("Open all ")
		if f.words != "" {
			says = text.Const("Open these ")
		}
		button := draw.Button(text.Concat(says, text.Int(len(f.found))), t.Button, openAllPlace{f.version})
		return m.headRow(l, text.Const("Not open  "), dir, &button)
	case fileNote:
		return one(r.name, draw.Style{Ink: t.Muted})
	case askOpen, askCancel:
		return one(r.name, draw.Style{Ink: l.Fill.Text, Bold: l.On})
	}

	name, heading := style(draw.Style{Ink: t.Muted}), style(draw.Style{Ink: theme.Mix(t.RGB(t.Popup.Ground), t.RGB(t.Popup.Text), 0.42)})
	mark, shows := m.signOf(r.doc), r.name
	if r.doc != nil {
		name, heading = style(m.inkOf(r.doc, l.Fill.Text)), style(draw.Style{Ink: t.Muted})
		if r.doc.tab.whole.String() != r.name.String() { // another has the same
			shows, r.inName = r.doc.tab.whole, nil
		}
	}
	hit := style(draw.Style{Ink: t.Accent, Bold: true, Underline: true})
	hit.Strike = name.Strike
	const wide = leastNames
	mark.Ground = l.Fill.Ground
	lead := m.pen.Line(draw.Run{Text: text.Const(" "), Style: style(draw.Style{})}, mark)
	title := m.pen.Line(marked(m.pen, r.heading, r.inTitle, heading, draw.Style{Ink: t.Accent, Ground: l.Fill.Ground, Bold: true, Underline: true})...)
	return draw.View{Lines: []draw.Line{draw.Join(
		lead,
		m.pen.Fit(m.pen.Line(marked(m.pen, shows, r.inName, name, hit)...), wide, l.Fill.Ground),
		draw.Blank(1, l.Fill.Ground),
		m.pen.Fit(title, min(title.Width(), max(l.W-lead.Width()-wide-2, 0)), l.Fill.Ground),
	)}}
}

// signOf is the mark at the left of a file that is open: that it is on the
// screen, or that it changed since it was.
func (m *model) signOf(d *document) draw.Run {
	switch {
	case d == nil:
		return draw.Run{Text: text.Const("  ")}
	case m.marked(d):
		return draw.Run{Text: text.Const("● "), Ink: m.theme.Changed}
	case d == m.shown:
		return draw.Run{Text: text.Const("• "), Ink: m.theme.Accent}
	}
	return draw.Run{Text: text.Const("  ")}
}

// inkOf is how the name of a document is written, in a list as on its tab.
func (m *model) inkOf(d *document, ink color.Color) draw.Style {
	s := draw.Style{Ink: ink, Bold: d == m.shown}
	if d.err != nil && !m.marked(d) {
		s.Ink, s.Strike = m.theme.Error, d.gone()
	}
	return s
}

// headRow is a heading of the list: what is below it, cut from the left where it
// is too long, and what can be done with all of that.
func (m *model) headRow(l popup.Look, says, dir text.Line, button *draw.Label) draw.View {
	t := &m.theme
	line := draw.Style{Ink: t.Line, Ground: l.Fill.Ground}
	muted := draw.Style{Ink: t.Muted, Ground: l.Fill.Ground}
	var right draw.Line
	var at draw.Places
	if button != nil {
		right, at = m.pen.Labels(draw.Label{Text: text.Const(" "), Style: muted}, *button, draw.Label{Text: text.Const("─"), Style: line})
	}
	wide := max(l.W-right.Width(), 0)
	left := m.pen.Line(draw.Run{Text: text.Const("─ "), Style: line},
		draw.Run{Text: text.Concat(says, tail(m.pen, dir, wide-4-m.pen.Width(says)), text.Const(" ")), Style: muted})
	if n := wide - left.Width(); n >= 0 {
		left = draw.Join(left, m.pen.Line(draw.Run{Text: text.Const("─").Repeat(n), Style: line}))
	} else {
		left = m.pen.Fit(left, wide, l.Fill.Ground)
	}
	return draw.View{Lines: []draw.Line{draw.Join(left, right)}, Places: at.Move(left.Width(), 0)}
}

// tail is l, or as much of its end as there is room for.
func tail(pen draw.Pen, l text.Line, room int) text.Line {
	w := pen.Width(l)
	if w <= room {
		return l
	}
	if room <= 0 {
		return text.Line{}
	}
	p := pen.Part(l, w-room+1, w)
	return text.Concat(text.Const("…"), l.Slice(p.Start, p.End))
}
