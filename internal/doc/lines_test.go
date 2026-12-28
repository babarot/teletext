package doc

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNewLines(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ old, now, want string }{
		{"a b c", "a b c", ""},
		{"a b c", "x b y", "0-1 2-3"},
		{"a b c d e", "a c d x e", "1-1 3-4"}, // one was taken away, and one is new
		{"a b c", "c a b", "0-1 3-3"},         // it was moved
		{"a - b - c - d", "a - x - c - y", "2-3 6-7"},
		{"- - - -", "- - x - -", "2-3"},
		{"a - b - c", "a - - c", "2-2"},
		{"a { 1 } b { 2 } c", "a { 3 } b { 4 } c", "2-3 6-7"},
		{"a b", "x y", "0-2"},
	} {
		got, ok := NewLines(strings.ReplaceAll(tt.old, " ", "\n"), strings.ReplaceAll(tt.now, " ", "\n"))
		var all []string
		for _, l := range got {
			all = append(all, fmt.Sprintf("%d-%d", l.From, l.To))
		}
		if s := strings.Join(all, " "); s != tt.want || !ok {
			t.Errorf("%q to %q is %q, want %q", tt.old, tt.now, s, tt.want)
		}
	}
}

// TestNewLinesAtRandom has all that is not new be in the old version, in order.
func TestNewLinesAtRandom(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 1)) //nolint:gosec // it is to be the same each time
	for range 50_000 {
		of := 1 + r.IntN(12)
		some := func() []string {
			out := make([]string, r.IntN(14))
			for i := range out {
				out[i] = fmt.Sprint(r.IntN(of))
			}
			return out
		}
		old, now := some(), some()
		got, _ := NewLines(strings.Join(old, "\n"), strings.Join(now, "\n"))
		left, at := slices.Clone(old), 0
		for _, l := range append(got, Lines{max(len(now), 1), 0}) {
			if l.From < at {
				t.Fatalf("%q to %q is %v", old, now, got)
			}
			for ; at < min(l.From, len(now)); at++ {
				i := slices.Index(left, now[at])
				if i < 0 {
					t.Fatalf("%q to %q is %v, without %q", old, now, got, now[at])
				}
				left = left[i+1:]
			}
			at = l.To
		}
	}
}

// TestNewLinesOfMany has it not take long, whatever the lines are.
func TestNewLinesOfMany(t *testing.T) {
	t.Parallel()
	const n = mostLines/2 - 1
	for name, line := range map[string]func(i, by int) string{
		"all others":       func(i, by int) string { return fmt.Sprint(i, by) },
		"all the same":     func(_, by int) string { return fmt.Sprint(by) },
		"the other way":    func(i, by int) string { return fmt.Sprint(i + by*(n-2*i)) },
		"every second":     func(i, by int) string { return fmt.Sprint(i, by*(i%2)) },
		"a few again":      func(i, by int) string { return fmt.Sprint(i * i % (97 + by)) },
		"pairs of the old": func(i, by int) string { return fmt.Sprint((i + by) / 2) },
	} {
		all := func(by int) string {
			out := make([]string, n)
			for i := range out {
				out[i] = line(i, by)
			}
			return strings.Join(out, "\n")
		}
		old, now := all(0), all(1)
		began := time.Now()
		if _, ok := NewLines(old, now); !ok {
			t.Errorf("%s: they are too many", name)
		}
		took := time.Since(began)
		t.Log(name, took)
		if took > 10*time.Second { // it is some tens of milliseconds
			t.Errorf("%s: it takes %v", name, took)
		}
	}
	if _, ok := NewLines(strings.Repeat("a\n", mostLines+1), "b"); ok {
		t.Error("there is no end to it")
	}
}
