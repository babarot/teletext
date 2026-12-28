package tui

import (
	"errors"
	"io/fs"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
)

// findTime is how long the disk gets to tell whether the file of a link is there.
const findTime = time.Second

// destination is where a link leads. One of heading, note, address, other and
// paths tells what it is, and heading goes with paths too.
type destination struct {
	heading string // the start of the document when it is empty and nothing else is set
	note    string
	address string // for the browser
	other   string // an address that is not opened
	// paths are the files it may mean, the likeliest first.
	paths []string
}

// scheme is that of an address, as in "javascript:".
var scheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// destinationOf reads a link of a document in dir. It looks at no file.
func destinationOf(k *doc.Link, dir string) destination {
	if k.Note != "" {
		return destination{note: k.Note}
	}
	dest := strings.TrimSpace(k.Dest)
	if !k.Wiki && scheme.MatchString(dest) {
		if address, ok := text.Address(dest); ok {
			return destination{address: address}
		}
		return destination{other: dest}
	}
	path, heading, _ := strings.Cut(dest, "#")
	out := destination{heading: heading}
	if path == "" {
		return out
	}
	add := func(p string) {
		if p = filepath.Join(dir, p); !slices.Contains(out.paths, p) {
			out.paths = append(out.paths, p)
		}
	}
	if k.Wiki {
		if files.IsMarkdown(path) {
			add(path)
		}
		add(path + ".md")
		add(strings.ReplaceAll(path, " ", "-") + ".md")
		return out
	}
	unquoted := func(p string) {
		if s, err := url.PathUnescape(p); err == nil {
			add(s)
		}
		add(p)
	}
	unquoted(path)
	if before, _, ok := strings.Cut(path, "?"); ok && before != "" {
		unquoted(before)
	}
	return out
}

// following is a link whose file is looked for.
type following struct {
	job  *job
	late timer
}

type pathMsg struct {
	job    *job
	path   string // the file, or empty
	err    error  // why not the first of them
	to     destination
	newTab bool
}

type browsedMsg struct {
	job *job
	url string
	err error
}

// openLink goes where a link of the document on the screen leads.
func (m *model) openLink(d *document, link int, newTab bool) tea.Cmd {
	m.stopFollowing()
	switch to := destinationOf(&d.doc.Links[link], d.src.Dir); {
	case to.note != "":
		if b := d.doc.Note(to.note); b != nil {
			m.remember(d)
			d.goTo(m, doc.Place{Key: b.Key})
		}
		return nil
	case to.address != "":
		return m.browse(to.address)
	case to.other != "":
		return m.say(text.Concat(text.Const("Not opened, not a web address: "), text.Code(to.other)))
	case len(to.paths) > 0:
		return m.openPath(d, to, newTab)
	default:
		m.goHeading(d, to.heading)
		return nil
	}
}

// browse opens an address outside of the program, one at a time.
func (m *model) browse(address string) tea.Cmd {
	if m.openURL == nil || m.browsing != nil {
		return nil
	}
	j := m.newJob()
	m.browsing = j
	return m.background(func() tea.Msg { return browsedMsg{j, address, m.openURL(j.ctx, address)} })
}

func (m *model) onBrowsed(msg browsedMsg) tea.Cmd {
	if msg.job != m.browsing {
		return nil
	}
	giveUp(&m.browsing)
	if msg.err != nil {
		m.log.Warn("cannot open the browser") // the error may hold the address
		m.warn(aboutLink, text.Concat(text.Const("Cannot open the browser: "), text.Clean(msg.err.Error()).Line()))
		return nil
	}
	return m.say(text.Concat(text.Const("Opened in the browser: "), text.Code(msg.url)))
}

// goHeading goes to a heading of the document on the screen, or to its start.
func (m *model) goHeading(d *document, name string) {
	p, ok := d.doc.Target(name)
	switch {
	case ok:
		m.remember(d)
		d.goTo(m, p)
	case name == "" || name == "top":
		m.remember(d)
		d.scroll(m, 0)
	default:
		m.warn(aboutHeading, noHeading(name))
	}
}

func noHeading(name string) text.Line {
	return text.Concat(text.Const("Heading not found: #"), text.Name(name))
}

// tabOf is the document of a file that is open, or nil.
func (m *model) tabOf(path string) *document {
	i := slices.IndexFunc(m.docs, func(d *document) bool { return d.src.Path != "" && d.src.Path == path })
	if i < 0 {
		return nil
	}
	return m.docs[i]
}

// openPath opens the file that a link leads to. Whether it is there is found out
// in the background.
func (m *model) openPath(d *document, to destination, newTab bool) tea.Cmd {
	if open := m.tabOf(to.paths[0]); open != nil {
		return m.goTab(open, to.heading)
	}
	if m.disk == nil {
		return nil
	}
	name := m.disk.Source(to.paths[0]).Name
	open := map[string]bool{}
	var paths []string
	for _, p := range to.paths {
		if open[p] = m.tabOf(p) != nil; open[p] || files.IsMarkdown(p) {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return m.say(text.Concat(text.Const("Not opened, not Markdown: "), name))
	}
	looks := make([]*document, len(paths))
	for i, p := range paths {
		looks[i] = newDocument(m.disk.Source(p))
		looks[i].gate = d.gate // one that never answers keeps the next from asking
	}
	j := m.newJob()
	m.following.job = j
	return tea.Batch(
		m.background(func() tea.Msg {
			msg := pathMsg{job: j, to: to, newTab: newTab}
			for i, p := range paths {
				var err error
				if !open[p] {
					err = looks[i].lookAt(j.ctx)().Err
				}
				if err == nil {
					msg.path = p
					return msg
				}
				if i == 0 {
					msg.err = err
				}
			}
			return msg
		}),
		m.following.late.after(findTime, func() tea.Cmd {
			m.stopFollowing()
			m.warn(aboutLink, text.Const("Cannot open, the disk does not answer"))
			return nil
		}),
	)
}

func (m *model) stopFollowing() {
	giveUp(&m.following.job)
	m.following.late.stop()
}

func (m *model) onPath(msg pathMsg) tea.Cmd {
	if msg.job != m.following.job {
		return nil
	}
	m.stopFollowing()
	if msg.path == "" {
		if errors.Is(msg.err, fs.ErrNotExist) || msg.err == nil {
			msg.err = fs.ErrNotExist
		}
		m.warn(aboutLink, WhyNot(m.disk.Source(msg.to.paths[0]).Name, msg.err))
		return nil
	}
	if open := m.tabOf(msg.path); open != nil {
		return m.goTab(open, msg.to.heading)
	}
	d, was := newDocument(m.disk.Source(msg.path)), m.doc()
	d.src.Heading = msg.to.heading
	if msg.newTab || was.src.Look == nil || was.onlyHere() {
		m.add([]*document{d})
		m.comeTo(d, true)
		return m.choose(d)
	}
	m.remember(was)
	return m.replace(d)
}

// onlyHere reports whether what the document says is nowhere else, and too much
// to be kept in the history.
func (d *document) onlyHere() bool { return d.lostIt() && len(d.seed().Source) > mostText }

// goTab goes to a document that is open, and there to a heading.
func (m *model) goTab(d *document, heading string) tea.Cmd {
	if d == m.doc() {
		m.goHeading(d, heading)
		return nil
	}
	if from := m.comeTo(d, true); heading != "" {
		m.aimAt(d, aim{name: heading}, from)
	}
	return m.choose(d)
}

// aimAt has a document go to a heading once it is on the screen. from is the place
// that one comes from, or nil.
func (m *model) aimAt(d *document, a aim, from *been) {
	if d.doc == nil && d.reviving == nil {
		d.src.Heading = a.name
	} else {
		d.aims(a, from)
	}
}

// aim is the heading or the bookmark to go to in a document that was open in the
// back. The version that is seen first may not be that of the file yet, so it is
// looked for again until that is known.
type aim struct {
	name string
	mark *bookRow // or a bookmark to go to
	in   *doc.Doc // the version that it was gone to in
	// sure has it not be looked for before that version is there, unless the disk
	// does not answer. What is read is not left then for a heading that is gone.
	sure bool
	// leaves tells that the document was being read, so that one can go back. When
	// one came from another tab, that is in its history already, as from if it is
	// still there. The place in this one is to be below that.
	leaves, came bool
	from         *been
}

// takeAim is called after everything.
func (m *model) takeAim() {
	d := m.doc()
	a := d.aim
	if a == nil || d.coming || d.rows == nil {
		return
	}
	comes := d.checking != nil || d.loading != nil || d.next != nil || d.due() && !d.tried
	if a.sure && (comes || d.reviving != nil) {
		return
	}
	waits := d.unsure || comes
	p, ok := d.doc.Target(a.name)
	if a.mark != nil {
		p, ok = d.markAt(*a.mark)
	}
	switch {
	case ok && a.in != d.doc:
		if a.leaves && a.in == nil {
			m.leaveFor(d, a)
		}
		if a.mark != nil {
			d.goToMark(m, p) // which forgets the aim
		} else {
			d.goTo(m, p)
		}
		a.in = d.doc
	case !ok && !waits && a.mark == nil:
		m.warn(aboutHeading, noHeading(a.name))
	}
	if d.aim = a; !waits {
		d.aim = nil
	}
}
