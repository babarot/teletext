package files

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
)

func TestList(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	for _, name := range []string{"10.md", "2.md", "B.MARKDOWN", "a.Md", "notes.txt", "md", ".hidden.md", "odd\x1b[31m.md"} {
		write(t, at(name), "")
	}
	for _, name := range []string{"sub", "Adr", ".git", "dir.md"} {
		must(t, os.Mkdir(at(name), 0o700))
	}
	must(t, syscall.Mkfifo(at("pipe.md"), 0o600))
	must(t, os.Symlink(at("a.Md"), at("link.md")))
	must(t, os.Symlink(at("sub"), at("linked")))
	must(t, os.Symlink(at("nothing"), at("broken.md")))
	must(t, os.Symlink(at("self.md"), at("self.md")))
	must(t, os.Symlink(at("pipe.md"), at("piped.md")))
	got, err := List(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Adr", "dir.md", "linked", "sub"}; !slices.Equal(got.Dirs, want) {
		t.Errorf("the directories are %q, want %q", got.Dirs, want)
	}
	if want := []string{"2.md", "10.md", "a.Md", "B.MARKDOWN", "link.md", "odd\x1b[31m.md"}; !slices.Equal(got.Files, want) {
		t.Errorf("the files are %q, want %q", got.Files, want)
	}
	if got.More {
		t.Error("it tells of more")
	}
}

// TestListLoops goes down as far as there are directories, and that has an end
// though links lead back up.
func TestListLoops(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a", "b"} {
		must(t, os.Mkdir(filepath.Join(dir, name), 0o700))
	}
	for name, to := range map[string]string{"a/up": "", "a/itself": "a", "a/other": "b", "b/other": "a", "root": ""} {
		must(t, os.Symlink(filepath.Join(dir, to), filepath.Join(dir, name)))
	}
	var seen []string
	var down func(path string, above []string)
	down = func(path string, above []string) {
		if len(above) > 5 {
			t.Fatalf("it goes on and on: %q", path)
		}
		l, err := List(t.Context(), path, above)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range l.Dirs {
			p := filepath.Join(path, d)
			seen = append(seen, strings.TrimPrefix(p, dir+"/"))
			down(p, append(slices.Clone(above), path))
		}
	}
	down(dir, nil)
	slices.Sort(seen)
	if want := []string{"a", "a/other", "b", "b/other"}; !slices.Equal(seen, want) {
		t.Errorf("it went to %q, want %q", seen, want)
	}
}

func TestListWrong(t *testing.T) {
	dir := t.TempDir()
	file, pipe, shut := filepath.Join(dir, "a.md"), filepath.Join(dir, "pipe"), filepath.Join(dir, "shut")
	write(t, file, "")
	must(t, syscall.Mkfifo(pipe, 0o600))
	must(t, os.Mkdir(shut, 0))
	for path, want := range map[string]error{
		filepath.Join(dir, "nothing"): fs.ErrNotExist, file: syscall.ENOTDIR, pipe: syscall.ENOTDIR, shut: fs.ErrPermission,
	} {
		if want == fs.ErrPermission && os.Geteuid() == 0 { //nolint:errorlint // it is that of the table
			continue
		}
		if _, err := List(t.Context(), path, nil); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", path, err, want)
		}
	}
	ctx, end := context.WithCancel(t.Context())
	end()
	if _, err := List(ctx, dir, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("after the end: %v", err)
	}
}

func TestListMany(t *testing.T) {
	dir := t.TempDir()
	const n = 12
	for i := range n {
		write(t, filepath.Join(dir, fmt.Sprintf("%d.md", i)), "")
	}
	for most, more := range map[int]bool{n - 1: true, n: false, n + 1: false} {
		l, err := list(t.Context(), dir, nil, most)
		if err != nil || l.More != more || len(l.Files) != min(most, n) {
			t.Errorf("of up to %d it lists %d, more %v, %v", most, len(l.Files), l.More, err)
		}
	}
}

func TestHead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.md")
	long := strings.Repeat("0123456789\n", 1000)
	for _, tt := range []struct{ name, src, want string }{
		{"empty", "", ""},
		{"short", "# A\ntext", "# A\ntext"},
		{"up to the end of a line", long, long[:headSize/11*11]},
		{"one long line", strings.Repeat("あ", 5000), strings.Repeat("あ", headSize/3)},
		{"as long as is read", strings.Repeat("a", headSize), strings.Repeat("a", headSize)},
	} {
		write(t, path, tt.src)
		got, err := Head(t.Context(), path)
		if err != nil || got != tt.want || !utf8.ValidString(got) {
			t.Errorf("%s: %d bytes, want %d, %v", tt.name, len(got), len(tt.want), err)
		}
	}
	ctx, end := context.WithCancel(t.Context())
	end()
	if _, err := Head(ctx, path); !errors.Is(err, context.Canceled) {
		t.Errorf("after the end: %v", err)
	}
	if _, err := Head(t.Context(), dir); !errors.Is(err, errDirectory) {
		t.Errorf("a directory: %v", err)
	}
}

// TestLeavesPipes has someone wait to write to a pipe that is where a file was.
// To open it would have them begin, and what they write be lost.
func TestLeavesPipes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.md")
	must(t, syscall.Mkfifo(path, 0o600))
	opened := make(chan error, 1)
	go func() {
		w, err := os.OpenFile(path, os.O_WRONLY, 0) //nolint:gosec // it is in the directory of the test
		if err == nil {
			err = w.Close()
		}
		opened <- err
	}()
	time.Sleep(100 * time.Millisecond) // it waits by then, and if not nothing fails that should not
	if _, _, err := At(path).Read(t.Context()); !errors.Is(err, errIrregular) {
		t.Errorf("to read it gives %v", err)
	}
	if _, err := Head(t.Context(), path); !errors.Is(err, errIrregular) {
		t.Errorf("to read its start gives %v", err)
	}
	if again, err := Check(path); again || err != nil {
		t.Errorf("to check it gives %v, %v", again, err)
	}
	select {
	case err := <-opened:
		t.Errorf("the writer began, with %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	r, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) //nolint:gosec // as above
	must(t, err)
	must(t, <-opened)
	must(t, r.Close())
}
