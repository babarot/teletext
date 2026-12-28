package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// frameTime is how long a screen is there at least while the user goes on doing
// something. Bubble Tea shows no more than 60 in a second.
const frameTime = time.Second / 60

// rush is for what the user does faster than the screen can be drawn: a wheel that
// is turned fast, the mouse that drags something, a key that is held down. If each
// step had a screen of its own, they would wait in line, and the text would go on
// moving after the hand has stopped. So each is taken in as it comes, one by one,
// but some of them have no screen.
//
// Not to draw in View would not be enough. Bubble Tea has every message wait while
// the terminal takes the last screen, which is long for Sixel images. What the
// filter of the messages keeps to itself does not wait.
type rush struct {
	waits bool          // a frameMsg is on its way
	late  bool          // something was taken in since the last screen
	quick bool          // what is taken in now gets no screen of its own
	send  func(tea.Msg) // gives the program a message
}

// frameMsg comes when there may be another screen.
type frameMsg struct{}

// filter is one of the messages. It is called where Update is, right before that.
// The first step gets its screen at once, and those that come within the time of
// that share the next.
//
// Bubble Tea runs the commands of a BatchMsg and draws nothing after it. It does not
// call View.OnMouse for such a step either, if there is one some day.
func (r *rush) filter(m *model, msg tea.Msg) tea.Msg {
	switch is := msg.(type) {
	case tea.MouseWheelMsg, tea.MouseMotionMsg, tea.KeyPressMsg:
		if !r.waits {
			r.next()
			return msg
		}
		r.late, r.quick = true, true
		_, cmd := m.Update(msg)
		r.quick = false
		if cmd == nil {
			return nil
		}
		return tea.BatchMsg{cmd}
	case frameMsg:
		if r.waits = false; !r.late {
			return nil
		}
		r.next()
	case timeUpMsg:
		if is.old() { // each step has begun one anew
			return nil
		}
	}
	return msg
}

func (r *rush) next() {
	r.waits = true
	time.AfterFunc(frameTime, func() { r.send(frameMsg{}) })
}

// drawn is called with each screen. The filter cannot tell which messages have one.
func (r *rush) drawn() { r.late = false }
