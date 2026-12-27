package tui

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/text"
)

const (
	// saveLimit is after how long a save is told to have failed, though it goes
	// on: a write to a disk cannot be stopped. One that waits for another
	// teletext gives up before.
	saveLimit = 10 * time.Second
	// saveWait is how long the end of the program waits for a save.
	saveWait = 2 * time.Second
)

var errSlowDisk = errors.New("the disk does not answer")

// saving is a save of the settings on its way. There is one at a time.
type saving struct {
	n    int // how many settings
	do   func() (config.File, error)
	once sync.Once
	done chan struct{} // closed when the two are there
	file config.File
	err  error

	slow, late     bool
	patient, limit timer
}

// run saves, once however often it is called.
func (s *saving) run() {
	s.once.Do(func() {
		defer close(s.done)
		s.file, s.err = s.do()
	})
}

type savedMsg struct{ of *saving }

// save writes what is tried to the config file.
func (m *model) save() tea.Cmd {
	if s := m.saving; s != nil {
		if s.late {
			return m.cannotSave(errSlowDisk)
		}
		return nil
	}
	if m.rereads > 0 {
		// What was tried would take the place of what was just written there
		return m.say(text.Const("Not saved, config.toml is still being read"))
	}
	if m.config == nil || len(m.live.Unsaved()) == 0 {
		return m.say(text.Const("Nothing to save"))
	}
	changes := m.live.Save()
	// The end of the program is not to stop it halfway
	ctx, to := context.WithoutCancel(m.ctx), m.config
	s := &saving{n: len(changes), done: make(chan struct{}), do: func() (config.File, error) { return to.Save(ctx, changes) }}
	m.saving = s
	return tea.Batch(
		m.background(func() tea.Msg {
			s.run()
			return savedMsg{s}
		}),
		s.patient.after(patience, func() tea.Cmd {
			s.slow = true
			return nil
		}),
		s.limit.after(saveLimit, func() tea.Cmd {
			s.late = true
			return m.cannotSave(errSlowDisk)
		}),
	)
}

// onSaved takes in the end of a save. What was tried stays when it failed.
func (m *model) onSaved(s *saving) tea.Cmd {
	m.saving = nil
	s.patient.stop()
	s.limit.stop()
	if s.err != nil {
		m.log.Warn("cannot save the settings", logging.KeyError, s.err)
		m.live.NotSaved()
		return tea.Batch(m.apply(), m.cannotSave(s.err))
	}
	m.live.Saved(s.file)
	m.learn(s.file) // what is wrong was told before, and is no news of the save
	m.refused = nil
	m.warn(aboutSaving, text.Line{})
	return tea.Batch(m.apply(), m.say(text.Concat(text.Const("Saved "), settingCount(s.n))))
}

// finishSave gives a save that is on its way when the program ends some time to
// end too, and begins it if that did not happen yet.
func (m *model) finishSave() error {
	s := m.saving
	if s == nil {
		return nil
	}
	go s.run()
	select {
	case <-s.done:
		if s.err != nil {
			return fmt.Errorf("the settings were not saved: %w", s.err)
		}
		return nil
	case <-time.After(saveWait):
		return fmt.Errorf("the settings may not be saved: %w", errSlowDisk)
	}
}
