package doc

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestSeed makes documents once more, those too that there was no time for, or
// whose source is not the same once its lines were counted.
func TestSeed(t *testing.T) {
	t.Parallel()
	keys := func(d *Doc) (out []Key) {
		for b := range d.All() {
			out = append(out, b.Key)
		}
		return out
	}
	for _, src := range []string{"", "a\r\r\nb\r\n", "\ufeff\ufeff# a\n", strings.Repeat("# a\n\nb [c](d)\n\n- e\n\n", 20)} {
		for _, parts := range []int{0, 1, 7, 1000} {
			looks, start := 0, time.Now()
			was, err := parse(t.Context(), src, func() time.Time {
				if looks++; looks > parts+1 {
					return start.Add(maxTime + 1)
				}
				return start
			})
			if err != nil {
				t.Fatal(err)
			}
			is, err := was.Seed().Parse(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if is.Source() != was.Source() || !reflect.DeepEqual(keys(is), keys(was)) || is.Seed() != was.Seed() {
				t.Errorf("%.20q after %d parts is another document", src, parts)
			}
		}
	}
}
