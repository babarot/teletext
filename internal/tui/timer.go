package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// timer does one thing a while later. To start it again or to stop it drops
// what was still to come, so nobody has to look whether a time that is over is
// that of the last wait. It is not to be copied: a wait knows it by its address.
type timer struct {
	n  int // the number of the last wait
	on bool
}

// timeUpMsg is the end of a wait.
type timeUpMsg struct {
	of *timer
	n  int
	do func() tea.Cmd
}

// after has do called once d is over.
func (t *timer) after(d time.Duration, do func() tea.Cmd) tea.Cmd {
	t.n, t.on = t.n+1, true
	n := t.n
	return tea.Tick(d, func(time.Time) tea.Msg { return timeUpMsg{t, n, do} })
}

func (t *timer) stop() { t.n, t.on = t.n+1, false }

func (t *timer) runs() bool { return t.on }

// old reports whether the wait was given up.
func (msg timeUpMsg) old() bool { return msg.n != msg.of.n }

func onTimeUp(msg timeUpMsg) tea.Cmd {
	if msg.old() {
		return nil
	}
	msg.of.stop()
	return msg.do()
}
