package whole

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestWriteAndRead(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "made", "here")
	path := filepath.Join(dir, "record")
	if b, err := Read(path, 10); b != nil || err != nil {
		t.Errorf("one that is not there: %q, %v", b, err)
	}
	for _, s := range []string{"first", "2nd", ""} {
		must(t, Write(path, []byte(s)))
		if b, err := Read(path, 10); string(b) != s || b == nil || err != nil {
			t.Errorf("got %q, %v; want %q", b, err, s)
		}
	}
	for p, want := range map[string]os.FileMode{path: 0o600, dir: 0o700} {
		fi, err := os.Stat(p)
		must(t, err)
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s has the mode %v, want %v", p, got, want)
		}
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
		t.Errorf("it leaves %v, %v", left, err)
	}
}

func TestReadRefuses(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	must(t, os.WriteFile(at("large"), []byte("12345678901"), 0o600))
	must(t, os.WriteFile(at("fits"), []byte("1234567890"), 0o600))
	must(t, syscall.Mkfifo(at("pipe"), 0o600))
	must(t, os.Mkdir(at("folder"), 0o700))
	if b, err := Read(at("fits"), 10); len(b) != 10 || err != nil {
		t.Errorf("one that just fits: %q, %v", b, err)
	}
	for _, name := range []string{"large", "pipe", "folder"} {
		done := make(chan error, 1)
		go func() {
			_, err := Read(at(name), 10)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s: %v, want an error that names it", name, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("reading the %s does not end", name)
		}
	}
}

func TestWriteThroughLink(t *testing.T) {
	dir := t.TempDir()
	to, link := filepath.Join(dir, "elsewhere"), filepath.Join(dir, "record")
	must(t, os.WriteFile(to, []byte("old"), 0o600))
	must(t, os.Symlink(to, link))
	must(t, Write(link, []byte("new")))
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is gone: %v, %v", fi, err)
	}
	if b, err := os.ReadFile(to); string(b) != "new" || err != nil {
		t.Errorf("where it leads has %q, %v", b, err)
	}
}

func TestWriteReplacesPipe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "record")
	must(t, syscall.Mkfifo(path, 0o600))
	must(t, Write(path, []byte("new")))
	if b, err := Read(path, 10); string(b) != "new" || err != nil {
		t.Errorf("got %q, %v", b, err)
	}
}

func TestWriteFails(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "folder")
	must(t, os.MkdirAll(filepath.Join(folder, "in it"), 0o700))
	if err := Write(folder, []byte("x")); err == nil {
		t.Error("a folder was replaced")
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
		t.Errorf("it leaves %v, %v", left, err)
	}
}

// Whoever reads while others write gets one of the contents and never a part.
func TestReadWhileWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "record")
	contents := []string{strings.Repeat("a", 40_000), strings.Repeat("b", 90_000)}
	must(t, Write(path, []byte(contents[0])))
	var writers sync.WaitGroup
	for _, s := range contents {
		writers.Go(func() {
			for range 20 {
				if err := Write(path, []byte(s)); err != nil {
					t.Error(err)
				}
			}
		})
	}
	done := make(chan struct{})
	go func() { writers.Wait(); close(done) }()
	for {
		b, err := Read(path, 100_000)
		if s := string(b); err != nil || s != contents[0] && s != contents[1] {
			t.Fatalf("read %d bytes, %v", len(b), err)
		}
		select {
		case <-done:
			return
		default:
		}
	}
}
