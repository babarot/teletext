package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui"
)

// maxSize is how much of a document is read. A device or a pipe can go on for
// ever.
const maxSize = 64 << 20

var (
	errTooLarge  = errors.New("larger than 64 MB")
	errDirectory = errors.New("it is a directory")
	errTwice     = errors.New("- stands for the standard input, and can be given once")
)

// document is what an argument names.
type document struct {
	path    string // as it was given
	heading string // to begin at, or empty
	stdin   bool   // it is the standard input, and has no path
}

func (d document) name() text.Line {
	if d.stdin {
		return text.Const("(stdin)")
	}
	return text.Name(d.path)
}

// documents finds what the arguments name, each file once.
func documents(args []string) ([]document, error) {
	var out []document
	seen := map[string]bool{}
	for _, arg := range args {
		if arg == "-" {
			if seen[arg] {
				return nil, errTwice
			}
			seen[arg] = true
			out = append(out, document{stdin: true})
			continue
		}
		d := documentOf(arg)
		path, err := filepath.Abs(d.path)
		if err != nil {
			return nil, failure{err}
		}
		if !seen[path] { // which is never -, being a full one
			seen[path] = true
			out = append(out, d)
		}
	}
	return out, nil
}

// documentOf tells a heading from a file that has # in its name. The file that
// is there and has the longest name is meant, and without any the last # is
// taken to begin a heading.
func documentOf(arg string) document {
	there := func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	}
	if there(arg) {
		return document{path: arg}
	}
	last := strings.LastIndexByte(arg, '#')
	for i := last; i > 0; i = strings.LastIndexByte(arg[:i], '#') {
		if there(arg[:i]) {
			return document{path: arg[:i], heading: arg[i+1:]}
		}
	}
	if last > 0 {
		return document{path: arg[:last], heading: arg[last+1:]}
	}
	return document{path: arg}
}

// readable tells why a file cannot be read, as far as that shows before it is.
// What is no regular file is taken to be readable: to open a pipe can wait for
// ever, or lose what is in it.
func readable(path string) error {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return err
	case info.IsDir():
		return errDirectory
	case !info.Mode().IsRegular():
		return nil
	case info.Size() > maxSize:
		return errTooLarge
	}
	f, err := os.Open(path) //nolint:gosec // it is what the user asks for
	if err != nil {
		return err
	}
	return f.Close()
}

func readFile(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // it is what the user asks for
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err == nil && info.IsDir() {
		return "", errDirectory
	}
	return limited(f)
}

// limited reads all of r, unless that is too much.
func limited(r io.Reader) (string, error) {
	var b strings.Builder
	n, err := io.Copy(&b, io.LimitReader(r, maxSize+1))
	if err == nil && n > maxSize {
		err = errTooLarge
	}
	if err != nil {
		return "", err
	}
	return b.String(), nil
}

// readAll is limited, until ctx ends. A read that waits cannot be stopped, so it
// is left behind then.
func readAll(ctx context.Context, r io.Reader) (string, error) {
	type result struct {
		s   string
		err error
	}
	done := make(chan result, 1)
	go func() {
		s, err := limited(r)
		done <- result{s, err}
	}()
	select {
	case got := <-done:
		return got.s, got.err
	case <-ctx.Done():
		return "", context.Cause(ctx)
	}
}

// sources are the documents for the screen. The standard input is read here: a
// program that writes to it may ask the user something on the same terminal.
// When none can be read, the error tells why of each.
func sources(ctx context.Context, docs []document, stdin io.Reader) ([]tui.Source, error) {
	var out []tui.Source
	var wrong several
	for _, d := range docs {
		s := tui.Source{Name: d.name(), Heading: d.heading}
		var err error
		if d.stdin {
			var src string
			src, err = readAll(ctx, stdin)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			s.Read = func(context.Context) (string, error) { return src, err }
		} else {
			err = readable(d.path)
			s.Read = func(context.Context) (string, error) { return readFile(d.path) }
		}
		if err != nil {
			wrong = append(wrong, errors.New(tui.WhyNot(s.Name, err).String()))
		}
		out = append(out, s)
	}
	if len(wrong) == len(docs) {
		return nil, failure{wrong}
	}
	return out, nil
}
