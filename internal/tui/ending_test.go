package tui

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
)

// TestEnding has the program end only once the terminal has told of images, and
// nothing be taken from the moment that it is to end.
func TestEnding(t *testing.T) {
	t.Parallel()
	told, key := tea.ImageSupportMsg{}, tea.KeyPressMsg{Code: 'e'}
	type world struct {
		*ending
		sent    chan tea.Msg
		stopped int
		outside func()
		ctx     context.Context
	}
	in := func(name string, f func(t *testing.T, w *world)) {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := &world{sent: make(chan tea.Msg, 10)}
				var from context.Context
				from, w.outside = context.WithCancel(t.Context())
				w.ending = newEnding(from, func() {
					if w.stopped++; w.ctx.Err() != nil {
						t.Error("the program ends before it takes no more")
					}
				})
				w.send = func(msg tea.Msg) { w.sent <- msg }
				ctx, free := w.context()
				w.ctx = ctx
				defer free()
				f(t, w)
				w.outside()
				time.Sleep(time.Minute)
			})
		})
	}
	gives := func(t *testing.T, w *world, msg, want tea.Msg) {
		t.Helper()
		if got := w.filter(nil, msg); got != want {
			t.Errorf("%T is %T, want %T", msg, got, want)
		}
	}
	over := func(t *testing.T, w *world, want bool, stopped int) {
		t.Helper()
		synctest.Wait()
		if is := w.ctx.Err() != nil; is != want || w.stopped != stopped {
			t.Errorf("it ended: %v, want %v, and it was stopped %d times, want %d", is, want, w.stopped, stopped)
		}
	}
	in("once it has told", func(t *testing.T, w *world) {
		gives(t, w, key, key)
		gives(t, w, told, told)
		gives(t, w, key, key)
		gives(t, w, tea.QuitMsg{}, tea.QuitMsg{})
		over(t, w, false, 1)
	})
	for _, msg := range []tea.Msg{tea.QuitMsg{}, tea.InterruptMsg{}} {
		in("before", func(t *testing.T, w *world) {
			gives(t, w, msg, nil)
			gives(t, w, tea.QuitMsg{}, nil) // the first one counts
			gives(t, w, key, nil)
			gives(t, w, tea.PasteMsg{}, nil)
			gives(t, w, tea.MouseClickMsg{}, nil)
			gives(t, w, tea.WindowSizeMsg{}, tea.WindowSizeMsg{}) // the screen goes on
			gives(t, w, lentMsg{}, lentMsg{})                     // and so do its jobs
			over(t, w, false, 1)
			gives(t, w, told, msg)
			over(t, w, false, 1)
		})
		in("it never tells", func(t *testing.T, w *world) {
			gives(t, w, msg, nil)
			if time.Sleep(toldTime - time.Nanosecond); len(w.sent) > 0 {
				t.Errorf("too early: %v", <-w.sent)
			}
			time.Sleep(time.Nanosecond)
			synctest.Wait()
			if n := len(w.sent); n != 1 {
				t.Fatalf("%d are sent", n)
			}
			if got := <-w.sent; got != msg {
				t.Errorf("sent %T", got)
			}
			gives(t, w, msg, msg)
		})
	}
	in("from outside", func(t *testing.T, w *world) {
		w.outside()
		over(t, w, false, 1)
		gives(t, w, key, nil)
		gives(t, w, told, tea.QuitMsg{})
		over(t, w, true, 1)
	})
	in("from outside, once it has told", func(t *testing.T, w *world) {
		gives(t, w, told, told)
		w.outside()
		over(t, w, true, 1)
	})
	in("from outside, and it never tells", func(t *testing.T, w *world) {
		w.outside()
		time.Sleep(toldTime - time.Nanosecond)
		over(t, w, false, 1)
		time.Sleep(time.Nanosecond)
		over(t, w, true, 1)
	})
	in("both", func(t *testing.T, w *world) {
		gives(t, w, tea.QuitMsg{}, nil)
		time.Sleep(toldTime / 2)
		w.outside()
		over(t, w, false, 1)
		time.Sleep(toldTime / 2)
		over(t, w, true, 1)
	})
}

// TestEditTold gives the terminal to an editor only once that has told of images,
// and not at all when the program is to end.
func TestEditTold(t *testing.T) {
	t.Parallel()
	ran := 0
	ranFor := func(t *testing.T, want int) {
		t.Helper()
		if ran != want {
			t.Errorf("the editor has run %d times, want %d", ran, want)
		}
	}
	silent := func(s setup) { s.world.shows.Protocol = tea.ImageProtocolAuto }
	told := tea.ImageSupportMsg{Protocol: tea.ImageProtocolHalfBlocks, CellWidth: 10, CellHeight: 20}
	for _, deaf := range []bool{false, true} {
		change := all(silent, func(s setup) {
			ran, s.world.deaf, s.world.editor.do = 0, deaf, func() { ran++ }
		})
		in(t, 60, 20, "words\n", change, func(x *world) {
			x.keys("e")
			x.pass(toldTime / 2)
			ranFor(t, 0)
			x.send(told)
			x.settle()
			ranFor(t, 1)
			x.pass(time.Minute)
			x.keys("e")
			x.pass(time.Second)
			ranFor(t, 2)
		})
		in(t, 60, 20, "words\n", change, func(x *world) {
			x.keys("e")
			x.pass(toldTime - time.Nanosecond)
			ranFor(t, 0)
			x.pass(time.Nanosecond)
			ranFor(t, 1)
		})
		// The message that ends it comes a while after the key
		in(t, 60, 20, "words\n", change, func(x *world) {
			x.keys("e")
			x.settle()
			_, quit := x.m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
			if quit == nil {
				t.Fatal("ctrl+c does nothing")
			}
			x.send(told)
			x.pass(time.Minute)
			ranFor(t, 0)
		})
		// Bubble Tea has the editor already when the key comes
		in(t, 60, 20, "words\n", change, func(x *world) {
			x.keys("e")
			x.settle()
			_, lends := x.m.Update(told)
			if _, quit := x.m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); quit == nil {
				t.Fatal("ctrl+c does nothing")
			}
			x.do(lends)
			x.pass(time.Minute)
			ranFor(t, 0)
		})
	}
}
