package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/editor"
	"github.com/babarot/teletext/internal/run"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/xdg"
)

// configFlag names the flag for another config file than that of the user.
const configFlag = "config"

func newConfigCommand(env xdg.Env, stdin io.Reader) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config <command>",
		Short: "check, show or edit the config file, and list the settings",
		Long: `Check, show or edit the config file, and print what each setting does.
To change how documents look, press , in the viewer instead.`,
		Args:                  cobra.NoArgs,
		DisableFlagsInUseLine: true,
		RunE:                  func(*cobra.Command, []string) error { return errNoCommand },
	}
	// It cannot run by itself, so there is one way to call it and not two
	cmd.SetUsageTemplate(strings.Replace(cmd.UsageTemplate(), "\n  {{.CommandPath}} [command]", "", 1))

	add := func(name, short string, do func(cmd *cobra.Command) error) *cobra.Command {
		sub := &cobra.Command{Use: name, Short: short, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return do(cmd) }}
		cmd.AddCommand(sub)
		return sub
	}
	// load is for a command that is about the file, with its path.
	load := func(do func(cmd *cobra.Command, path string) error) func(cmd *cobra.Command) error {
		return func(cmd *cobra.Command) error {
			path, err := configPath(cmd, env)
			if err != nil {
				return failure{err}
			}
			return do(cmd, path)
		}
	}
	add("check", "print the mistakes in the config file, and exit 1 when there is one", load(func(cmd *cobra.Command, path string) error {
		return checkConfig(cmd.OutOrStdout(), path)
	}))
	add("edit", "open the config file in your editor, and check it afterwards", load(func(cmd *cobra.Command, path string) error {
		return editConfig(cmd, path, env, stdin)
	}))
	add("reference", "print what each setting does and its default", func(cmd *cobra.Command) error {
		return printed(io.WriteString(cmd.OutOrStdout(), config.Reference()))
	})
	add("schema", "print the JSON Schema of the config file, for editors", func(cmd *cobra.Command) error {
		return printed(cmd.OutOrStdout().Write(config.Schema()))
	})
	var diff bool
	show := add("show", "print the settings in effect; --diff only those not at their default", load(func(cmd *cobra.Command, path string) error {
		f := config.Load(path)
		s := config.Show(f.Settings, diff)
		if s == "" {
			fmt.Fprintln(cmd.ErrOrStderr(), "Every setting is at its default")
		}
		if n := len(f.Problems); n > 0 {
			fmt.Fprintf(cmd.ErrOrStderr(), "%s has %s, and what is wrong is not used (teletext config check tells more)\n", text.Name(path), mistakes(n))
		}
		return printed(io.WriteString(cmd.OutOrStdout(), s))
	}))
	show.Flags().BoolVar(&diff, "diff", false, "only the settings that are not at their default")
	return cmd
}

// printed is the error of a write to the output, which is a failure.
func printed(_ int, err error) error {
	if err != nil {
		return failure{err}
	}
	return nil
}

// configPath is the config file to use: the one that --config names, which has
// to be there, or that of the user, which need not be.
func configPath(cmd *cobra.Command, env xdg.Env) (string, error) {
	if f := cmd.Flag(configFlag); f != nil && f.Changed {
		path, err := filepath.Abs(f.Value.String())
		if err != nil {
			return "", err
		}
		if f.Value.String() == "" || config.Load(path).Missing {
			return "", fmt.Errorf("--%s: %q is not there", configFlag, f.Value.String())
		}
		return path, nil
	}
	dir, err := xdg.ConfigDir(env)
	return filepath.Join(dir, config.FileName), err
}

// checkConfig prints what is wrong with the config file at path. Without one
// nothing is.
func checkConfig(out io.Writer, path string) error {
	f, shown := config.Load(path), text.Name(path).String()
	switch {
	case f.Missing:
		return printed(fmt.Fprintf(out, "%s is not there, so the defaults are used\n", shown))
	case len(f.Problems) == 0:
		return printed(fmt.Fprintf(out, "%s has no mistakes\n", shown))
	}
	for _, p := range f.Problems {
		fmt.Fprintln(out, problemText(shown, p))
	}
	fmt.Fprintln(out, mistakes(len(f.Problems)))
	return failure{}
}

func mistakes(n int) string {
	if n == 1 {
		return "1 mistake"
	}
	return fmt.Sprintf("%d mistakes", n)
}

// problemText is a problem with its place, as compilers write it, and the
// line with the mistake marked:
//
//	config.toml:2:8: code.wrap: must be true or false, not 1
//	  |
//	2 | wrap = 1
//	  |        ^
func problemText(path string, p config.Problem) string {
	message := text.Clean(p.Message()).Line().String()
	if p.Line == 0 {
		return path + ": " + message + "\n"
	}
	// The mark is placed by characters. It is off after wide ones, which a
	// line of settings seldom has before its mistake.
	start := min(max(p.Column-1, 0), len(p.Source))
	end := min(start+p.Width, len(p.Source))
	shown := func(s string) int { return utf8.RuneCountInString(text.Code(s).String()) }
	var b strings.Builder
	fmt.Fprintf(&b, "%s:%d:%d: %s\n", path, p.Line, p.Column, message)
	num := fmt.Sprint(p.Line)
	gutter := strings.Repeat(" ", len(num))
	fmt.Fprintf(&b, "%s |\n%s | %s\n", gutter, num, text.Code(p.Source))
	fmt.Fprintf(&b, "%s | %s%s\n", gutter, strings.Repeat(" ", shown(p.Source[:start])), strings.Repeat("^", max(1, shown(p.Source[start:end]))))
	return b.String()
}

// editConfig opens the config file in the editor of the user, making it first
// when there is none, and checks it afterwards.
func editConfig(cmd *cobra.Command, path string, env xdg.Env, stdin io.Reader) error {
	out := cmd.OutOrStdout()
	// open.editor comes last, other than for documents: it is for going to a
	// line, and often one that does not wait for the file to close. It is that
	// of the user's own file, also for another one that --config names: whoever
	// wrote that must not choose what runs, as it is opened to be looked at.
	s := editor.Sources{Visual: env.Get("VISUAL"), Editor: env.Get("EDITOR")}
	if strings.TrimSpace(s.Visual+s.Editor) == "" {
		if dir, err := xdg.ConfigDir(env); err == nil {
			s.Setting = config.Load(filepath.Join(dir, config.FileName)).Settings.Open.Editor
		}
	}
	c, err := editor.For(s, path, 1)
	if err != nil {
		return failure{err}
	}
	// Known before a file is made for it. What the shell has still to fill in
	// is left to it.
	if _, err := run.LookPath(env, c.Program); err != nil && !strings.ContainsAny(c.Program, "$`~") {
		return failure{fmt.Errorf("%s is not installed", c.Program)}
	}
	if wrote, err := config.Init(path); err != nil {
		return failure{fmt.Errorf("%s is not written: %w", path, err)}
	} else if wrote {
		fmt.Fprintf(out, "wrote %s\n", text.Name(path))
	}
	before, err := os.Stat(path)
	if err == nil && !before.Mode().IsRegular() {
		return failure{fmt.Errorf("%s is not a regular file", path)}
	}

	// ctrl+c in the editor reaches teletext as well, and is for the editor.
	// Ignoring it would have the editor ignore it too.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	t := run.InTerminal(ctx, run.Cmd{
		Name: "/bin/sh", Args: c.Args(), Dir: filepath.Dir(path), Env: append(append(xdg.Env{}, env...), c.Vars[:]...), What: c.Program,
	})
	t.SetStdin(stdin)
	t.SetStdout(out)
	t.SetStderr(cmd.ErrOrStderr())
	if err := t.Run(); err != nil && !run.Interrupted(err) {
		return failure{err}
	}
	err = checkConfig(out, path)
	if after, _ := os.Stat(path); c.Window && untouched(before, after) {
		// Most editors with a window end their command at once. This cannot be
		// told from one that was closed without a change.
		fmt.Fprintf(out, "if %s is still open, run teletext config check after saving\n", text.Name(filepath.Base(c.Program)))
	}
	return err
}

// untouched reports whether nobody wrote a file between two looks at it.
func untouched(before, after os.FileInfo) bool {
	return before != nil && after != nil && os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime().Equal(after.ModTime())
}
