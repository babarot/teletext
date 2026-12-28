// teletext is a Markdown viewer for the terminal.
package main

import (
	_ "embed"
	"os"

	"github.com/babarot/teletext/internal/app"
	"github.com/babarot/teletext/internal/picture/render"
)

// changelog has the release notes up to this version, which need no network then.
//
//go:embed CHANGELOG.md
var changelog string

func main() {
	// The viewer starts itself once more to draw the pictures
	if viewer := os.Getenv(render.Env); viewer != "" {
		os.Exit(render.Main(viewer))
	}
	os.Exit(app.Build{Changelog: changelog}.Run(os.Args[1:], os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}
