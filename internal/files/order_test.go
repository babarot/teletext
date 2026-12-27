package files

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func TestByName(t *testing.T) {
	want := []string{
		"(stdin)", "/a/02-b.md", "/a/2-b.md", "/b/2-b.md", "/a/10-a.md", "/a/99999999999999999999998.md", "/a/99999999999999999999999.md",
		"/a/a-b.md", "/z2/README.md", "/z10/readme.md", "/a/v1.2.md", "/a/v1.10.md", "/a/設定2.md", "/a/設定10.md",
	}
	for seed := range uint64(20) {
		got := slices.Clone(want)
		r := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // it is to be the same each time
		r.Shuffle(len(got), func(i, j int) { got[i], got[j] = got[j], got[i] })
		if slices.SortFunc(got, ByName); !slices.Equal(got, want) {
			t.Fatalf("in the order of\n%q, not\n%q", got, want)
		}
	}
}

// TestByNameIsAnOrder has names of a few characters that can be taken for one
// another, in any two and three of which there has to be an order.
func TestByNameIsAnOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 1)) //nolint:gosec // it is to be the same each time
	name := func() string {
		var b []rune
		for range r.IntN(6) {
			b = append(b, []rune("0012aAb./-設")[r.IntN(11)])
		}
		return string(b)
	}
	for range 200_000 {
		a, b, c := name(), name(), name()
		if ByName(a, b) != -ByName(b, a) {
			t.Fatalf("%q and %q: %d and %d", a, b, ByName(a, b), ByName(b, a))
		}
		if (ByName(a, b) == 0) != (a == b) {
			t.Fatalf("%q and %q are taken to be the same", a, b)
		}
		if ByName(a, b) <= 0 && ByName(b, c) <= 0 && ByName(a, c) > 0 {
			t.Fatalf("%q, %q, %q go round", a, b, c)
		}
	}
}
