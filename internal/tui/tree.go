package tui

import (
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
	treeCells = 46
	// With more files than longRun in a directory, only the first and the last
	// of them are there, and those that are open.
	longRun, runFirst, runLast = 10, 3, 2
)

// tree is the tree of files from the directory that the program was started in.
// The column at the left and the popup show the same one.
type tree struct {
	open    map[string]bool // the directories that are unfolded
	whole   map[string]bool // and those of which all files are there
	changes int             // of the two
	rows    []treeRow
	made    treeKey // what the rows were made of
	seen    bool    // it is on the screen
	// want is the file whose row is to be chosen, once the directories down to
	// it were read. Nothing is, after one moved in the tree meanwhile.
	want string

	side
}

func newTree() tree {
	return tree{open: map[string]bool{}, whole: map[string]bool{}, w: sideCells}
}

type treeKey struct {
	shelf, tree int
	docs        []*document
}

type treeKind uint8

const (
	treeDir treeKind = iota
	treeFile
	treeMore
	treeNote
)

// treeID tells the rows apart.
type treeID struct {
	kind treeKind
	path string // for treeMore that of the file before it
}

type treeRow struct {
	treeID
	in    string // the directory it is in
	depth int
	doc   *document // that is open, or nil
	open  bool      // of a directory
	n     int       // how many files are in it, or are left out; -1 when it was not read
	note  text.Line
}

// treeSeen reports whether the tree is on the screen.
func (m *model) treeSeen() bool {
	return m.side() > 0 || m.over != nil && m.over.kind == treePopup
}

// setTree has the tree follow the documents and what is read of the disk.
func (m *model) setTree() tea.Cmd {
	t := &m.tree
	if m.side() == 0 {
		t.focus, t.held = false, false
	}
	var cmds []tea.Cmd
	if seen := m.treeSeen(); seen != t.seen {
		if t.seen = seen; seen {
			m.reveal()
			cmds = append(cmds, m.listAgain())
		}
	}
	if !t.seen {
		return nil
	}
	found := m.openDown()
	key := treeKey{m.shelf.changes, t.changes, m.docs}
	if key.shelf != t.made.shelf || key.tree != t.made.tree || !slices.Equal(key.docs, t.made.docs) {
		key.docs = slices.Clone(m.docs)
		t.made = key
		cmds = append(cmds, m.growTree())
	}
	if found {
		id := treeID{treeFile, t.want}
		if slices.ContainsFunc(t.rows, func(r treeRow) bool { return r.treeID == id }) {
			t.list.Choose(id)
			if m.over != nil && m.over.kind == treePopup {
				m.over.box.Choice.Choose(id)
			}
		}
		t.want = ""
	}
	t.list.Keep(&treeList{m: m}, m.sideRoom())
	return tea.Batch(cmds...)
}

// reveal has the row of the document on the screen be chosen.
func (m *model) reveal() {
	if m.treeSeen() {
		m.tree.want = m.shown.src.Path
	}
}

// openDown unfolds the directories down to the file that is wanted, as far as
// they were read, and reports whether that was all of them. One that is not
// listed, such as a hidden one, is not in the tree.
func (m *model) openDown() bool {
	t := &m.tree
	if t.want == "" {
		return false
	}
	dirs := append(m.above(t.want), "")
	for i, dir := range dirs[:len(dirs)-1] {
		if dir != m.root && !t.open[dir] {
			t.open[dir] = true
			t.changes++
		}
		d := m.shelf.dirs[dir]
		if !d.known() {
			return false // the rows have it read
		}
		if next := dirs[i+1]; next != "" && !slices.Contains(d.Dirs, filepath.Base(next)) {
			break
		}
	}
	return true
}

// listAgain reads again what is seen of the disk.
func (m *model) listAgain() tea.Cmd {
	var cmds []tea.Cmd
	if m.tree.seen {
		cmds = append(cmds, m.list(m.root, true))
		for _, r := range m.tree.rows {
			if r.kind == treeDir && r.open {
				cmds = append(cmds, m.list(r.path, true))
			}
		}
	}
	if m.over != nil && m.over.kind == filesPopup {
		if dir := m.dirShown(); dir != "" {
			cmds = append(cmds, m.list(dir, true))
		}
	}
	return tea.Batch(cmds...)
}

// growTree makes the rows, and reads the directories that are unfolded and were
// not read yet.
func (m *model) growTree() tea.Cmd {
	t := &m.tree
	t.rows = nil
	if m.root == "" || m.disk == nil {
		t.rows = []treeRow{{kind: treeNote, note: text.Const("No Markdown files")}}
		return nil
	}
	docs := map[string][]*document{}
	for _, d := range m.docs {
		if d.src.Path != "" {
			dir := filepath.Dir(d.src.Path)
			docs[dir] = append(docs[dir], d)
		}
	}
	var cmds []tea.Cmd
	var grow func(dir string, depth int)
	grow = func(dir string, depth int) {
		d := m.shelf.dirs[dir]
		if !d.known() {
			cmds = append(cmds, m.list(dir, false))
			d = m.shelf.dirs[dir]
		}
		note, more := d.note()
		add := func(l text.Line) {
			t.rows = append(t.rows, treeRow{treeID: treeID{treeNote, dir}, in: dir, depth: depth, note: l})
		}
		if note.String() != "" && !more {
			add(note)
		}
		if !d.known() {
			return
		}
		for _, name := range d.Dirs {
			r := treeRow{treeID: treeID{treeDir, filepath.Join(dir, name)}, in: dir, depth: depth, n: -1}
			r.open = t.open[r.path]
			if is := m.shelf.dirs[r.path]; is != nil && is.read {
				r.n = len(is.Files)
			}
			t.rows = append(t.rows, r)
			if r.open {
				grow(r.path, depth+1)
			}
		}
		m.growFiles(dir, depth, d.Files, docs[dir])
		if more {
			add(note)
		}
		if d.read && d.err == nil && len(d.Dirs)+len(d.Files)+len(docs[dir]) == 0 {
			add(text.Const("No Markdown files"))
		}
	}
	grow(m.root, 0)
	return tea.Batch(cmds...)
}

// growFiles adds the files of one directory. Those that are open are there also
// when they are not on the disk any more, or are no Markdown by their names.
func (m *model) growFiles(dir string, depth int, names []string, docs []*document) {
	open := make(map[string]*document, len(docs))
	var missing []string
	for _, d := range docs {
		name := filepath.Base(d.src.Path)
		open[name] = d
		if _, ok := slices.BinarySearchFunc(names, name, files.ByName); !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		names = append(slices.Clone(names), missing...)
		slices.SortFunc(names, files.ByName)
	}
	t := &m.tree
	folds := len(names) > longRun && !t.whole[dir]
	for i, name := range names {
		if folds && i >= runFirst && i < len(names)-runLast && open[name] == nil {
			if last := &t.rows[len(t.rows)-1]; last.kind == treeMore {
				last.n++
			} else {
				t.rows = append(t.rows, treeRow{treeID: treeID{treeMore, last.path}, in: dir, depth: depth, n: 1})
			}
			continue
		}
		t.rows = append(t.rows, treeRow{treeID: treeID{treeFile, filepath.Join(dir, name)}, in: dir, depth: depth, doc: open[name]})
	}
}

// unfold opens or folds a directory. What is in it is read again.
func (m *model) unfold(path string, open bool) tea.Cmd {
	if m.tree.open[path] == open {
		return nil
	}
	m.tree.open[path] = open
	m.tree.changes++
	if open {
		return m.list(path, true)
	}
	return nil
}

// useTree does what a row is for.
func (m *model) useTree(r treeRow) tea.Cmd {
	m.tree.want = ""
	switch r.kind {
	case treeDir:
		return m.unfold(r.path, !r.open)
	case treeMore:
		m.tree.whole[r.in] = true
		m.tree.changes++
	case treeFile:
		m.closePopup()
		return m.openFile(r.path)
	case treeNote:
	}
	return nil
}

// foldTree unfolds the directory of a row, or folds it. To fold anything else is
// to fold the directory it is in, which is chosen then.
func (m *model) foldTree(r treeRow, open bool, list *popup.Choice) tea.Cmd {
	m.tree.want = ""
	switch {
	case r.kind == treeDir && (open || r.open):
		return m.unfold(r.path, open)
	case !open && r.in != m.root:
		list.Choose(treeID{treeDir, r.in})
		return m.unfold(r.in, false)
	}
	return nil
}

// sideways tells which way a key goes, if it is one of the two.
func sideways(a keymap.Action, name string) (open, ok bool) {
	switch {
	case a == keymap.CodeRight || name == "right":
		return true, true
	case a == keymap.CodeLeft || name == "left":
		return false, true
	}
	return false, false
}

// treeList is the tree in a popup, and its rows for the column too.
type treeList struct {
	m *model
	// most is how many rows there were at most since the popup was opened. It
	// stays as high as that, so that no directory that is folded moves the frame.
	most int
}

func (l *treeList) Title() text.Line {
	if l.m.w < narrow {
		return l.m.rootName()
	}
	return text.Const("Files")
}

func (l *treeList) Sub() text.Line {
	if l.m.w < narrow {
		return text.Line{}
	}
	return l.m.rootName()
}

func (l *treeList) update() tea.Cmd {
	l.most = max(l.most, l.Len())
	return nil
}

func (l *treeList) Widest() int      { return treeCells }
func (l *treeList) Need() int        { return l.most } // a sheet is as high in any case
func (l *treeList) Spot() popup.Spot { return popup.UnderButton }
func (l *treeList) Len() int         { return len(l.m.tree.rows) }
func (l *treeList) Head(i int) bool  { return l.m.tree.rows[i].kind == treeNote }
func (l *treeList) ID(i int) any     { return l.m.tree.rows[i].treeID }

func (l *treeList) Hints() []popup.Hint {
	out := []popup.Hint{{Key: "enter", Says: text.Const("⏎"), Does: text.Const("open")}}
	fold, unfold, find := l.m.keyOf(keymap.CodeLeft), l.m.keyOf(keymap.CodeRight), l.m.keyOf(keymap.FileList)
	if fold != "" && unfold != "" {
		out = append(out, popup.Hint{Key: unfold, Says: text.Name(fold + " " + unfold), Does: text.Const("fold unfold")})
	}
	if find != "" {
		out = append(out, popup.Hint{Key: find, Says: text.Name(find), Does: text.Const("by name")})
	}
	return out
}

func (l *treeList) Enter(i int) tea.Cmd { return l.m.useTree(l.m.tree.rows[i]) }

func (l *treeList) Key(name string, i int) (tea.Cmd, bool) {
	m := l.m
	m.tree.want = ""
	action, _ := m.settings.Keys.Lookup(name)
	if open, ok := sideways(action, name); ok {
		if i < 0 {
			return nil, true
		}
		return m.foldTree(m.tree.rows[i], open, &m.over.box.Choice), true
	}
	switch {
	case action == keymap.FileTree:
		m.closePopup()
		return nil, true
	case popup.Moves(name): // whatever the config file says
	case action == keymap.FileList, action == keymap.FindFile:
		return m.actions[action](m), true
	}
	return nil, false
}

func (l *treeList) Row(i int, k popup.Look) draw.View {
	return draw.View{Lines: []draw.Line{l.m.drawTreeRow(l.m.tree.rows[i], k.W, k.Fill)}}
}

func (m *model) rootName() text.Line {
	return text.Name(strings.TrimSuffix(filepath.Base(m.root), string(filepath.Separator)) + string(filepath.Separator))
}

// drawTreeRow draws a row in the color and on the ground of fill.
func (m *model) drawTreeRow(r treeRow, w int, fill theme.Fill) draw.Line {
	t := &m.theme
	run := func(l text.Line, s draw.Style) draw.Run {
		s.Ground = fill.Ground
		return draw.Run{Text: l, Style: s}
	}
	muted := draw.Style{Ink: t.Muted}
	runs := []draw.Run{run(text.Const(" ").Repeat(1+2*r.depth), draw.Style{})}
	name := func() text.Line { return text.Name(filepath.Base(r.path)) }
	switch r.kind {
	case treeDir:
		sign := text.Const("▸ ")
		if r.open {
			sign = text.Const("▾ ")
		}
		runs = append(runs, run(sign, muted), run(text.Concat(name(), text.Const("/")), draw.Style{Ink: t.Accent, Bold: true}))
		if !r.open && r.n >= 0 {
			runs = append(runs, run(text.Concat(text.Const(" "), text.Int(r.n)), muted))
		}
	case treeMore:
		runs = append(runs, run(text.Concat(text.Const("  ⋯ "), text.Int(r.n), text.Const(" more")), muted))
	case treeNote:
		runs = append(runs, run(text.Concat(text.Const("  "), r.note), muted))
	case treeFile:
		sign, ink := draw.Run{Text: text.Const("  ")}, muted
		if d := r.doc; d != nil {
			if sign = m.signOf(d); !m.marked(d) {
				sign = draw.Run{Text: text.Const("• "), Ink: t.Accent}
			}
			if ink = m.inkOf(d, fill.Text); d == m.shown && d.err == nil {
				ink.Ink = t.Heading
			}
		}
		runs = append(runs, run(sign.Text, sign.Style), run(name(), ink))
	}
	return m.pen.Fit(m.pen.Line(runs...), w, fill.Ground)
}
