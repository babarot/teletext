package tui

import (
	"context"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

// toldTime is how long to wait at most for the terminal to have told of images.
// Bubble Tea gives up after a second, and after half a second more in tmux.
const toldTime = 2 * time.Second

// ending has the program not end before the terminal has told of images. At its
// end Bubble Tea reads what the terminal still answers, but takes the answer to
// that question for the one to its last. The last is then left for the shell,
// which has it as if it was typed.
type ending struct {
	outside context.Context // ends when it is to end from outside
	stops   func()          // called once, as soon as it is to end
	send    func(tea.Msg)

	told    chan struct{} // closed once nothing is waited for
	telling sync.Once
	held    tea.Msg // what ends it, once that waits. Only filter is to use it.
}

func newEnding(outside context.Context, stops func()) *ending {
	return &ending{outside: outside, stops: sync.OnceFunc(stops), told: make(chan struct{})}
}

func (e *ending) tell() { e.telling.Do(func() { close(e.told) }) }

func (e *ending) wait() {
	select {
	case <-e.told:
	case <-time.After(toldTime):
		e.tell()
	}
}

// filter is one of the messages. Those that end the program wait, and until then
// nothing that the user does counts any more.
func (e *ending) filter(_ tea.Model, msg tea.Msg) tea.Msg {
	ends := e.held != nil || e.outside.Err() != nil
	switch msg.(type) {
	case tea.ImageSupportMsg:
		e.tell()
		switch { // at once, before anything else can come
		case e.held != nil:
			return e.held
		case ends:
			return tea.QuitMsg{}
		}
	case tea.QuitMsg, tea.InterruptMsg:
		e.stops()
		select {
		case <-e.told:
			return msg
		default:
		}
		if e.held == nil {
			e.held = msg
			go func() {
				e.wait()
				e.send(msg)
			}()
		}
		return nil
	case tea.KeyMsg, tea.MouseMsg, tea.PasteMsg:
		if ends {
			return nil
		}
	}
	return msg
}

// context is one that ends after what is outside, once the terminal has told.
func (e *ending) context() (context.Context, func()) {
	out, end := context.WithCancel(context.WithoutCancel(e.outside))
	free := context.AfterFunc(e.outside, func() {
		e.stops()
		e.wait()
		end()
	})
	return out, func() {
		free()
		end()
	}
}

// ends reports whether the program is to end, though the message that ends it may
// not have come yet.
func (m *model) ends() bool { return m.quits || m.ctx.Err() != nil }

// quit is the one way to end the program from within.
func (m *model) quit() tea.Cmd {
	m.quits = true
	return tea.Quit
}
