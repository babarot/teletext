package tui

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
)

// folder is a disk with directories, which begin at /k.
type folder struct {
	mu    sync.Mutex
	files map[string]*disk
	empty []string         // directories without anything in them
	shut  map[string]error // those that cannot be read
	wait  func() time.Duration
	hung  bool // what is asked for from now on is never told

	lists, heads  map[string]int // how often each was read
	listing, most int            // how many are read now, and were at most
}

// among has files be on the disk besides those that are open: a path below /k,
// what is in it, and so on.
func among(pairs ...string) func(setup) {
	return func(s setup) {
		f := &folder{files: map[string]*disk{}, shut: map[string]error{}, lists: map[string]int{}, heads: map[string]int{}, wait: at0}
		for i, src := range s.options.Sources {
			if src.Path != "" {
				f.files[src.Path] = s.world.disks[i]
			}
		}
		for i := 0; i < len(pairs); i += 2 {
			f.files["/k/"+pairs[i]] = newDisk(pairs[i+1])
		}
		s.world.folder, s.options.Disk, s.options.Root = f, f, "/k"
	}
}

func (f *folder) sleep(ctx context.Context) {
	f.mu.Lock()
	hung, wait := f.hung, f.wait()
	f.listing++
	f.most = max(f.most, f.listing)
	f.mu.Unlock()
	if hung {
		<-ctx.Done() // the bubble has to end
	}
	time.Sleep(wait)
	f.mu.Lock()
	f.listing--
	f.mu.Unlock()
}

func (f *folder) List(ctx context.Context, dir string, _ []string) (files.Listing, error) {
	f.sleep(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists[dir]++
	if err := f.shut[dir]; err != nil {
		return files.Listing{}, &fs.PathError{Op: "open", Path: dir, Err: err}
	}
	var out files.Listing
	add := func(path string, is bool) {
		rest, ok := below(dir, path)
		if !ok || rest == "" {
			return
		}
		name, _, more := strings.Cut(rest, "/")
		if in := &out.Files; more || !is {
			if in = &out.Dirs; !slices.Contains(*in, name) {
				*in = append(*in, name)
			}
		} else if strings.HasSuffix(name, ".md") {
			*in = append(*in, name)
		}
	}
	for path, d := range f.files {
		d.mu.Lock()
		if !errors.Is(d.is.Err, fs.ErrNotExist) {
			add(path, true)
		}
		d.mu.Unlock()
	}
	for _, path := range f.empty {
		add(path, false)
	}
	slices.SortFunc(out.Dirs, files.ByName)
	slices.SortFunc(out.Files, files.ByName)
	return out, nil
}

func (f *folder) Head(ctx context.Context, path string) (string, error) {
	f.sleep(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.heads[path]++
	return f.files[path].says(), nil
}

func (f *folder) Source(path string) Source {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := f.files[path]
	if d == nil { // it may come
		d = newDisk("")
		d.lose(errGone)
		f.files[path] = d
	}
	return Source{Path: path, File: path, Dir: filepath.Dir(path), Name: text.Name(strings.TrimPrefix(path, "/k/")), Read: d.read, Look: d.look}
}

// put has one more file be there.
func (f *folder) put(name, src string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files["/k/"+name] = newDisk(src)
}

func (f *folder) hang(is bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hung = is
}

func (f *folder) listed(dir string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists[dir]
}

func (f *folder) headsRead() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, k := range f.heads {
		n += k
	}
	return n
}

// types writes with the keyboard, one character after the other.
func (x *world) types(s string) {
	for _, r := range s {
		x.send(tea.KeyPressMsg{Code: r, Text: string(r)})
		x.settle()
	}
}

// open are the names of the files that are open, in the order of their tabs, and
// the one on the screen marked.
func (x *world) open() string {
	var out []string
	for _, d := range x.m.docs {
		name := filepath.Base(d.src.Path)
		if d == x.m.shown {
			name = "[" + name + "]"
		}
		out = append(out, name)
	}
	return strings.Join(out, " ")
}

// isOpen reports the files that are open when they are not those that are to be.
func (x *world) isOpen(want string) {
	x.t.Helper()
	if got := x.open(); got != want {
		x.t.Errorf("open is %s, want %s\n%s", got, want, x.screen())
	}
}

// read is how many of the files were read as documents.
func (f *folder) read() int {
	n := 0
	for _, d := range f.files {
		if d.wasRead() > 0 {
			n++
		}
	}
	return n
}

// wasRead is how often a file was read.
func (d *disk) wasRead() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.reads
}

// asked is how often a file was read or looked at.
func (d *disk) asked() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.reads + d.looks
}
