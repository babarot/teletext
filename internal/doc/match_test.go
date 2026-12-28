package doc

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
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

// TestMatchAcrossDetails has text come into a <details> or leave it, as when the
// line that ends one is taken away or added. What there is one of in both
// versions is itself, wherever it is.
func TestMatchAcrossDetails(t *testing.T) {
	open := func(s string) string { return "<details><summary>" + s + "</summary>\n\n" }
	const end = "</details>\n\n"
	for _, tt := range []struct{ name, old, now, want string }{
		{"the end is taken away", open("s") + "a\n\nb\n\n" + end + "c\n\nd\n\n# e", open("s") + "c\n\nd\n\n# e", "s>s0 a>- b>- c>c d>d e>e"},
		{"the end is taken away, and nothing else", open("s") + "a\n\n" + end + "c\n\nd", open("s") + "a\n\nc\n\nd", "s>s0 a>a c>c d>d"},
		{"an end is added", open("s") + "a\n\nb\n\nc\n\nd", open("s") + "x\n\ny\n\n" + end + "c\n\nd", "s>s0 a>x b>y c>c d>d"},
		{"out of the inner one", open("s") + open("t") + "a\n\nb\n\n" + end + "c\n\n" + end + "d", open("s") + open("t") + "x\n\n" + end + "b\n\nc\n\n" + end + "d",
			"s>s0 t>t0 a>x b>b c>c d>d"},
		{"into the inner one", open("s") + open("t") + "a\n\n" + end + "b\n\nc\n\n" + end + "d", open("s") + open("t") + "b\n\n" + end + "c\n\n" + end + "d",
			"s>s0 t>t0 a>- b>b c>c d>d"},
		{"out of both", open("s") + open("t") + "a\n\nb\n\n" + end + end + "c", open("s") + open("t") + "x\n\n" + end + end + "b\n\nc", "s>s0 t>t0 a>x b>b c>c"},
		{"from one to the other", open("s") + "a\n\nb\n\n" + end + open("t") + "c\n\n" + end, open("s") + "x\n\n" + end + open("t") + "b\n\nd\n\n" + end,
			"s>s0 a>x b>b t>t0 c>d"},
		{"two change places", open("s") + "a\n\n" + end + open("t") + "b\n\n" + end, open("s") + "b\n\n" + end + open("t") + "a\n\n" + end, "s>s0 a>a t>t0 b>b"},
		// Which of several it is cannot be told, and each <details> keeps its own
		{"the same twice, and one goes out", open("s") + "a\n\n" + end + "b\n\nb", open("s") + "b\n\n" + end + "b", "s>s0 a>b0 b>- b>b"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			old, now := mustParse(t, tt.old), mustParse(t, tt.now)
			if got := moved(old, now); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
			checkMatch(t, old, now)
		})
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

// TestMatchPlaceInLines is at the start of a line, marked with |, of a text that
// changes around it. The mark in what it became is where that is now.
func TestMatchPlaceInLines(t *testing.T) {
	for _, tt := range []struct{ name, old, now string }{
		{"a line before it", "one\n|two\nlast", "one\nnew\n|two\nlast"},
		{"one that begins the same", "one\n|two\nlast", "one\ntwice\n|two\nlast"},
		{"one of the same indent", "f {\n|    b()\n}", "f {\n    a()\n|    b()\n}"},
		{"several of them", "f {\n|    b()\n}", "f {\n    a()\n    c()\n    bb()\n|    b()\n}"},
		{"one that says the same", "f {\n|    b()\n}", "f {\n    b()\n|    b()\n}"},
		{"Japanese", "一\n|日本語\n終", "一\n日木語\n|日本語\n終"},
		{"Japanese that shares two bytes", "一\n|本\n終", "一\n木\n|本\n終"},
		{"Japanese that ends the same", "あ、|い、う", "あ、い、え、|い、う"},
		{"words in a paragraph", "one |two three", "one to twenty |two three"},
		{"at the start of the text", "|    b()\nlast", "    a()\n|    b()\nlast"},
		{"at the end of the text", "one\n|two", "one\n|two\nthree"},
		{"at the end, being there", "one\n|", "one\n|two\n"},
		{"at the end, the same once more", "a\n|a\na\n", "a\n|a\na\na\n"},
		{"before the last, which it begins with", "one\n|two", "one\ntwo or more\n|two"},
		{"at the end of the last line", "one\n|two", "one\n|two or more"},
		{"after it", "one\n|two\nlast", "one\n|two\nnew\nlast"},
		{"the line before is gone", "f {\n    a()\n|    b()\n}", "f {\n|    b()\n}"},
		{"it is gone", "f {\n|    a()\n    b()\n}", "f {\n|    b()\n}"},
		{"it is gone at the end", "one\ntwo\n|three", "one\ntwo\n|"},
		{"what follows is gone", "one\n|two\nthree", "one\n|two\n"},
		{"the line before is another", "f {\n    a()\n|    b()\n}", "f {\n    long()\n|    b()\n}"},
		{"lines before and after", "a\nb\n|c\nd\ne", "a\nnew\nb\n|c\nd\nnew\ne"},
		{"far into the line", "a\nb\nsome 日|本\nd\ne", "a\nnew\nb\nsome 日|本\nd\nnew\ne"},
		{"at the end of the line", "a\nb\nc|\nd\ne", "a\nnew\nb\nc|\nd\nnew\ne"},
		{"right before it and after", "a\n|c\nd\ne", "a\nnew\n|c\nd\nnew\ne"},
		{"the same indent, and after", "a\n|  c\nd\ne", "a\n  b\n|  c\nd\nnew\ne"},
		{"some are gone", "a\nb\nc\n|d\ne\nf\ng", "a\nc\n|d\ne\ng"},
		{"it is another, and lines before", "a\nb\nc\n|d\ne", "a\nnew\nb\nc\n|other\ne\nnew"},
		{"another far into it", "a\nb\nc\nd|d\ne", "a\nnew\nb\nc\n|other\ne\nnew"},
		{"another after one that is there twice", "a\nb\n}\n|d\n}\ne", "a\nnew\nb\n}\n|other\n}\nnew\ne"},
		{"one that is there twice", "a\nb\n}\nc\n|}\ne", "a\nnew\nb\n}\nc\n|}\nnew\ne"},
		{"it is gone, and lines before", "a\nb\n|c\nd\ne", "a\nnew\nb\n|d\nnew\ne"},
		{"the last is gone, and lines before", "a\nb\nc\n|d", "a\nnew\nb\nc|"},
		{"cells of a table", "h\ti\n1\tx\n2\t|x\n3\tx\n4\tx", "h\ti\nn\tx\n1\tx\n2\t|x\n3\tx\nn\tx\n4\tx"},
		{"the only empty line", "a\nb\n|\nc\nd\ne\n", "a\nb\nx\ny\n|\nc\nd\nnew\ne\n"},
		{"the only empty line, up to the end", "a\nb\n|\nc\nd\n", "a\nx\nb\ny\n|\nc\nd\nnew\n"},
		{"after the last line", "a\nb\n\nc\n|", "a\nx\nb\n\nc\nnew\n|"},
		{"the line before is several", "f {\n    a()\n|    b()\n}", "f {\n    x()\n    y()\n|    b()\n}"},
	} {
		old, off := strings.Replace(tt.old, "|", "", 1), strings.Index(tt.old, "|")
		now, want := strings.Replace(tt.now, "|", "", 1), strings.Index(tt.now, "|")
		if got := carry(old, now, off); got != want {
			t.Errorf("%s: byte %d of %q is byte %d of %q, want %d", tt.name, off, old, got, now, want)
		}
	}
}

// TestCarryFar has a line be another after so many that are gone that the one
// before them is not looked for.
func TestCarryFar(t *testing.T) {
	gone := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintln(&b, "gone", i)
		}
		return b.String()
	}
	for _, tt := range []struct {
		lines int
		want  string
	}{{near / 2, "other"}, {near * 2, "new"}} {
		old, now := "a\nb\nkept\n"+gone(tt.lines), "a\nnew\nb\nkept\nother\nlast\nnew"
		if got := lineAt(now, carry(old+"this\nlast", now, len(old))); got != tt.want {
			t.Errorf("after %d lines that are gone it is at %q, want %q", tt.lines, got, tt.want)
		}
	}
	// In a text that is too large the line itself is found, and no other
	large := strings.Repeat("the same\n", tooLarge/9)
	old, now := "a\nkept\nthis\n"+large+"z", "a\nnew\nkept\nthis\n"+large+"new\nz"
	if got := lineAt(now, carry(old, now, 7)); got != "this" {
		t.Errorf("in a large text it is at %q", got)
	}
	now = "a\nnew\nkept\nother\n" + large + "new\nz"
	if got := lineAt(now, carry(old, now, 7)); got != "new" {
		t.Errorf("in a large text what is gone is at %q", got)
	}
}

// TestCarryAtRandom adds to texts that say the same again and again, and takes
// away from them, where it cannot be told what the change was.
func TestCarryAtRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 1)) //nolint:gosec // it is to be the same each time
	some := func(n int) string {
		var b strings.Builder
		for range r.IntN(n) {
			b.WriteString([]string{"a", "\n", " ", "日", "木", "本"}[r.IntN(6)])
		}
		return b.String()
	}
	for range 20_000 {
		a, b, x := some(6), some(6), some(5)
		long, short := a+x+b, a+b
		for off := range len(short) + 1 {
			if off < len(short) && !utf8.RuneStart(short[off]) {
				continue
			}
			// All that follows is there, or all that was before, or the
			// line itself
			is := carry(short, long, off)
			if is < 0 || is > len(long) {
				t.Fatalf("%q in %q: byte %d is byte %d", x, long, off, is)
			}
			was, in := lineWith(short, off)
			if now, at := lineWith(long, is); now == was && at == in {
				continue
			}
			if long[is:] != short[off:] && long[:is] != short[:off] {
				t.Fatalf("%q in %q: byte %d is byte %d", x, long, off, is)
			}
			if off >= len(a) && !strings.HasPrefix(long, short) && long[is:] != short[off:] {
				t.Fatalf("%q added to %q at %d: byte %d is byte %d", x, short, len(a), off, is)
			}
		}
		for off := range len(long) + 1 {
			is := carry(long, short, off)
			if is < 0 || is > len(short) || is < len(short) && !utf8.RuneStart(short[is]) && (off == len(long) || utf8.RuneStart(long[off])) {
				t.Fatalf("%q taken from %q: byte %d is byte %d", x, long, off, is)
			}
		}
		if is := carry(a+x, b, len(a)); is < 0 || is > len(b) {
			t.Fatalf("%q to %q: byte %d is byte %d", a+x, b, len(a), is)
		}
	}
}

// TestPlaces has many places go to the next version at once, and each to where it
// goes alone.
func TestPlaces(t *testing.T) {
	r := rand.New(rand.NewPCG(2, 2)) //nolint:gosec // it is to be the same each time
	some := func(n int) string {
		var b strings.Builder
		for range n {
			switch r.IntN(6) {
			case 0:
				fmt.Fprintf(&b, "# %d\n\n", r.IntN(9))
			case 1:
				b.WriteString("```\n")
				for range r.IntN(30) {
					fmt.Fprintf(&b, "%s日 %d\n", strings.Repeat(" ", r.IntN(3)), r.IntN(20))
				}
				b.WriteString("```\n\n")
			default:
				fmt.Fprintf(&b, "word %d\nand 本 %d\n\n", r.IntN(9), r.IntN(9))
			}
		}
		return b.String()
	}
	for range 200 {
		before, after := some(5), some(5)
		old, now := mustParse(t, before+some(4)+after), mustParse(t, before+some(4)+after)
		m := Match(old, now)
		places := []Place{{}}
		for b := range old.All() {
			for range 3 {
				places = append(places, Place{Key: b.Key, Off: r.IntN(len(b.Text) + 1), Part: r.Float64()})
			}
		}
		for i, p := range m.Places(places) {
			if alone := m.Place(places[i]); p != alone {
				t.Fatalf("%+v goes to %+v, and alone to %+v", places[i], p, alone)
			}
		}
	}
	if got := Match(mustParse(t, "a"), mustParse(t, "b")).Places(nil); len(got) != 0 {
		t.Errorf("no places are %v", got)
	}
}

// TestPlacesLarge has a thousand places in one large piece of code that changed
// at both ends.
func TestPlacesLarge(t *testing.T) {
	const limit = 5 * time.Second
	var b strings.Builder
	for i := range 60_000 {
		fmt.Fprintf(&b, "line %d of code that is long\n", i)
	}
	old := mustParse(t, "```\n"+b.String()+"```")
	now := mustParse(t, "```\nnew\n"+strings.Replace(b.String(), "line 30000 ", "line x ", 1)+"end\n```")
	places := make([]Place, 1000)
	for i := range places {
		places[i] = Place{Key: old.Blocks[0].Key, Off: i * len(old.Blocks[0].Text) / len(places)}
	}
	m := Match(old, now)
	start := used(t)
	got := m.Places(places)
	if d := used(t) - start; d > limit {
		t.Errorf("it took %v", d)
	}
	for i, p := range got {
		was, in := lineWith(old.Blocks[0].Text, places[i].Off)
		if is, at := lineWith(now.Blocks[0].Text, p.Off); (is != was || at != in) && !strings.HasPrefix(was, "line 30000 ") {
			t.Fatalf("%q byte %d is now %q byte %d", was, in, is, at)
		}
	}
}

// lineWith is the line that a byte is in, and how far into it.
func lineWith(s string, at int) (string, int) {
	from := strings.LastIndexByte(s[:at], '\n') + 1
	return lineAt(s, from), at - from
}

// FuzzCarry has a place be in what a text became, and not within a character.
func FuzzCarry(f *testing.F) {
	f.Add("a\nb\n|c\nd", "a\nnew\nb\nc\nnew\nd", 4)
	f.Add("日\n本\n木\n", "木\n日\n語\n本\n", 3)
	f.Add("木\n惬\n", "本\n", 3)
	f.Add("木\n本\n", "木\n日\n語\n本\n", 3)
	f.Add("}\n}\n\n}", "\n}\n\n\n}\n", 2)
	f.Fuzz(func(t *testing.T, old, now string, off int) {
		if !utf8.ValidString(old) || !utf8.ValidString(now) {
			t.Skip()
		}
		off = min(max(off, 0), len(old))
		for off < len(old) && !utf8.RuneStart(old[off]) {
			off++
		}
		is := carry(old, now, off)
		if is < 0 || is > len(now) || is < len(now) && !utf8.RuneStart(now[is]) {
			t.Fatalf("byte %d of %q is byte %d of %q", off, old, is, now)
		}
		// A line that is there once in each is found again
		once := func(s, line string) bool {
			n := 0
			for l := range strings.SplitSeq(s, "\n") {
				if l == line {
					n++
				}
			}
			return n == 1
		}
		l, in := lineWith(old, off)
		if l == "" || old == now || !once(old, l) || !once(now, l) {
			return
		}
		if to, at := lineWith(now, is); to != l || at != in {
			t.Fatalf("byte %d of %q, byte %d of %q, is byte %d of %q in %q", off, old, in, l, at, to, now)
		}
	})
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
