package tui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/tui/theme"
)

// answerTime is how long the first screen waits for the terminal to tell its
// colors. Without the wait a dark theme would flash up on a light terminal.
const answerTime = 100 * time.Millisecond

// terminal is what the terminal tells of its colors.
type terminal struct {
	known theme.Terminal // what the theme is made with
	// told are the answers so far. They are used all at once: one after the
	// other, half of the screen would have the colors of another theme.
	told   theme.Terminal
	waits  bool // nothing is drawn yet
	answer timer
}

// askTerminal asks the terminal for its colors.
//
// The background is asked for last. A terminal answers in order, so that one
// tells that all the others are there.
func (m *model) askTerminal() tea.Cmd {
	m.terminal.waits = true
	var sixteen strings.Builder
	for i := range len(m.terminal.told.ANSI) {
		fmt.Fprintf(&sixteen, "\x1b]4;%d;?\x07", i)
	}
	return tea.Batch(
		tea.Sequence(tea.Raw(sixteen.String()), tea.RequestForegroundColor, tea.RequestBackgroundColor),
		m.terminal.answer.after(answerTime, func() tea.Cmd {
			m.terminal.waits = false
			return nil
		}),
	)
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
		t.known, t.waits = t.told, false
		t.answer.stop()
		return m.retheme()
	}
	return nil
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
	return m.doc().layOut(m)
}
