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

// TestSourcesReadAgain looks for changes of files only: what is read of a pipe is
// gone from it.
func TestSourcesReadAgain(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	docs := []document{{stdin: true}, {path: put(t, dir, "a.md", "text")}, {path: pipe}, {path: filepath.Join(dir, "nope")}, {path: "/dev/null"}}
	out, err := sources(t.Context(), docs, strings.NewReader("piped"))
	if err != nil {
		t.Fatal(err)
	}
	for i, again := range []bool{false, true, false, true, false} {
		if (out[i].Look != nil) != again {
			t.Errorf("%+v is looked at: %v", docs[i], !again)
		}
	}
}

func TestReadAll(t *testing.T) {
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
