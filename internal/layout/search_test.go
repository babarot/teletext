package layout

import (
	"slices"
	"strings"
	"testing"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
)

// sayTexts are the texts, with "#" for each byte that is not to be read.
func sayTexts(l *Layout) []string {
	var out []string
	for _, s := range l.Texts() {
		b := []byte(s.Block.Text)
		for _, h := range s.Hidden {
			for i := h[0]; i < h[1]; i++ {
				b[i] = '#'
			}
		}
		out = append(out, string(b))
	}
	return out
}

func TestTexts(t *testing.T) {
	src := "---\nowner: b\n---\n\none[^n]\n\n[^n]: note\n\n<details>\n<summary>sum</summary>\n\nin\n\n</details>\n\n---\n\n- item\n\n|a|b|\n|-|-|\n|c|d|\n\nlast"
	d := parse(t, src)
	want := []string{"owner: b", "one#", "sum", "in", "item", "a\tb\nc\td", "last", "note"}
	got := sayTexts(lay(t, d, Options{Width: 40}))
	if got[0] = strings.TrimSpace(got[0]); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := sayTexts(lay(t, d, Options{Width: 40, Front: Hidden})); !slices.Equal(got, want[1:]) {
		t.Errorf("without the front %q", got)
	}
}

// TestTextsOfPictures has only what is written on the screen among the texts.
func TestTextsOfPictures(t *testing.T) {
	d := parse(t, "```mermaid\ngraph TD\n```\n\nx ![alt](a) y $5x1$ z $a+b$\n\n|h|\n|-|\n|![6x1](b)|\n")
	have := Drawn{}
	o := Options{Width: 40, Formula: formula, Picture: func(Ask) Drawn { return have }}
	l := lay(t, d, o)
	for _, tt := range []struct {
		drawn Drawn
		want  []string
	}{
		{Drawn{}, []string{"x alt y 5x1 z a+b", "h\n6x1"}},
		{Drawn{Stage: Ready, Cols: 5, Rows: 1}, []string{"x ### y ### z a+b", "h\n###"}},
		{Drawn{Stage: Ready, Cols: 5, Rows: 3}, []string{"x ### y ### z a+b", "h\n6x1"}},
		{Drawn{Stage: Ready, Cols: 50, Rows: 1}, []string{"x alt y 5x1 z a+b", "h\n6x1"}},
		{Drawn{Stage: Failed, Why: text.Const("No")}, []string{"graph TD", "x alt y 5x1 z a+b", "h\n6x1"}},
	} {
		have = tt.drawn
		l.Refresh()
		got := sayTexts(l)
		for i := range got {
			got[i] = strings.TrimSuffix(got[i], "\n")
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%+v: %q, want %q", tt.drawn, got, tt.want)
		}
		// The same as is found in the rows
		pics := 0
		for _, r := range l.Rows(0, l.Len()) {
			for _, s := range r.Segs {
				if s.Pic != nil && s.Pic.Span >= 0 && s.Pic.Row == 0 {
					pics++
				}
			}
		}
		if n := strings.Count(strings.Join(got, ""), "###"); n != pics {
			t.Errorf("%+v: %d are hidden, and %d drawn", tt.drawn, n, pics)
		}
	}
}

// TestShiftTo moves code so far that a part of it is seen, and no further than
// it has to.
func TestShiftTo(t *testing.T) {
	line := strings.Repeat("0123456789", 8)
	for _, src := range []string{"```\nab\n" + line + "日本語\n```\n", "---\n" + line + "日本語: a\n---\n"} {
		d := parse(t, src)
		b := d.Blocks[0]
		for _, width := range []int{20, 33, 50} {
			l := lay(t, d, Options{Width: width, Cut: true, Front: Shown})
			start := strings.Index(b.Text, "0123")
			for off := start; off < start+80; off++ {
				p := doc.Place{Key: b.Key, Off: off}
				for _, from := range []int{0, 24, 1000} {
					l.Shift(from)
					was := l.shift
					by := l.ShiftTo(p, 3)
					sees := func() bool {
						row, _ := l.RowOf(p)
						n := 0
						for _, s := range l.Rows(row, row+1)[0].Segs {
							from, to := s.Part(off, off+3)
							n += to - from
						}
						return n == 3
					}
					if saw := sees(); saw && by != was {
						t.Fatalf("width %d: byte %d is seen at %d, and it is moved to %d", width, off, was, by)
					}
					if got := l.Shift(by); got != by || by%8 != 0 || !sees() {
						t.Fatalf("width %d: byte %d is not seen at %d, from %d:\n%s", width, off, by, was, screen(l))
					}
				}
			}
		}
	}
	d := parse(t, "text\n\n```\n"+line+"\n```")
	for _, o := range []Options{{Width: 30}, {Width: 30, Cut: true}} {
		l := lay(t, d, o)
		l.Shift(8)
		if by := l.ShiftTo(doc.Place{Key: d.Blocks[0].Key, Off: 2}, 2); by != l.shift {
			t.Errorf("text moves code to %d", by)
		}
	}
	if by := lay(t, d, Options{Width: 30}).ShiftTo(doc.Place{Key: d.Blocks[1].Key, Off: 70}, 5); by != 0 {
		t.Errorf("wrapped code is moved to %d", by)
	}
}

func BenchmarkTexts(b *testing.B) {
	l := lay(b, long(b), Options{Width: 80})
	b.Logf("%d texts", len(l.Texts()))
	for b.Loop() {
		l.Texts()
	}
}
