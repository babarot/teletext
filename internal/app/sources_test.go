package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/babarot/teletext/internal/tui"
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

// named are the documents of some arguments.
func named(t testing.TB, args ...string) []document {
	t.Helper()
	docs, err := documents(args)
	if err != nil {
		t.Fatal(err)
	}
	return docs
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
	docs := named(t, "-", put(t, dir, "a.md", "text"), pipe, filepath.Join(dir, "nope"), "/dev/null")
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

// TestSourcesInOrder has many files, some of which cannot be read. They and what
// is wrong keep the order of the arguments.
func TestSourcesInOrder(t *testing.T) {
	dir := t.TempDir()
	var all, gone []string
	for i := range 100 {
		name := fmt.Sprintf("%02d.md", i)
		if i%3 > 0 {
			put(t, dir, name, "text")
		} else {
			gone = append(gone, filepath.Join(dir, name))
		}
		all = append(all, filepath.Join(dir, name))
	}
	out, err := sources(t.Context(), named(t, all...), nil)
	if err != nil || len(out) != len(all) {
		t.Fatalf("%d documents, %v", len(out), err)
	}
	for i, s := range out {
		if s.Path != all[i] {
			t.Errorf("document %d is %s", i, s.Path)
		}
		if _, _, err := s.Read(t.Context()); (err != nil) != (i%3 == 0) {
			t.Errorf("%s: %v", s.Path, err)
		}
	}
	_, err = sources(t.Context(), named(t, gone...), nil)
	if err == nil {
		t.Fatal("nothing can be read, and that is no error")
	}
	lines := strings.Split(err.Error(), "\n")
	if len(lines) != len(gone) {
		t.Fatalf("%d lines for %d files:\n%v", len(lines), len(gone), err)
	}
	for i, l := range lines {
		if !strings.Contains(l, filepath.Base(gone[i])) {
			t.Errorf("line %d is %q", i, l)
		}
	}
}

// TestPathsOverALink goes up from where a link leads to, which is not where the
// path seems to go. What is called by one path has to be one document, and two
// documents may not have one.
func TestPathsOverALink(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, "a.md", "near")
	put(t, dir, "far/a.md", "far")
	put(t, dir, "far/in/b.md", "in")
	put(t, dir, "other/a.md", "other")
	put(t, dir, "other/in/b.md", "other in")
	link := func(to string) {
		t.Helper()
		is := filepath.Join(dir, "link")
		_ = os.Remove(is)
		if err := os.Symlink(to, is); err != nil {
			t.Fatal(err)
		}
	}
	link("far/in")
	t.Chdir(dir)
	shown := func(args ...string) []tui.Source {
		t.Helper()
		out, err := sources(t.Context(), named(t, args...), nil)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	says := func(s tui.Source) string {
		t.Helper()
		src, _, err := s.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return src
	}
	two := shown("a.md", "link/../a.md")
	if len(two) != 2 {
		t.Fatalf("two documents are %d", len(two))
	}
	if two[0].Path != filepath.Join(dir, "a.md") || two[1].Path != filepath.Join(dir, "far", "a.md") {
		t.Errorf("they are %s and %s", two[0].Path, two[1].Path)
	}
	if n := two[1].Name.String(); n != "link/../a.md" && n != "a.md" {
		t.Errorf("it is called %s", n)
	}
	if one := shown("far/a.md", "link/../a.md", dir+"/link/../a.md", "far/in/../a.md"); len(one) != 1 {
		t.Errorf("one document is %d", len(one))
	}
	// Later the link leads elsewhere. The document stays the one it is
	straight := shown("link/b.md")[0]
	if s := says(two[1]); s != "far" {
		t.Errorf("it says %q", s)
	}
	link("other/in")
	if s := says(two[1]); s != "far" {
		t.Errorf("after the link was changed it says %q", s)
	}
	// But one below a link without any .. is followed, as where a whole
	// directory is replaced by another
	if straight.Path != filepath.Join(dir, "link", "b.md") || says(straight) != "other in" {
		t.Errorf("%s says %q", straight.Path, says(straight))
	}
	// Where a link leads nowhere, it is not the one that is called the same
	link("gone/in")
	if lost := shown("a.md", "link/../c.md")[1]; lost.File != dir+"/link/../c.md" {
		t.Errorf("one that is not there is to be opened as %s", lost.File)
	}
	if two[1].Dir != filepath.Join(dir, "far") {
		t.Errorf("its images are in %s", two[1].Dir)
	}
}

// TestUpFromALink starts in a directory by the name of a link to it. A path that
// goes up and down again is that of the same document without it.
func TestUpFromALink(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "real/a.md", "text")
	put(t, dir, "real/sub/b.md", "text")
	if err := os.Symlink("real", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	// Up from the link itself is beside where it leads to
	put(t, dir, "far/c.md", "far")
	put(t, dir, "far/in/d.md", "text")
	put(t, dir, "c.md", "near")
	if err := os.Symlink("far/in", filepath.Join(dir, "in")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(dir, "in"))
	out, err := sources(t.Context(), named(t, "../c.md"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if src, _, err := out[0].Read(t.Context()); src != "far" || err != nil {
		t.Errorf("%s says %q, %v", out[0].Path, src, err)
	}
	t.Chdir(filepath.Join(dir, "link", "sub"))
	up := named(t, "../a.md")[0].full
	t.Chdir(filepath.Join(dir, "link"))
	if here := named(t, "a.md")[0].full; up != here {
		t.Errorf("a.md is %s, and from below %s", here, up)
	}
}
