package pick

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
)

type cellPen struct{}

func (cellPen) Next(l text.Line, from int) (size, cells int) {
	c, w := ansi.FirstGraphemeCluster(l.String()[from:], ansi.GraphemeWidth)
	return len(c), w
}

func parse(t *testing.T, src string) *doc.Doc {
	t.Helper()
	d, err := doc.Parse(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func lay(t *testing.T, d *doc.Doc) *layout.Layout {
	t.Helper()
	l, err := layout.New(context.Background(), d, layout.Options{Width: 60, Pen: cellPen{}})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// char is the character that s is, or none before it when none is set.
func char(t *testing.T, d *doc.Doc, s string, none bool) layout.Char {
	t.Helper()
	for b := range d.All() {
		if at := strings.Index(b.Text, s); at >= 0 {
			c := layout.Char{Key: b.Key, Off: at, To: at + len(s)}
			if none {
				c.To = at
			}
			return c
		}
	}
	t.Fatalf("no %q", s)
	return layout.Char{}
}

func TestTake(t *testing.T) {
	d := parse(t, "a\tb\n\n```\nx\ty \x1b[2J\u202e\n日本\u2028\n```\n\n"+strings.Repeat("long ", Most/5))
	l := lay(t, d)
	var none Choice
	if got := none.Take(l); got != (Taken{}) || none.On() {
		t.Errorf("of nothing %+v", got)
	}
	for _, tt := range []struct {
		from, to string
		want     Taken
	}{
		{"b", "b", Taken{Text: "b", Count: 1}},
		{"x", "y", Taken{Text: "x\ty", Count: 3}},
		{"x", "本", Taken{Text: "x\ty [2J\n日本", Count: 10, Hidden: 2}},
		{"本", "\u2028", Taken{Text: "本 ", Count: 2}},
		{"b", "long", Taken{Text: "b\n\nx\ty [2J\n日本 \n\nlong", Count: 20, Hidden: 2}},
	} {
		c := From(char(t, d, tt.from, false)).To(l, char(t, d, tt.to, false))
		if got := c.Take(l); got != tt.want || !c.On() {
			t.Errorf("from %q to %q: %+v, want %+v", tt.from, tt.to, got, tt.want)
		}
	}
	c := From(l.CharAt(-1, 0)).To(l, l.CharAt(l.Len(), 0))
	if got := c.Take(l); !got.Long || got.Text != "" {
		t.Errorf("%d bytes are taken, long: %v", len(got.Text), got.Long)
	}
}

// TestMoved has what is chosen stay as long as both ends of it are there.
func TestMoved(t *testing.T) {
	for _, tt := range []struct {
		name, old, now, from, to string
		want                     string // empty when it is dropped
	}{
		{"the same", "one two\n\nthree", "one two\n\nthree", "w", "h", "wo\n\nth"},
		{"more above", "one two", "new\n\none two", "w", "o", "one tw"},
		{"before it", "one two three", "one and two three", "w", "h", "wo th"},
		{"after it", "one two three", "one two three four", "w", "h", "wo th"},
		{"between", "one two\n\nmiddle\n\nthree", "one two\n\nother\n\nmore\n\nthree", "w", "h", "wo\n\nother\n\nmore\n\nth"},
		{"in one", "one two three", "one two and three", "w", "h", "wo and th"},
		{"an end is gone", "one two\n\nthree", "one two", "w", "h", ""},
		{"an end is another", "one two three", "one 2 three", "w", "h", ""},
		{"the other order", "abcdefXYZabcdef", "abcdef", "f", "Z", ""},
		{"blocks change places", "one two\n\nthree four", "three four\n\none two", "w", "h", ""},
		{"notes change places", "A[^a] B[^b]\n\n[^a]: alph\n[^b]: bravo", "B[^b] A[^a]\n\n[^a]: alph\n[^b]: bravo", "h", "v", ""},
		{"notes are written in another order", "A[^a] B[^b]\n\n[^a]: alph\n[^b]: bravo", "A[^a] B[^b]\n\n[^b]: bravo\n[^a]: alph", "h", "v", "h\nbrav"},
		{"all of it is empty", "one two", "", "w", "o", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			old, now := parse(t, tt.old), parse(t, tt.now)
			c, ok := From(char(t, old, tt.from, false)).To(lay(t, old), char(t, old, tt.to, false)).Moved(old, doc.Match(old, now), lay(t, now))
			if ok != (tt.want != "") || ok != c.On() {
				t.Fatalf("it is kept: %v", ok)
			}
			if got := c.Take(lay(t, now)).Text; got != tt.want {
				t.Errorf("%q, want %q", got, tt.want)
			}
		})
	}
	// The end of a prefix and the start of a suffix, that are the same in the next
	old, now := parse(t, "abcdefXYZabcdef"), parse(t, "abcdef")
	key := old.Blocks[0].Key
	c := From(layout.Char{Key: key, Off: 5, To: 6}).To(lay(t, old), layout.Char{Key: key, Off: 9, To: 10})
	if c, ok := c.Moved(old, doc.Match(old, now), lay(t, now)); ok {
		t.Errorf("turned around it is %q", c.Take(lay(t, now)).Text)
	}
}

// TestMovedBeside has an end where there is no character go with the one it is
// beside.
func TestMovedBeside(t *testing.T) {
	whole := func(d *doc.Doc) Choice {
		b := d.Blocks[0]
		return From(layout.Char{Key: b.Key}).To(lay(t, d), layout.Char{Key: b.Key, Off: len(b.Text), To: len(b.Text)})
	}
	for _, tt := range []struct{ old, now, want string }{
		{"one two", "one two", "one two"},
		{"one two", "one big two", "one big two"},
		{"one two", "one two three", "one two"},
		{"one two", "and one two", "one two"},
		{"one two", "something else", ""},
	} {
		old, now := parse(t, tt.old), parse(t, tt.now)
		c, _ := whole(old).Moved(old, doc.Match(old, now), lay(t, now))
		if got := c.Take(lay(t, now)).Text; got != tt.want {
			t.Errorf("%q in %q: %q, want %q", tt.old, tt.now, got, tt.want)
		}
	}
}
