// teletext reads Markdown in the terminal.
package main

import (
	"os"

	"github.com/babarot/teletext/internal/app"
)

func main() {
	os.Exit(app.Run(os.Args[1:], os.Stdout, os.Stderr))
}
