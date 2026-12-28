package tui

import (
	"bytes"
	"context"
	"io"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// wire is the way to the terminal for all that is written to it: the screens of
// Bubble Tea, which it writes one by one and each at once, and the images, which
// go in between in small parts.
//
// The images belong to the alternate screen. So they go out only while Bubble Tea is
// there, and are deleted in the same write that has it leave, whether that is for an
// editor, at the end or after a panic. Nobody else has to think of them then, and
// none can come after that, however late what sends them hears of it.
type wire struct {
	out  io.Writer
	wrap func(string) string // for the commands of images, in tmux

	mu     sync.Mutex
	open   bool          // the alternate screen is there
	opened chan struct{} // closed when it is
	kept   map[int]bool  // the images that the terminal has, whole or not
	half   int           // the one of which not all was sent, or 0

	// left is how often the alternate screen was left, and cleared how often all of it
	// was erased. The images are gone after the first. The second takes from Kitty what
	// is half sent. It comes with each new size, and that with a terminal that is opened
	// on another device, so nobody knows what is still there.
	left, cleared atomic.Int64
	// broken is set once anything could not be written. Nobody knows then what the
	// terminal has and which screen it shows, so it gets no more images.
	broken atomic.Bool
}

// file is a terminal, which Bubble Tea asks for its size.
type file interface {
	io.ReadWriteCloser
	Fd() uintptr
}

// wiredFile is a wire to one.
type wiredFile struct {
	*wire
	file
}

func (w wiredFile) Write(b []byte) (int, error) { return w.wire.Write(b) }

func newWire(out io.Writer, wrap func(string) string) *wire {
	return &wire{out: out, wrap: wrap, opened: make(chan struct{}), kept: map[int]bool{}}
}

// output is what Bubble Tea is to write to.
func (w *wire) output() io.Writer {
	if f, ok := w.out.(file); ok {
		return wiredFile{w, f}
	}
	return w
}

// unwired is what is behind a wire, for a program that gets the terminal itself.
func unwired(out io.Writer) io.Writer {
	switch w := out.(type) {
	case *wire:
		return w.out
	case wiredFile:
		return w.out
	}
	return out
}

// Write is for all but images.
func (w *wire) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	enters, leaves := bytes.LastIndex(b, []byte(ansi.SetModeAltScreenSaveCursor)), bytes.LastIndex(b, []byte(ansi.ResetModeAltScreenSaveCursor))
	clears := bytes.Contains(b, []byte(ansi.EraseEntireScreen))
	var before []byte
	var gone []int
	switch {
	case leaves >= 0 && w.open:
		gone = slices.Sorted(maps.Keys(w.kept))
		before = w.deletes(gone)
		w.left.Add(1)
	case clears && w.half != 0:
		gone = []int{w.half}
		before = w.deletes(gone)
	}
	if len(before) > 0 {
		b = append(before, b...)
	}
	half := w.half
	if len(before) > 0 {
		half = 0
	}
	n, err := w.puts(b, gone, half)
	if clears {
		w.cleared.Add(1)
	}
	if open := enters > leaves; (enters >= 0 || leaves >= 0) && open != w.open {
		if w.open = open; open {
			close(w.opened)
		} else {
			w.opened = make(chan struct{})
		}
	}
	return max(n-len(before), 0), err // the caller is told of its own bytes only
}

// puts writes what deletes the images gone, or none, and leaves half as half sent, or 0.
// What it could not delete or end is tried again when the screen is left.
func (w *wire) puts(b []byte, gone []int, half int) (int, error) {
	n, err := w.out.Write(b)
	if err != nil {
		w.broken.Store(true)
		return n, err
	}
	w.half = half
	for _, id := range gone {
		delete(w.kept, id)
	}
	return n, nil
}

// deletes are the commands that delete images. What is half sent is ended before. That a
// terminal does so by itself when the image is deleted is not certain: it could take the
// next one for the rest of it.
func (w *wire) deletes(ids []int) []byte {
	var out []byte
	if w.half != 0 {
		out = append(out, w.wrap(ansi.KittyGraphics(nil, "m=0", "q=2"))...)
	}
	for _, id := range ids {
		o := kitty.Options{Action: kitty.Delete, Delete: kitty.DeleteID, DeleteResources: true, ID: id, Quiet: 2}
		out = append(out, w.wrap(ansi.KittyGraphics(nil, o.Options()...))...)
	}
	return out
}

// stage is one time that the alternate screen is there, until all of it is erased.
type stage struct{ left, cleared int64 }

func (w *wire) stage() stage { return stage{w.left.Load(), w.cleared.Load()} }

// begin waits for the alternate screen. Without ok there will be none.
func (w *wire) begin(ctx context.Context) (s stage, ok bool) {
	for {
		w.mu.Lock()
		open, opened := w.open, w.opened
		s = w.stage()
		w.mu.Unlock()
		if open {
			return s, true
		}
		select {
		case <-opened:
		case <-ctx.Done():
			return s, false
		}
	}
}

// drop deletes images. Those that are not there any more need not be.
func (w *wire) drop(ids []int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	ids = slices.DeleteFunc(slices.Clone(ids), func(id int) bool { return !w.kept[id] })
	if len(ids) > 0 && !w.broken.Load() {
		_, _ = w.puts(w.deletes(ids), ids, 0)
	}
}

// part is some of the commands that send images: those that begin in it, and the one
// that is not at its end after it, or 0.
type part struct {
	data   []byte
	begins []int
	half   int
}

// send writes a part, unless the stage that it is for is over. What was half sent has
// been deleted then.
func (w *wire) send(s stage, p part) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.open || w.broken.Load() || s != w.stage() {
		return false
	}
	for _, id := range p.begins {
		w.kept[id] = true
	}
	if _, err := w.puts(p.data, nil, p.half); err != nil {
		if w.half == 0 && len(p.begins) > 0 { // some of it may have come
			w.half = p.begins[len(p.begins)-1]
		}
		return false
	}
	return true
}
