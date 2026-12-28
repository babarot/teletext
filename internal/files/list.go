package files

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"
)

const (
	// MaxList is how many files and directories are listed of one directory.
	MaxList = 50_000
	// headSize is how much is read to find the first heading of a file.
	headSize = 4 << 10
)

// Listing is what is in one directory: its directories and its Markdown files,
// by name and in the order of ByName.
type Listing struct {
	Dirs, Files []string
	More        bool // there are more than are listed
}

// List reads one directory. Left out are names that begin with a dot, what is
// neither a directory nor a regular file, and links that lead nowhere or back
// to a directory they are in: dir itself, or one of above, which are those it
// was reached through.
func List(ctx context.Context, dir string, above []string) (Listing, error) {
	return list(ctx, dir, above, MaxList)
}

func list(ctx context.Context, dir string, above []string, most int) (Listing, error) {
	// A pipe can have taken its place, and is not to be waited for
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0) //nolint:gosec // it is what the user asks for
	if err != nil {
		return Listing{}, err
	}
	defer func() { _ = f.Close() }()
	var out Listing
	var ups []fs.FileInfo // only links need them
	for !out.More {
		if ctx.Err() != nil {
			return Listing{}, context.Cause(ctx)
		}
		entries, err := f.ReadDir(1000)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Listing{}, err
		}
		for _, e := range entries {
			name, kind := e.Name(), e.Type()
			if strings.HasPrefix(name, ".") {
				continue
			}
			link := kind&fs.ModeSymlink != 0
			var info fs.FileInfo
			if link {
				if ctx.Err() != nil {
					return Listing{}, context.Cause(ctx)
				}
				if info, err = os.Stat(filepath.Join(dir, name)); err != nil {
					continue
				}
				kind = info.Mode().Type()
			}
			switch {
			case kind.IsDir():
				if link {
					if ups == nil {
						ups = infos(append(slices.Clone(above), dir))
					}
					if slices.ContainsFunc(ups, func(up fs.FileInfo) bool { return os.SameFile(up, info) }) {
						continue
					}
				}
			case !kind.IsRegular() || !IsMarkdown(name):
				continue
			}
			if len(out.Dirs)+len(out.Files) == most {
				out.More = true
				break
			}
			if kind.IsDir() {
				out.Dirs = append(out.Dirs, name)
			} else {
				out.Files = append(out.Files, name)
			}
		}
	}
	slices.SortFunc(out.Dirs, ByName)
	slices.SortFunc(out.Files, ByName)
	return out, nil
}

func infos(paths []string) []fs.FileInfo {
	var out []fs.FileInfo
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil {
			out = append(out, info)
		}
	}
	return out
}

func IsMarkdown(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown":
		return true
	}
	return false
}

// Head gives the start of a file, up to the end of a line where there is one.
func Head(ctx context.Context, path string) (string, error) {
	r, _, err := regular(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	b := make([]byte, headSize+1)
	n, err := io.ReadFull(until{ctx, r}, b)
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return string(b[:n]), nil
	case err != nil:
		return "", err
	}
	src := string(b[:headSize])
	if i := strings.LastIndexByte(src, '\n'); i >= 0 {
		return src[:i+1], nil
	}
	for i := range utf8.UTFMax { // the last character may be a part of one
		if r, size := utf8.DecodeLastRuneInString(src); r != utf8.RuneError || size != 1 || i == utf8.UTFMax-1 {
			break
		}
		src = src[:len(src)-1]
	}
	return src, nil
}
