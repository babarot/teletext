package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/text"
)

// editConfig opens the config file in the editor, at its first mistake. One that
// is not there is made, but not when nothing can open it.
func (m *model) editConfig() tea.Cmd {
	file, saving := m.config, m.saving
	if file == nil {
		return nil
	}
	line := 1
	for _, p := range m.problems {
		if p.Line > 0 {
			line = p.Line
			break
		}
	}
	return m.openEditor(errand{
		path: file.Path(), line: line,
		ready: func(ctx context.Context) refusal {
			if saving != nil { // the editor would have the file as it was before
				select {
				case <-saving.done:
				case <-ctx.Done():
					return refusal{}
				}
			}
			return refusal{}
		},
		make: func() refusal {
			if err := file.Make(); err != nil {
				return refusal{text.Concat(text.Const("Cannot edit config.toml: "), text.Clean(err.Error()).Line()), true}
			}
			return refusal{}
		},
		still: func() refusal { return refusal{} },
		back: func(failed text.Line) tea.Cmd {
			if failed.String() != "" {
				m.warn(aboutEditor, failed)
			}
			m.rereads++
			return m.background(func() tea.Msg { return rereadMsg{file.Read()} })
		},
	})
}

// onReread takes in what was written in the editor.
func (m *model) onReread(f config.File) tea.Cmd {
	m.rereads--
	return m.onConfig(f)
}
