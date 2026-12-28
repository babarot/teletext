package app

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/highlight"
	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/near"
	"github.com/babarot/teletext/internal/picture"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/release"
	"github.com/babarot/teletext/internal/state"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui"
	"github.com/babarot/teletext/internal/tui/theme"
	"github.com/babarot/teletext/internal/version"
	"github.com/babarot/teletext/internal/xdg"
)

// errNoScreen is for an output that is a file or another program.
var errNoScreen = errors.New("the output is not a terminal, and teletext has nowhere to draw")

// view are the flags of how documents look this time, and of who else may open
// them.
type view struct {
	theme    string
	width    widthFlag
	noRemote bool // no images from the web
	socket   string
}

// widthFlag is a value of text.width.
type widthFlag struct {
	set   bool
	value int
}

func (w *widthFlag) String() string { return "" } // the usage tells the default
func (w *widthFlag) Type() string   { return "int" }

func (w *widthFlag) Set(s string) error {
	n, err := strconv.Atoi(s)
	switch {
	case s == "full":
		n = config.FullWidth
	case err != nil || n < config.MinWidth:
		return fmt.Errorf("must be a whole number, %d or more, or full", config.MinWidth)
	}
	w.set, w.value = true, n
	return nil
}

// try has the flags take the place of what the config file says.
func (v view) try(l *config.Live) error {
	set := func(name string, value any) error {
		d, ok := config.Find(name)
		if !ok {
			return fmt.Errorf("no setting is called %s", name)
		}
		return l.Try(d, value)
	}
	if v.width.set {
		if err := set("text.width", v.width.value); err != nil {
			return err
		}
	}
	if v.noRemote {
		if err := set("images.remote", false); err != nil {
			return err
		}
	}
	if v.theme == "" {
		return nil
	}
	custom := l.Settings().Themes
	_, own := custom[v.theme]
	dark := own || slices.Contains(theme.DarkNames(), v.theme)
	light := own || slices.Contains(theme.LightNames(), v.theme)
	if !dark && !light {
		names := theme.Names()
		for n := range custom {
			names = append(names, n)
		}
		slices.Sort(names)
		if n, ok := near.Closest(v.theme, names); ok {
			return fmt.Errorf("no theme is called %q, did you mean %s?", v.theme, n)
		}
		return fmt.Errorf("no theme is called %q: there are %s", v.theme, strings.Join(names, ", "))
	}
	var errs []error
	if dark {
		errs = append(errs, set("theme.dark", v.theme))
	}
	if light {
		errs = append(errs, set("theme.light", v.theme))
	}
	// One that is for one side only is wanted whatever the terminal is
	switch {
	case !light:
		errs = append(errs, set("theme.mode", theme.Dark))
	case !dark:
		errs = append(errs, set("theme.mode", theme.Light))
	}
	return errors.Join(errs...)
}

// start shows what the arguments name until the user quits. What can fail does
// so before the screen opens, where it can be read.
func start(cmd *cobra.Command, args []string, v view, b Build, env xdg.Env, stdin io.Reader) error {
	if len(args) == 0 {
		if stdin == nil || isTerminal(stdin) {
			return errNothingToRead
		}
		args = []string{"-"}
	}
	docs, err := documents(args)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(docs, func(d document) bool { return d.stdin }) && (stdin == nil || isTerminal(stdin)) {
		return errors.New("- stands for the standard input, and that is the terminal")
	}

	path, err := configPath(cmd, env)
	if err != nil {
		return failure{err}
	}
	dir, err := xdg.StateDir(env)
	if err != nil {
		return failure{err}
	}
	follower, file := config.Follow(path, filepath.Join(dir, "config.lock"))
	live := config.NewLive(file.Settings)
	if v.theme == "" && cmd.Flags().Changed("theme") {
		return errors.New("--theme: no name is given")
	}
	if err := v.try(live); err != nil {
		return fmt.Errorf("--theme: %w", err)
	}

	// What ends the program from outside ends this, and everything stops by it
	lent := &lease{}
	ctx, stop := untilSignal(cmd.Context(), lent)
	defer stop()
	shown, err := sources(ctx, docs, stdin)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return failure{err}
	}
	out := cmd.OutOrStdout()
	if !isTerminal(out) {
		return failure{errNoScreen}
	}

	// Set by one who looks into another program, these would have Bubble Tea
	// write all that is drawn to a file, which is what the documents say
	for _, name := range []string{"TEA_TRACE", "TEA_DEBUG"} {
		if err := os.Unsetenv(name); err != nil {
			return failure{err}
		}
	}

	// The umask is changed for the time that the socket is made, and that is of the
	// whole process. So this has to be before all that makes files: the log, and what
	// goes on in the background once the screen is open
	var requests tui.Requests
	if cmd.Flags().Changed(socketFlag) {
		server, err := listen(v.socket)
		if err != nil {
			return err
		}
		defer server.Close()
		requests = server
	}
	log, closeLog := openLog(dir)
	defer closeLog()
	log.Info("start", logging.KeyVersion, version.String())
	root, err := os.Getwd()
	if err != nil { // it was deleted, which leaves the documents to be read
		log.Warn("working directory", logging.KeyError, err)
		root = ""
	}
	err = tui.Run(ctx, tui.Options{
		Sources: shown, Live: live, Problems: file.Problems, Config: follower, Colors: highlight.New(), Version: b.shown(), Log: log, Env: env, Out: out,
		Pictures: func(changed func(render.Request)) tui.Pictures {
			return picture.New(picture.Options{Program: self, Home: env.Get("HOME"), Changed: changed, Log: log})
		},
		Root: root, Disk: disk{root}, State: state.New(filepath.Join(dir, "documents")), Editor: editors{ctx, env, lent, opened}, Romaji: dictionary(env), OpenURL: openURL(env, opened),
		Releases: b.releases(dir), UpdateHint: func() text.Line { return release.UpdateHint(self) },
		Requests: requests,
	})
	if err != nil {
		log.Error("end", logging.KeyError, err)
		if all, ok := err.(interface{ Unwrap() []error }); ok { //nolint:errorlint // only this one is made of others
			err = several(all.Unwrap())
		}
		return failure{err}
	}
	log.Info("end")
	return nil
}

func isTerminal(stream any) bool {
	f, ok := stream.(*os.File)
	return ok && term.IsTerminal(f.Fd())
}

// openLog opens the log below the state directory. To read a document needs
// none, so nothing is said when it cannot be written.
func openLog(state string) (log *slog.Logger, done func()) {
	log, closer, err := logging.Open(logging.Options{Path: logging.Path(state), Level: slog.LevelInfo})
	if err != nil {
		return slog.New(slog.DiscardHandler), func() {}
	}
	return log.With(logging.KeyRun, logging.NewID()), func() { _ = closer.Close() }
}
