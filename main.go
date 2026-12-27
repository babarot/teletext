// teletext reads Markdown in the terminal.
package main

import (
	"os"

	"github.com/babarot/teletext/internal/app"
	"github.com/babarot/teletext/internal/picture/render"
)

func main() {
	// The viewer starts itself once more to draw the pictures
	if viewer := os.Getenv(render.Env); viewer != "" {
		os.Exit(render.Main(viewer))
	}
	os.Exit(app.Run(os.Args[1:], os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}
