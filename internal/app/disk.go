package app

import (
	"context"
	"path/filepath"

	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui"
)

// disk is where the files are that were not given, and root the directory that
// the program was started in.
type disk struct{ root string }

func (disk) List(ctx context.Context, dir string, above []string) (files.Listing, error) {
	return files.List(ctx, dir, above)
}

func (disk) Head(ctx context.Context, path string) (string, error) { return files.Head(ctx, path) }

// Source is a file that was not given. Unlike with one that was, nothing is known
// of it: the screen asks for this, and must not wait for a disk.
func (d disk) Source(path string) tui.Source {
	name := path
	if rel, err := filepath.Rel(d.root, path); err == nil && filepath.IsLocal(rel) {
		name = rel
	}
	f := files.At(path)
	return tui.Source{Path: path, File: path, Name: text.Name(name), Dir: filepath.Dir(path), Read: f.Read, Look: f.Look}
}
