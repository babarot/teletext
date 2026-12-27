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
	"github.com/babarot/teletext/internal/xdg"
)

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// errNothingToRead is for a command line that names nothing to open. How to
// call teletext says more than a message would.
var errNothingToRead = errors.New("nothing to read")

// errNoCommand is the same for a command that needs another after it.
var errNoCommand = errors.New("no command")

// failure is an error of something that was called rightly, but could not be
// done. Every other error is one of the command line.
type failure struct{ error } // nil when all is said already

// Run runs teletext with args, the command line without the program's name,
// in the environment env, and returns the exit code.
func Run(args []string, env xdg.Env, stdin io.Reader, stdout, stderr io.Writer) int {
	root := newRootCommand(env, stdin)
	// Given nil, cobra would take the arguments of the process
	root.SetArgs(append([]string{}, args...))
	root.SetOut(stdout)
	root.SetErr(stderr)
	cmd, err := root.ExecuteC()
	code := exitUsage
	if f, ok := errors.AsType[failure](err); ok {
		if err, code = f.error, exitError; err == nil {
			return code
		}
	}
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, errNothingToRead), errors.Is(err, errNoCommand):
		fmt.Fprint(stderr, cmd.UsageString())
	default:
		// The message can have an argument in it, whatever that holds
		fmt.Fprintf(stderr, "teletext: %s\n", text.Clean(err.Error()).Line())
	}
	return code
}

func newRootCommand(env xdg.Env, stdin io.Reader) *cobra.Command {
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
	root.PersistentFlags().String(configFlag, "", "path to the config file\n(default \"~/.config/teletext/config.toml\")")
	root.AddCommand(newConfigCommand(env, stdin))
	// --help says what the command help would, and a file can be called help.
	// Nothing that begins with - is taken for a command, and the completion can
	// offer this name
	root.SetHelpCommand(&cobra.Command{Use: "--help", Short: "help for teletext", Hidden: true})
	return root
}
