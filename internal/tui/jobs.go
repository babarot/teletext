package tui

import (
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"runtime/debug"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/logging"
)

// job is something that goes on in the background. What it sends back names it,
// so that whoever has begun another since can tell. It is to be ended also when
// it is done: the program keeps its context until then.
type job struct {
	ctx context.Context
	end context.CancelFunc
}

func (m *model) newJob() *job {
	ctx, end := context.WithCancel(m.ctx)
	return &job{ctx, end}
}

// background makes a command of f. Nobody waits for it when the program ends, so
// it must leave nothing behind that is outside of the program.
func (m *model) background(f func() tea.Msg) tea.Cmd {
	return func() tea.Msg {
		defer guard(m.log)
		return f()
	}
}

// guard is deferred where the program can panic. Bubble Tea puts the terminal
// back and prints what happened there, so that must hold no text of a document.
func guard(log *slog.Logger) {
	r := recover()
	if r == nil {
		return
	}
	// Only what Go itself says is known to hold none.
	what := fmt.Sprintf("%T", r)
	if err, ok := r.(runtime.Error); ok {
		what = err.Error()
	}
	log.Error("panic", logging.KeyWhat, what, logging.KeyStack, string(debug.Stack()))
	panic(what)
}
