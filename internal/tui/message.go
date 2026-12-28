package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/text"
)

// messageTime is how long the screen says what a key did.
const messageTime = 3 * time.Second

// subject is what a warning is about. There is one for each, and they stand
// beside each other in this order.
type subject int

const (
	aboutConfig subject = iota
	aboutSaving
	aboutHeading
	aboutFonts
	aboutEditor
	aboutLink
	aboutRomaji
	subjects
)

// message is what the screen has to say, on its last row and only while there
// is something.
type message struct {
	result   text.Line           // what a key did, for a while
	warnings [subjects]text.Line // what is wrong, until the next key
	over     timer
}

// line is what to show, and whether something is wrong. A warning is not hidden
// by a result: it may not have been read yet.
func (m *message) line() (l text.Line, wrong bool) {
	for _, w := range m.warnings {
		switch {
		case w.String() == "":
		case l.String() == "":
			l = w
		default:
			l = text.Concat(l, text.Const(" · "), w)
		}
	}
	if l.String() != "" {
		return l, true
	}
	return m.result, false
}

// unwarn drops the warnings at a key. That there is no dictionary turns up while
// one types, and stays until that is over: else nobody could read it.
func (m *message) unwarn(typed bool) {
	about := m.warnings[aboutRomaji]
	m.warnings = [subjects]text.Line{}
	if typed {
		m.warnings[aboutRomaji] = about
	}
}

func (m *message) clear() {
	m.unwarn(false)
	m.result = text.Line{}
}

// say tells what a key did.
func (m *model) say(l text.Line) tea.Cmd {
	m.message.result = l
	return m.message.over.after(messageTime, func() tea.Cmd {
		m.message.result = text.Line{}
		return nil
	})
}

// warn tells that something is wrong, or with an empty line that it no longer
// is.
func (m *model) warn(about subject, l text.Line) { m.message.warnings[about] = l }
