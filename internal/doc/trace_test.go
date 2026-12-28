package doc

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// marked is a document and the place in it that | marks.
func marked(t *testing.T, src string) (*Doc, Place) {
	t.Helper()
	before, _, ok := strings.Cut(src, "|")
	if !ok {
		t.Fatalf("no mark in %q", src)
	}
	// The end of what is before the mark is easiest found in the text
	d := mustParse(t, strings.Replace(src, "|", "", 1))
	var at Place
	for b := range d.All() {
		if !b.Holds() {
			continue
		}
		for off := range len(b.Text) + 1 {
			if off < len(b.Text) && !utf8.RuneStart(b.Text[off]) {
				continue
			}
			if b.SourceOf(off) == len(before) {
				return d, Place{Key: b.Key, Off: off}
			}
		}
	}
	t.Fatalf("the mark of %q is nowhere", src)
	return d, at
}

func where(d *Doc, p Place) string {
	b := d.Block(p.Key)
	if b == nil {
		return "nowhere"
	}
	return b.Text[:p.Off] + "|" + b.Text[p.Off:]
}

// TestFind has a place be found again by its trace in another version.
func TestFind(t *testing.T) {
	const filler = "Filler that is long enough to tell of, and says %d.\n\n"
	fill := func(from, n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, filler, from+i)
		}
		return b.String()
	}
	code := func(lines ...string) string { return "```\n" + strings.Join(lines, "\n") + "\n```\n" }
	var many []string
	for i := range 40 {
		many = append(many, fmt.Sprintf("    call(%d) // one of the many lines of this code", i))
	}
	long := strings.Join(many, "\n")
	comment := "// a comment that each of the functions begins with, always"
	for _, tt := range []struct{ name, old, now string }{
		{"nothing changed", "a\n\nb |c", "a\n\nb |c"},
		{"lines above", fill(0, 3) + "The |place", "new\n\n" + fill(10, 5) + fill(0, 3) + "The |place"},
		{"lines above are gone", fill(0, 5) + "The |place", fill(4, 1) + "The |place"},
		{"it is rewritten in part", fill(0, 2) + "The first part of a paragraph, and |the second part of it stays.\n\n" + fill(2, 2),
			"New.\n\n" + fill(0, 2) + "Another first part, and |the second part of it stays.\n\n" + fill(2, 2)},
		{"what follows is rewritten", fill(0, 2) + "The first part of a paragraph, and |the second part of it stays.\n\n" + fill(2, 2),
			"New.\n\n" + fill(0, 2) + "The first part of a paragraph, and |nothing else.\n\n" + fill(2, 2)},
		{"all of it is rewritten", fill(0, 2) + "|Some words.\n\n" + fill(2, 2), "New.\n\n" + fill(0, 2) + "|Others.\n\n" + fill(2, 2)},
		{"it is gone", fill(0, 2) + "Some |words.\n\n" + fill(2, 2), "New.\n\n" + fill(0, 2) + strings.Replace(fill(2, 1), "F", "|F", 1) + fill(3, 1)},
		{"it is gone at the end", fill(0, 2) + "Some |words.", "New.\n\n" + fill(0, 1) + "Filler that is long enough to tell of, and says 1.|"},
		{"it moved below another heading", "# A\n\n" + fill(0, 2) + "Words that are |there once only.\n\n# B\n\n" + fill(2, 2),
			"# A\n\n" + fill(0, 2) + "# B\n\n" + fill(2, 2) + "Words that are |there once only."},
		{"one of the same", "# A\n\nSame.\n\n# B\n\nS|ame.\n\n# C\n\nSame.", "# A\n\nSame.\n\nSame.\n\nSame.\n\n# B\n\nS|ame.\n\n# C\n\nSame."},
		{"one of the same, with a new heading", "# A\n\none\n\nSame.\n\ntwo\n\n# B\n\nthree\n\nS|ame.\n\nfour", "# X\n\nSame.\n\none\n\nSame.\n\ntwo\n\n# Y\n\nthree\n\nS|ame.\n\nfour"},
		{"by the heading", "# A\n\na\n\n# B\n\nb\n\nc\n\nd |e", "# A\n\nx\n\ny\n\nz\n\n# B\n\nf\n\ng\n\n|h"},
		{"by the line", "a\n\nb\n\nc |d", "x\n\ny\n\n|z\n\nw"},
		{"a line of code", "# h\n\n" + code(long, "before()", "    |x()", "after()") + "\nafter", "# h\n\n" + code("new()", long, "other()", "    |x()", "another()") + "\nafter"},
		{"a line of code, and a comment is elsewhere too",
			code(comment, "one()", long, comment, "|two()", "end()"), code(comment, "one()", long, "// new", "|two()", "fin()")},
		{"a line of code that is there often", code("a()", "}", long, "b()", "|}", "c()"), code("x()", "a()", "}", long, "b()", "|}", "d()")},
		{"a line of code that is gone", code("a()", long, "b()", "|x()", "c()", "d()"), code("new()", "a()", long, "e()", "|c()", "d()")},
		{"the last lines of code are gone", code("a()", long, "b()", "|x()"), code("new()", "a()", long, "b()|")},
		{"Japanese", "一\n\nここは長い段落で、書き換えられる前の文。|残る文はこれである。\n\n二", "零\n\n一\n\nここは短い。|残る文はこれである。\n\n二"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			old, at := marked(t, tt.old)
			now, want := marked(t, tt.now)
			got := now.Find(old.Traces([]Place{at}), false)[0]
			if got.Key != want.Key || got.Off != want.Off {
				t.Errorf("it is at %q, want %q", where(now, got), where(now, want))
			}
			if same := old.Find(old.Traces([]Place{at}), true)[0]; same != at {
				t.Errorf("without a change it is at %+v, not at %+v", same, at)
			}
		})
	}
}

// some is a document of n blocks, some of which say the same.
func someBlocks(r *rand.Rand, n int) []string {
	words := strings.Fields("reader place keeps the text file when it was saved again and more lines come above 位置を 覚えて 開き直す 文書の 続きから")
	say := func(k int) string {
		var b strings.Builder
		for range k {
			b.WriteString(words[r.IntN(len(words))] + " ")
		}
		return strings.TrimSpace(b.String())
	}
	var out []string
	for i := range n {
		switch r.IntN(8) {
		case 0:
			out = append(out, "## "+say(2))
		case 1:
			out = append(out, "- "+say(3)+"\n- "+say(2)+"\n- ok")
		case 2:
			out = append(out, "```\n"+say(6)+"\n"+say(4)+"\n}\n```")
		case 3:
			out = append(out, "Note")
		default:
			out = append(out, fmt.Sprint(say(10+r.IntN(40)), " ", i, "."))
		}
	}
	return out
}

// TestFindAtRandom changes documents, and holds what a trace leads to against
// what is known with both versions at hand.
func TestFindAtRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // it is to be the same each time
	kept, found := 0, 0
	for range 200 {
		src := someBlocks(r, 60)
		next := append([]string(nil), src...)
		for range 1 + r.IntN(8) {
			at := r.IntN(len(next))
			switch r.IntN(4) {
			case 0:
				next = append(next[:at:at], append(someBlocks(r, 1+r.IntN(4)), next[at:]...)...)
			case 1:
				next = append(next[:at:at], next[at+1:]...)
			default:
				if !strings.HasPrefix(next[at], "```") { // else the end of the code may go
					w := strings.Split(next[at], " ")
					w[len(w)-1] = "edited"
					next[at] = strings.Join(w, " ")
				}
			}
		}
		old, now := mustParse(t, strings.Join(src, "\n\n")), mustParse(t, strings.Join(next, "\n\n"))
		m := Match(old, now)
		var places []Place
		for b := range old.All() {
			if b.Holds() {
				places = append(places, Place{Key: b.Key, Off: cut(b.Text, r.IntN(len(b.Text)+1))})
			}
		}
		traces := old.Traces(places)
		for i, p := range old.Find(traces, false) {
			if p != places[i] {
				t.Fatalf("%q is found as %q in the same text", where(old, places[i]), where(old, p))
			}
		}
		for i, p := range now.Find(traces, false) {
			b := old.Block(places[i].Key)
			to := m.Block(b)
			if to == nil || to.Text != b.Text || len(b.Text) < telling {
				continue
			}
			kept++
			if n := now.Block(p.Key); n != nil && n.Text == b.Text && p.Off == places[i].Off {
				found++
			}
		}
	}
	if kept < 5000 || found != kept {
		t.Errorf("%d of %d places in what is still there were found", found, kept)
	}
}

// TestTraceTellsNothing looks for the text in what is written of a place.
func TestTraceTellsNothing(t *testing.T) {
	d := mustParse(t, "# Heading secret\n\nParagraph secret, which is long enough for all of the prints.\n\n```\nfourth secret\nmore secret\n```\n\nEnd secret.")
	var places []Place
	for b := range d.All() {
		for off := range len(b.Text) + 1 {
			places = append(places, Place{Key: b.Key, Off: off})
		}
	}
	b, err := json.Marshal(d.Traces(places))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"secret", "Heading", "Paragraph", "fourth", "prints"} {
		if strings.Contains(string(b), s+" ") || strings.Contains(string(b), `"`+s+`"`) {
			t.Errorf("%q is in %s", s, b)
		}
	}
	var back []Trace
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	for i, p := range d.Find(back, false) {
		if p != places[i] {
			t.Fatalf("%+v is %+v after it was written and read", places[i], p)
		}
	}
}

// TestFindAnything has traces that no document made, as a file can say anything.
func TestFindAnything(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 4)) //nolint:gosec // it is to be the same each time
	docs := []*Doc{mustParse(t, ""), mustParse(t, "\n\n"), mustParse(t, walkthrough), mustParse(t, "日本語\n語\n\n```\na\nb\n```")}
	number := func() int {
		return []int{0, 1, -1, 3, 16, 48, 1 << 40, -1 << 40, r.IntN(200)}[r.IntN(9)]
	}
	for range 20_000 {
		from, d := docs[r.IntN(len(docs))], docs[r.IntN(len(docs))]
		var p Place
		for b := range from.All() {
			if r.IntN(5) == 0 {
				p.Key = b.Key
			}
		}
		x := from.Traces([]Place{p})[0]
		for _, at := range []*int{&x.Off, &x.Line, &x.Below, &x.In, &x.Ahead.Len, &x.Soon.Len, &x.Behind.Len} {
			if r.IntN(3) == 0 {
				*at = number()
			}
		}
		x.Part = float64(number())
		if r.IntN(3) == 0 {
			x.Key.Hash, x.Key.Kind = r.Uint64(), Kind(r.IntN(40)-5) //nolint:gosec // any will do
		}
		for _, unchanged := range []bool{false, true} {
			is := d.Find([]Trace{x}, unchanged)[0]
			b := d.Block(is.Key)
			switch {
			case b == nil && (is != Place{} || len(d.Blocks) > 0):
				t.Fatalf("%+v leads nowhere: %+v", x, is)
			case b != nil && (is.Off < 0 || is.Off > len(b.Text) || !unchanged && (is.Part < 0 || is.Part > 1)):
				t.Fatalf("%+v leads to %+v", x, is)
			}
		}
	}
}

// TestAlike has a heading come above what folds. Which of two of one name is which
// cannot be told then.
func TestAlike(t *testing.T) {
	fold := func(name, body string) string {
		return "<details><summary>" + name + "</summary>\n\n" + body + "\n\n</details>\n\n"
	}
	old := mustParse(t, "---\na: b\n---\n\n"+fold("s", "one")+fold("s", "two")+fold("t", "three")+"# h\n\n"+fold("u", "four"))
	now := mustParse(t, "---\na: c\n---\n\nnew\n\n# x\n\n"+fold("s", "one")+fold("s", "two")+fold("t", "three")+"# y\n\n"+fold("v", "four"))
	var keys []Key
	for _, b := range old.Blocks {
		if b.Kind == Details || b.Kind == Front {
			keys = append(keys, b.Key)
		}
	}
	var got []string
	for _, b := range now.Alike(keys) {
		if b == nil {
			got = append(got, "-")
			continue
		}
		got = append(got, fmt.Sprint(kindNames[b.Kind], " ", b.Text))
	}
	want := fmt.Sprint([]string{kindNames[Front] + " " + now.Blocks[0].Text, "-", "-", "details t", "-"})
	if s := fmt.Sprint(got); s != want {
		t.Errorf("they are %s, want %s", s, want)
	}
	for i, b := range old.Alike(keys) {
		if b == nil || b.Key != keys[i] {
			t.Errorf("%+v is not itself", keys[i])
		}
	}
}

// TestTracesStay fails when a hash is made in another way. Then the traces in the
// files of all users find nothing, though no text has changed. If that has to
// be, count up the version of those files, and write the new number here.
func TestTracesStay(t *testing.T) {
	d := mustParse(t, walkthrough)
	var places []Place
	for b := range d.All() {
		places = append(places, Place{Key: b.Key, Off: cut(b.Text, len(b.Text)/2)})
	}
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "%+v", d.Traces(places))
	const want = 0x35cb67ed9a8b3e08
	if got := h.Sum64(); got != want {
		t.Errorf("the traces are %#x and were %#x", got, uint64(want))
	}
}

// TestFindLarge checks that a place takes no longer to find for there being many,
// or for much that is the same. Eight times as many in eight times as much text
// take some ten or twenty times as long, and more than 64 times when all of the
// text is looked at for each. It is the one against the other, since how long
// either takes is up to the machine.
func TestFindLarge(t *testing.T) {
	for name, make := range map[string]func(n int) []string{
		"large": func(n int) []string { return someBlocks(rand.New(rand.NewPCG(5, 6)), n) }, //nolint:gosec // it is to be the same each time
		"same":  func(n int) []string { return slices.Repeat([]string{"Note"}, n) },
		"code":  func(n int) []string { return []string{"```\n" + strings.Repeat("}\n\nend\n", 2*n) + "```"} },
	} {
		took := func(n int) time.Duration {
			r := rand.New(rand.NewPCG(7, 8)) //nolint:gosec // it is to be the same each time
			src := make(n)
			old := mustParse(t, strings.Join(src, "\n\n"))
			for i := range src {
				if i%7 == 0 {
					src[i] = "x " + src[i]
				}
			}
			now := mustParse(t, "new\n\n"+strings.Join(src, "\n\n"))
			blocks := slices.Collect(old.All())
			var places []Place
			for range n / 8 {
				b := blocks[r.IntN(len(blocks))]
				places = append(places, Place{Key: b.Key, Off: r.IntN(len(b.Text) + 1)})
			}
			traces, least := old.Traces(places), time.Hour
			for range 3 {
				start := used(t)
				now.Find(traces, false)
				least = min(least, used(t)-start)
			}
			return least
		}
		few, many := took(1000), took(8000)
		if t.Log(name, few, many); many > 40*few {
			t.Errorf("%s: 1000 take %v, and 8000 take %v", name, few, many)
		}
	}
}
