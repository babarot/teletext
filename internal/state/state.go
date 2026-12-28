// Package state keeps what is known of each document for the next time: the
// place read up to, what was folded and the bookmarks.
//
// There is a file for each document. Several teletext can have one open, so what
// is written is a change of what is there, and never all that one of them knows.
package state

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/flock"
	"github.com/babarot/teletext/internal/whole"
)

const (
	// version is that of the form of a file. It is to be counted up when the form
	// changes, and when doc makes its hashes in another way.
	version = 1
	// limit is how large a file can be, in bytes.
	limit = 4 << 20
	// lockWait is how long another teletext gets to write its change.
	lockWait = 2 * time.Second
	// fresh is how long a file goes without a note that it was read once more.
	fresh = 24 * time.Hour

	suffix = ".json"
)

var (
	errTooLarge = errors.New("there is no room for more")
	errNewer    = errors.New("it is from another version of teletext")
	errPath     = errors.New("it is of another document")
)

// Record is what is known of a document. The zero value is of one that was never
// read.
type Record struct {
	Version   int        `json:"version"`
	Path      string     `json:"path"`
	Raw       []byte     `json:"raw,omitempty"` // the path, when it is no UTF-8 and JSON cannot have it
	Seen      int64      `json:"seen"`          // when it was read last, in seconds
	Reading   *Reading   `json:"reading,omitempty"`
	Folds     *Folds     `json:"folds,omitempty"`
	Bookmarks []Bookmark `json:"bookmarks,omitempty"`
}

// Reading is the place read up to.
type Reading struct {
	Sum   string    `json:"sum"` // of the document that the place is in
	Trace doc.Trace `json:"trace"`
	Below int       `json:"below,omitempty"` // the first row is so many below that of the place
	Head  bool      `json:"head,omitempty"`  // it is the start of the document
	End   bool      `json:"end,omitempty"`   // the end was on the screen
	Shut  bool      `json:"shut,omitempty"`  // the place was folded away
	Code  int       `json:"code,omitempty"`  // by how much code was moved to the left
}

// Folds is what was folded or unfolded by hand.
type Folds struct {
	Sum    string `json:"sum"`
	Blocks []Fold `json:"blocks,omitempty"`
}

// Fold is one block of those.
type Fold struct {
	Key  doc.Key `json:"key"`
	Open bool    `json:"open,omitempty"`
}

func (f *Folds) equal(g *Folds) bool {
	if f == nil || g == nil {
		return f == g
	}
	return f.Sum == g.Sum && slices.Equal(f.Blocks, g.Blocks)
}

// Bookmark is a place that the user wants to find again.
type Bookmark struct {
	ID    string    `json:"id"`
	Made  int64     `json:"made"` // in milliseconds
	Sum   string    `json:"sum"`
	Trace doc.Trace `json:"trace"`
}

// Sum tells one version of a document from another.
func Sum(src string) string {
	h := sha256.Sum256([]byte(src))
	return hex.EncodeToString(h[:16])
}

// Store is where the files are.
type Store struct {
	dir string
	now func() time.Time
}

// New is the store in a directory, which is made once there is something to
// write.
func New(dir string) *Store { return &Store{dir: dir, now: time.Now} }

func (s *Store) file(path string) string {
	h := sha256.Sum256([]byte(path))
	return filepath.Join(s.dir, hex.EncodeToString(h[:16])+suffix)
}

func (s *Store) lock(ctx context.Context, wait time.Duration) (func(), error) {
	return flock.Lock(ctx, filepath.Join(s.dir, ".lock"), wait)
}

// Load is what is known of the document at a path. A file that is damaged counts
// as none. An error tells that there may be something, but not what.
func (s *Store) Load(path string) (Record, error) {
	r, _, err := s.read(path)
	return r, err
}

// read tells too whether there is a file that is damaged.
func (s *Store) read(path string) (r Record, damaged bool, err error) {
	r, err = open(s.file(path))
	if err == nil && r.Version != 0 && r.Path != path {
		err = damage{errPath}
	}
	if d := (damage{}); errors.As(err, &d) {
		return Record{}, true, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	return r, false, nil
}

// damage is why a file says nothing.
type damage struct{ error }

func open(file string) (Record, error) {
	b, err := whole.Read(file, limit)
	if b == nil || err != nil {
		return Record{}, err
	}
	// The form of another version may not be known, so that comes first
	var is struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(b, &is); err != nil {
		return Record{}, damage{err}
	}
	if is.Version > version {
		return Record{}, errNewer
	}
	var r Record
	if err := json.Unmarshal(b, &r); err != nil {
		return Record{}, damage{err}
	}
	if is.Version != version {
		return Record{}, damage{fmt.Errorf("version %d", is.Version)}
	}
	if len(r.Raw) > 0 {
		r.Path = string(r.Raw)
	}
	return r, nil
}

// Save makes a change in what is known of the document at a path. made tells
// that nothing was known before.
func (s *Store) Save(ctx context.Context, path string, c Change) (made bool, err error) {
	unlock, err := s.lock(ctx, lockWait)
	if err != nil {
		return false, err
	}
	defer unlock()
	was, damaged, err := s.read(path)
	if err != nil {
		return false, err
	}
	is, now := was.With(c), s.now()
	if was.Version != 0 && is.equal(was) && now.Sub(time.Unix(was.Seen, 0)).Abs() < fresh {
		return false, nil
	}
	is.Version, is.Path, is.Seen = version, path, now.Unix()
	if !utf8.ValidString(path) {
		is.Raw = []byte(path)
	}
	b, err := json.Marshal(is)
	if err != nil {
		return false, err
	}
	if len(b) > limit {
		return false, errTooLarge
	}
	file := s.file(path)
	if damaged {
		// For whoever wants to look what happened, unless there is one already
		_ = os.Link(file, file+".broken")
	}
	return was.Version == 0, whole.Write(file, b)
}

// Marked are the records with bookmarks. Those that cannot be read are left out,
// and the error is of the first of them.
func (s *Store) Marked(ctx context.Context) ([]Record, error) {
	names, err := s.names()
	if err != nil {
		return nil, err
	}
	var out []Record
	var first error
	for _, name := range names {
		if ctx.Err() != nil {
			return out, context.Cause(ctx)
		}
		r, err := s.named(name)
		if err != nil && first == nil {
			first = err
		}
		if len(r.Bookmarks) > 0 {
			out = append(out, r)
		}
	}
	return out, first
}

// named is the record in a file, of whichever document that is.
func (s *Store) named(name string) (Record, error) {
	r, err := open(filepath.Join(s.dir, name))
	if err == nil && r.Version != 0 && filepath.Base(s.file(r.Path)) != name {
		err = damage{errPath}
	}
	if err != nil {
		return Record{}, fmt.Errorf("%s: %w", name, err)
	}
	return r, nil
}

func (s *Store) names() ([]string, error) {
	all, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var out []string
	for _, e := range all {
		if name := e.Name(); strings.HasSuffix(name, suffix) && name[0] != '.' {
			out = append(out, name)
		}
	}
	return out, err
}
