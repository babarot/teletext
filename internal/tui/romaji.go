package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/migemo"
	"github.com/babarot/teletext/internal/text"
)

// romaji has Japanese be found by how it is read, in Latin letters. The
// dictionary for that is read once something is looked for.
type romaji struct {
	open    func(ctx context.Context, path string) (*migemo.Dict, error)
	path    string // of the dictionary
	tried   bool   // it was asked for, and is not again
	reading *job
	dict    *migemo.Dict // or nil
	version int          // counts the changes of dict

	// made is for the words that were looked for last.
	made  *migemo.Matcher
	words string
	of    int // the version
}

type romajiMsg struct {
	job  *job
	dict *migemo.Dict
	err  error
}

// wantRomaji reads the dictionary that the settings name, unless that was tried.
func (m *model) wantRomaji() tea.Cmd {
	r, path := &m.romaji, m.settings.Search.MigemoDict
	if path != r.path {
		giveUp(&r.reading)
		r.path, r.tried, r.dict = path, false, nil
		r.version++
		m.warn(aboutRomaji, text.Line{})
	}
	if path == "" || r.open == nil || r.tried {
		return nil
	}
	r.tried = true
	j := m.newJob()
	r.reading = j
	return m.background(func() tea.Msg {
		d, err := r.open(j.ctx, path)
		return romajiMsg{j, d, err}
	})
}

func (m *model) onRomaji(msg romajiMsg) {
	r := &m.romaji
	if msg.job != r.reading {
		return
	}
	giveUp(&r.reading)
	if msg.err != nil {
		m.log.Warn("cannot use the dictionary for romaji", logging.KeyError, reason(msg.err))
		m.warn(aboutRomaji, text.Concat(text.Const("Romaji search is off: "), text.Clean(reason(msg.err).Error()).Line()))
		return
	}
	r.dict = msg.dict
	r.version++
}

// matcher finds what is read as the words say. It is nil, and finds nothing,
// without a dictionary and for words that are no reading.
func (r *romaji) matcher(words string) *migemo.Matcher {
	if words != r.words || r.version != r.of {
		r.made, r.words, r.of = r.dict.Matcher(words), words, r.version
	}
	return r.made
}
