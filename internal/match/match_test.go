package match

import (
	"slices"
	"strings"
	"testing"
)

func TestIndex(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text, words string
		want        []int
	}{
		{"Total total TOTAL", "total", []int{0, 6, 12}},
		{"Total total TOTAL", "Total", []int{0}},
		{"aaaa", "aa", []int{0, 2}},
		{"a.b a*b", ".", []int{1}}, // no pattern
		{"short", "longer than it", nil},
		{"any", "", nil},
		{"ÀÉ é", "é", []int{5}}, // only ASCII has two cases here
		{"\xffA\xff", "a", []int{1}},
		{"合計 Total", "計 t", []int{3}},
	} {
		if got := All(c.text, c.words, 10); !slices.Equal(got, c.want) {
			t.Errorf("All(%q, %q) = %v, want %v", c.text, c.words, got, c.want)
		}
		first := -1
		if len(c.want) > 0 {
			first = c.want[0]
		}
		if got := Index(c.text, c.words); got != first {
			t.Errorf("Index(%q, %q) = %d, want %d", c.text, c.words, got, first)
		}
	}
	if got := All("aaaa", "a", 3); len(got) != 3 {
		t.Errorf("All gave %d, want no more than 3", len(got))
	}
}

func TestLetters(t *testing.T) {
	for _, c := range []struct {
		text, words string
		want        []int
	}{
		{"cart/Cart.go", "ctg", []int{0, 3, 10}},
		{"cart/Cart.go", "Cg", []int{5, 10}},
		{"日本/語.go", "本語g", []int{3, 7, 11}},
		{"abc", "cb", nil}, {"abc", "", nil}, {"a", "aa", nil}, {"a\xffb", "ab", []int{0, 2}},
		// A byte that is not UTF-8 is not the character that stands for one
		{"abc\xff", "\ufffdx", nil}, {"a\xff\ufffd", "\ufffd", []int{2}},
	} {
		if got, ok := Letters(c.text, c.words, 100); ok != (c.want != nil) || !slices.Equal(got, c.want) {
			t.Errorf("Letters(%q, %q) = %v, %v; want %v", c.text, c.words, got, ok, c.want)
		}
	}
}

// TestLettersApart takes the first that are near each other.
func TestLettersApart(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text string
		most int
		want []int
	}{
		{"a--b", 4, []int{0, 3}},
		{"a---b", 4, nil},
		{"a---ab", 4, []int{4, 5}},
		{"aa--b", 4, []int{1, 4}},
		{"a日日日b", 4, nil},
		{"a日日b", 4, []int{0, 7}},
		{strings.Repeat("A", 1<<20) + "-----b", 4, nil},
		{strings.Repeat("a-----b", 1<<17), 4, nil},
	} {
		if got, ok := Letters(c.text, "ab", c.most); ok != (c.want != nil) || ok && !slices.Equal(got, c.want) {
			t.Errorf("in %.10q they are at %v, %v; want %v", c.text, got, ok, c.want)
		}
	}
}
