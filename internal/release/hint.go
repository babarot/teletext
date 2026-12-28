package release

import (
	"path/filepath"
	"strings"

	"github.com/babarot/teletext/internal/text"
)

const (
	// nixStore is where Nix has everything it installs.
	nixStore = "/nix/store/"
	// cellar is in the path of what Homebrew installs, under its prefix.
	cellar = "/Cellar/teletext/"
)

// UpdateHint tells in a few words how to update the teletext that runs from exe:
// with Nix when it is in its store, with Homebrew when it is in its cellar, else
// from the page of the releases. Call it early, as an update may remove the file.
func UpdateHint(exe string) text.Line {
	at, err := filepath.EvalSymlinks(exe)
	if err != nil {
		at = exe
	}
	switch {
	case strings.HasPrefix(at, nixStore):
		return text.Const("update with Nix")
	case strings.Contains(at, cellar):
		return text.Const("brew upgrade teletext")
	}
	return text.Const("github.com/" + repository + "/releases")
}
