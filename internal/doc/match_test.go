package doc

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// moved is where every block with a text went: "a>a b>- c>x".
func moved(old, now *Doc) string {
	m := Match(old, now)
	var out []string
	for b := range old.All() {
		if !b.Holds() || b.Kind == Rule {
			continue
		}
		to := "-"
		if n := m.Block(b); n != nil {
			to = n.Text
			if n.Kind == Details || slices.ContainsFunc(now.Blocks, func(o *Block) bool { return o != n && o.Text == n.Text }) {
				to += fmt.Sprint(n.Key.N)
			}
		}
		out = append(out, b.Text+">"+to)
	}
	return strings.Join(out, " ")
}

func TestMatch(t *testing.T) {
	details := func(summary, body string) string {
		return "<details>\n" + summary + "\n\n" + body + "\n\n</details>\n\n"
	}
	for _, tt := range []struct{ name, old, now, want string }{
		{"nothing changed", "a\n\nb\n\nb\n\n- c", "a\n\nb\n\nb\n\n- c", "a>a b>b0 b>b1 c>c"},
		{"added above", "a\n\nb", "x\n\ny\n\na\n\nb", "a>a b>b"},
		{"rewritten", "a\n\nb\n\nc", "a\n\nx\n\nc", "a>a b>x c>c"},
		{"rewritten, and one added after", "a\n\nb\n\nc", "a\n\nx\n\ny\n\nc", "a>a b>x c>c"},
		{"deleted", "a\n\nb\n\nc", "a\n\nc", "a>a b>- c>c"},
		{"another kind", "a\n\nb\n\nc", "a\n\n# b\n\nc", "a>a b>- c>c"},
		{"swapped", "a\n\nb\n\nc", "c\n\nb\n\na", "a>a b>b c>c"},
		{"a heading renamed", "# a\n\nb\n\nc\n\n# d\n\ne", "# x\n\nb\n\nc\n\n# d\n\ne", "a>x b>b c>c d>d e>e"},
		{"a heading put above", "a\n\nb\n\nc", "# x\n\na\n\nb\n\nc", "a>a b>b c>c"},
		{"one more of the same before", "a\n\na\n\nb\n\na\n\nc", "a\n\na\n\na\n\nb\n\na\n\nc", "a>a1 a>a2 b>b a>a3 c>c"},
		{"one more of the same at the top", "a\n\nb", "a\n\na\n\nb", "a>a1 b>b"},
		{"rewritten beside what stays", "a\n\nb\n\nc\n\nd", "a\n\nx\n\nb\n\ny\n\nd", "a>a b>b c>y d>d"},
		{"rewritten in a list", "- a\n- b\n- c", "- a\n- x\n- c", "a>a b>x c>c"},
		{"details of one name put before", details("<summary>s</summary>", "a"), details("<summary>s</summary>", "x") + details("<summary>s</summary>", "a"), "s>s1 a>a"},
		{"details without a name put before", details("", "a"), details("", "x") + details("", "a"), "Details>Details0 a>a"},
		{"details with one text swapped", details("<summary>s</summary>", "a") + details("<summary>t</summary>", "a"),
			details("<summary>t</summary>", "a") + details("<summary>s</summary>", "a"), "s>s0 a>a t>t0 a>a"},
		{"a summary rewritten", details("<summary>s</summary>", "a"), details("<summary>t</summary>", "a"), "s>t0 a>a"},
		{"empty details with a new summary", "a\n\n<details><summary>s</summary></details>\n\nb", "a\n\n<details><summary>t</summary></details>\n\nb", "a>a s>t0 b>b"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := moved(mustParse(t, tt.old), mustParse(t, tt.now)); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// TestMatchDetails looks at which <details> is which by what is in them, where
// their texts do not tell.
func TestMatchDetails(t *testing.T) {
	d := func(summary, body string) string {
		return "<details><summary>" + summary + "</summary>\n\n" + body + "\n\n</details>\n\n"
	}
	for name, tt := range map[string]struct {
		old, now string
		want     []int // the index in the new one of each block of the old
	}{
		"same text, other names": {d("s", "a") + d("t", "a"), d("t", "a") + d("s", "a"), []int{1, 0}},
		"same names":             {d("s", "a") + d("s", "b"), d("s", "x") + d("s", "a") + d("s", "b"), []int{1, 2}},
		"same names, swapped":    {d("s", "a") + d("s", "b"), d("s", "b") + d("s", "a"), []int{1, 0}},
		"one parted in two":      {d("s", "a\n\nb\n\nc\n\nd\n\ne"), d("s", "a\n\nd\n\ne") + d("s", "b\n\nc"), []int{0}},
		"no names":               {d("", "a") + d("", "b"), d("", "x") + d("", "a") + d("", "b\n\nc"), []int{1, 2}},
	} {
		old, now := mustParse(t, tt.old), mustParse(t, tt.now)
		m := Match(old, now)
		for i, want := range tt.want {
			if got := slices.Index(now.Blocks, m.Block(old.Blocks[i])); got != want {
				t.Errorf("%s: block %d is now %d, want %d", name, i, got, want)
			}
		}
	}
}

func TestMatchPlace(t *testing.T) {
	old := mustParse(t, "one two three\n\n    gone\n\n日本語\n\nlast")
	now := mustParse(t, "# new\n\none 2 and three\n\n日木語")
	m := Match(old, now)
	for _, tt := range []struct {
		block, off int
		want       string
	}{
		{0, 0, "one 2 and three 0"},
		{0, 4, "one 2 and three 4"},
		{0, 5, "one 2 and three 4"},
		{0, 8, "one 2 and three 10"},
		{0, 13, "one 2 and three 15"},
		{2, 3, "日木語 3"},
		{2, 6, "日木語 6"},
	} {
		p := m.Place(Place{Key: old.Blocks[tt.block].Key, Off: tt.off, Part: 0.5})
		b := now.Block(p.Key)
		if b == nil {
			t.Fatalf("%+v is nowhere", tt)
		}
		if got := fmt.Sprint(b.Text, " ", p.Off); got != tt.want {
			t.Errorf("byte %d of %q is now %s, want %s", tt.off, old.Blocks[tt.block].Text, got, tt.want)
		}
	}
	old, now = mustParse(t, "a\n\n# b\n\nc"), mustParse(t, "a\n\nc")
	if p := Match(old, now).Place(Place{Key: old.Blocks[1].Key, Off: 1}); p.Key != now.Blocks[1].Key || p.Off != 0 {
		t.Errorf("what is gone is at %+v", p)
	}
	now = mustParse(t, "a")
	if p := Match(old, now).Place(Place{Key: old.Blocks[1].Key}); p.Key != now.Blocks[0].Key || p.Off != 1 {
		t.Errorf("what is gone at the end is at %+v", p)
	}
	if p := Match(old, mustParse(t, "")).Place(Place{Key: old.Blocks[1].Key}); p != (Place{}) {
		t.Errorf("a place in nothing is %+v", p)
	}
}

func checkMatch(t testing.TB, old, now *Doc) *Moves {
	t.Helper()
	m := Match(old, now)
	seen := map[*Block]bool{}
	for b := range old.All() {
		n := m.Block(b)
		if n == nil {
			continue
		}
		if seen[n] || n.Kind != b.Kind || now.Block(n.Key) != n {
			t.Fatalf("%s %.40q became %s %.40q", kindNames[b.Kind], b.Text, kindNames[n.Kind], n.Text)
		}
		seen[n] = true
	}
	return m
}

func FuzzMatch(f *testing.F) {
	for i, s := range seeds {
		f.Add(s, seeds[(i+1)%len(seeds)], uint16(i))
	}
	f.Add("a\n\nb\n\nb", "b\n\na\n\nb\n\nb", uint16(1))
	f.Fuzz(func(t *testing.T, a, b string, at uint16) {
		old, now := mustParse(t, a), mustParse(t, b)
		m := checkMatch(t, old, now)
		for k := range old.All() {
			p := m.Place(Place{Key: k.Key, Off: int(at) % (len(k.Text) + 1)})
			if n := now.Block(p.Key); n == nil && len(now.Blocks) > 0 || n != nil && (p.Off < 0 || p.Off > len(n.Text)) {
				t.Fatalf("a place in %.40q went to %+v", k.Text, p)
			}
		}
		same := checkMatch(t, old, old)
		for k := range old.All() {
			if same.Block(k) != k {
				t.Fatalf("%s %.40q is not itself", kindNames[k.Kind], k.Text)
			}
		}
	})
}

// TestMatchLarge has documents of nothing but the same.
func TestMatchLarge(t *testing.T) {
	const limit = 3 * time.Second
	for name, s := range map[string]string{"paragraphs": "a\n\n", "details": "<details>\n\n</details>\n\n"} {
		old := mustParse(t, strings.Repeat(s, 9_000))
		now := mustParse(t, "b\n\n"+strings.Repeat(s, 4_000)+"c\n\n"+strings.Repeat(s, 4_500))
		start := used(t)
		checkMatch(t, old, now)
		if d := used(t) - start; d > limit {
			t.Errorf("%s: took %v", name, d)
		}
	}
}
