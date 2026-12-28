package tui

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/babarot/teletext/internal/doc"
)

func TestChanged(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ old, now, want string }{
		{"a\nb\nc\n", "a\nx\nc\n", "2-2 x"},
		{"a\nb\nc\n", "a\nx\ny\nc\n", "2-3 x\ny"},
		{"a\nb\nc\n", "a\nb\nc\nd\n", "4-4 d"},
		{"a\nb\nc\n", "a\nb\nc\nd\ne\n", "4-5 d\ne"},
		{"a\nb\nc", "a\nb\nc\nd\n", "4-4 d"},
		{"b\nc\n", "a\nb\nc\n", "1-1 a"},
		{"a\nb\nc\n", "a\nc\n", "2-2 c"},
		{"a\nb\nc\n", "b\nc\n", "1-1 b"},
		{"a\nb\nc\n", "a\nb\n", "2-2 b"},
		{"a\nb\nc\n", "a\n", "1-1 a"},
		{"a\nb\nc\n", "", "1-1 "},
		{"", "a\nb\n", "1-2 a\nb"},
		{"a\na\na\n", "a\na\na\na\n", "4-4 a"},
		{"a\na\na\n", "a\na\n", "2-2 a"},
		{"a\n", "a", "1-1 a"},
		{"a\n\nb\n", "a\n\nb\n\nc\n", "4-5 \nc"},
		{"a\nb\nc\nd\n", "x\nb\nc\ny\n", "1-4 x\nb\nc\ny"},
	} {
		c := changed(tt.old, tt.now)
		if got := fmt.Sprintf("%d-%d %s", c.first, c.last, tt.now[c.from:c.to]); got != tt.want {
			t.Errorf("%q to %q is %q, want %q", tt.old, tt.now, got, tt.want)
		}
	}
	if s := (lines{first: 3, last: 3}).says().String(); s != "line 3" {
		t.Error(s)
	}
	if s := (lines{first: 3, last: 9}).says().String(); s != "lines 3-9" {
		t.Error(s)
	}
}

// TestChangedAtRandom puts what is new into the old text again.
func TestChangedAtRandom(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 1)) //nolint:gosec // it is to be the same each time
	some := func() string {
		var b strings.Builder
		for range r.IntN(7) {
			b.WriteString([]string{"a\n", "b\n", "\n"}[r.IntN(3)])
		}
		return b.String()
	}
	for range 50_000 {
		old, now := some(), some()
		if old == now {
			continue
		}
		c := changed(old, now)
		if c.from < 0 || c.to < c.from || c.to > len(now) || c.first != 1+strings.Count(now[:c.from], "\n") ||
			c.last != c.first+strings.Count(now[c.from:c.to], "\n") {
			t.Fatalf("%q to %q is %+v", old, now, c)
		}
		if is := c.parts; is[0].first != c.first || is[len(is)-1].last != c.last {
			t.Fatalf("%q to %q is %+v, whose parts are not all of it", old, now, c)
		}
		for i, p := range c.parts {
			if i > 0 && p.first <= c.parts[i-1].last || p.first != 1+strings.Count(now[:p.from], "\n") ||
				now[p.from:p.to] != strings.Join(strings.Split(now, "\n")[p.first-1:p.last], "\n") {
				t.Fatalf("%q to %q is %+v", old, now, c)
			}
		}
		// What is around the change was there before
		if !strings.HasPrefix(old+"\n", now[:c.from]) || !strings.HasSuffix("\n"+old, strings.TrimPrefix(now[c.to:], "\n")) {
			t.Fatalf("%q to %q is %+v, and more than that changed", old, now, c)
		}
	}
}

func TestChangePlace(t *testing.T) {
	t.Parallel()
	now := "# Title\n\nsome words\nand more\n\n- one\n- two\n\n<!-- a\nb -->\n\n```\nx\ny\n```\n"
	d, err := doc.Parse(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}
	for old, want := range map[string]string{
		strings.Replace(now, "and more", "and", 1):  "and more",
		strings.Replace(now, "- two", "- three", 1): "two",
		strings.Replace(now, "\ny\n", "\nz\n", 1):   "y",
		strings.Replace(now, "Title", "A title", 1): "Title",
		strings.Replace(now, "- one\n", "", 1):      "one",
		strings.Replace(now, "<!-- a", "<!-- c", 1): "",
	} {
		got := ""
		if p, ok := changed(old, now).place(d); ok {
			got = d.Block(p.Key).Text[p.Off:]
		}
		if !strings.HasPrefix(got, want) || (want == "") != (got == "") {
			t.Errorf("%q is at %q, want %q", old, got, want)
		}
	}
}
