package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/remote"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui"
)

const (
	// socketFlag names the flag for where a viewer listens.
	socketFlag = "socket"
	// askTime is how long the disk gets to tell of the file, and then the viewer
	// to answer.
	askTime = 2 * time.Second
)

// noViewer is an error of teletext open when there is none to open the file.
type noViewer struct{ error }

// newOpenCommand has another teletext open a file. It needs nothing that a viewer
// does, neither the settings nor a terminal, and is over at once.
func newOpenCommand() *cobra.Command {
	var socket string
	cmd := &cobra.Command{
		Use:   "open --socket <path> <file>[#heading]",
		Short: "open a file in a viewer that is already running",
		Long: `Open a file in a viewer that was started with --socket <path>. A file that is
open there keeps its place, unless a heading is given. While the viewer is in the
middle of something, such as a search, the file comes after that.`,
		Example: `  teletext --socket /tmp/notes.sock index.md        start a viewer
  teletext open --socket /tmp/notes.sock answer.md  open a file in it`,
		DisableFlagsInUseLine: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case len(args) != 1:
				return errors.New("open takes one file")
			case socket == "":
				return errors.New("--socket is needed: the path that the viewer listens at")
			case args[0] == "-":
				return errors.New("- stands for the standard input, which a running viewer cannot read")
			}
			return askToOpen(cmd.Context(), socket, args[0], find)
		},
	}
	cmd.Flags().StringVar(&socket, socketFlag, "", "the path that the viewer listens at")
	return cmd
}

type found struct {
	document
	err error
}

// find looks for the file on the disk, and whether it can be opened.
func find(arg string) found {
	d := documentOf(arg)
	err := d.place()
	if err == nil {
		err = canOpen(d.read) // which fails where it is not known where that leads
	}
	return found{d, err}
}

func askToOpen(ctx context.Context, socket, arg string, find func(string) found) error {
	// The disk may never answer, and nobody waits for it at the end
	looked := make(chan found, 1)
	go func() { looked <- find(arg) }()
	var is found
	select {
	case is = <-looked:
	case <-time.After(askTime):
		return failure{errors.New("the disk does not answer")}
	}
	if is.err != nil {
		return failure{errors.New(tui.WhyNot(is.name(), is.err).String())}
	}

	ctx, end := context.WithTimeout(ctx, askTime)
	defer end()
	err := remote.Open(ctx, socket, is.full, is.heading)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, remote.ErrNone):
		return noViewer{fmt.Errorf("no viewer listens at %s", text.Name(socket))}
	case errors.Is(err, remote.ErrSilent):
		return noViewer{fmt.Errorf("the viewer at %s does not answer", text.Name(socket))}
	}
	return failure{fmt.Errorf("the viewer did not open it: %w", err)}
}

// canOpen tells why a running viewer cannot open a file. What can be read only
// once, such as a pipe, may be there for the one who asks alone.
func canOpen(path string) error {
	if err := files.At(path).Look().Err; err != nil {
		return err
	}
	_, err := files.Check(path)
	return err
}

// listen has other processes be able to open files in this viewer.
func listen(path string) (*remote.Server, error) {
	s, err := remote.Listen(path, remote.Options{Check: func(path string) error {
		if err := canOpen(path); err != nil {
			return errors.New(tui.WhyNot(text.Name(path), err).String())
		}
		return nil
	}})
	switch {
	case errors.Is(err, remote.ErrNoPath):
		return nil, fmt.Errorf("--%s: %w", socketFlag, err)
	case err != nil:
		return nil, failure{fmt.Errorf("--%s: %w", socketFlag, err)}
	}
	return s, nil
}
