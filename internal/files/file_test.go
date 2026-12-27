package files

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// odd are paths that are read once or not at all, and why not.
func odd(t *testing.T) map[string]error {
	t.Helper()
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	write(t, at("big"), "")
	must(t, os.Truncate(at("big"), maxSize+1))
	write(t, at("closed"), "")
	must(t, os.Chmod(at("closed"), 0))
	return map[string]error{at("big"): errTooLarge, dir: errDirectory, at("nope"): fs.ErrNotExist, at("closed"): fs.ErrPermission}
}

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	full, pipe := filepath.Join(dir, "full"), filepath.Join(dir, "pipe")
	write(t, full, "")
	must(t, os.Truncate(full, maxSize))
	must(t, syscall.Mkfifo(pipe, 0o600))
	for path, want := range map[string]bool{full: true, pipe: false, "/dev/null": false} {
		// Nobody writes to the pipe, and to find out would take what is in it
		if again, err := Check(path); again != want || err != nil {
			t.Errorf("%s: again %v, %v", path, again, err)
		}
	}
	for path, want := range odd(t) {
		if want == fs.ErrPermission && os.Geteuid() == 0 { //nolint:errorlint // it is that of the table
			continue
		}
		// It can become a file that is read
		if again, err := Check(path); !again || !errors.Is(err, want) {
			t.Errorf("%s: again %v, %v, want %v", path, again, err, want)
		}
	}
}

func TestRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.md")
	write(t, path, "text")
	f := At(path)
	src, is, err := f.Read(t.Context())
	if src != "text" || err != nil || is == (Stamp{}) || !f.Look().Same(Found{Stamp: is}) {
		t.Errorf("it read %q, %+v, %v", src, is, err)
	}
	for path, want := range odd(t) {
		if want == fs.ErrPermission && os.Geteuid() == 0 { //nolint:errorlint // it is that of the table
			continue
		}
		if _, is, err := At(path).Read(t.Context()); !errors.Is(err, want) || is != (Stamp{}) {
			t.Errorf("%s: %+v, %v, want %v", path, is, err, want)
		}
	}
	ctx, end := context.WithCancel(t.Context())
	end()
	if _, _, err := f.Read(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("after the end: %v", err)
	}
}

// TestReadPipe has a pipe where a file was: to read it would wait for ever, or
// take what is in it.
func TestReadPipe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.md")
	must(t, syscall.Mkfifo(path, 0o600))
	done := make(chan error, 1)
	go func() {
		_, _, err := regular(path)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, errIrregular) {
			t.Errorf("it is opened with %v", err)
		}
	case <-time.After(time.Minute):
		t.Fatal("it waits for a writer")
	}
	if got := At(path).Look(); !errors.Is(got.Err, errIrregular) {
		t.Errorf("it looks like %+v", got)
	}
}

func TestOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipe")
	must(t, syscall.Mkfifo(path, 0o600))
	go func() { _ = os.WriteFile(path, []byte("piped"), 0o600) }()
	if src, err := Once(path); src != "piped" || err != nil {
		t.Errorf("it read %q, %v", src, err)
	}
	// What has no size and no end is not read for ever
	if _, err := Once("/dev/zero"); !errors.Is(err, errTooLarge) {
		t.Errorf("/dev/zero: %v", err)
	}
	if _, err := Limited(strings.NewReader("a")); err != nil {
		t.Error(err)
	}
}

// TestLook has every way to change a file be seen.
func TestLook(t *testing.T) {
	dir := t.TempDir()
	path, other, link := filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(dir, "link")
	write(t, path, "one")
	write(t, other, "two")
	must(t, os.Symlink(path, link))
	then := time.Now().Add(-time.Hour)
	must(t, os.Chtimes(path, then, then))
	must(t, os.Chtimes(other, then, then))
	f := At(link)
	is := f.Look()
	changed := func(what string, want bool) {
		t.Helper()
		now := f.Look()
		if now.Same(is) == want {
			t.Errorf("%s: it was %+v and is %+v", what, is, now)
		}
		is = now
	}
	changed("nothing", false)
	write(t, path, "six")
	changed("the same size", true)
	must(t, os.Chtimes(path, then, then))
	changed("an old time", true)
	write(t, path, "more")
	must(t, os.Chtimes(path, then, then))
	changed("the old time and another size", true)
	must(t, os.Chmod(path, 0o400))
	changed("the permissions", true)
	must(t, os.Remove(link))
	changed("it is gone", true)
	if !errors.Is(is.Err, fs.ErrNotExist) {
		t.Errorf("it is gone with %v", is.Err)
	}
	changed("it is still gone", false)
	must(t, os.Symlink(other, link))
	changed("another file behind the link", true)
	write(t, filepath.Join(dir, "c"), "two")
	must(t, os.Chtimes(filepath.Join(dir, "c"), then, then))
	must(t, os.Rename(filepath.Join(dir, "c"), other))
	changed("one like it in its place", true)
}

// changing is a context that writes to a file whenever somebody looks whether it
// ended, as a read does all the time.
type changing struct {
	context.Context
	change func()
}

func (c changing) Err() error {
	c.change()
	return nil
}

// TestReadWhileWritten has what may be half of a version be told from a whole
// one.
func TestReadWhileWritten(t *testing.T) {
	// Another file is there for just as long as it is read
	dir := t.TempDir()
	at, kept := filepath.Join(dir, "a.md"), filepath.Join(dir, "kept")
	write(t, kept, "one")
	write(t, at, "two")
	once := sync.OnceFunc(func() { must(t, os.Rename(kept, at)) })
	src, was, err := At(at).Read(changing{t.Context(), once})
	if is := At(at).Look(); err != nil || src != "two" || was == is.Stamp {
		t.Errorf("%q is taken for what is there now: %+v, %v", src, was, err)
	}

	path := filepath.Join(t.TempDir(), "a.md")
	write(t, path, "a")
	_, is, err := At(path).Read(changing{t.Context(), func() { write(t, path, "a and more") }})
	if err != nil || is != (Stamp{}) {
		t.Errorf("it is a version: %+v, %v", is, err)
	}
}
