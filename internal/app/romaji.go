package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/babarot/teletext/internal/migemo"
	"github.com/babarot/teletext/internal/xdg"
)

// dictionary opens the one for romaji at a path of the settings, where ~/ is the
// home directory.
func dictionary(env xdg.Env) func(context.Context, string) (*migemo.Dict, error) {
	return func(_ context.Context, path string) (*migemo.Dict, error) {
		if rest, ok := strings.CutPrefix(path, "~/"); ok {
			home := env.Get("HOME")
			if !filepath.IsAbs(home) {
				return nil, errors.New("$HOME is not set")
			}
			path = filepath.Join(home, rest)
		}
		// To open a pipe would wait for whoever writes to it
		if is, err := os.Stat(path); err != nil {
			return nil, err
		} else if !is.Mode().IsRegular() {
			return nil, errors.New("it is not a regular file")
		}
		f, err := os.Open(path) //nolint:gosec // the user names it
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		b, err := io.ReadAll(io.LimitReader(f, migemo.MaxSize+1))
		if err != nil {
			return nil, err
		}
		return migemo.Parse(string(b))
	}
}
