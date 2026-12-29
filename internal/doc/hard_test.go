package doc

import (
	"fmt"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// filled is s over and over, up to n bytes.
func filled(s string) func(n int) string {
	return func(n int) string { return strings.Repeat(s, max(n, 0)/len(s)+1)[:max(n, 0)] }
}

// hard are texts that made some Markdown parser take time that grows faster
// than their size, or could make one.
var hard = []struct {
	name string
	text func(n int) string
}{
	{"open brackets", filled("[")},
	{"open images", filled("![")},
	{"open links", filled("[a](")},
	{"open links in angles", filled("[a](<b")},
	{"open titles", filled("[a](b \"")},
	{"open links with text", filled("[a](b")},
	{"brackets in brackets", func(n int) string { return strings.Repeat("[", n/2) + strings.Repeat("]", n/2) }},
	{"links in links", func(n int) string { return strings.Repeat("[", n/5) + "a" + strings.Repeat("](b)", n/5) }},
	{"images in images", func(n int) string { return strings.Repeat("![", n/6) + "a" + strings.Repeat("](b)", n/6) }},
	{"more and more backticks", func(n int) string {
		var b strings.Builder
		for i := 1; b.Len() < n; i++ {
			b.WriteString(strings.Repeat("`", i) + "a")
		}
		return b.String()[:n]
	}},
	{"backticks that do not match", filled("`a``")},
	{"emphasis in words", filled("a**b_c")},
	{"open emphasis", filled("*a_ ")},
	{"emphasis in emphasis", func(n int) string { return strings.Repeat("*a **b ", n/14) + strings.Repeat("b** a* ", n/14) }},
	{"stars", filled("*")},
	{"three stars", filled("***a ")},
	{"tildes", filled("~~a ~b ")},
	{"less than", filled("<")},
	{"open tags", filled("a <a ")},
	{"open comments", filled("a <!-- ")},
	{"open instructions", filled("a <? ")},
	{"open declarations", filled("a <!A ")},
	{"open cdata", filled("a <![CDATA[ ")},
	{"open attributes", filled("a <a b='")},
	{"tags in a block", filled("<div a='\n")},
	{"open tags in a block", filled("<div <a b=\"<a b='")},
	{"comments", filled("<!-- a -->\n\n")},
	{"links with titles", filled("[a](b 'c') ")},
	{"attributes", filled("<p a=b>\n")},
	{"attributes of one tag", func(n int) string { return "<p " + filled("a=b ")(n-4) + ">" }},
	{"details in details", filled("<details><summary>")},
	{"details in blocks", filled("<details>\n\n")},
	{"open scripts", filled("a <script> ")},
	{"scripts", filled("a <script>b</script> ")},
	{"open scripts before one end", func(n int) string { return filled("a <script> ")(n-9) + "</script>" }},
	{"scripts in images", func(n int) string { return strings.Repeat("![<script>", n/14) + strings.Repeat("](b)", n/14) }},
	{"styles in a comment", func(n int) string { return "a <style><!-- " + filled("</style><style>")(n-20) + "-->" }},
	{"ends of a style in a comment", func(n int) string { return "a <style><!-- " + filled("</style> <a b=' <a b=\"")(n-20) + "-->" }},
	{"tags in a comment with the end of a style", func(n int) string { return "a <style><!-- </style>" + filled("<a b=' ' c='")(n-26) + "-->" }},
	{"anchors", filled("<p><a href='x'>")},
	{"quote in quote", filled("> ")},
	{"quote in quote by line", func(n int) string {
		var b strings.Builder
		for i := 1; b.Len() < n; i++ {
			b.WriteString(strings.Repeat(">", i%300) + "a\n")
		}
		return b.String()[:n]
	}},
	{"list in list", func(n int) string { return strings.Repeat("- ", n/2) + "a" }},
	{"list in list by line", func(n int) string {
		var b strings.Builder
		for i := 0; b.Len() < n; i++ {
			b.WriteString(strings.Repeat("  ", i%300) + "- a\n")
		}
		return b.String()[:n]
	}},
	{"list, quote and number", filled("> - 1. ")},
	{"one long list", filled("- a\n")},
	{"empty items", filled("-\n\n")},
	{"lists of other marks", filled("- a\n+ b\n* c\n")},
	{"footnote in footnote", filled("[^a]: ")},
	{"footnotes", filled("[^a]: b\n")},
	{"notes on a footnote", func(n int) string { return filled("[^a] ")(n-10) + "\n\n[^a]: b" }},
	{"table of empty cells", func(n int) string {
		return strings.Repeat("|a", n/8) + "\n" + strings.Repeat("|-", n/8) + "\n" + strings.Repeat("|\n", n/4)
	}},
	{"long table", func(n int) string { return "|a|b|\n|-|-|\n" + filled("|x|y|\n")(n-12) }},
	{"wide table", func(n int) string {
		return strings.Repeat("|a", n/6) + "\n" + strings.Repeat("|-", n/6) + "\n" + strings.Repeat("|b", n/6)
	}},
	{"table of long words", func(n int) string {
		return "|a|b|\n|-|-|\n|" + strings.Repeat("x", n/2) + "|" + strings.Repeat("y", n/2) + "|"
	}},
	{"pipes in code", func(n int) string { return "|a|b|\n|-|-|\n|`" + filled("\\|")(n-15) }},
	{"rows of dashes", filled("a|b\n-|x\n")},
	{"link definitions", filled("[a]: b\n")},
	{"many link definitions", func(n int) string {
		var b strings.Builder
		for i := 0; b.Len() < n; i++ {
			fmt.Fprintf(&b, "[%d]: [%d]\n", i, i+1)
		}
		return b.String()[:n]
	}},
	{"definitions with open titles", filled("[a]: b \"\n")},
	{"open labels", filled("[a\n")},
	{"links to one definition", func(n int) string { return filled("[a] ")(n-2010) + "\n\n[a]: /" + strings.Repeat("b", 2000) }},
	{"paragraphs of one definition", func(n int) string { return filled("[a]\n\n")(n-2010) + "\n\n[a]: /" + strings.Repeat("b", 2000) }},
	{"definition that is too long", func(n int) string { return filled("[a]\n\n")(n/2) + "\n\n[a]: /" + strings.Repeat("b", n/2-10) }},
	{"addresses", filled("http://a.b ")},
	{"an address of brackets", filled("http://a.b/(")},
	{"www", filled("www.")},
	{"mail", filled("a.b-@")},
	{"entities", filled("&amp;&#x;&a")},
	{"open math", filled("$a ")},
	{"open display math", filled("a $$b ")},
	{"open math blocks", filled("$$\na\n")},
	{"open math in round brackets", filled(`\(a `)},
	{"open math in square brackets", filled(`\[a `)},
	{"open math in backticks", filled("$`a ")},
	{"open math that ends nowhere", func(n int) string { return strings.Repeat("\\["+strings.Repeat("a", 20)+"\n", min(n/23, maxLines-9)) }},
	{"open math in items", func(n int) string { return strings.Repeat("- \\[\n", n/8) + strings.Repeat("a\n", n/6) + "\\]" }},
	// One that is any longer is no heading.
	{"headings under a long one", func(n int) string {
		return "<h1>\n\n" + strings.Repeat("a", 60_000) + "\n\n</h1>\n\n" + strings.Repeat("## x\n", min(n/10, maxLines-99))
	}},
	{"quotes that hide tags", filled(`<p " ="`)},
	{"open wiki links", filled("[[a|")},
	{"wiki links", filled("[[a|b]] ")},
	{"definitions that are none", func(n int) string { return "a\n" + filled(" : x\n")(n-2) }},
	{"definitions of nothing", func(n int) string { return "a\n" + filled(":\n")(n-2) }},
	{"definitions in definitions", func(n int) string { return "a\n" + filled(": ")(n-2) }},
	{"definitions in definitions by line", func(n int) string {
		var b strings.Builder
		for i := 0; b.Len() < n; i++ {
			b.WriteString(strings.Repeat("  ", i%300) + "a\n" + strings.Repeat("  ", i%300) + ": b\n")
		}
		return b.String()[:n]
	}},
	{"styles in tags", filled("a <b><i>")},
	{"names", filled("a <a id=b>")},
	{"open tables", filled("<table>\n\n")},
	{"headings of one name", filled("# a\n")},
	{"open paragraphs", filled("<p align=center>\n\n")},
	{"ends of paragraphs", filled("a </p> </details> ")},
	{"backslashes", filled("\\")},
	{"underlines", filled("a\n-\n")},
	{"short paragraphs", filled("ab\n\n")},
	{"text", filled("lorem ipsum dolor sit amet\n")},
	{"one line", filled("lorem ipsum dolor sit amet ")},
	{"one word", filled("x")},
	{"one long comment", func(n int) string { return "<!--" + filled("a\n\n")(n-4) }},
	{"spaces", filled(" ")},
	{"spaces at the ends", filled("a          \n")},
	{"tabs", filled("\ta\n")},
	{"deep code", filled("```\n\n")},
	{"wide characters", filled("日本語の")},
	{"accents on one letter", filled("\u0301")},
	{"joined emoji", filled("👩\u200d")},
	{"flags", filled("🇯🇵")},
	{"no width", filled("a\u200d")},
	{"broken text", filled("\xff\xe3 ")},
	{"zeros", filled("\x00")},
}

// used is how much of the processors the program has taken so far. That is of all
// its tests, so none of this package may run beside another.
func used(t *testing.T) time.Duration {
	t.Helper()
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		t.Fatal(err)
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

// took is how much of the processors the text takes to parse. The time on the
// clock depends on what else the computer does. Parse gives up on a document
// that takes too long, which would hide that from the test, so here its clock
// stands still.
func took(t *testing.T, src string) time.Duration {
	t.Helper()
	start := used(t)
	d, err := parse(t.Context(), src, func() time.Time { return time.Time{} })
	if err != nil {
		t.Fatal(err)
	}
	spent := used(t) - start
	check(t, d)
	return spent
}

// TestHardTexts looks for texts that take time that grows with the square of
// their size. Of a text four times as long, a parser that is quick takes four
// times as long, and up to eight with what else goes on. One that is not takes
// sixteen times as long, however quick the computer is.
//
// Some need to be large to be slow, or are kept quick by a limit that a small one
// does not reach. Those have a limit in time. So has one whose time rightly grows
// faster than its size, which is too near to sixteen times to be told from it.
func TestHardTexts(t *testing.T) {
	for _, c := range hard {
		size, limit := 0, 5*time.Second
		if strings.Contains(c.name, "definitions") || slices.Contains([]string{
			"quote in quote", "quote in quote by line", "list in list", "list in list by line", "list, quote and number", "footnote in footnote",
		}, c.name) {
			size = 512 << 10
		}
		if strings.Contains(c.name, "table") {
			size = maxBlock - 1 // a larger one is not read as a table
		}
		if strings.Contains(c.name, "a long one") || strings.Contains(c.name, "hide") {
			size = 512 << 10
		}
		// Each run of backticks is looked for once in all that follows, and four times
		// the size has twice as many: that is eight times as long. With the race
		// detector and coverage, as mise run test has them, it takes a tenth of a
		// second or two, and more than ten seconds when each backtick is looked for.
		// Without them that takes half a second and is not found.
		unmatched := c.name == "more and more backticks"
		if unmatched {
			size, limit = maxBlock-1, 2*time.Second
		}
		// As many lines as there can be: looking for the end from each of them
		// takes far longer than the limit, and else it is quick.
		if strings.Contains(c.name, "math that") {
			size = 1 << 20
		}
		if strings.Contains(c.name, "math in items") {
			size = 160 << 10
		}
		// These two take three seconds, and more than thirty when the time grows
		// with the square.
		if c.name == "headings under a long one" || c.name == "open math in items" {
			limit = 20 * time.Second
		}
		t.Run(c.name, func(t *testing.T) {
			if size > 0 {
				if d := took(t, c.text(size)); d > limit {
					t.Errorf("took %v", d)
				}
			}
			if !unmatched && !strings.Contains(c.name, "hide") { // which only the limit keeps quick
				grows(t, c.text)
			}
		})
	}
}

// grows fails when the time grows with the square of the size. Up to maxBlock a
// text can be one paragraph.
func grows(t *testing.T, text func(n int) string) {
	t.Helper()
	// What takes less than this is too short to tell. A busy computer can have a
	// text look slow, so then it is looked at again, and the least time counts.
	const most, unclear, rounds = 10, 50 * time.Millisecond, 5
	small, large := time.Hour, time.Hour
	for range rounds {
		if large = min(large, took(t, text(maxBlock-1))); large <= unclear {
			return
		}
		for range 2 {
			small = min(small, took(t, text(maxBlock/4)))
		}
		if large <= most*small {
			return
		}
	}
	t.Errorf("four times as much takes %v instead of %v", large, small)
}
