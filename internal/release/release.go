// Package release knows about the releases of teletext: whether a newer one is
// out, what changed in each, and what to tell after an update. teletext never
// replaces itself; it only tells.
//
// Several teletext run at once, and some stay open for days. What is found is
// kept in files they share, so that one of them looks for all and each thing is
// told once.
//
// Nothing about the user or a document is sent. What comes back is text that a
// stranger may have written, also in the release notes: a title in them is that
// of a pull request.
package release

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"
)

const (
	repository = "babarot/teletext"
	github     = "https://github.com/" + repository

	// Page is where people find the releases.
	Page = github + "/releases"

	// Every is the time between two calls of Look while teletext runs. Most of
	// them only read a file.
	Every = time.Hour
	// between is the time between two looks at GitHub.
	between = 24 * time.Hour

	// Patience is the longest that telling others that something was told can
	// take, the wait for the lock with it.
	Patience = 5 * time.Second
)

// Options are what a Client is made of.
type Options struct {
	// Dir is the state directory of teletext.
	Dir string
	// Running is the version of this teletext, and Released whether it is a
	// build of the release workflow. Any other build is updated by whoever built
	// it, and may be newer than the last release: it does not look, and has no
	// part in what is kept.
	Running  string
	Released bool
	// Changelog is the CHANGELOG.md this teletext was built with.
	Changelog string

	// Site and Files stand in for GitHub in tests: the page of the repository,
	// and where its files are by tag. Empty, they are the real ones.
	Site, Files string
	// Now is the clock, time.Now when nil.
	Now func() time.Time
}

// Client is what one teletext knows about the releases. Its methods read files,
// and some wait for the network or for another teletext, so none is to be called
// where a screen is drawn. They can be called at the same time.
//
// An error is for the log. What is returned with it can be used.
//
// Whether the network may be used is up to the caller: Look and Newer are only
// to be called when it may, with a context that ends when it no longer may.
type Client struct {
	dir         string
	running     Version // zero when it is none that can be compared
	released    bool
	changelog   string
	site, files string
	now         func() time.Time
	http        *http.Client
	lookTime    time.Duration
	notesTime   time.Duration
	lockWait    time.Duration

	mu    sync.Mutex
	first time.Time // when the look of the first run was claimed, until it is done
	newer newer
}

// New is a Client. It touches no file.
func New(o Options) *Client {
	c := &Client{
		dir: o.Dir, released: o.Released, changelog: o.Changelog,
		site:  cmp.Or(o.Site, github),
		files: cmp.Or(o.Files, "https://raw.githubusercontent.com/"+repository),
		now:   o.Now, http: newHTTP(), lookTime: lookTime, notesTime: notesTime, lockWait: Patience,
	}
	if c.now == nil {
		c.now = time.Now
	}
	c.running, _ = ParseVersion(o.Running)
	return c
}

// TakesPart reports whether this teletext looks for releases and keeps what it
// finds. A build that is no release does neither.
func (c *Client) TakesPart() bool { return c.released && !c.running.IsZero() }

// Running is the version that runs, zero in a build that is no release.
func (c *Client) Running() Version {
	if !c.TakesPart() {
		return Version{}
	}
	return c.running
}

// Known is the version newer than this one that some teletext found, zero when
// none is known.
func (c *Client) Known() (Version, error) {
	if !c.TakesPart() {
		return Version{}, nil
	}
	r, err := c.readRecord()
	if r.latest.Compare(c.running) <= 0 {
		return Version{}, err
	}
	return r.latest, err
}

// Look looks for a newer release when the last look of any teletext was a day
// ago, and tells what is known then. Call it after Started, and then each Every.
func (c *Client) Look(ctx context.Context) (Version, error) {
	if !c.TakesPart() {
		return Version{}, nil
	}
	err := c.look(ctx)
	v, kerr := c.Known()
	return v, errors.Join(err, kerr)
}

func (c *Client) look(ctx context.Context) error {
	c.mu.Lock()
	// Much later it would be a look like any other
	first := !c.first.IsZero() && c.now().Sub(c.first) < time.Minute
	c.first = time.Time{}
	c.mu.Unlock()
	if !first {
		if mine, err := c.claimLook(ctx); err != nil || !mine {
			return err
		}
	}
	latest, err := c.latest(ctx)
	if err != nil {
		return err // what was known before stays
	}
	return c.change(ctx, func(r *record) bool {
		r.latest = latest
		if first && r.told.Compare(latest) < 0 {
			// It was out when teletext was installed, and is no news
			r.told = latest
		}
		return true
	})
}

// claimLook reports whether this teletext is the one to look. The time is
// written first, so that one looks and not all, and so that one without a
// network does not try again each hour. When it cannot be written nobody looks,
// or every teletext would each time.
func (c *Client) claimLook(ctx context.Context) (bool, error) {
	if r, _ := c.readRecord(); !c.due(r) {
		return false, nil
	}
	mine := false
	err := c.change(ctx, func(r *record) bool {
		mine = c.due(*r) // another may have been first
		if mine {
			r.checked = c.now()
		}
		return mine
	})
	return mine && err == nil, err
}

// due reports whether it is time to look again. A time that is still to come is
// of a clock that was set back since. Some seconds are left to a clock that is
// only being corrected.
func (c *Client) due(r record) bool {
	ago := c.now().Sub(r.checked)
	return ago >= between || ago < -time.Minute
}

// Updated is what there is to tell after an update. The zero value is nothing.
type Updated struct {
	To Version
	// Settings are the names of the settings that are new since.
	Settings []string
}

// IsZero reports whether there is nothing to tell.
func (u Updated) IsZero() bool { return u.To.IsZero() }

// Started tells whether this version is newer than the last one that an update
// was told of. Call it once, before any other method. settings are the names of
// all settings but the keys, and looks is whether Look will be called.
//
// It writes nothing about an update: that is up to ClaimUpdate, when there is
// room to tell it. On the first run there is nothing to tell, now or of a
// release that is out already, so the first look is claimed as well.
func (c *Client) Started(ctx context.Context, settings []string, looks bool) (Updated, error) {
	if !c.TakesPart() {
		return Updated{}, nil
	}
	// Most times nothing is to be written, and there is no need to wait
	if last, err := c.readLast(); err == nil && !last.IsZero() {
		known, err := c.readKnown()
		fresh := added(known, settings)
		if c.running.Compare(last) > 0 {
			if len(known) == 0 {
				fresh = nil // nobody knows which were there before
			}
			return Updated{To: c.running, Settings: fresh}, err
		}
		if err == nil && len(fresh) == 0 {
			return Updated{}, nil
		}
	}

	unlock, err := c.lock(ctx)
	if err != nil {
		return Updated{}, err
	}
	defer unlock()
	// What cannot be read is as if it were not there, and is replaced. Only one
	// that is not there at all is a first run.
	last, lerr := c.readLast()
	if lerr == nil && last.IsZero() && looks {
		r, _ := c.readRecord()
		r.checked = c.now()
		if err := c.writeRecord(r); err != nil {
			return Updated{}, err
		}
		c.mu.Lock()
		c.first = r.checked
		c.mu.Unlock()
	}
	kerr := c.learn(settings)
	if last.IsZero() {
		lerr = errors.Join(lerr, c.writeLast(c.running))
	}
	return Updated{}, errors.Join(lerr, kerr)
}

// learn has the settings be known. The names that are gone stay, so that a step
// back to an older version and forth tells of nothing twice.
func (c *Client) learn(settings []string) error {
	known, err := c.readKnown()
	fresh := added(known, settings)
	if len(fresh) == 0 {
		return err
	}
	return errors.Join(err, c.writeKnown(slices.Concat(known, fresh)))
}

// added are the names that are not known.
func added(known, names []string) []string {
	var out []string
	for _, n := range names {
		if !slices.Contains(known, n) {
			out = append(out, n)
		}
	}
	return out
}
