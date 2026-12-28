package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui"
)

var errTwice = errors.New("- stands for the standard input, and can be given once")

// document is what an argument names.
type document struct {
	path    string // as it was given
	full    string // the whole path, without any ".."
	read    string // the path to read it by
	file    string // that as a full one
	heading string // to begin at, or empty
	vague   bool   // the links before a ".." in it cannot be followed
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
		if err := d.place(); err != nil {
			return nil, failure{err}
		}
		if !seen[d.full] { // which is never -, being a full one
			seen[d.full] = true
			out = append(out, d)
		}
	}
	return out, nil
}

// place finds the path that tells the document from all others. To leave out
// ".." together with the name before it leads elsewhere when that is a link. Then
// the links are followed, and the document stays the one that is there now.
func (d *document) place() error {
	full, err := filepath.Abs(d.path)
	if err != nil {
		return err
	}
	d.full, d.read, d.file = full, d.path, full
	if in, _ := filepath.Split(d.path); !slices.Contains(strings.Split(in, string(filepath.Separator)), "..") {
		return nil
	}
	if d.file = d.path; !filepath.IsAbs(d.path) {
		dir, err := os.Getwd()
		if err != nil {
			return err
		}
		d.file = dir + string(filepath.Separator) + d.path // which Join would shorten
	}
	in, name := filepath.Split(d.file)
	seems, err := os.Stat(filepath.Dir(full))
	is, wrong := os.Stat(in)
	if err == nil && wrong == nil && os.SameFile(seems, is) {
		d.read, d.file = full, full
		return nil
	}
	if in, err = filepath.EvalSymlinks(in); err != nil {
		d.vague = true
		return nil //nolint:nilerr // it cannot be read now either, and that is told later
	}
	d.full = filepath.Join(in, name)
	d.read, d.file = d.full, d.full
	return nil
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

// readAll reads all of r, unless that is too much, until ctx ends. A read that waits cannot be stopped, so it
// is left behind then.
func readAll(ctx context.Context, r io.Reader) (string, error) {
	type result struct {
		s   string
		err error
	}
	done := make(chan result, 1)
	go func() {
		s, err := files.Limited(r)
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
	found := checked(docs)
	var out []tui.Source
	var wrong several
	for i, d := range docs {
		s := tui.Source{Name: d.name(), Heading: d.heading}
		var err error
		// Without a path it is the directory that teletext was started in
		if s.Dir, err = filepath.Abs(filepath.Dir(d.path)); err != nil {
			return nil, failure{err}
		}
		if d.stdin {
			var src string
			src, err = readAll(ctx, stdin)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			s.Read = once(func() (string, error) { return src, err })
		} else {
			s.Path, s.File, s.Dir, s.Vague = d.full, d.file, filepath.Dir(d.full), d.vague
			if err = found[i].err; found[i].again {
				s.Read, s.Look = files.At(d.read).Read, files.At(d.read).Look
			} else {
				s.Read = once(func() (string, error) { return files.Once(d.read) })
			}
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

// atOnce is how many files are looked at together.
const atOnce = 16

// reachable is what files.Check tells of a document.
type reachable struct {
	again bool
	err   error
}

// checked looks at the files, several at once: to open one takes a while, and
// nothing is on the screen before all were.
func checked(docs []document) []reachable {
	out := make([]reachable, len(docs))
	var next atomic.Int64
	var all sync.WaitGroup
	for range min(atOnce, len(docs)) {
		all.Go(func() {
			for i := int(next.Add(1)) - 1; i < len(docs); i = int(next.Add(1)) - 1 {
				if d := docs[i]; !d.stdin {
					out[i].again, out[i].err = files.Check(d.read)
				}
			}
		})
	}
	all.Wait()
	return out
}

// once is for what has no other version.
func once(read func() (string, error)) func(context.Context) (string, files.Stamp, error) {
	return func(context.Context) (string, files.Stamp, error) {
		src, err := read()
		return src, files.Stamp{}, err
	}
}
