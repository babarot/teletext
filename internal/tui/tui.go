// Package tui is the program on the screen: it shows documents and does what
// the keys and the mouse ask for.
//
// Nothing waits in it. Reading, parsing, laying out and finding the syntax of
// code go on in the background, and what they found comes back as messages.
package tui

import (
	"context"
	"errors"
	"io"
	"log/slog"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/highlight"
	"github.com/babarot/teletext/internal/migemo"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/text"
)

// Options are what the program is given.
type Options struct {
	Sources []Source // what to show, in this order; at least one
	// Live is the settings, with what the flags ask for being tried.
	Live     *config.Live
	Problems []config.Problem // the mistakes in the config file
	Config   Follower         // the config file, or nil
	Colors   Highlighter
	// Pictures starts what draws the pictures. It calls changed with each that
	// was drawn or that failed, from any goroutine.
	Pictures func(changed func(render.Request)) Pictures
	// Romaji opens the dictionary at a path of the settings, in the background.
	// Without it Japanese is not found by Latin letters.
	Romaji func(ctx context.Context, path string) (*migemo.Dict, error)
	Editor Editor // or nil, and then nothing can be edited
	// OpenURL opens an address outside of the program, in the background. It is
	// always one of http, https or mailto. Without it none is opened.
	OpenURL func(ctx context.Context, url string) error
	Log     *slog.Logger
	Version string // which one runs, as the list of keys tells it
	// Releases knows about the releases, or is nil. UpdateHint tells how to get a
	// newer one, and is called in the background.
	Releases   Releases
	UpdateHint func() text.Line
	Requests   Requests // of other processes, or nil. They need a Disk.
	Env        []string
	Out        io.Writer // the terminal
	// Root is the directory that the program was started in, and Disk where the
	// files are that are not open. Without it only those that are open are
	// listed.
	Root  string
	Disk  Disk
	State Keeper // what is known of the documents from another time, or nil
}

// Source is a document to show.
type Source struct {
	Path string // the whole path, or empty for what is no file
	// File is the path that Read reads, as a full one. It is Path, unless that
	// has no ".." in it and this one has: when the directory cannot be found
	// that the links before it lead to.
	File    string
	Name    text.Line // what it is called on the screen
	Heading string    // to begin at, as in a link, or empty
	Dir     string    // the full path that those of its images start from
	// Vague tells that Path may name another document too, so that nothing may be
	// kept by it.
	Vague bool
	// Images are those that come with it, by what it calls them. No file is
	// looked for then.
	Images map[string]string
	// Read gives all that is in it, and which version that is. It is called
	// in the background, once for each version, and need not end with ctx.
	Read func(ctx context.Context) (string, files.Stamp, error)
	// Look tells which version is there now, in the background too. It is nil
	// for what can be read only once.
	Look func() files.Found
}

// Follower is a *config.Follower.
type Follower interface {
	// Next waits for the file to change, and gives it.
	Next(ctx context.Context) (config.File, error)
	// Save makes the changes in the file, and gives it as it is then. Nothing
	// was changed when there is an error.
	Save(ctx context.Context, changes []config.Change) (config.File, error)
	// Path is where the file is, Make has one be there, and Read gives it as it
	// is now. Next does not tell of that again.
	Path() string
	Make() error
	Read() config.File
}

// Highlighter is a *highlight.Highlighter.
type Highlighter interface {
	Code(ctx context.Context, info, src string) (highlight.Code, error)
}

// Run shows the documents until the user quits or ctx ends.
func Run(ctx context.Context, o Options) error {
	ctx, end := context.WithCancel(ctx)
	defer end()
	m, err := newModel(ctx, o)
	if err != nil {
		return err
	}
	defer m.pictures.draws.Close()
	ends := newEnding(ctx, func() {
		if o.Requests != nil { // what came after that would never be opened
			o.Requests.Stop()
		}
	})
	until, free := ends.context()
	defer free()
	p := tea.NewProgram(m, tea.WithEnvironment(o.Env), tea.WithOutput(m.out.output()), tea.WithoutSignalHandler(), tea.WithContext(until), tea.WithFilter(func(is tea.Model, msg tea.Msg) tea.Msg {
		if msg = ends.filter(is, msg); msg == nil {
			return nil
		}
		return m.rush.filter(m, msg)
	}))
	ends.send, m.rush.send = p.Send, p.Send
	_, err = p.Run() // it returns after a panic too
	if o.Requests != nil {
		o.Requests.Close()
	}
	// What was sent to it last may have come after the renderer put it back
	_, _ = io.WriteString(o.Out, quiet)
	var lost error
	if !errors.Is(err, tea.ErrProgramPanic) { // after which nothing is sure
		lost = m.finishKeeping()
	}
	if ctx.Err() != nil && errors.Is(err, context.Canceled) {
		err = nil // it was asked to end from outside
	}
	err = errors.Join(err, lost, m.finishSave())
	m.finishTelling()
	return err
}
