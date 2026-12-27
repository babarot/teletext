package tui

import (
	"context"
	"hash/maphash"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
)

const (
	// readers is how many directories are read at once, and how many starts of
	// files. A disk that does not answer keeps them, and a read cannot be
	// stopped, so there are never more, whatever one opens and closes.
	readers = 4
	// gathers is for how long headings are gathered before they are told.
	gathers = 50 * time.Millisecond
	// headingLimit is how much of a heading is kept, in bytes.
	headingLimit = 200
)

// Disk is where the files are that are not open.
type Disk interface {
	// List reads a directory that was reached through those above it, and Head
	// the start of a file. They are called in the background, and need not end
	// with ctx.
	List(ctx context.Context, dir string, above []string) (files.Listing, error)
	Head(ctx context.Context, path string) (string, error)
	// Source is a file to open. It does not look at the disk.
	Source(path string) Source
}

// shelf is what is known of the files that are not open: what is in the
// directories that were looked at, and the first headings of files.
type shelf struct {
	dirs    map[string]*dir
	changes int // of all that is here

	first, later []string // the directories to read, and those to read again
	reading      map[string]bool

	heads    map[string]head
	starts   *starts
	gathered bool // whoever tells of the headings is on their way
}

// dir is one directory, as it was read last.
type dir struct {
	files.Listing
	read  bool
	err   error // why it could not be, the last time
	slow  bool  // it takes long
	waits timer
}

// known reports whether there is something to tell of it.
func (d *dir) known() bool { return d != nil && (d.read || d.err != nil) }

// head is the first heading of a file. sum tells of which text, as the same is
// not to be parsed again.
type head struct {
	line text.Line
	sum  uint64
}

type listedMsg struct {
	path string
	is   files.Listing
	err  error
}

// headsMsg tells that some headings were found, or that none are looked for any
// more.
type headsMsg struct{}

func newShelf() shelf {
	return shelf{
		dirs: map[string]*dir{}, reading: map[string]bool{}, heads: map[string]head{},
		starts: &starts{sums: map[string]uint64{}, reading: map[string]bool{}, found: map[string]head{}, news: make(chan struct{}, 1), seed: maphash.MakeSeed()},
	}
}

// list has a directory be read, or read again.
func (m *model) list(path string, again bool) tea.Cmd {
	s := &m.shelf
	if m.disk == nil {
		return nil
	}
	if s.dirs[path] == nil {
		s.dirs[path] = &dir{}
	}
	switch d := s.dirs[path]; {
	case again && d.known():
		if !slices.Contains(s.later, path) {
			s.later = slices.Insert(s.later, 0, path)
		}
	case !d.known() && !s.reading[path] && !slices.Contains(s.first, path):
		s.first = append(s.first, path)
		return tea.Batch(m.listNext(), d.waits.after(patience, func() tea.Cmd {
			d.slow = true
			s.changes++
			return nil
		}))
	}
	return m.listNext()
}

// listNext reads the next directories. Those that nothing is known of go first.
func (m *model) listNext() tea.Cmd {
	s := &m.shelf
	var cmds []tea.Cmd
	next := func(of *[]string) bool {
		for i, path := range *of {
			if s.reading[path] {
				continue // once more, when that is over
			}
			*of = slices.Delete(*of, i, i+1)
			s.reading[path] = true
			above := m.above(path)
			cmds = append(cmds, m.background(func() tea.Msg {
				is, err := m.disk.List(m.ctx, path, above)
				return listedMsg{path, is, err}
			}))
			return true
		}
		return false
	}
	for len(s.reading) < readers && (next(&s.first) || next(&s.later)) {
	}
	return tea.Batch(cmds...)
}

func (m *model) onListed(msg listedMsg) tea.Cmd {
	s := &m.shelf
	delete(s.reading, msg.path)
	s.changes++
	d := s.dirs[msg.path]
	d.waits.stop()
	d.slow = false
	if d.err = msg.err; d.err == nil {
		d.Listing, d.read = msg.is, true
	}
	return m.listNext()
}

// leaveUnread gives up the directories that were only to be read again, but for
// one.
func (s *shelf) leaveUnread(but string) {
	s.later = slices.DeleteFunc(s.later, func(path string) bool { return path != but })
}

// above are the directories from the one of the tree down to a path, or none
// when it is not below that.
func (m *model) above(path string) []string {
	rest, ok := below(m.root, path)
	if !ok || rest == "" {
		return nil
	}
	out := []string{m.root}
	at := m.root
	names := strings.Split(rest, string(filepath.Separator))
	for _, name := range names[:len(names)-1] {
		at = filepath.Join(at, name)
		out = append(out, at)
	}
	return out
}

// below is the way from a directory down to a path, which is empty for itself.
func below(dir, path string) (string, bool) {
	if dir == "" {
		return "", false
	}
	if path == dir {
		return "", true
	}
	sep := string(filepath.Separator)
	return strings.CutPrefix(path, strings.TrimSuffix(dir, sep)+sep)
}

// starts are the starts of files that are read in the background. Unlike all
// else there it is shared with that: with a message for each of ten thousand
// files the screen would have no time for anything else.
type starts struct {
	mu      sync.Mutex
	wanted  []string
	sums    map[string]uint64 // of the texts whose heading is known
	reading map[string]bool   // by the readers that are there
	readers int
	found   map[string]head
	news    chan struct{} // that found or readers changed
	seed    maphash.Seed
}

// look has the first headings of files be looked for, after those that are to be
// already.
func (m *model) look(paths []string) tea.Cmd {
	s := m.shelf.starts
	if m.disk == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range paths {
		if h, ok := m.shelf.heads[p]; ok {
			s.sums[p] = h.sum
		}
	}
	s.wanted = append(s.wanted, paths...)
	var cmds []tea.Cmd
	for ; s.readers < min(readers, len(s.wanted)); s.readers++ {
		cmds = append(cmds, m.background(func() tea.Msg {
			s.read(m.ctx, m.disk)
			return nil
		}))
	}
	if !m.shelf.gathered && s.readers > 0 {
		cmds = append(cmds, m.gather())
	}
	return tea.Batch(cmds...)
}

// stop has no more be read than what is on its way.
func (s *starts) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wanted = nil
}

// read reads one start after the other until none is wanted.
func (s *starts) read(ctx context.Context, disk Disk) {
	for {
		path, sum, ok := s.next()
		if !ok {
			break
		}
		h, found := head{}, false
		if src, err := disk.Head(ctx, path); err == nil {
			if h.sum = maphash.String(s.seed, src); h.sum != sum {
				h.line, found = firstHeading(ctx, src), true
			}
		}
		s.mu.Lock()
		delete(s.reading, path)
		if found && ctx.Err() == nil {
			s.found[path] = h
		}
		s.mu.Unlock()
		s.tell()
	}
	s.tell()
}

func (s *starts) next() (path string, sum uint64, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.wanted) > 0 {
		path, s.wanted = s.wanted[0], s.wanted[1:]
		if !s.reading[path] {
			s.reading[path] = true
			return path, s.sums[path], true
		}
	}
	s.readers--
	return "", 0, false
}

func (s *starts) tell() {
	select {
	case s.news <- struct{}{}:
	default:
	}
}

// gather waits for headings, and tells of those that come in a while at once.
func (m *model) gather() tea.Cmd {
	m.shelf.gathered = true
	s := m.shelf.starts
	return m.background(func() tea.Msg {
		select {
		case <-s.news:
		case <-m.ctx.Done():
			return nil
		}
		select {
		case <-time.After(gathers):
		case <-m.ctx.Done():
			return nil
		}
		return headsMsg{}
	})
}

func (m *model) onHeads() tea.Cmd {
	m.shelf.gathered = false
	s := m.shelf.starts
	s.mu.Lock()
	found, goesOn := s.found, s.readers > 0
	s.found = map[string]head{}
	s.mu.Unlock()
	maps.Copy(m.shelf.heads, found)
	if len(found) > 0 {
		m.shelf.changes++
	}
	if goesOn {
		return m.gather()
	}
	return nil
}

// firstHeading is that of the start of a file.
func firstHeading(ctx context.Context, src string) text.Line {
	d, err := doc.Parse(ctx, src)
	if err != nil {
		return text.Line{}
	}
	return headingOf(d)
}

// headingOf is the first heading of a document, or nothing.
func headingOf(d *doc.Doc) text.Line {
	if len(d.Headings) == 0 {
		return text.Line{}
	}
	return nameOfHeading(d.Headings[0])
}

// nameOfHeading is a heading as a list has it.
func nameOfHeading(b *doc.Block) text.Line {
	s := b.Text
	return text.Clean(s[:min(len(s), 4*headingLimit)]).Line().Slice(0, headingLimit)
}
