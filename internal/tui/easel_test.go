package tui

import (
	"image"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/babarot/teletext/internal/picture"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/text"
)

// easel stands for what draws the pictures. Until a test says how one looks, all
// fail without a word.
type easel struct {
	changed func(render.Request)
	// draw tells what comes of a picture, and after how long. It is set
	// before the world begins.
	draw func(render.Request) (picture.State, time.Duration)

	mu     sync.Mutex
	wants  []picture.Want // the last ones
	asked  int            // how often there were any
	states map[render.Request]picture.State
	going  map[render.Request]bool
	old    map[render.Source]picture.State
	closed bool
	// forgets has it know nothing of what is not wanted any more
	forgets bool
}

func newEasel() *easel {
	return &easel{states: map[render.Request]picture.State{}, going: map[render.Request]bool{}, old: map[render.Source]picture.State{}}
}

// pictures are those of a model that is made by hand.
func (e *easel) pictures() *pictures {
	return newPictures(newWire(io.Discard, strings.Clone), func(func(render.Request)) Pictures { return e })
}

func (e *easel) Want(wants []picture.Want) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.wants = wants
	e.asked++
	if e.forgets {
		now := map[render.Request]picture.State{}
		for _, w := range wants {
			if s, ok := e.states[w.Request]; ok {
				now[w.Request] = s
			}
		}
		e.states, e.old = now, map[render.Source]picture.State{}
	}
	if e.draw == nil {
		return
	}
	for _, w := range wants {
		if _, done := e.states[w.Request]; done || e.going[w.Request] {
			continue
		}
		e.going[w.Request] = true
		s, wait := e.draw(w.Request)
		go func() {
			time.Sleep(wait)
			e.mu.Lock()
			if e.closed {
				e.mu.Unlock()
				return
			}
			e.states[w.Request] = s
			delete(e.going, w.Request)
			if s.Picture != nil {
				e.old[subjectOf(w.Request)] = s
			}
			e.mu.Unlock()
			e.changed(w.Request)
		}()
	}
}

func subjectOf(r render.Request) render.Source {
	r.Source.Reading = 0
	r.Source.Data = r.Kind + r.Source.Data
	return r.Source
}

func (e *easel) Get(r render.Request) picture.State {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.draw == nil {
		return picture.State{Failed: true}
	}
	if s, ok := e.states[r]; ok {
		return s
	}
	s, ok := e.old[subjectOf(r)]
	s.Old = ok
	return s
}

func (e *easel) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
}

// wanted are the requests of the last Want.
func (e *easel) wanted() []picture.Want {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.wants
}

// letGo drops the pixels of all pictures, as when there is no room for them.
func (e *easel) letGo() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for r, s := range e.states {
		s.Picture = nil
		e.states[r] = s
	}
	clear(e.old)
}

// forget has nothing be known of any picture, as when none is wanted.
func (e *easel) forget() {
	e.mu.Lock()
	defer e.mu.Unlock()
	clear(e.states)
	clear(e.going)
	clear(e.old)
}

// drawn is a picture of w by h pixels.
func drawn(w, h int) picture.State {
	size := image.Pt(w, h)
	return picture.State{Picture: &render.Picture{Image: image.NewRGBA(image.Rectangle{Max: size}), Size: size}, Size: size, Sum: uint64(w)<<32 | uint64(h)} //nolint:gosec // they are small
}

func failed(why text.Line) picture.State { return picture.State{Failed: true, Reason: why} }

// drawsAll has every picture be the same, after a while.
func drawsAll(s picture.State, wait time.Duration) func(setup) {
	return func(x setup) {
		x.world.easel.draw = func(render.Request) (picture.State, time.Duration) { return s, wait }
	}
}
