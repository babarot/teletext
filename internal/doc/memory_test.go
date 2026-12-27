package doc

import (
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"testing"
	"time"
)

// maxPeak is how much memory a document may take while it is parsed. As much
// again is left for laying it out, up to half a gigabyte in all.
const maxPeak = 350 << 20

// packed fills a document up to its limits: parts of nearly maxBlock, each of
// s over and over between a start and an end. There is room for a definition.
func packed(start, s, end string) string {
	part := start + strings.Repeat(s, (maxBlock-1-len(start)-len(end))/len(s)) + end + "\n\n"
	return strings.Repeat(part, maxBytes/len(part)-1)
}

// full are documents of the largest size that is formatted, or as many lines,
// each of nothing but one thing.
var full = []struct {
	name   string
	src    func() string
	always bool // it is looked at in every test: one for each limit that ends it
}{
	{"items in items", func() string { return strings.Repeat(strings.Repeat("- ", maxDepth)+"a\n", maxLines-1) }, true},
	{"rules", func() string { return packed("", "<hr>", "") }, true},
	{"links", func() string { return packed("", "[a](b) ", "") }, false},
	{"links in emphasis", func() string { return packed("", "*[a](b)* ", "") }, false},
	{"emphasis", func() string { return packed("", "*a* ", "") }, false},
	{"emphasis in emphasis", func() string { return packed("", "*a **b*** ", "") }, false},
	{"escapes", func() string { return packed("", `\*a`, "") }, false},
	{"characters by name", func() string { return packed("", "&lt;a", "") }, false},
	{"open brackets", func() string { return packed("", "[", "") }, false},
	{"code spans", func() string { return packed("", "`a` ", "") }, false},
	{"images", func() string { return packed("", "![a](b)", "") }, false},
	{"tags", func() string { return packed("", "<b>a</b>", "") }, false},
	{"names", func() string { return packed("", "<a id=b>a", "") }, false},
	{"notes", func() string { return packed("", "[^a] ", "") + "[^a]: b" }, false},
	{"wiki links", func() string { return packed("", "[[a]] ", "") }, true},
	{"math", func() string { return packed("", "$a$ ", "") }, false},
	{"paragraphs in tags", func() string { return packed("", "<p>a", "") }, false},
	{"items on lines", func() string { return strings.Repeat("- a\n", maxLines-1) }, false},
	{"details", func() string { return packed("", "<details></details>", "") }, false},
	{"empty cells", func() string {
		return strings.Repeat(strings.Repeat("|a", 999)+"\n"+strings.Repeat("|-", 999)+"\n"+strings.Repeat("|\n", 37)+"\n", 60)
	}, true},
	{"cells", func() string {
		return strings.Repeat(strings.Repeat("|a", 199)+"\n"+strings.Repeat("|-", 199)+"\n"+strings.Repeat(strings.Repeat("|b", 199)+"\n", 150)+"\n", 80)
	}, false},
	{"one long address", func() string { return packed("", "[a] ", "") + "[a]: /" + strings.Repeat("b", 2000) }, false},
	{"a long heading", func() string { return "<h1>\n\n" + packed("", "*a* ", "")[:maxBytes-200_000] + "</h1>" }, false},
	{"quotes in a heading", func() string { return "<h1>\n\n" + packed("> ", "*a* ", "")[:maxBytes-200_000] + "</h1>" }, false},
	{"names of images", func() string { return packed("", "![][a]", "") + "[a]: /" + strings.Repeat("b", 60_000) }, true},
	{"text", func() string { return packed("", "lorem ipsum ", "") }, false},
	{"paragraphs", func() string { return strings.Repeat("a\n\n", maxLines/2-1) }, false},
	{"lines", func() string { return strings.Repeat(strings.Repeat("a", 100)+"\n\n", maxLines/2-1) }, false},
	{"code", func() string { return packed("```\n", strings.Repeat("a", 200)+"\n", "```") }, false},
	{"tags that are open", func() string { return packed("", "<p>", "") }, false},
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

func TestMemory(t *testing.T) {
	for _, c := range full {
		if !c.always {
			continue
		}
		src := c.src()
		var d *Doc
		if peak := peakOf(func() { d = mustParse(t, src) }); peak > maxPeak {
			t.Errorf("%s: %d MB", c.name, peak>>20)
		}
		runtime.KeepAlive(d)
	}
}

// BenchmarkMemory measures all of them. Run it with -benchtime 1x.
func BenchmarkMemory(b *testing.B) {
	for _, c := range full {
		b.Run(strings.ReplaceAll(c.name, " ", "_"), func(b *testing.B) {
			src := c.src()
			for b.Loop() {
				var d *Doc
				peak := peakOf(func() { d = mustParse(b, src) })
				debug.FreeOSMemory()
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				b.ReportMetric(float64(peak>>20), "peak-MB")
				b.ReportMetric(float64(m.HeapAlloc>>20), "kept-MB")
				b.ReportMetric(float64(whys(d)), "unread")
				runtime.KeepAlive(src)
			}
		})
	}
}
