// Package app puts teletext together: it reads the command line and passes
// down what each part needs.
package app

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/version"
)

// Exit codes.
const (
	exitOK    = 0
	exitUsage = 2
)

// errNothingToRead is for a command line that names nothing to open. How to
// call teletext says more than a message would.
var errNothingToRead = errors.New("nothing to read")

// Run runs teletext with args, the command line without the program's name,
// and returns the exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	root := newRootCommand()
	// Given nil, cobra would take the arguments of the process
	root.SetArgs(append([]string{}, args...))
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.Execute()
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, errNothingToRead):
		fmt.Fprint(stderr, root.UsageString())
	default:
		// The message can have an argument in it, whatever that holds
		fmt.Fprintf(stderr, "teletext: %s\n", text.Clean(err.Error()).Line())
	}
	return exitUsage
}

func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		// The name stays the same when it is run by another, such as a link
		Use: "teletext",
		Long: `teletext reads Markdown in the terminal, one tab per file, with Mermaid
diagrams, math and images drawn in place.`,
		Version:       version.String(),
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE:          func(*cobra.Command, []string) error { return errNothingToRead },
	}
	root.SetVersionTemplate("teletext {{.Version}}\n")
	root.Flags().BoolP("version", "v", false, "print the version and revision")
	return root
}
