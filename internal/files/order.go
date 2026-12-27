package files

import (
	"cmp"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ByName compares two paths by the names of the files, and by their directories
// where those are the same. A number counts as one, so that 2.md comes before
// 10.md, and the case of letters does not count. Only a path and itself are the
// same.
func ByName(a, b string) int {
	return cmp.Or(
		natural(filepath.Base(a), filepath.Base(b)),
		natural(filepath.Dir(a), filepath.Dir(b)),
		strings.Compare(a, b),
	)
}

func natural(a, b string) int {
	for a != "" && b != "" {
		n, m := digits(a), digits(b)
		if n > 0 && m > 0 {
			// Of any length, so they are not read as numbers
			x, y := strings.TrimLeft(a[:n], "0"), strings.TrimLeft(b[:m], "0")
			if c := cmp.Or(cmp.Compare(len(x), len(y)), strings.Compare(x, y)); c != 0 {
				return c
			}
			a, b = a[n:], b[m:]
			continue
		}
		r, n := utf8.DecodeRuneInString(a)
		s, m := utf8.DecodeRuneInString(b)
		if c := cmp.Compare(unicode.ToLower(r), unicode.ToLower(s)); c != 0 {
			return c
		}
		a, b = a[n:], b[m:]
	}
	return cmp.Compare(len(a), len(b))
}

// digits is how many digits s begins with.
func digits(s string) int {
	return len(s) - len(strings.TrimLeft(s, "0123456789"))
}
