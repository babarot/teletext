package tui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/files"
)

// TestOneCallAtATime chooses a document again and again whose disk does not
// answer. One call is left behind there and no more, and once it answers what is
// shown is the file of now.
func TestOneCallAtATime(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name       string
		look, read bool // what does not answer
	}{{"nothing answers", true, true}, {"only the text does not come", false, true}} {
		var inside, most atomic.Int32
		var stuck atomic.Bool
		opens := make(chan struct{})
		call := func(hangs bool) func() {
			most.Store(max(most.Load(), inside.Add(1)))
			if hangs && stuck.Load() {
				<-opens
			}
			return func() { inside.Add(-1) }
		}
		var d *disk
		slow := func(s setup) {
			d = s.world.disks[1]
			opens = make(chan struct{}) // of this bubble
			at := &s.options.Sources[1]
			at.Look = func() files.Found { defer call(tt.look)(); return d.look() }
			at.Read = func(ctx context.Context) (string, files.Stamp, error) { defer call(tt.read)(); return d.read(ctx) }
		}
		in(t, 70, 16, "The first.\n", all(beside("/k/b.md", "Second.\n"), slow), func(x *world) {
			x.keys("tab")
			x.has("Second.")
			x.keys("tab")
			stuck.Store(true)
			d.write("Second, once more.\n")
			for range 20 {
				x.keys("tab")
				x.pass(700 * time.Millisecond)
				x.keys("tab")
				x.pass(700 * time.Millisecond)
			}
			if n := most.Load(); n != 1 {
				t.Errorf("%s: there were %d calls at once", tt.name, n)
			}
			x.keys("tab")
			x.pass(2 * readTime)
			x.has("Second.", "Showing the last version read")
			d.write("Second, the last.\n")
			stuck.Store(false)
			close(opens)
			x.pass(3 * time.Second)
			x.has("Second, the last.")
			x.hasNot("Showing the last version read")
		})
	}
}

// TestReadOnceStays leaves a document that can be read only once while that goes
// on. What is in it is there in the end.
func TestReadOnceStays(t *testing.T) {
	t.Parallel()
	var reads atomic.Int32
	pipe := func(s setup) {
		s.options.Sources = append(s.options.Sources, Source{Path: "/k/pipe", Read: func(context.Context) (string, files.Stamp, error) {
			reads.Add(1)
			time.Sleep(3 * time.Second)
			return "Piped.\n", files.Stamp{}, nil
		}})
	}
	in(t, 70, 16, "The first.\n", pipe, func(x *world) {
		for range 5 {
			x.send(tea.KeyPressMsg{Code: tea.KeyTab})
			x.pass(500 * time.Millisecond)
		}
		x.pass(3 * time.Second)
		x.has("Piped.")
		if n := reads.Load(); n != 1 {
			t.Errorf("it was read %d times", n)
		}
	})
}
