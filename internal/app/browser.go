package app

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/run"
	"github.com/babarot/teletext/internal/xdg"
)

// openURL opens an address with the command of the settings, or else with that
// of the system. The command goes on when this program ends: it can be the
// browser itself, with all that the user has open in it. It gets the time opened
// to fail.
func openURL(env xdg.Env, opened time.Duration) func(context.Context, string) error {
	return func(ctx context.Context, url string) error {
		words := opener(env, runtime.GOOS, ownOpen(env).URL, url)
		return run.Start(ctx, run.Cmd{Name: words[0], Args: words[1:], Env: env, What: filepath.Base(words[0])}, opened)
	}
}

// opener is the command to run, with its arguments. No shell reads the address,
// and it begins with http: or the like, so it is not taken for an option.
func opener(env xdg.Env, system, command, url string) []string {
	if words := config.Words(command); len(words) > 0 {
		if !strings.Contains(command, "{url}") {
			return append(words, url)
		}
		for i := range words {
			words[i] = strings.ReplaceAll(words[i], "{url}", url)
		}
		return words
	}
	// The user can look at the terminal from another computer, where a browser
	// that starts on this one is of no use
	if env.Get("REX_BLOCK") != "" {
		if _, err := run.LookPath(env, "rex"); err == nil {
			return []string{"rex", "open", url}
		}
	}
	if system == "darwin" {
		return []string{"open", url}
	}
	return []string{"xdg-open", url}
}
