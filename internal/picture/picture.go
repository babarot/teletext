// Package picture gets the pictures of documents drawn, in a process apart
// from the viewer. A picture that never ends or that needs all the memory
// takes only that process with it, and the next one is drawn by a new one.
package picture

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/babarot/teletext/internal/picture/fetch"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/text"
)

// Limits of time and memory. A picture has 10 seconds to be drawn, the start
// of the process included, and one from the web has as long to arrive.
const (
	drawLimit = 10 * time.Second
	idleLimit = 30 * time.Second // the process ends when it has had nothing to do for this long
	grace     = time.Second      // for a process to end

	maxKept    = 128 << 20 // pixels of the pictures, old ones included
	maxSources = 32 << 20  // files from the web that were drawn, kept to draw them again
	maxFetches = 4         // files that are on their way or wait to be drawn
)

// Options are what New needs.
type Options struct {
	Program string // the path of teletext
	Home    string // the home directory, where there may be fonts
	// Changed is called after each picture that was drawn or that failed, from
	// a goroutine of its own. It may wait for the screen.
	Changed func()
	Log     *slog.Logger
}

// Want is a picture that is needed.
type Want struct {
	render.Request
	// Rows is how far it is from what the screen shows, 0 when it is on it.
	Rows int
	// Behind is for one in a tab that is not shown.
	Behind bool
}

// State is what there is of a picture. With neither a picture nor a failure,
// it is still to be drawn.
type State struct {
	Picture *render.Picture
	// Old is for a picture of the same source that was drawn for another
	// size or other colors, to show until the new one is there.
	Old bool
	// Size is how large the picture is to be shown. It is known, too, when the
	// pixels were let go to save memory.
	Size image.Point
	// Failed tells that it cannot be drawn, and Reason why.
	Failed bool
	Reason text.Line
}

// Pictures draws the pictures that are wanted, one at a time, and keeps them.
type Pictures struct {
	changed func()
	drawer  *drawer
	fetch   func(context.Context, string) ([]byte, error)
	idle    time.Duration
	keep    int // maxKept

	ctx    context.Context
	cancel context.CancelFunc
	wake   chan struct{}

	mu      sync.Mutex
	wants   []want // in the order to draw them
	drawn   map[key]*result
	old     map[subject]*render.Picture
	sources map[string]*download // by URL
}

type want struct {
	Want
	key key
}

// key tells pictures apart: two requests have the same when they give the
// same pixels.
type key [sha256.Size]byte

type result struct {
	pic    *render.Picture // nil when it failed or was let go
	size   image.Point
	bytes  int
	origin subject
	failed bool
	reason text.Line
}

type download struct {
	cancel context.CancelFunc
	done   bool
	body   []byte
	err    error
}

// New returns a Pictures that wants nothing yet. No process is started before
// there is something to draw.
func New(o Options) *Pictures {
	p := newPictures(o, &drawer{
		command: func() *exec.Cmd { return newCommand(o.Program, o.Home) },
		limit:   drawLimit,
		grace:   grace,
		wait:    (*exec.Cmd).Wait,
		log:     o.Log,
	})
	p.start()
	return p
}

func newPictures(o Options, d *drawer) *Pictures {
	ctx, cancel := context.WithCancel(context.Background())
	return &Pictures{
		changed: o.Changed,
		drawer:  d,
		fetch:   fetch.New().Get,
		idle:    idleLimit,
		keep:    maxKept,
		ctx:     ctx,
		cancel:  cancel,
		wake:    make(chan struct{}, 1),
		drawn:   map[key]*result{},
		old:     map[subject]*render.Picture{},
		sources: map[string]*download{},
	}
}

func (p *Pictures) start() { go p.run() }

// Close stops drawing and ends the process. It does not wait for Changed, so
// it can be called where Changed waits to be heard.
func (p *Pictures) Close() {
	p.cancel()
	p.drawer.close()
}

// Want says which pictures are needed now, in place of those before: all those
// of the documents that are open, or as many as the caller cares for. The
// nearest to the screen are drawn first. What is not wanted any more is
// forgotten, a failure too.
func (p *Pictures) Want(pictures []Want) {
	wants := make([]want, len(pictures))
	for i, w := range pictures {
		wants[i] = want{w, keyOf(w.Request)}
	}
	slices.SortStableFunc(wants, func(a, b want) int {
		if a.Behind != b.Behind {
			if b.Behind {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Rows, b.Rows)
	})

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctx.Err() != nil {
		return
	}
	p.wants = wants
	keys, sources, urls := map[key]bool{}, map[subject]bool{}, map[string]bool{}
	for _, w := range wants {
		keys[w.key], sources[origin(w.Request)], urls[w.Source.URL] = true, true, true
		if r := p.drawn[w.key]; r != nil && r.pic != nil {
			delete(p.old, origin(w.Request))
		}
	}
	for k, r := range p.drawn {
		if !keys[k] {
			delete(p.drawn, k)
			if r.pic != nil && sources[r.origin] {
				p.old[r.origin] = r.pic
			}
		}
	}
	for s := range p.old {
		if !sources[s] {
			delete(p.old, s)
		}
	}
	for url, d := range p.sources {
		if !urls[url] {
			d.cancel()
			delete(p.sources, url)
		}
	}
	p.settle()
}

// Get returns what there is of a picture. It never waits for one.
func (p *Pictures) Get(r render.Request) State {
	k := keyOf(r)
	p.mu.Lock()
	defer p.mu.Unlock()
	d := p.drawn[k]
	if d != nil && d.failed {
		return State{Failed: true, Reason: d.reason}
	}
	var s State
	if d != nil {
		s.Size, s.Picture = d.size, d.pic
	}
	if s.Picture == nil {
		if old := p.old[origin(r)]; old != nil {
			s.Picture, s.Old = old, true
			if d == nil {
				s.Size = old.Size
			}
		}
	}
	return s
}

// run draws until p is closed.
func (p *Pictures) run() {
	last := time.Now() // that something was drawn
	for {
		p.mu.Lock()
		w, source, failure, ok := p.next()
		p.mu.Unlock()
		if !ok {
			select {
			case <-p.wake:
			case <-time.After(time.Until(last.Add(p.idle))):
				p.drawer.rest()
				last = last.Add(1000 * time.Hour) // there is no process to end until the next one
			case <-p.ctx.Done():
				return
			}
			continue
		}
		var pic render.Picture
		err := failure
		if err == nil {
			pic, err = p.drawer.draw(p.ctx, w.Request, source)
			last = time.Now()
		}
		if p.ctx.Err() != nil {
			return
		}
		p.store(w, pic, err)
		p.changed()
	}
}

// store keeps what came of w.
func (p *Pictures) store(w want, pic render.Picture, err error) {
	r := &result{origin: origin(w.Request)}
	if err != nil {
		r.failed, r.reason = true, reason(err)
	} else {
		r.pic, r.size, r.bytes = &pic, pic.Size, len(pic.Image.Pix)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	same := func(f func(want) bool) bool { return slices.ContainsFunc(p.wants, f) }
	switch {
	case same(func(o want) bool { return o.key == w.key }):
		p.drawn[w.key] = r
		delete(p.old, r.origin)
	case r.pic != nil && same(func(o want) bool { return origin(o.Request) == r.origin }):
		p.old[r.origin] = r.pic // drawn for a size that changed meanwhile
	}
	p.settle()
}

// next is the first picture to draw that has all it needs, or that cannot be
// had. p.mu is held.
func (p *Pictures) next() (w want, source []byte, failure error, ok bool) {
	for _, w := range p.missing() {
		switch {
		case w.Source.File != "":
			return w, []byte(w.Source.File), nil, true
		case w.Source.URL == "":
			return w, []byte(w.Source.Data), nil, true
		}
		if d := p.sources[w.Source.URL]; d != nil && d.done {
			return w, d.body, d.err, true
		}
	}
	return want{}, nil, nil, false
}

// missing are the pictures to draw, in their order. Those that were let go
// are among them only when there is room for them now, so that none is drawn
// to be let go again. p.mu is held.
func (p *Pictures) missing() []want {
	var out []want
	p.walk(func(w want, r *result, fits bool) {
		if r == nil || !r.failed && r.pic == nil && fits {
			out = append(out, w)
		}
	})
	return out
}

// walk goes over the pictures in their order, each once, and tells which of
// them fit in the memory there is for pictures, the nearest first. The first
// always does. r is nil for one that was not drawn yet. p.mu is held.
func (p *Pictures) walk(f func(w want, r *result, fits bool)) {
	seen, sum, first := map[key]bool{}, 0, true
	olds := map[subject]bool{}
	for _, w := range p.wants {
		if seen[w.key] {
			continue
		}
		seen[w.key] = true
		r, size := p.drawn[w.key], 0
		if r != nil {
			size = r.bytes
		}
		// An old one takes room until it is let go
		if old := p.old[origin(w.Request)]; old != nil && !olds[origin(w.Request)] {
			olds[origin(w.Request)] = true
			size += len(old.Image.Pix)
		}
		fits := first || sum+size <= p.keep
		if fits {
			sum += size
		}
		if size > 0 {
			first = false
		}
		f(w, r, fits)
	}
}

// settle lets go of what there is no room for, and gets what is needed next
// on its way. p.mu is held.
func (p *Pictures) settle() {
	p.walk(func(w want, r *result, fits bool) {
		if fits {
			return
		}
		delete(p.old, origin(w.Request))
		if r != nil {
			r.pic = nil
		}
	})

	// Files that wait to be drawn count as well: they come faster than they
	// are drawn
	waiting := map[string]bool{}
	missing := p.missing()
	for _, w := range missing {
		waiting[w.Source.URL] = true
	}
	busy := 0
	for url, d := range p.sources {
		if !d.done || waiting[url] {
			busy++
		}
	}
	for _, w := range missing {
		if url := w.Source.URL; url != "" && p.sources[url] == nil && busy < maxFetches {
			busy++
			p.get(url)
		}
	}

	kept := 0
	for _, w := range p.wants {
		d := p.sources[w.Source.URL]
		if d == nil || !d.done || waiting[w.Source.URL] {
			continue
		}
		waiting[w.Source.URL] = true // each once
		if kept += len(d.body); kept > maxSources {
			delete(p.sources, w.Source.URL)
		}
	}

	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// get gets a file from the web. p.mu is held.
func (p *Pictures) get(url string) {
	ctx, cancel := context.WithCancel(p.ctx)
	d := &download{cancel: cancel}
	p.sources[url] = d
	go func() {
		defer cancel()
		body, err := p.fetch(ctx, url)
		p.mu.Lock()
		defer p.mu.Unlock()
		d.done, d.body, d.err = true, body, err
		if p.sources[url] == d {
			p.settle()
		}
	}()
}

// subject is what a picture is of, however large and in whatever colors. The
// kind is a part of it: one formula can be in a sentence and by itself.
type subject struct {
	kind   string
	source render.Source
}

// origin is the subject of r, which stays the same when its source is read
// again.
func origin(r render.Request) subject {
	r.Source.Reading = 0
	return subject{r.Kind, r.Source}
}

func keyOf(r render.Request) key {
	h := sha256.New()
	// A Request has nothing that JSON cannot tell. All of it counts, so that
	// what is added to it later does too.
	b, _ := json.Marshal(r)
	for _, s := range []string{string(b), r.Source.Data, r.Source.File, r.Source.URL} {
		fmt.Fprintf(h, "%d:%s", len(s), s)
	}
	fmt.Fprintf(h, "%d", r.Source.Reading)
	return key(h.Sum(nil))
}

// reason is err as the reader is told of it.
func reason(err error) text.Line {
	if f, ok := errors.AsType[render.Failure](err); ok {
		return text.Clean(string(f)).Line()
	}
	if s, ok := errors.AsType[fetch.StatusError](err); ok {
		return text.Concat(text.Const("The server answered "), text.Int(int(s)))
	}
	switch {
	case errors.Is(err, fetch.ErrNotWeb):
		return text.Const("Not a web address")
	case errors.Is(err, fetch.ErrPrivate):
		return text.Const("The address is not on the public internet")
	case errors.Is(err, fetch.ErrTooLarge):
		return text.Const("Larger than 10 MB")
	case errors.Is(err, fetch.ErrTimeout):
		return text.Const("No answer in 10 seconds")
	case errors.Is(err, fetch.ErrRedirects):
		return text.Const("Too many redirects")
	}
	return text.Const("Could not reach the server")
}
