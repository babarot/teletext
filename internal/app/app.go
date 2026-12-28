// Package app puts teletext together: it reads the command line and passes
// down what each part needs.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/version"
	"github.com/babarot/teletext/internal/xdg"
)

// Exit codes.
const (
	exitOK       = 0
	exitError    = 1
	exitUsage    = 2
	exitNoViewer = 3
)

// errNothingToRead is for a command line that names nothing to open. How to
// call teletext says more than a message would.
var errNothingToRead = errors.New("nothing to read")

// errNoCommand is the same for a command that needs another after it.
var errNoCommand = errors.New("no command")

// failure is an error of something that was called rightly, but could not be
// done. Every other error is one of the command line.
type failure struct{ error } // nil when all is said already

// several are errors that get a line each.
type several []error

func (s several) Error() string { return errors.Join(s...).Error() }

// Build is what this teletext was built with.
type Build struct {
	// Changelog is its CHANGELOG.md.
	Changelog string

	// as has it be another build, for tests, and is nil in a real one.
	as *released
}

// released is a build of the release workflow, with what stands in for GitHub.
type released struct{ version, site, files string }

// Run runs teletext with args, the command line without the program's name,
// in the environment env, and returns the exit code.
func (b Build) Run(args []string, env xdg.Env, stdin io.Reader, stdout, stderr io.Writer) int {
	root := newRootCommand(b, env, stdin)
	// Given nil, cobra would take the arguments of the process
	root.SetArgs(append([]string{}, args...))
	root.SetOut(stdout)
	root.SetErr(stderr)
	cmd, err := root.ExecuteContextC(context.Background())
	code := exitUsage
	if f, ok := errors.AsType[failure](err); ok {
		if err, code = f.error, exitError; err == nil {
			return code
		}
	}
	if n, ok := errors.AsType[noViewer](err); ok {
		err, code = n.error, exitNoViewer
	}
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, errNothingToRead), errors.Is(err, errNoCommand):
		fmt.Fprint(stderr, cmd.UsageString())
	default:
		all := several{err}
		_ = errors.As(err, &all)
		for _, err := range all {
			// The message can have an argument in it, whatever that holds
			fmt.Fprintf(stderr, "teletext: %s\n", text.Clean(err.Error()).Line())
		}
	}
	return code
}

func newRootCommand(b Build, env xdg.Env, stdin io.Reader) *cobra.Command {
	var v view
	root := &cobra.Command{
		// The name stays the same when it is run by another, such as a link
		Use: "teletext [flags] <file>[#heading]...",
		Long: `teletext reads Markdown in the terminal, one tab per file, with Mermaid
diagrams, math and images drawn in place.`,
		Example: `  teletext README.md               open a file
  teletext README.md docs/*.md     open several, each in a tab
  teletext README.md#install       open at a heading
  gh pr view 12 --json body -q .body | teletext
                                   read standard input
  teletext --theme nord README.md  use another theme this time`,
		Version:       version.String(),
		Args:          cobra.ArbitraryArgs,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE:          func(cmd *cobra.Command, args []string) error { return start(cmd, args, v, b, env, stdin) },
	}
	root.SetVersionTemplate("teletext {{.Version}}\n")
	root.Flags().StringVarP(&v.theme, "theme", "t", "", "a built-in theme, or one from the config file, in\nplace of the one in the settings")
	root.Flags().VarP(&v.width, "width", "w", "widest the text may be, in columns, or full (default 100)")
	root.Flags().BoolVar(&v.noRemote, "no-remote-images", false, "do not fetch images from the web")
	root.Flags().StringVar(&v.socket, socketFlag, "", "listen here for teletext open")
	root.Flags().BoolP("version", "v", false, "print the version and revision")
	root.PersistentFlags().String(configFlag, "", "path to the config file\n(default \"~/.config/teletext/config.toml\")")
	// The commands are listed below that, and one can pipe into it instead. What
	// it ends with is for those who read, and not for those who look for a command
	usage := strings.Replace(root.UsageTemplate(), "{{.CommandPath}} [command]{{end}}",
		"{{if .HasParent}}{{.CommandPath}} [command]{{else}}<command> | {{.CommandPath}} [flags]{{end}}{{end}}", 1)
	const more = `Use "{{.CommandPath}} [command] --help" for more information about a command.`
	root.SetUsageTemplate(strings.Replace(usage, more, "{{if .HasParent}}"+more+`{{else}}Files are read again when they change. In the viewer, press , to change how
it looks and ? for all keys.{{end}}`, 1))
	root.AddCommand(newConfigCommand(env, stdin), newOpenCommand())
	// --help says what the command help would, and a file can be called help.
	// Nothing that begins with - is taken for a command, and the completion can
	// offer this name
	root.SetHelpCommand(&cobra.Command{Use: "--help", Short: "help for teletext", Hidden: true})
	return root
}
