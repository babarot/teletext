package layout

import (
	"math"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
)

// These are close to the limits up to which a document is formatted.
const (
	maxBlock = 64 << 10
	maxLines = 50_000
	maxBytes = 8 << 20
)

// packed fills a document with parts that are as large as a block can be, each
// of s over and over between a start and an end.
func packed(size int, start, s, end string) string {
	part := start + strings.Repeat(s, (maxBlock-1-len(start)-len(end))/len(s)) + end + "\n\n"
	return strings.Repeat(part, max(size/len(part)-1, 1))
}

// hard are documents that are a lot of work for their size, or could be.
var hard = []struct {
	name string
	text func(size int) string
	// memory is set for the one that takes the most of it, by far. With -v, all
	// of them are measured.
	memory bool
}{
	{"text", func(n int) string { return packed(n, "", "lorem ipsum ", "") }, false},
	{"Japanese", func(n int) string { return packed(n, "", "日本語の、文章「です」。", "") }, false},
	{"one word", func(n int) string { return packed(n, "", "x", "") }, false},
	{"marks that end no row", func(n int) string { return packed(n, "", "「", "") }, false},
	{"marks that start no row", func(n int) string { return packed(n, "", "。", "") }, false},
	{"spaces in code", func(n int) string { return packed(n, "`a", " ", "a`") }, false},
	{"accents on one letter", func(n int) string { return packed(n, "a", "\u0301", "") }, false},
	{"joined emoji", func(n int) string { return packed(n, "", "👩\u200d", "") }, false},
	{"flags", func(n int) string { return packed(n, "", "🇯🇵", "") }, false},
	{"signs", func(n int) string { return packed(n, "", "\u202e", "") }, false},
	{"zeros", func(n int) string { return packed(n, "", "\x00", "") }, false},
	{"links", func(n int) string { return packed(n, "", "[a](b) ", "") }, false},
	{"emphasis", func(n int) string { return packed(n, "", "*a* ", "") }, false},
	{"keys", func(n int) string { return packed(n, "", "<kbd>a</kbd>", "") }, false},
	{"small text", func(n int) string { return packed(n, "", "<sup>1</sup>", "") }, false},
	{"small text in one", func(n int) string { return packed(n, "<sup>", "1*2*", "</sup>") }, false},
	{"math", func(n int) string { return packed(n, "", "$a$ ", "") }, false},
	{"images", func(n int) string { return packed(n, "", "![a](b) ", "") }, true},
	{"notes", func(n int) string { return packed(n, "", "[^a] ", "") + "[^a]: b" }, false},
	{"breaks", func(n int) string { return packed(n, "", "<br>a", "") }, false},
	{"footnotes", func(n int) string {
		var b strings.Builder
		for i := range min(n/20, maxLines-9) {
			b.WriteString("[^" + text.Int(i).String() + "]: [^" + text.Int(i+1).String() + "]\n")
		}
		return b.String()
	}, false},
	{"paragraphs", func(n int) string { return strings.Repeat("a\n\n", min(n/3, maxLines/2-1)) }, false},
	{"items", func(n int) string { return strings.Repeat("- a\n", min(n/4, maxLines-1)) }, false},
	{"items in items", func(n int) string { return strings.Repeat(strings.Repeat("- ", 12)+"a\n", min(n/26, maxLines-1)) }, false},
	{"rules", func(n int) string { return packed(n, "", "<hr>", "") }, false},
	{"details", func(n int) string { return packed(n, "", "<details></details>", "") }, false},
	{"code", func(n int) string {
		return "```\n" + strings.Repeat(strings.Repeat("a b ", 50)+"\n", min(n, maxBlock-99)/201) + "```"
	}, false},
	{"lines of code", func(n int) string {
		return strings.Repeat("```\n"+strings.Repeat("\t\n", 2000)+"```\n\n", min(n/4010, maxLines/2005))
	}, false},
	{"a line of code", func(n int) string { return packed(n, "```\n", "\t", "\n```") }, false},
	{"too many lines", func(n int) string { return strings.Repeat("a b\n", maxLines+n/8) }, false},
	{"one line that is too large", func(n int) string { return strings.Repeat("ab\t", n/3) }, false},
	{"a long table", func(n int) string { return "|a|b|\n|-|-|\n" + strings.Repeat("|x|y|\n", min(n, maxBlock-99)/6) }, false},
	{"empty cells", func(n int) string {
		one := strings.Repeat("|a", 999) + "\n" + strings.Repeat("|-", 999) + "\n" + strings.Repeat("|\n", 37) + "\n"
		return strings.Repeat(one, min(max(n/len(one), 1), 60))
	}, false},
	{"cells", func(n int) string {
		one := strings.Repeat("|a", 199) + "\n" + strings.Repeat("|-", 199) + "\n" + strings.Repeat(strings.Repeat("|b", 199)+"\n", 150) + "\n"
		return strings.Repeat(one, min(max(n/len(one), 1), 80))
	}, false},
	{"long names of columns", func(n int) string {
		name := strings.Repeat("|"+strings.Repeat("a", 500), 60)
		return name + "\n" + strings.Repeat("|-", 60) + "\n" + strings.Repeat("|\n", 600)
	}, false},
	{"names of columns that take no cells", func(n int) string {
		return "|" + strings.Repeat("[\u0301](x)", 5000) + "|b|c|d|\n|---|---|---|---|\n" + strings.Repeat("|x|\n", 5000)
	}, false},
	{"cells of long words", func(n int) string {
		return "|a|b|\n|-|-|\n|" + strings.Repeat("x", 30_000) + "|" + strings.Repeat("y ", 15_000) + "|"
	}, false},
}

// used is how much of the processors the tests have taken so far. The time on
// the clock depends on what else the computer does.
func used(t testing.TB) time.Duration {
	t.Helper()
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		t.Fatal(err)
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

// TestHard looks for documents that take a time that grows faster than they do.
func TestHard(t *testing.T) {
	// With the race detector and coverage, as mise run test has them, each takes a
	// few seconds at most, and a layout that looks through all of a block for
	// every character of it more than five minutes. Without them that one takes 17
	// seconds and is not found.
	const limit = 30 * time.Second
	for _, c := range hard {
		t.Run(c.name, func(t *testing.T) {
			d := parse(t, c.text(256<<10))
			for _, o := range []Options{{Width: 3}, {Width: 80, Frame: Box, Numbers: true, Cut: true}} {
				start := used(t)
				l := lay(t, d, o)
				l.Pictures(0, 0, math.MaxInt)
				made := used(t) - start
				start = used(t)
				for i := range 5 {
					at := l.Len() / 5 * i
					l.Rows(at, at+50)
					p, _ := l.PlaceAt(at)
					l.RowOf(p)
					l.At(at, 5)
				}
				drawn := used(t) - start
				t.Logf("width %d: made in %v, %d rows, 5 screens in %v", o.Width, made, l.Len(), drawn)
				if made > limit || drawn > limit {
					t.Errorf("width %d: made in %v, 5 screens in %v", o.Width, made, drawn)
				}
			}
		})
	}
}

// long is a document of about 2 MB with some of everything.
func long(t testing.TB) *doc.Doc {
	t.Helper()
	_, blocks, _ := strings.Cut(read(t, "testdata/blocks.md"), "\n---\n")
	one := read(t, "../doc/testdata/walkthrough.md") + "\n\n" + blocks + "\n\n"
	// The lines are as long as they have to be for that many bytes to be read.
	one += strings.Repeat("A paragraph on one line with **some** words, and 日本語の文章も続きます。", 80) + "\n\n"
	d := parse(t, strings.Repeat(one, 2<<20/len(one)))
	if why := d.Why.String(); why != "" {
		t.Fatal(why)
	}
	return d
}

// quickest is the least of the processors that do takes in some tries. The others
// tell what else went on, such as the collecting of garbage.
func quickest(t *testing.T, do func()) time.Duration {
	t.Helper()
	least := time.Hour
	for range 20 {
		start := used(t)
		do()
		least = min(least, used(t)-start)
	}
	return least
}

// TestQuick folds and draws in a long document. That is to be over before the
// screen shows its next frame, in 16 milliseconds, which it is by far as long as it
// does not go through all of the document. So it is held against the time to lay
// out all of it, which is slower on a slow computer, and with the race detector and
// coverage, just as the folding is. It takes some 400 times as long as to fold, and
// more than 1,000 times as long as to draw a screen.
func TestQuick(t *testing.T) {
	t.Run("all", func(t *testing.T) { quick(t, long(t)) })
	t.Run("in details", func(t *testing.T) {
		quick(t, parse(t, "<details open>\n<summary>all</summary>\n\n"+long(t).Source()+"\n\n</details>"))
	})
}

func quick(t *testing.T, d *doc.Doc) {
	start := used(t)
	l := lay(t, d, Options{Width: 80})
	all := used(t) - start
	var details []*doc.Block
	for b := range d.All() {
		if b.Kind == doc.Details {
			details = append(details, b)
		}
	}
	if len(details) < 10 {
		t.Fatalf("%d details", len(details))
	}
	fold := func(b *doc.Block) {
		l.Fold(b, !l.Open(b))
		row, _ := l.RowOf(doc.Place{Key: b.Key})
		l.Rows(row, row+60)
		l.Pictures(0, 0, math.MaxInt)
	}
	// The first has all of the document in it in one of the tests.
	first := quickest(t, func() { fold(details[0]) })
	i := 0
	other := quickest(t, func() {
		i += 7
		fold(details[i%len(details)])
	})
	l.Reveal(doc.Place{Key: details[1].Key})
	screen := quickest(t, func() { l.Rows(l.Len()/2, l.Len()/2+60) })
	t.Logf("%d rows: laid out in %v, folded and drawn in %v and %v, a screen in %v", l.Len(), all, first, other, screen)
	if max(first, other) > all/50 {
		t.Errorf("folding took %v and %v, and to lay out everything %v", first, other, all)
	}
	if screen > all/100 {
		t.Errorf("drawing took %v, and to lay out everything %v", screen, all)
	}
}

func BenchmarkNew(b *testing.B) {
	d := long(b)
	b.ReportAllocs()
	for b.Loop() {
		lay(b, d, Options{Width: 80})
	}
}

func BenchmarkFold(b *testing.B) {
	d := long(b)
	l := lay(b, d, Options{Width: 80})
	var x *doc.Block
	for y := range d.All() {
		if y.Kind == doc.Details {
			x = y
		}
	}
	for b.Loop() {
		l.Fold(x, !l.Open(x))
	}
}

func BenchmarkRows(b *testing.B) {
	d := long(b)
	l := lay(b, d, Options{Width: 80})
	b.ReportAllocs()
	at := 0
	for b.Loop() {
		l.Rows(at, at+60)
		at = (at + 997) % l.Len()
	}
}

// peakOf is the most memory that is in use while do runs, garbage and all.
func peakOf(do func()) uint64 {
	debug.FreeOSMemory()
	used := func() uint64 {
		s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/heap/unused:bytes"}, {Name: "/memory/classes/heap/free:bytes"}}
		metrics.Read(s)
		return s[0].Value.Uint64() + s[1].Value.Uint64() + s[2].Value.Uint64()
	}
	done, peak := make(chan struct{}), make(chan uint64)
	go func() {
		most := used()
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				most = max(most, used())
			case <-done:
				peak <- max(most, used())
				return
			}
		}
	}()
	do()
	close(done)
	return <-peak
}

// TestMemory reads the largest documents and lays them out, in half a gigabyte.
func TestMemory(t *testing.T) {
	for _, c := range hard {
		if !c.memory && !testing.Verbose() {
			continue
		}
		src := c.text(maxBytes - 99)
		var l *Layout
		// Two cells is where text takes the most rows.
		var parsed uint64
		peak := peakOf(func() {
			d := parse(t, src)
			parsed = live()
			l = lay(t, d, Options{Width: 2})
		})
		t.Logf("%s: %d MB at most, %d of the document, %d of both", c.name, peak>>20, parsed>>20, live()>>20)
		if peak > 500<<20 {
			t.Errorf("%s: %d MB", c.name, peak>>20)
		}
		runtime.KeepAlive(l)
	}
}

func live() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

// BenchmarkShift draws the longest line of code there can be at its far end.
func BenchmarkShift(b *testing.B) {
	l := lay(b, parse(b, "```\n"+strings.Repeat("ab日", maxBlock/5-9)+"\n```"), Options{Width: 80, Cut: true})
	l.Shift(maxBlock)
	for b.Loop() {
		l.Rows(0, 1)
	}
}
