package tui

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/release"
	"github.com/babarot/teletext/internal/text"
)

// releases are those of teletext as one program sees them, without a disk and a
// network.
type releases struct {
	kept    *record
	running release.Version

	mu      sync.Mutex
	updated release.Updated
	// lag is how long the network takes, and down that it does not answer.
	lag    time.Duration
	down   bool
	slow   time.Duration // each look at the disk
	looks  int           // over the network
	reads  int
	lookAt time.Time
	broken error // the disk
	stops  int   // requests that were given up
}

// record is what several programs share.
type record struct {
	mu         sync.Mutex
	latest     release.Version // that the site has
	known      release.Version // that was found
	toldOut    release.Version
	toldUpdate release.Version
	right      chan struct{} // held by whoever may tell
	tells      int
	telling    time.Duration // how long it takes to write that it was told
}

func v(t testing.TB, s string) release.Version {
	t.Helper()
	is, err := release.ParseVersion(s)
	if err != nil {
		t.Fatal(err)
	}
	return is
}

func newReleases(t testing.TB) *releases {
	return &releases{running: v(t, "v0.2.0"), kept: &record{right: make(chan struct{}, 1)}}
}

// site are the notes of all versions.
func site() []release.Release {
	item := func(title string, number int) release.Part {
		return release.Part{Kind: release.Item, Text: text.Clean(title).Line(), Number: number}
	}
	head := func(title string) release.Part {
		return release.Part{Kind: release.Heading, Text: text.Clean(title).Line()}
	}
	is := func(s string) release.Version {
		v, err := release.ParseVersion(s)
		if err != nil {
			panic(err)
		}
		return v
	}
	return []release.Release{
		{Version: is("v0.4.0"), Date: text.Const("2027-03-20"), Parts: []release.Part{item("Copy code", 40)}},
		{Version: is("v0.3.0"), Date: text.Const("2027-02-14"), Parts: []release.Part{
			head("New Features"), item("Open a file in a viewer that is already running", 31), item("Follow links and go back", 33),
			item("Show an image in the size of the screen", 36),
			head("Bug fixes"), item("Keep the place in the text when an image above it is drawn later than the text below it", 35)}},
		{Version: is("v0.2.0"), Date: text.Const("2027-01-28"), Parts: []release.Part{
			head("New Features"), item("Add bookmarks", 12), item("Search Japanese text by typing romaji", 15),
			head("Bug fixes"), item("Fix the colors after the system turns dark", 17)}},
		{Version: is("v0.1.0"), Date: text.Const("2027-01-10"), Parts: []release.Part{
			{Text: text.Const("The first release of teletext: read Markdown in the terminal, with its diagrams, math and images drawn in place.")},
			head("Reading"), item("GitHub's Markdown, with alerts, details and tables", 0),
			item("Files that are read again when they change, at the place you were reading", 0),
			head("Files"), item("One tab per file, a tree, and a list to filter by name or heading", 0)}},
	}
}

func (r *releases) Running() release.Version { return r.running }

func (r *releases) Notes() []release.Release {
	return slices.DeleteFunc(site(), func(is release.Release) bool {
		return !r.running.IsZero() && is.Version.Compare(r.running) > 0
	})
}

func (r *releases) Started(context.Context, []string, bool) (release.Updated, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.updated, r.broken
}

func (r *releases) Known() (release.Version, error) {
	r.kept.mu.Lock()
	defer r.kept.mu.Unlock()
	if r.kept.known.Compare(r.running) <= 0 {
		return release.Version{}, nil
	}
	return r.kept.known, nil
}

// ask is a request over the network.
func (r *releases) ask(ctx context.Context) error {
	r.mu.Lock()
	lag, down := r.lag, r.down
	r.mu.Unlock()
	select {
	case <-time.After(lag):
	case <-ctx.Done():
		r.mu.Lock()
		r.stops++
		r.mu.Unlock()
		return ctx.Err()
	}
	if down {
		return errors.New("no network")
	}
	return nil
}

func (r *releases) Look(ctx context.Context) (release.Version, error) {
	r.mu.Lock()
	due := r.lookAt.IsZero() || time.Since(r.lookAt) >= 24*time.Hour
	if due && ctx.Err() == nil {
		r.looks++
		r.lookAt = time.Now()
	}
	r.mu.Unlock()
	var err error
	if due {
		if err = r.ask(ctx); err == nil {
			r.kept.mu.Lock()
			r.kept.known = r.kept.latest
			r.kept.mu.Unlock()
		}
	}
	is, _ := r.Known()
	return is, err
}

func (r *releases) Newer(ctx context.Context, at release.Version) ([]release.Release, error) {
	r.mu.Lock()
	r.reads++
	r.mu.Unlock()
	if err := r.ask(ctx); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(site(), func(is release.Release) bool {
		return is.Version.Compare(r.running) <= 0 || is.Version.Compare(at) > 0
	}), nil
}

func (r *releases) claim(ctx context.Context, what func() release.Version, told func(release.Version)) (*release.Claim, error) {
	r.mu.Lock()
	slow, broken := r.slow, r.broken
	r.mu.Unlock()
	time.Sleep(slow)
	if broken != nil {
		return nil, broken
	}
	select {
	case r.kept.right <- struct{}{}:
	case <-time.After(release.Patience):
		return nil, errors.New("another one has it")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	r.kept.mu.Lock()
	is, telling := what(), r.kept.telling
	r.kept.mu.Unlock()
	if is.IsZero() {
		<-r.kept.right
		return nil, nil
	}
	return &release.Claim{Version: is, Leave: func() { <-r.kept.right }, Told: func() error {
		time.Sleep(telling)
		r.kept.mu.Lock()
		told(is)
		r.kept.tells++
		r.kept.mu.Unlock()
		<-r.kept.right
		return nil
	}}, nil
}

func (r *releases) ClaimUpdate(ctx context.Context, _ []string) (*release.Claim, error) {
	return r.claim(ctx, func() release.Version {
		if r.kept.toldUpdate.Compare(r.updated.To) >= 0 {
			return release.Version{}
		}
		return r.updated.To
	}, func(is release.Version) { r.kept.toldUpdate = is })
}

func (r *releases) ClaimNewer(ctx context.Context) (*release.Claim, error) {
	return r.claim(ctx, func() release.Version {
		if k := r.kept.known; k.Compare(r.running) > 0 && k.Compare(r.kept.toldOut) > 0 {
			return k
		}
		return release.Version{}
	}, func(is release.Version) { r.kept.toldOut = is })
}

func (r *releases) asked() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.looks + r.reads
}

func (r *releases) tells() int {
	r.kept.mu.Lock()
	defer r.kept.mu.Unlock()
	return r.kept.tells
}

// releasing has the site have a newer version.
func (r *releases) releasing(is release.Version) {
	r.kept.mu.Lock()
	defer r.kept.mu.Unlock()
	r.kept.latest = is
}
