package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// put puts a file into dir.
func put(t testing.TB, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDocuments(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, f := range []string{"a.md", "b.md", "c#.md", "c#.md#x", "d/e.md", "-x.md"} {
		put(t, dir, f, "text")
	}
	for _, tt := range []struct {
		args []string
		want string // path#heading of each
	}{
		{[]string{"a.md"}, "a.md#"},
		{[]string{"a.md", "b.md"}, "a.md# b.md#"},
		{[]string{"a.md#install"}, "a.md#install"},
		{[]string{"a.md#"}, "a.md#"},
		{[]string{"c#.md"}, "c#.md#"},
		{[]string{"c#.md#y"}, "c#.md#y"},
		{[]string{"c#.md#x"}, "c#.md#x#"}, // there is a file of that name
		{[]string{"c#.md#x#y"}, "c#.md#x#y"},
		{[]string{"nope.md#one#two"}, "nope.md#one#two"},
		{[]string{"nope.md"}, "nope.md#"},
		{[]string{"#a"}, "#a#"},
		{[]string{"a.md", "./a.md#b", "d/../a.md", filepath.Join(dir, "a.md")}, "a.md#"},
		{[]string{"nope.md", "nope.md"}, "nope.md#"},
		{[]string{"-", "a.md"}, "(stdin) a.md#"},
		{[]string{"./-x.md"}, "./-x.md#"},
	} {
		docs, err := documents(tt.args)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, d := range docs {
			if d.stdin {
				got = append(got, "(stdin)")
				continue
			}
			got = append(got, d.path+"#"+d.heading)
		}
		if s := strings.Join(got, " "); s != tt.want {
			t.Errorf("%q is %s, want %s", tt.args, s, tt.want)
		}
	}
	if _, err := documents([]string{"-", "a.md", "-"}); err == nil {
		t.Error("- was taken twice")
	}
}

func TestReadFile(t *testing.T) {
	dir := t.TempDir()
	big := put(t, dir, "big.md", "")
	if err := os.Truncate(big, maxSize+1); err != nil {
		t.Fatal(err)
	}
	full := put(t, dir, "full.md", "")
	if err := os.Truncate(full, maxSize); err != nil {
		t.Fatal(err)
	}
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	closed := put(t, dir, "closed.md", "")
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		path string
		want error
	}{
		{put(t, dir, "a.md", "text"), nil},
		{big, errTooLarge}, {full, nil}, {dir, errDirectory}, {filepath.Join(dir, "nope"), os.ErrNotExist},
		{closed, os.ErrPermission},
		{"/dev/null", nil},
		{pipe, nil}, // nobody writes to it, and to find out would take what is in it
	} {
		if os.Geteuid() == 0 && tt.want == os.ErrPermission { //nolint:errorlint // it is that of the table
			continue
		}
		if err := readable(tt.path); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", tt.path, err, tt.want)
		}
		if tt.path == pipe {
			continue
		}
		if _, err := readFile(tt.path); !errors.Is(err, tt.want) {
			t.Errorf("%s: reading gives %v, want %v", tt.path, err, tt.want)
		}
	}
	// What has no size and no end is not read for ever
	if _, err := readFile("/dev/zero"); !errors.Is(err, errTooLarge) {
		t.Errorf("/dev/zero: %v", err)
	}
	if _, err := readAll(context.Background(), strings.NewReader("a")); err != nil {
		t.Error(err)
	}
	ctx, end := context.WithCancel(t.Context())
	end()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = w.Close(), r.Close() }()
	if _, err := readAll(ctx, r); !errors.Is(err, context.Canceled) {
		t.Errorf("a pipe that is held open: %v", err)
	}
}
