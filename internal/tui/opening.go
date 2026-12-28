package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
)

// openAsk is how many files are opened at once without asking.
const openAsk = 20

// openFile goes to the document of a file, and opens it if it is not open yet: at
// the right of the one on the screen, or by the setting in its place.
func (m *model) openFile(path string) tea.Cmd {
	if open := m.tabOf(path); open != nil {
		return m.choose(open)
	}
	return m.openNew(path, false)
}

// openNew opens a file that is not open yet. leads tells that something led there,
// so that one can go back from its tab.
func (m *model) openNew(path string, leads bool) tea.Cmd {
	if m.disk == nil {
		return nil
	}
	d, was := newDocument(m.disk.Source(path)), m.shown
	if m.settings.Files.OpenIn != "same_tab" || !was.canGo() {
		m.add([]*document{d})
		if leads {
			m.comeTo(d, true)
		}
		return m.choose(d)
	}
	m.remember(was)
	return m.replace(d)
}

// canGo reports whether another document may take the place of this one. What
// cannot be read again would be lost, or may be when the disk does not tell.
func (d *document) canGo() bool {
	if d.doc == nil {
		return d.src.Look != nil && d.err == nil
	}
	return d.src.Look != nil && d.err == nil && !d.unsure && !d.coming && !d.tried
}

// add puts documents at the right of the one on the screen, or where their names
// have them.
func (m *model) add(docs []*document) {
	m.shown.keepPlace(m, func() { // the row of tabs may come
		m.docs = slices.Insert(m.docs, m.tabAt()+1, docs...)
		m.tabs.given = slices.Insert(m.tabs.given, slices.Index(m.tabs.given, m.shown)+1, docs...)
		m.sortDocs()
	})
	m.nameTabs()
}

// sortDocs puts the documents by name if the settings ask for that.
func (m *model) sortDocs() {
	if m.tabs.sort == "name" {
		slices.SortStableFunc(m.docs, func(a, b *document) int { return files.ByName(a.path(), b.path()) })
	}
}

// openAll opens files in the back. They are read when they are chosen.
func (m *model) openAll(paths []string) tea.Cmd {
	docs := make([]*document, len(paths))
	for i, p := range paths {
		docs[i] = newDocument(m.disk.Source(p))
	}
	m.add(docs)
	m.bulk = append(m.bulk, docs...)
	return m.say(text.Concat(text.Const("Opened "), fileCount(len(docs))))
}

// opened are the documents that were opened many at once, without the one on the
// screen.
func (m *model) opened() []*document {
	if len(m.bulk) == 0 {
		return nil
	}
	open := make(map[*document]bool, len(m.docs))
	for _, d := range m.docs {
		open[d] = d != m.shown
	}
	m.bulk = slices.DeleteFunc(m.bulk, func(d *document) bool { _, is := open[d]; return !is })
	return slices.DeleteFunc(slices.Clone(m.bulk), func(d *document) bool { return !open[d] })
}

// closeMany closes the documents that were opened many at once, or without any,
// all but the one on the screen.
func (m *model) closeMany() tea.Cmd {
	gone := map[*document]bool{}
	for _, d := range m.opened() {
		gone[d] = true
	}
	if len(gone) == 0 {
		for _, d := range m.docs {
			if d != m.shown {
				gone[d] = true
			}
		}
	}
	if len(gone) == 0 {
		return nil
	}
	m.shown.keepPlace(m, func() { // the row of tabs may go
		is := func(d *document) bool { return gone[d] }
		m.docs = slices.DeleteFunc(m.docs, is)
		m.tabs.given = slices.DeleteFunc(m.tabs.given, is)
		m.bulk = slices.DeleteFunc(m.bulk, is)
	})
	var kept []tea.Cmd
	for d := range gone {
		kept = append(kept, m.keepDoc(d, nil, false))
		m.closes(d)
		d.drop()
	}
	m.nameTabs()
	return tea.Batch(tea.Batch(kept...), m.say(text.Concat(text.Const("Closed "), fileCount(len(gone)))))
}

func fileCount(n int) text.Line {
	if n == 1 {
		return text.Const("1 file")
	}
	return text.Concat(text.Int(n), text.Const(" files"))
}
