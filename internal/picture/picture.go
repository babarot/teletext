// Package picture gets the pictures of documents drawn, in a process apart
// from the viewer. A picture that never ends or that needs all the memory
// takes only that process with it, and the next one is drawn by a new one.
package picture

import (
	"cmp"
	"container/heap"
	"context"
	"errors"
	"hash/maphash"
	"image"
	"log/slog"
	"os/exec"
	"runtime/debug"
	"slices"
	"strings"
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

	maxKept    = 16 << 20 // pixels of the pictures that are not on the screen, with those that are
	maxLoose   = 16 << 20 // pixels that were let go, before the memory is given back
	maxSources = 32 << 20 // files from the web that were drawn, kept to draw them again
	maxFetches = 4        // files that are on their way or wait to be drawn
)

// Options are what New needs.
type Options struct {
	Program string // the path of teletext
	Home    string // the home directory, where there may be fonts
	// Changed is called with each picture that was drawn or that failed, from
	// a goroutine of its own. The next one is drawn when it returns.
	Changed func(render.Request)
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
	// Sum tells pictures with other pixels apart, as two of the same request can
	// be when a file changed in between. It is of Size, and stays as that does.
	Sum uint64
	// Failed tells that it cannot be drawn, and Reason why.
	Failed bool
	Reason text.Line
}

// Pictures draws the pictures that are wanted, one at a time, and keeps them.
type Pictures struct {
	changed func(render.Request)
	drawer  *drawer
	fetch   func(context.Context, string) ([]byte, error)
	idle    time.Duration
	keep    int // maxKept
	seed    maphash.Seed

	ctx    context.Context
	cancel context.CancelFunc
	wake   chan struct{}

	mu    sync.Mutex
	items map[render.Request]*item // all that is wanted
	of    map[subject][]*item      // the same, the nearest first
	old   map[subject]*render.Picture

	// What is to be drawn, the nearest first. Want makes the lists, and they
	// only get shorter until the next one: with many pictures, to look at all
	// of them after each would take longer than drawing them.
	local []*item
	web   []*item
	hand  []*item // from web, whose files are on their way or there

	holders holders
	held    int // the bytes of all pixels
	loose   int // and of those let go since memory was given back

	sources map[string]*download // by URL
	loading int                  // how many of them are on their way
	bodies  int                  // the bytes of the others
}

// item is a picture that is wanted.
type item struct {
	request render.Request
	place   int  // in the order of all
	shown   bool // some of it is on the screen

	done   bool // it was drawn, or failed
	failed bool
	reason text.Line
	size   image.Point
	sum    uint64
	bytes  int             // that its pixels take, or took
	pic    *render.Picture // nil when it failed or was let go

	old  int // the bytes of the old picture that goes when this one does
	heap int // where it is in holders, or -1
}

func (i *item) subject() subject { return origin(i.request) }

// holders are the items that have pixels, the farthest from the screen first.
type holders []*item

func (h holders) Len() int           { return len(h) }
func (h holders) Less(a, b int) bool { return h[a].place > h[b].place }
func (h holders) Swap(a, b int) {
	h[a], h[b] = h[b], h[a]
	h[a].heap, h[b].heap = a, b
}

func (h *holders) Push(x any) {
	i := x.(*item) //nolint:errcheck // there are no others
	i.heap = len(*h)
	*h = append(*h, i)
}

func (h *holders) Pop() any {
	last := len(*h) - 1
	i := (*h)[last]
	(*h)[last], *h = nil, (*h)[:last]
	i.heap = -1
	return i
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
		seed:    maphash.MakeSeed(),
		ctx:     ctx,
		cancel:  cancel,
		wake:    make(chan struct{}, 1),
		items:   map[render.Request]*item{},
		of:      map[subject][]*item{},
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
// nearest to the screen are drawn first, and those on it keep their pixels
// whatever these take. What is not wanted any more is forgotten, a failure too.
func (p *Pictures) Want(pictures []Want) {
	wants := slices.Clone(pictures)
	slices.SortStableFunc(wants, func(a, b Want) int {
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
	was, had := p.items, p.old
	p.items, p.of, p.old = make(map[render.Request]*item, len(wants)), map[subject][]*item{}, map[subject]*render.Picture{}
	var order []*item
	urls := map[string]bool{}
	for _, w := range wants {
		if p.items[w.Request] != nil {
			continue // another that is the same is nearer
		}
		i := was[w.Request]
		if i == nil {
			i = &item{}
		}
		// The text of the one before can be a part of a document that is gone
		i.request = w.Request
		i.place, i.shown, i.old, i.heap = len(order), w.Rows <= 0 && !w.Behind, 0, -1
		order = append(order, i)
		p.items[w.Request] = i
		p.of[i.subject()] = append(p.of[i.subject()], i)
		urls[w.Source.URL] = true
	}
	for s, pic := range had {
		p.keepOld(s, pic)
	}
	for r, i := range was {
		if p.items[r] == nil && i.pic != nil {
			p.loose += i.bytes
			p.keepOld(i.subject(), i.pic)
		}
	}
	p.arrange(order)
	for url, d := range p.sources {
		if !urls[url] {
			p.forget(url, d)
		}
	}
	p.fill()
	p.wakeUp()
}

// keepOld has pic stand for the nearest picture of s that is still to be drawn.
// Without one it is of no use. p.mu is held.
func (p *Pictures) keepOld(s subject, pic *render.Picture) {
	for _, i := range p.of[s] {
		if !i.done {
			p.old[i.subject()] = pic
			i.old = len(pic.Image.Pix)
			return
		}
	}
}

// arrange finds what there is room for, the nearest first, lets go of the rest,
// and lists what is to be drawn. p.mu is held.
func (p *Pictures) arrange(order []*item) {
	p.local, p.web, p.hand, p.holders, p.held = nil, nil, nil, nil, 0
	for _, i := range order {
		size := i.bytes + i.old // the pixels of one that was let go are needed again
		fits := i.shown || p.held == 0 || p.held+size <= p.keep
		switch {
		case !fits:
			p.letGo(i)
		case size > 0:
			p.held += size
			p.holders = append(p.holders, i)
			i.heap = len(p.holders) - 1
		}
		if i.done && (i.failed || i.pic != nil || !fits) {
			continue
		}
		if i.request.Source.URL != "" {
			p.web = append(p.web, i)
		} else {
			p.local = append(p.local, i)
		}
	}
	// What is still to be drawn has no pixels yet
	p.held = 0
	p.holders = slices.DeleteFunc(p.holders, func(i *item) bool {
		i.heap = -1
		return i.holds() == 0
	})
	for n, i := range p.holders {
		p.held += i.holds()
		i.heap = n
	}
	heap.Init(&p.holders)
}

// holds is how many bytes i has now.
func (i *item) holds() int {
	if i.pic == nil {
		return i.old
	}
	return i.bytes + i.old
}

// letGo drops the pixels of i, and not how large it is. p.mu is held.
func (p *Pictures) letGo(i *item) {
	p.loose += i.holds()
	if i.old > 0 {
		delete(p.old, i.subject())
	}
	i.pic, i.old = nil, 0
}

// makeRoom lets go of what is far from the screen, until the rest fits. What is
// on the screen stays, and so does the last one there is. p.mu is held.
func (p *Pictures) makeRoom() {
	for p.held > p.keep && len(p.holders) > 1 && !p.holders[0].shown {
		i := heap.Pop(&p.holders).(*item) //nolint:errcheck // there are no others
		p.held -= i.holds()
		p.letGo(i)
	}
}

// Get returns what there is of a picture. It never waits for one, and can be
// asked for one that is not wanted yet.
func (p *Pictures) Get(r render.Request) State {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.items[r]
	var s State
	switch {
	case i != nil && i.failed:
		return State{Failed: true, Reason: i.reason}
	case i != nil && i.done:
		s.Size, s.Sum, s.Picture = i.size, i.sum, i.pic
	}
	if s.Picture != nil {
		return s
	}
	old := p.old[origin(r)]
	for _, other := range p.of[origin(r)] {
		if old == nil {
			old = other.pic
		}
	}
	if old != nil {
		s.Picture, s.Old = old, true
		if s.Size == (image.Point{}) {
			s.Size = old.Size
		}
	}
	return s
}

// run draws until p is closed.
func (p *Pictures) run() {
	last := time.Now() // that something was drawn
	for {
		p.mu.Lock()
		r, source, failure, ok := p.next()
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
			pic, err = p.drawer.draw(p.ctx, r, source)
			last = time.Now()
		}
		if p.ctx.Err() != nil {
			return
		}
		p.store(r, pic, err)
		p.changed(r)
		p.giveBack()
	}
}

// giveBack returns memory to the system once much of it was let go. Left to
// itself, Go would first let as much again come together.
func (p *Pictures) giveBack() {
	p.mu.Lock()
	much := p.loose > maxLoose
	if much {
		p.loose = 0
	}
	p.mu.Unlock()
	if much {
		debug.FreeOSMemory()
	}
}

// store keeps what came of r.
func (p *Pictures) store(r render.Request, pic render.Picture, err error) {
	var sum uint64
	if err == nil { // which takes a while, and Get is not to wait for that
		sum = p.sum(pic.Image)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	defer p.wakeUp()
	i := p.items[r]
	if i == nil {
		if err != nil {
			return
		}
		// Drawn for a size that changed meanwhile
		s := origin(r)
		for _, other := range p.of[s] {
			if other.old > 0 {
				p.has(other, func() { other.old = 0 })
			}
		}
		delete(p.old, s)
		p.keepOld(s, &pic)
		for _, other := range p.of[s] {
			if n := other.old; n > 0 {
				other.old = 0
				p.has(other, func() { other.old = n })
			}
		}
		p.makeRoom()
		return
	}
	p.has(i, func() {
		i.done, i.failed, i.reason, i.pic = true, err != nil, text.Line{}, nil
		if err != nil {
			i.reason = reason(err)
			return
		}
		i.pic, i.size, i.sum, i.bytes = &pic, pic.Size, sum, len(pic.Image.Pix)
	})
	// Its old one has done its work, whoever of its subject has it
	for _, other := range p.of[i.subject()] {
		if other.old > 0 {
			p.has(other, func() { other.old = 0 })
		}
	}
	delete(p.old, i.subject())
	p.makeRoom()
}

func (p *Pictures) sum(img *image.RGBA) uint64 {
	var h maphash.Hash
	h.SetSeed(p.seed)
	maphash.WriteComparable(&h, img.Rect)
	_, _ = h.Write(img.Pix)
	return h.Sum64()
}

// has changes the pixels that i holds, and counts them again. p.mu is held.
func (p *Pictures) has(i *item, change func()) {
	p.held -= i.holds()
	change()
	p.held += i.holds()
	switch holds := i.holds() > 0; {
	case holds && i.heap < 0:
		heap.Push(&p.holders, i)
	case !holds && i.heap >= 0:
		heap.Remove(&p.holders, i.heap)
	}
}

// needed tells whether i is still to be drawn. One that was let go is not, when
// it would be let go again. p.mu is held.
func (p *Pictures) needed(i *item) bool {
	switch {
	case !i.done:
		return true
	case i.failed || i.pic != nil:
		return false
	}
	return i.shown || len(p.holders) == 0 || p.held+i.bytes <= p.keep || p.holders[0].place > i.place
}

// next takes the first picture to draw that has all it needs, or that cannot be
// had. p.mu is held.
func (p *Pictures) next() (r render.Request, source []byte, failure error, ok bool) {
	p.fill()
	for len(p.local) > 0 && !p.needed(p.local[0]) {
		p.local = p.local[1:]
	}
	first := -1
	for n, i := range p.hand {
		if d := p.sources[i.request.Source.URL]; d.done && (first < 0 || i.place < p.hand[first].place) {
			first = n
		}
	}
	if first >= 0 && (len(p.local) == 0 || p.hand[first].place < p.local[0].place) {
		i := p.hand[first]
		p.hand = slices.Delete(p.hand, first, first+1)
		d := p.sources[i.request.Source.URL]
		return i.request, d.body, d.err, true
	}
	if len(p.local) == 0 {
		return render.Request{}, nil, nil, false
	}
	r = p.local[0].request
	p.local = p.local[1:]
	if r.Source.File != "" {
		return r, []byte(r.Source.File), nil, true
	}
	return r, []byte(r.Source.Data), nil, true
}

// fill gets the files on their way that are needed next. Those that wait to be
// drawn count as well: they come faster than they are drawn. p.mu is held.
func (p *Pictures) fill() {
	for len(p.web) > 0 && len(p.hand) < maxFetches {
		i := p.web[0]
		if p.needed(i) {
			url := i.request.Source.URL
			if p.sources[url] == nil {
				if p.loading >= maxFetches {
					break
				}
				p.get(url)
			}
			p.hand = append(p.hand, i)
		}
		p.web = p.web[1:]
	}
	if p.bodies <= maxSources {
		return
	}
	inHand := map[string]bool{}
	for _, i := range p.hand {
		inHand[i.request.Source.URL] = true
	}
	for url, d := range p.sources {
		if p.bodies <= maxSources {
			return
		}
		if d.done && len(d.body) > 0 && !inHand[url] {
			p.forget(url, d)
		}
	}
}

// forget drops the file from url, or stops getting it. p.mu is held.
func (p *Pictures) forget(url string, d *download) {
	d.cancel()
	if d.done {
		p.bodies -= len(d.body)
	} else {
		p.loading--
	}
	delete(p.sources, url)
}

func (p *Pictures) wakeUp() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// get gets a file from the web. p.mu is held.
func (p *Pictures) get(url string) {
	ctx, cancel := context.WithCancel(p.ctx)
	d := &download{cancel: cancel}
	url = strings.Clone(url) // it can be a part of a document
	p.sources[url] = d
	p.loading++
	go func() {
		defer cancel()
		body, err := p.fetch(ctx, url)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.sources[url] != d {
			return
		}
		d.done, d.body, d.err = true, body, err
		p.loading--
		p.bodies += len(body)
		p.wakeUp()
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
