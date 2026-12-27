package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/text"
)

// copy puts s on the clipboard of the terminal, wherever that runs, and says so.
// Nothing else does. A terminal does not tell whether it took it.
func (m *model) copy(s string, says text.Line) tea.Cmd {
	return tea.Batch(tea.SetClipboard(s), m.say(says))
}
