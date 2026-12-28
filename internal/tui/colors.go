package tui

import (
	"fmt"
	"image/color"
	"io"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// answerTime is how long the first screen waits for the terminal to tell
	// its colors. Without the wait a dark theme would flash up on a light
	// terminal.
	answerTime = 100 * time.Millisecond
	// silence is how long it is until a terminal is taken not to answer.
	silence = time.Second
	// turnTime is how long a terminal gets that told of new colors and has the
	// old ones still.
	turnTime = 200 * time.Millisecond
)

// stopListening takes back what listen asked for. The end of the program writes
// it too, since nothing else does.
const stopListening = ansi.ResetModeLightDark

// terminal is what the terminal tells of its colors.
type terminal struct {
	known theme.Terminal // what the theme is made with
	// told are the answers so far. They are used all at once: one after the
	// other, half of the screen would have the colors of another theme.
	told   theme.Terminal
	waits  bool // nothing is drawn yet
	answer timer

	asking bool // answers are on their way
	again  bool // and are of no use, since the colors changed meanwhile
	silent timer
	// said is what the terminal called itself when it told of a change: "" or
	// one of the sides. Its colors go before that, once they are known.
	said  string
	retry bool // to ask once more is worth it
	turn  timer

	reports bool // it answers what its modes are
}

// forget is for a terminal that another program had. An answer that was on its way
// may not come any more.
func (t *terminal) forget() {
	t.asking = false
	t.silent.stop()
}

// listen has the terminal tell when it turns light or dark. Not all can.
func (m *model) listen() tea.Cmd { return tea.Raw(ansi.SetModeLightDark) }

// firstAsk is ask, with the first screen waiting for the answer.
//
// The renderer writes what it is given at its next turn, and the first screen
// one turn after the answer at the soonest. So the first question goes to the
// terminal at once. It is one write, as all of the renderer are, and none of
// them can come within it. It is no command: one may still be on its way when
// the program has ended, and the answer would go to the shell.
func (m *model) firstAsk() tea.Cmd {
	m.terminal.waits = true
	_, _ = io.WriteString(m.out, sixteen()+ansi.RequestForegroundColor+ansi.RequestBackgroundColor)
	return tea.Batch(m.asks(nil), m.terminal.answer.after(answerTime, func() tea.Cmd {
		m.terminal.waits = false
		return nil
	}))
}

// ask asks the terminal for its colors, unless the answers are on their way or
// an editor is to get it. That ends with ask.
//
// The background is asked for last. A terminal answers in order, so that one
// tells that all the others are there.
func (m *model) ask() tea.Cmd {
	if m.terminal.asking || m.editing.run != nil { // else the editor may get the answers
		return nil
	}
	return m.asks(tea.Sequence(tea.Raw(sixteen()), tea.RequestForegroundColor, tea.RequestBackgroundColor))
}

// asks has a command ask for the colors.
func (m *model) asks(cmd tea.Cmd) tea.Cmd {
	t := &m.terminal
	t.asking, t.again, t.told = true, false, theme.Terminal{}
	return tea.Batch(cmd, t.silent.after(silence, m.onSilence))
}

// sixteen asks for the 16 colors.
func sixteen() string {
	var b strings.Builder
	for i := range 16 {
		fmt.Fprintf(&b, "\x1b]4;%d;?\x07", i)
	}
	return b.String()
}

// onTurn takes in that the terminal is dark or light now.
func (m *model) onTurn(side string) tea.Cmd {
	t := &m.terminal
	t.said, t.retry = side, true
	return m.askAnew()
}

// askAnew is ask, and answers that are on their way do not count.
func (m *model) askAnew() tea.Cmd {
	if m.terminal.asking {
		m.terminal.again = true
		return nil
	}
	return m.ask()
}

// onSilence goes by what the terminal called itself, when it tells no colors.
func (m *model) onSilence() tea.Cmd {
	t := &m.terminal
	t.asking = false
	if t.said == "" {
		return nil
	}
	return m.know(theme.Terminal{SchemeKnown: true, SchemeDark: t.said == theme.Dark})
}

// onColor takes in an answer.
func (m *model) onColor(msg tea.Msg) tea.Cmd {
	t := &m.terminal
	switch msg := msg.(type) {
	case uv.UnknownOscEvent:
		if i, c, ok := oneOf16(string(msg)); ok {
			t.told.ANSI[i] = c
		}
	case tea.ForegroundColorMsg:
		t.told.Foreground = msg.Color
	case tea.BackgroundColorMsg:
		t.told.Background = msg.Color
		t.asking = false
		t.silent.stop()
		if t.again {
			return m.ask()
		}
		t.waits = false
		t.answer.stop()
		cmd := m.know(t.told)
		if t.retry && t.said != "" && t.told.Dark() != (t.said == theme.Dark) {
			t.retry = false
			cmd = tea.Batch(cmd, t.turn.after(turnTime, m.askAnew))
		}
		return cmd
	}
	return nil
}

// know draws with the colors of the terminal.
func (m *model) know(is theme.Terminal) tea.Cmd {
	if is == m.terminal.known {
		return nil
	}
	m.terminal.known = is
	return m.retheme()
}

// oneOf16 reads the answer about one of the 16 colors.
func oneOf16(answer string) (i int, c color.Color, ok bool) {
	s, ok := strings.CutPrefix(answer, "\x1b]4;")
	if !ok {
		return 0, nil, false
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s, "\x07"), "\x1b\\")
	number, spec, _ := strings.Cut(s, ";")
	i, err := strconv.Atoi(number)
	c = ansi.XParseColor(spec)
	return i, c, err == nil && i >= 0 && i < 16 && c != nil
}

// chooseTheme finds the theme that the settings name.
func (m *model) chooseTheme() error {
	s := m.settings
	t, err := theme.Choose(s.Theme.Mode, s.Theme.Dark, s.Theme.Light, s.Themes, m.terminal.known)
	if err == nil {
		m.theme = t
	}
	return err
}

// retheme draws with what is known of the terminal and the settings now. A few
// themes have rows of their own.
func (m *model) retheme() tea.Cmd {
	if err := m.chooseTheme(); err != nil { // the names were checked with the settings
		m.log.Warn("cannot use a theme", logging.KeyError, err)
	}
	m.relook()
	return m.doc().layOut(m)
}
