package tui

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/release"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/keymap"
)

// newsWait is how long after the first document is on the screen anything is done
// about releases. Nothing of it is to slow the start down.
const newsWait = 200 * time.Millisecond

// Releases is a *release.Client. Any of its methods but Running can take long.
type Releases interface {
	Running() release.Version
	Notes() []release.Release
	Started(ctx context.Context, settings []string, looks bool) (release.Updated, error)
	Known() (release.Version, error)
	Look(ctx context.Context) (release.Version, error)
	Newer(ctx context.Context, at release.Version) ([]release.Release, error)
	ClaimUpdate(ctx context.Context, settings []string) (*release.Claim, error)
	ClaimNewer(ctx context.Context) (*release.Claim, error)
}

// news is what is known of the releases of teletext.
type news struct {
	from Releases
	hint func() text.Line // how to update, which looks at the disk

	running release.Version // zero when it was built from source
	how     text.Line
	begun   bool // the program is on the screen, and began is on its way
	started bool // what ran before is known
	first   timer

	// net is what may use the network, by the settings as they are now, and nil
	// when nothing may. What it began ends with it.
	net *job
	// fileSays is release.check in the config file as it was last read, also while
	// that is not in use yet.
	fileSays bool

	updated release.Updated
	known   release.Version // the newest that some teletext found
	// notes are those this teletext was built with, and read the ones since.
	notes    []release.Release
	hasNotes bool
	read     newerNotes

	// update and out are whether the two may still have to be told. One that
	// another teletext has told, or that could not be, is tried again later.
	update, out bool
	toldUpdate  bool
	claiming    bool
	telling     *telling // the last that was told, or nil
	away        bool     // the terminal said that it has not the focus
}

// newerNotes are the notes of the releases that are out since this one.
type newerNotes struct {
	at       release.Version // up to which one
	job      *job            // while they are read
	releases []release.Release
	failed   bool
}

type (
	startedMsg struct {
		updated release.Updated
		how     text.Line
	}
	hourMsg struct{}
	// knownMsg is which version is out, and of the look that has job when it has
	// one.
	knownMsg struct {
		job   *job
		known release.Version
	}
	claimedMsg struct {
		claim *release.Claim // or nil
		out   bool           // a version that is out, and else the update
	}
	notesMsg struct{ notes []release.Release }
	newerMsg struct {
		job      *job
		releases []release.Release
		err      error
	}
)

func newNews(o Options) news {
	n := news{from: o.Releases, hint: o.UpdateHint, fileSays: true, hasNotes: o.Releases == nil}
	if n.from != nil {
		n.running = n.from.Running()
	}
	return n
}

// settingNames are the names of all settings but the keys.
func settingNames() []string {
	var out []string
	for _, d := range config.All() {
		out = append(out, d.Name)
	}
	return out
}

// mayAsk reports whether the network may be used for releases. One who meant to
// turn it off and wrote it wrongly is not to have it used.
func (m *model) mayAsk() bool {
	if m.news.from == nil || m.news.running.IsZero() || !m.settings.Release.Check || m.saving != nil && !m.news.fileSays {
		return false
	}
	return !slices.ContainsFunc(m.problems, func(p config.Problem) bool {
		return p.Setting == "" || ofReleases(p.Setting) || ofReleases(p.DidYouMean)
	})
}

// ofReleases reports whether a name of the config file is about the releases,
// also when there is no such setting.
func ofReleases(name string) bool {
	table, _, _ := strings.Cut(name, ".")
	return table == "release"
}

// newer is the version that is out, zero when none is, or nothing is to be told of
// it.
func (m *model) newer() release.Version {
	if m.news.net == nil {
		return release.Version{}
	}
	return m.news.known
}

// askNews has the use of the network follow the settings. The lists come after it:
// they show no more than what may be told.
func (m *model) askNews() tea.Cmd {
	n := &m.news
	switch may := m.mayAsk(); {
	case may && n.net == nil:
		n.net = m.newJob()
		if n.started {
			return m.lookForRelease()
		}
	case !may && n.net != nil:
		n.net.end()
		n.net, n.read = nil, newerNotes{}
		if m.message.news && n.telling.out {
			m.message.result, m.message.news = text.Line{}, false
		}
	}
	return nil
}

// followNews tells what there is to tell when the screen is ready for it.
func (m *model) followNews() tea.Cmd {
	n := &m.news
	if n.from == nil {
		return nil
	}
	var cmds []tea.Cmd
	if d := m.doc(); !n.begun && !m.terminal.waits && (d.rows != nil || d.err != nil) {
		n.begun = true
		cmds = append(cmds, n.first.after(newsWait, m.startNews))
	}
	return tea.Batch(append(cmds, m.tellNews())...)
}

func (m *model) startNews() tea.Cmd {
	n, looks := &m.news, m.news.net != nil
	return m.background(func() tea.Msg {
		u, err := n.from.Started(m.ctx, settingNames(), looks)
		m.newsTrouble("cannot keep which version runs", err)
		return startedMsg{u, n.hint()}
	})
}

func (m *model) onStarted(msg startedMsg) tea.Cmd {
	n := &m.news
	n.started, n.updated, n.how = true, msg.updated, msg.how
	n.update = !n.updated.IsZero()
	if n.running.IsZero() {
		return nil
	}
	return tea.Batch(m.lookForRelease(), m.nextHour())
}

// nextHour waits for the time to look again. It ends with the program.
func (m *model) nextHour() tea.Cmd {
	return m.background(func() tea.Msg {
		t := time.NewTimer(release.Every)
		defer t.Stop()
		select {
		case <-t.C:
			return hourMsg{}
		case <-m.ctx.Done():
			return nil
		}
	})
}

// onHour tries all again that is still to be done.
func (m *model) onHour() tea.Cmd {
	m.news.retry()
	return tea.Batch(m.lookForRelease(), m.nextHour())
}

func (n *news) retry() { n.update, n.out = !n.updated.IsZero() && !n.toldUpdate, true }

// lookForRelease looks for a newer release when it is time to, or reads what is known.
func (m *model) lookForRelease() tea.Cmd {
	n, j := &m.news, m.news.net
	if j == nil {
		return nil
	}
	return m.background(func() tea.Msg {
		v, err := n.from.Look(j.ctx)
		if j.ctx.Err() == nil {
			m.newsTrouble("cannot look for a newer release", err)
		}
		return knownMsg{j, v}
	})
}

// readKnown reads what another teletext may have found meanwhile, and has all be
// tried again that could not be told.
func (m *model) readKnown() tea.Cmd {
	n, j := &m.news, m.news.net
	n.retry()
	if j == nil || !n.started {
		return nil
	}
	return m.background(func() tea.Msg {
		v, err := n.from.Known()
		m.newsTrouble("cannot read what is known of the releases", err)
		return knownMsg{j, v}
	})
}

func (m *model) onKnown(msg knownMsg) {
	if msg.job == m.news.net {
		m.news.known, m.news.out = msg.known, true
	}
}

// newsTrouble logs an error. None is worth a word on the screen.
func (m *model) newsTrouble(what string, err error) {
	if err != nil && m.ctx.Err() == nil {
		m.log.Warn(what, logging.KeyError, err)
	}
}

// readNotes reads the notes this teletext was built with, when they are shown for
// the first time, and has those of newer versions be tried again.
func (m *model) readNotes() tea.Cmd {
	n := &m.news
	n.read.failed = false
	if m.message.news {
		m.message.result, m.message.news = text.Line{}, false
	}
	if n.hasNotes {
		return nil
	}
	return m.background(func() tea.Msg { return notesMsg{n.from.Notes()} })
}

// readNewer reads the notes of the versions that are out, once, while they are to
// be seen.
func (m *model) readNewer() tea.Cmd {
	n := &m.news
	at := m.newer()
	if at.IsZero() || n.read.at == at && (n.read.job != nil || n.read.failed || n.read.releases != nil) {
		return nil
	}
	if n.read.job != nil {
		n.read.job.end()
	}
	ctx, end := context.WithCancel(n.net.ctx)
	j := &job{ctx, end}
	n.read = newerNotes{at: at, job: j}
	return m.background(func() tea.Msg {
		rs, err := n.from.Newer(ctx, at)
		if ctx.Err() == nil {
			m.newsTrouble("cannot read the release notes", err)
		}
		return newerMsg{j, rs, err}
	})
}

func (m *model) onNewer(msg newerMsg) {
	r := &m.news.read
	if msg.job != r.job {
		return
	}
	r.job.end()
	r.job, r.releases, r.failed = nil, msg.releases, msg.err != nil || len(msg.releases) == 0
}

// hasRoom reports whether news can be told: only where it hides nothing, and is
// seen.
func (m *model) hasRoom() bool {
	d := m.doc()
	says, _ := m.message.line()
	return m.over == nil && !m.selecting() && !m.writing() && !m.inEditor() && !m.news.away && !m.terminal.waits &&
		m.browsing == nil && m.following.job == nil && // what comes of a link is told there
		says.String() == "" && !m.lost.box && !d.coming && !d.unsure && (d.rows != nil || d.err != nil)
}

// tellNews tells of a release when there is room, first of an update. Of all
// teletext that run, one tells each: it has to have the right to before.
func (m *model) tellNews() tea.Cmd {
	n := &m.news
	out := !n.update
	if n.claiming || !n.started || !m.hasRoom() || out && (!n.out || m.newer().IsZero()) {
		return nil
	}
	n.claiming = true
	return m.background(func() tea.Msg {
		var c *release.Claim
		var err error
		if out {
			c, err = n.from.ClaimNewer(m.ctx)
		} else {
			c, err = n.from.ClaimUpdate(m.ctx, settingNames())
		}
		m.newsTrouble("cannot tell of a release", err)
		return claimedMsg{c, out}
	})
}

func (m *model) onClaimed(msg claimedMsg) tea.Cmd {
	n := &m.news
	n.claiming = false
	due := &n.update
	if msg.out {
		due = &n.out
	}
	if msg.claim == nil {
		*due = false // it was told, or the next hour may do better
		return nil
	}
	if !m.hasRoom() || msg.out && m.newer().IsZero() {
		return m.background(func() tea.Msg {
			msg.claim.Leave()
			return nil
		})
	}
	*due = false
	var says text.Line
	v := msg.claim.Version
	if msg.out {
		n.known = v // it may be newer than what was known here
		says = text.Concat(text.Const("teletext "), v.Line(), text.Const(" is out"))
	} else {
		n.toldUpdate = true
		says = text.Concat(text.Const("Updated to "), v.Line())
		switch k := len(n.updated.Settings); k {
		case 0:
		case 1:
			says = text.Concat(says, text.Const(" · 1 new setting"))
		default:
			says = text.Concat(says, text.Const(" · "), text.Int(k), text.Const(" new settings"))
		}
	}
	says = text.Concat(says, text.Const(" · "))
	if key := m.keyOf(keymap.Keys); key != "" {
		says = text.Concat(says, text.Code(keymap.Show(key)), text.Const(" w "))
	}
	t := &telling{claim: msg.claim, out: msg.out, done: make(chan struct{})}
	n.telling = t
	return tea.Batch(m.sayFor(text.Concat(says, text.Const("what's new")), newsTime, true), m.background(func() tea.Msg {
		t.keep()
		m.newsTrouble("cannot keep that a release was told of", t.err)
		return nil
	}))
}

// telling is news that is on the screen, or was, while that is written down.
type telling struct {
	claim *release.Claim
	out   bool
	once  sync.Once
	done  chan struct{} // closed when err is there
	err   error
}

func (t *telling) keep() {
	t.once.Do(func() {
		t.err = t.claim.Told()
		close(t.done)
	})
	<-t.done
}

// finishTelling waits until it is written down what was told, or else it would be
// told again the next time. A signal ends the wait: the terminal is no longer the
// program's, and it would seem to hang.
func (m *model) finishTelling() {
	t := m.news.telling
	if t == nil || m.ctx.Err() != nil {
		return
	}
	go t.keep()
	select {
	case <-t.done:
	case <-m.ctx.Done():
	case <-time.After(release.Patience):
	}
}
