package highlight

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// TestCode finds a language by what people call it in a text.
func TestCode(t *testing.T) {
	h := New()
	for _, tt := range []struct {
		info, src string
		want      bool
	}{
		{"go", "func a() {}", true}, {"Go", "func a() {}", true}, {"golang", "func a() {}", true}, {" go ", "func a() {}", true},
		{"py", "def a(): pass", true}, {"yml", "a: 1", true}, {"", "func a() {}", false}, {"no such one", "func", false},
		{"http", "GET / HTTP/1.1\n\nfunc", false}, {strings.Repeat("go", 50), "func", false},
		{"rust,ignore", "fn a() {}", true}, {"go title=\"a.go\"", "func a() {}", true}, {"{.go}", "func a() {}", true},
		{"{.go .numbers}", "func a() {}", true}, {"{}", "func", false}, {",", "func", false},
	} {
		c, err := h.Code(t.Context(), tt.info, tt.src)
		if err != nil || (len(c.Lines.At(1)) > 0) != tt.want {
			t.Errorf("%q gives %v, %v", tt.info, c, err)
		}
		if c.Marks != nil {
			t.Errorf("%q has marks of a diff", tt.info)
		}
	}
	c, _ := h.Code(t.Context(), "go", "x\nfunc a() {}")
	if got := c.Lines.At(2); len(got) == 0 || got[0].Kind != Keyword || got[0].End != 4 {
		t.Errorf("the second line is %v", got)
	}
	for _, info := range []string{"go", "diff", "diff go"} {
		if _, err := h.Code(t.Context(), info, strings.Repeat("x", maxBytes+1)); !errors.Is(err, ErrTooLarge) {
			t.Errorf("too much %s gives %v", info, err)
		}
	}
}

func TestDiff(t *testing.T) {
	src := "--- a/x.go\n+++ b/x.go\n@@ -1,3 +1,3 @@\n func a() {\n-\treturn 1 // one\n+\treturn \"b\"\n }\n\\ No newline at end of file"
	marks := []Mark{Head, Head, Head, Same, Removed, Added, Same, Head}
	for info, want := range map[string][]string{
		"diff":    {"", "", "", "", "", "", "", ""},
		"diff go": {"", "", "", "keyword:func function:a", "keyword:return constant:1 comment:// one", "keyword:return string:\"b\"", "", ""},
		"patch":   {"", "", "", "", "", "", "", ""},
	} {
		c, err := New().Code(t.Context(), info, src)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(c.Marks, marks) {
			t.Errorf("%s: marks %v, want %v", info, c.Marks, marks)
		}
		if got := found(src, c.Lines); !slices.Equal(got, want) {
			t.Errorf("%s: got %q\nwant %q", info, got, want)
		}
	}
}

// TestDiffVersions has a comment that only one of the versions opens: read as
// one text, everything after it would be a comment in both.
func TestDiffVersions(t *testing.T) {
	src := "-/* old\n-*/ if x {\n+/* new */\n+if y {\n return"
	c, err := New().Code(t.Context(), "diff go", src)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"comment:/* old", "comment:*/ keyword:if", "comment:/* new */", "keyword:if", "keyword:return"}
	if got := found(src, c.Lines); !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// TestDiffHeads tells the names of the files from lines that only look so.
func TestDiffHeads(t *testing.T) {
	for src, want := range map[string][]Mark{
		"--- a comment\n-- b": {Removed, Removed},
		"+++ x":               {Added},
		"diff --git a/x b/x\nindex 1..2\n--- a\n+++ b": {Head, Head, Head, Head},
		"index of things": {Same},
		"":                {Same},
	} {
		c, err := New().Code(t.Context(), "diff", src)
		if err != nil || !slices.Equal(c.Marks, want) {
			t.Errorf("%q: got %v, %v, want %v", src, c.Marks, err, want)
		}
	}
}
