package state

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	// most is how many documents without a bookmark are remembered, and slack how
	// many more there can be before the oldest are forgotten.
	most, slack = 1000, 100
	// left is after how long a file that was being written is taken to be left
	// by one that has crashed.
	left = 24 * time.Hour
	// tryWait is how long the lock is waited for. What is not forgotten now is
	// the next time.
	tryWait = 10 * time.Millisecond
)

// Tidy forgets the documents that were not read for the longest time, when there
// are too many. One with a bookmark is not forgotten, nor is a file that cannot
// be read: it may be from a newer teletext.
//
// It looks at all files, and nobody waits for it: the lock is taken for each that
// goes, and not for longer.
func (s *Store) Tidy(ctx context.Context) error {
	s.sweep()
	names, err := s.names()
	if err != nil || len(names) <= most+slack {
		return err
	}
	type old struct {
		path string
		seen int64
	}
	var all []old
	for _, name := range names {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if r, err := s.named(name); err == nil && r.Version != 0 && len(r.Bookmarks) == 0 {
			all = append(all, old{r.Path, r.Seen})
		}
	}
	if len(all) <= most+slack {
		return nil
	}
	slices.SortFunc(all, func(a, b old) int { return cmp.Compare(a.seen, b.seen) })
	for _, o := range all[:len(all)-most] {
		if err := s.forget(ctx, o.path, o.seen); err != nil {
			return err
		}
	}
	return nil
}

// forget removes the file of a document, unless that was read or got a bookmark
// meanwhile.
func (s *Store) forget(ctx context.Context, path string, seen int64) error {
	unlock, err := s.lock(ctx, tryWait)
	if err != nil {
		return err
	}
	defer unlock()
	r, _, err := s.read(path)
	if err != nil || r.Version == 0 || r.Seen != seen || len(r.Bookmarks) > 0 {
		return nil //nolint:nilerr // then it stays
	}
	return os.Remove(s.file(path))
}

// sweep removes what a crash has left half written.
func (s *Store) sweep() {
	all, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, e := range all {
		if !strings.HasPrefix(e.Name(), ".") || !strings.Contains(e.Name(), suffix+"-") {
			continue
		}
		if i, err := e.Info(); err == nil && s.now().Sub(i.ModTime()) > left {
			_ = os.Remove(filepath.Join(s.dir, e.Name()))
		}
	}
}
