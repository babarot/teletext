package doc

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
)

func mustParse(t testing.TB, src string) *Doc {
	t.Helper()
	d, err := Parse(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

var kindNames = map[Kind]string{Paragraph: "para", Heading: "heading", Code: "code", List: "list", Item: "item", Quote: "quote",
	Table: "table", Rule: "rule", Details: "details", Picture: "picture", Definitions: "defs", Term: "term",
	Description: "desc", Footnote: "note", Front: "front", Source: "source"}

// outline is a tree in one line: `quote(para "a" para "b")`.
func outline(blocks []*Block) string {
	var out []string
	for _, b := range blocks {
		s := kindNames[b.Kind]
		if b.Text != "" {
			s += fmt.Sprintf(" %q", b.Text)
		}
		if len(b.Kids) > 0 {
			s += "(" + outline(b.Kids) + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestOutline(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"nothing", "", ""},
		{"blank", " \n\n", ""},
		{"a paragraph", "a *b* `c`\nd", `para "a b c d"`},
		{"wide lines", "日本\n語 a\nb、\n「c", `para "日本語 a b、「c"`},
		{"breaks", "a  \nb\\\nc<br>d", `para "a\nb\nc\nd"`},
		{"breaks at the ends", "<br>a<br>", `para "a"`},
		{"spaces", "a   b\t c", `para "a b c"`},
		{"escapes", `\*a\* &amp; &copy;&nbsp;b \d &no; &semi;`, "para \"*a* & ©\\u00a0b \\\\d &no; ;\""},
		{"headings", "# a\n\nb\n===\n\n## c ##", `heading "a" heading "b" heading "c"`},
		{"code", "```go x\na\n\n\tb\n```\n\n    c\n     d", `code "a\n\n\tb" code "c\n d"`},
		{"code spans", "`` a ` b `` `c\nd`", "para \"a ` b c d\""},
		{"lists", "- a\n- b\n  - c\n\n    d\n\n3. e", `list(item(para "a") item(para "b" list(item(para "c" para "d")))) list(item(para "e"))`},
		{"an empty item", "- \n- a", `list(item item(para "a"))`},
		{"quotes", "> a\n> > b\n\nc", `quote(para "a" quote(para "b")) para "c"`},
		{"a rule", "a\n\n---\n\n***", `para "a" rule rule`},
		{"a table", "|a|b|\n|-|-|\n|`c\\|d`|\n||*e*|f|", `table "a\tb\nc|d\t\n\te"`},
		{"a heading before a table", "a|b\n-|-\nc|d\n---\n", `table "a\tb\nc\td" rule`},
		{"footnotes", "a[^1] [^2]\n\n[^1]: b\n\n    c", `para "a1 [^2]" note(para "b" para "c")`},
		{"definitions", "a\nb\n: c\n\n  d\n: e", `defs(term "a" term "b" desc(para "c" para "d") desc(para "e"))`},
		{"links", "[a](b \"c\") <http://d.e> [f] www.g.h\n\n[f]: i", `para "a http://d.e f www.g.h"`},
		{"an image", "![a *b*](c)", `picture`},
		{"an image in a link", "[![a](b)](c)", `picture`},
		{"two images", "![a](b)\n![](c/d.png)", `para "a d.png"`},
		{"an image in text", "a ![b](c) d", `para "a b d"`},
		{"mermaid and math", "```mermaid\na\n```\n\n~~~ TeX\nb\n~~~\n\n$$\nc\nd\n$$\n\n\\[e\\]", `picture "a" picture "b" picture "c\nd" picture "e"`},
		{"math in a quote", "> $$\n> a\n> $$\n> b", `quote(picture "a" para "b")`},
		{"math right after text", "a\n$$b$$\nc", `para "a" picture "b" para "c"`},
		{"math that is not closed", "$$\na\n\nb\n$$", `para "$$ a" para "b $$"`},
		{"math in a line", "$a$ $`b`$ \\(c\\) $$d$$ x$e$ $5 and $10 日$f$本 $g $", `para "a b c d x$e$ $5 and $10 日f本 $g $"`},
		{"math over lines", "$a\nb$ and \\$c$", `para "a b and $c$"`},
		{"wiki links", "[[a]] [[b#c|d e]] [[]] [[f", `para "a d e [[]] [[f"`},
		{"a wiki link in a table", "|a|\n|-|\n|[[b\\|c]]|", `table "a\nc"`},
		{"an alert", "> [!note]\n> a\n\n> [!NOTE] b\n\n> [!WARNING]", `quote(para "a") quote(para "[!NOTE] b") quote`},
		{"tasks", "- [x] a\n- [ ] b", `list(item(para "a") item(para "b"))`},
		{"yaml", "---\na: b\n---\n# c", `front "a: b" heading "c"`},
		{"toml", "+++\n[a]\nb = 1\n+++\n", `front "[a]\nb = 1"`},
		{"rules and no settings", "---\n\na\n\n---\n", `rule para "a" rule`},
		{"what looks like a definition below a table", "a\nb|c\n-|-\n: d\n\ne", `para "a" table "b\tc" para ": d" para "e"`},
		{"the same with nothing before the table", "b|c\n-|-\n: d", `table "b\tc" para ": d"`},
		{"what is too far in for a definition", "a\nb|c\n-|-\n : d", `para "a" table "b\tc\n: d\t"`},
		{"definitions below what is no table", "a\nb|c|d\n-|-\n: e", `defs(term "a" term "b|c|d" term "-|-" desc(para "e"))`},
		{"a table with cells that are not there", "a\n|b||\n|-|-|\n: d\n\ne\n|b\\|c|\n|-|\n: d", `para "a" table "b\t" para ": d" para "e" table "b|c" para ": d"`},
		{"link definitions", "[a]: b\n[c]: d\ne [a]", `para "e a"`},

		{"html", "<div>\n  a <b>b</b>\n</div>\n<!-- c\n\nd -->\n", `para "a b"`},
		{"a comment in a line", "<p>a <!-- b\nc --> d</p>", `para "a d"`},
		{"scripts", "<script>\na\n\nb</script>\n\n<style>c</style>\n\nd", `para "d"`},
		{"scripts in a line", "before <script>hello</script> after <style>x{}</style> end", `para "before after end"`},
		{"scripts in capitals and with attributes", "a <SCRIPT type=\"b\" src='>'>c</Script > d <Style\nmedia=e>f</STYLE> g", `para "a d g"`},
		{"scripts over lines", "a<script>\nb  \nc\\\nd\n</script>e\nf", `para "ae f"`},
		{"what is of Markdown in a script", "a <script>*b* `c` $d$ [e](f) ![g](h) <http://i> [[j]] www.k.l &amp; <br><b><img src=m></script> n", `para "a n"`},
		{"marks that begin or end in a script", "*a <script>b* c</script> d <style>*e</style> f* [g <script>h](i) j</script> k", `para "a d f g k"`},
		{"a script ends at its first end", "a <script>b<script>c</script>d</script> e", `para "a d e"`},
		{"a script and a style in each other", "a <script>b<style>c</script>d</style> e <style><script></style>f</script> g", `para "a d e f g"`},
		{"a script that is not closed", "a <script>b *c* `</script>` d\n\ne</script> f", `para "a b c </script> d" para "e f"`},
		{"one that is closed and one that is not", "a <script>b</script> c <script>d <style>e", `para "a c d e"`},
		{"an end before the start", "a </script> b <script> c", `para "a b c"`},
		{"nothing but a script in a line", "*<script>a</script>*\n\nb", `para "b"`},
		{"an end in a comment", "a <style>p{content:\"<!--\"}</style><!-- note --> b <style>c</style> d", `para "a b d"`},
		{"an end in a comment and no other", "a <script><!-- b </SCRIPT > c --> d", `para "a d"`},
		{"an end in an attribute", "a <script><b c=\"</script>\">d", `para "a d"`},
		{"an end in the start itself", "a <script b=\"</script>\">c", `para "a c"`},
		{"what only looks like an end", "a <script>b</scripts> </ script> <!--</script--> c</script> d", `para "a d"`},
		{"a script in a heading", "# a <script>b</script> c\n\nd <style>e</style>\n---", `heading "a c" heading "d"`},
		{"a script in a table", "|a <script>b</script>|c <script>d|\n|-|-|\n|e</script>|f|", `table "a\tc d\ne\tf"`},
		{"a script in the text of an image", "a ![b <script>c</script> d <script>e](f) g </script> h", `para "a b d e g h"`},
		{"an end in the text of an image", "a <script>b ![c</script>](d) e", `para "a b c e"`},
		{"a script in a list and a quote", "- a <script>b</script>\n\n> c <style>d\n> e</style> f", `list(item(para "a")) quote(para "c f")`},
		{"html headings", "<h2 align=\"center\">a</h2>\n\n<h1>\n\n![b](c)\n\nd</h1>", `heading "a" heading "b\nd"`},
		{"a heading that is not closed", "<h2>a\n\nb", `heading "a" para "b"`},
		{"a number in a tag", "<h2>1. a</h2>\n<p>- b</p>", `heading "1. a" para "- b"`},
		{"what looks like a definition in a tag", "<p>[1]: a</p>\n<p>[^1]: b</p>", `para "[1]: a" para "[^1]: b"`},
		{"tags that split", "<ul><li>a</li><li>b</li></ul>", `para "a" para "b"`},
		{"pre", "<pre lang=\"go\"><b>a</b>\n\n &lt;b</pre>", `code "a\n\n <b"`},
		{"hr", "<p>a</p><hr><p>b", `para "a" rule para "b"`},
		{"an html table", "<table>\n<tr>\n\n<td>a\n\n</table>\n\nb", `code "<table>\n<tr>\n\n<td>a\n\n</table>" para "b"`},
		{"an html table in a tag", "<div>\n<table>\n\n<td>a\n\n</table>\n</div>\n\nb", `code "<table>\n\n<td>a\n\n</table>" para "b"`},
		{"a table that is not closed", "<table>\n<td>a\n\nb", `para "a" para "b"`},
		{"an image in tags", "<p align=center>\n  <a href=a><img src=b alt=c></a>\n</p>", `picture`},

		{"details", "<details>\n<summary>a <b>b</b></summary>\n\nc\n\n- d\n\n</details>\n\ne", `details "a b"(para "c" list(item(para "d"))) para "e"`},
		{"details in one block", "<details><summary>a</summary>b</details>c", `details "a"(para "b") para "c"`},
		{"two starts in a block", "<details>\n<summary>a</summary>\n<details>\n<summary>b</summary>\n\nc\n\n</details>\n</details>\n\nd", `details "a"(details "b"(para "c")) para "d"`},
		{"two starts in a row", "<details>\n<details>\n\na\n\n</details>\n</details>", `details "Details"(details "Details"(para "a"))`},
		{"details that are not closed", "<details>\n\na\n\nb", `details "Details"(para "a" para "b")`},
		{"an end too many", "a\n\n</details>\n\nb", `para "a" para "b"`},
		{"details in a quote", "> <details>\n>\n> a\n\nb\n\n</details>", `quote(details "Details"(para "a")) para "b"`},
		{"an end in a paragraph", "<details>\n\na </details>\n\nb", `details "Details"(para "a") para "b"`},
		{"a start in a paragraph", "<details>\n\na <details> b\n\n</details>\n\nc\n\n</details>\n\nd", `details "Details"(para "a b" para "c") para "d"`},
		{"a summary over blocks", "<details>\n<summary>\n\n### a\n\n</summary>\n\nb\n\n</details>", `details "a"(para "b")`},
		{"a heading in a summary", "<details><summary><h3>1. a</h3></summary>\n\nb\n</details>", `details "1. a"(para "b")`},
		{"a summary that is not closed", "<details>\n<summary>a\n\nb\n</details>\n\nc", `details "a"(para "b") para "c"`},
		{"a summary by itself", "<summary>a</summary>", `para "a"`},
		{"text after a table and a comment", "<div><table>\n\n<td></table> a\n\n<div><!--\n\nb --> c *d*", `code "<table>\n\n<td></table>" para "a" para "c d"`},
		{"an alert after tags", "- <p>a</p>\n\n  > [!TIP]\n  > b", `list(item(para "a" quote(para "b")))`},
		{"details in an item", "- <details>\n  <summary>a</summary>\n\n  b\n\n  </details>\n- c", `list(item(details "a"(para "b")) item(para "c"))`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := mustParse(t, tt.src)
			if got := outline(d.Blocks); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
			check(t, d)
		})
	}
}

// TestNothingOfAScript has no link, image or name come from what is left out.
func TestNothingOfAScript(t *testing.T) {
	d := mustParse(t, "a <script>[b](c) ![d](e) <a href=f>g</a> <i id=h></script> i [j](k)")
	if len(d.Links) != 1 || d.Links[0].Dest != "k" || len(d.Images) != 0 || len(d.Blocks[0].Spans) != 1 {
		t.Errorf("got the links %+v, the images %+v and the spans %+v", d.Links, d.Images, d.Blocks[0].Spans)
	}
	if _, ok := d.Target("h"); ok {
		t.Error("a place in the script has a name")
	}
	// What begins before it is of the text that is seen, and stays
	d = mustParse(t, "[a <script>b](c)</script> d <script>[e</script> f](g)")
	if got := outline(d.Blocks); got != `para "a d f"` || len(d.Links) != 1 || d.Links[0].Dest != "c" || d.Links[0].From != 0 || d.Links[0].To != 2 {
		t.Errorf("got %s with the links %+v", got, d.Links)
	}
}

// check looks at what is so of every document.
func check(t testing.TB, d *Doc) {
	t.Helper()
	src := d.Source()
	keys := map[Key]bool{}
	var walk func(parent *Block, blocks []*Block, from, to, depth int)
	walk = func(parent *Block, blocks []*Block, from, to, depth int) {
		for _, b := range blocks {
			switch b.Kind {
			case Item, Quote, Footnote, Description, Details:
				if depth+1 > maxDepth {
					t.Fatalf("%s is nested too deeply", kindNames[b.Kind])
				}
			}
			if b.Parent != parent || keys[b.Key] || d.Block(b.Key) != b {
				t.Fatalf("%s %.40q: a wrong parent or key", kindNames[b.Kind], b.Text)
			}
			keys[b.Key] = true
			if b.From < from || b.To > to || b.From > b.To {
				t.Fatalf("%s %.40q is at %d to %d, in %d to %d", kindNames[b.Kind], b.Text, b.From, b.To, from, to)
			}
			from = b.To
			checkText(t, d, b)
			inner := depth
			switch b.Kind {
			case Item, Quote, Footnote, Description, Details:
				inner++
			}
			walk(b, b.Kids, b.From, b.To, inner)
		}
	}
	walk(nil, d.Blocks, 0, len(src), 0)
	for _, l := range d.Links {
		if l.Block == nil || d.Block(l.Block.Key) != l.Block || l.From > l.To || int(l.To) > len(l.Block.Text) {
			t.Fatalf("a link to %.40q is nowhere", l.Dest)
		}
	}
	for name, p := range d.names {
		b := d.Block(p.Key)
		if b == nil || p.Off < 0 || p.Off > len(b.Text) {
			t.Fatalf("%.40q goes nowhere", name)
		}
	}
}

func checkText(t testing.TB, d *Doc, b *Block) {
	t.Helper()
	last := 0
	for off := range len(b.Text) + 1 {
		at := b.SourceOf(off)
		if at < b.From || at > b.To || at < last {
			t.Fatalf("%s %.40q: byte %d is at %d after %d, in %d to %d", kindNames[b.Kind], b.Text, off, at, last, b.From, b.To)
		}
		last = at
	}
	for _, r := range b.runs {
		if b.Text[r.at:r.at+r.n] != d.src[r.src:r.src+r.n] {
			t.Fatalf("%.40q is not %.40q", b.Text[r.at:r.at+r.n], d.src[r.src:r.src+r.n])
		}
	}
	end := int32(0)
	for _, s := range b.Spans {
		if s.From < end || s.To <= s.From || int(s.To) > len(b.Text) || int(s.Link) >= len(d.Links) || int(s.Image) >= len(d.Images) ||
			s.Style == 0 && s.Link < 0 && s.Image < 0 {
			t.Fatalf("%.40q: span %v after %d", b.Text, s, end)
		}
		end = s.To
	}
	if b.Table != nil {
		end := int32(0)
		for _, row := range b.Table.Rows {
			if len(row) != len(b.Table.Align) {
				t.Fatalf("a row of %d cells in %d columns", len(row), len(b.Table.Align))
			}
			for _, c := range row {
				if c.From < end || c.To < c.From || int(c.To) > len(b.Text) {
					t.Fatalf("a cell at %v after %d", c, end)
				}
				end = c.To
			}
		}
	}
	shown := Show(b.Text)
	for _, r := range shown.Line().String() {
		if unicode.IsControl(r) {
			t.Fatalf("%q is drawn", r)
		}
	}
}

// TestLines looks for the line of every word: each is named after its own.
func TestLines(t *testing.T) {
	src := strings.Join([]string{
		"---", "l2: l2", "---",
		"l4 *l4*", "l5 [l5](x 'l0') &amp; l5", "l6 \\* `l6", "l7` <b>l7</b>", "",
		"## l9 ##", "",
		"l11", "===", "",
		"| l14 | l14 |", "|---|---|", "| l16 | `l16\\|l16` |", "|     | l17 |", "",
		"> l19", "> l20", ">", "> ```", "> l23", ">   l24", "> ```", "",
		"1. l27", "   l28", "", "   - l30", "\tl31", "",
		"<details>", "<summary>l34 <b>l34</b>", "l35</summary>", "", "l37", "l38 </details>", "",
		"<div>", "l41 &lt; l41", "", "l43", "</div>", "",
		"<pre>", "l47", "l48</pre>", "",
		"$$", "l51", "l52", "$$", "",
		"$l55", "l56$ [[x|l56]]", "",
		"l58", ": l59", "", "[^1]: l61", "    l62", "", "```", "", "l66", "```",
		"",
		"    l69", "", "\tl71",
	}, "\n")
	d := mustParse(t, src)
	check(t, d)
	seen := map[string]bool{}
	for b := range d.All() {
		for i := 0; i < len(b.Text); i++ {
			if b.Text[i] != 'l' {
				continue
			}
			end := i + 1
			for end < len(b.Text) && b.Text[end] >= '0' && b.Text[end] <= '9' {
				end++
			}
			word := b.Text[i:end]
			seen[word] = true
			for off := i; off < end; off++ {
				if got := fmt.Sprintf("l%d", d.LineOf(Place{Key: b.Key, Off: off})); got != word {
					t.Errorf("%s in %s %q is on line %s", word, kindNames[b.Kind], b.Text, got)
				}
			}
		}
	}
	for i, line := range strings.Split(src, "\n") {
		if w := fmt.Sprintf("l%d", i+1); strings.Contains(line, w) && !seen[w] {
			t.Errorf("%s is not read", w)
		}
	}
	empty := mustParse(t, "a\n\n| a |\n|-|\n| b |\n| |\n")
	table := empty.Blocks[1]
	if got := empty.LineOf(Place{Key: table.Key, Off: int(table.Table.Rows[2][0].From)}); got != 6 {
		t.Errorf("an empty cell is on line %d", got)
	}
}

func TestLineEndings(t *testing.T) {
	d := mustParse(t, "\ufeff# a\r\n\r\nb\r\nc\r\n")
	if got := outline(d.Blocks); got != `heading "a" para "b c"` {
		t.Error(got)
	}
	if got := d.LineOf(Place{Key: d.Blocks[1].Key, Off: 2}); got != 4 {
		t.Errorf("c is on line %d", got)
	}
}

func styleOf(b *Block, word string) (Style, *Span) {
	at := strings.Index(b.Text, word)
	for i, s := range b.Spans {
		if int(s.From) <= at && at+len(word) <= int(s.To) {
			return s.Style, &b.Spans[i]
		}
	}
	return 0, nil
}

func TestStyles(t *testing.T) {
	d := mustParse(t, "aa *bb **cc*** ~~dd~~ `ee` $ff$ $$gg$$ <kbd>hh</kbd> <mark>ii</mark> x<sub>jj</sub><sup>kk</sup> <u>ll</u><ins>mm</ins> <s>nn</s> <code>oo</code> **pp\nqq**\n\n[^r]: x")
	for word, want := range map[string]Style{"aa": 0, "bb": Italic, "cc": Italic | Bold, "dd": Strike, "ee": CodeSpan, "ff": Math, "gg": Math | Display,
		"hh": Kbd, "ii": Mark, "jj": Sub, "kk": Sup, "ll": Underline, "mm": Underline, "nn": Strike, "oo": CodeSpan, "pp qq": Bold} {
		if got, _ := styleOf(d.Blocks[0], word); got != want {
			t.Errorf("%s has %b, want %b", word, got, want)
		}
	}
}

func TestLinks(t *testing.T) {
	d := mustParse(t, "[aa](b) [cc *dd*][x] <ee@f.g> https://h.i [[jj#k]] [^1] <a href=\"l&amp;m\">nn</a> [](none)\n\n[![o](p)](q)\n\n[x]: <r s> 't'\n[^1]: u")
	var got []string
	for _, l := range d.Links {
		got = append(got, fmt.Sprintf("%s>%s %t %s", l.Block.Text[l.From:l.To], l.Dest, l.Wiki, l.Note))
	}
	want := []string{"aa>b false ", "cc dd>r s false ", "ee@f.g>mailto:ee@f.g false ", "https://h.i>https://h.i false ",
		"jj#k>jj#k true ", "1> false 1", "nn>l&m false ", ">q false "}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if p := d.Blocks[1].Picture; p == nil || p.Kind != FromImage || d.Images[p.Image].Src != "p" || d.Images[p.Image].Alt != "o" || d.Links[p.Link].Dest != "q" {
		t.Errorf("the picture is %+v", p)
	}
	if _, s := styleOf(d.Blocks[0], "dd"); s == nil || s.Link != 1 || s.Style != Italic {
		t.Errorf("dd is %v", s)
	}
	if n := d.Note("1"); n == nil || outline(n.Kids) != `para "u"` {
		t.Errorf("the footnote is %v", n)
	}
}

func TestImages(t *testing.T) {
	d := mustParse(t, "<picture>\n<source media=\"(prefers-color-scheme: dark)\" srcset=\"d.png 1x, e.png 2x\">\n<source media=\"(prefers-color-scheme: light)\" srcset=\"l.png\">\n<img src=\"a.png\" alt=\"b\" width=\"50%\">\n</picture>\n\n![c][x]\n\n[x]: y")
	want := []Image{{Alt: "b", Src: "a.png", Dark: "d.png", Light: "l.png", Width: "50%"}, {Alt: "c", Src: "y"}}
	if !slices.Equal(d.Images, want) || len(d.Blocks) != 2 || d.Blocks[0].Kind != Picture || d.Blocks[0].Picture.Link != -1 {
		t.Errorf("got %+v in %s", d.Images, outline(d.Blocks))
	}
}

func TestAttributes(t *testing.T) {
	d := mustParse(t, "> [!TIP]\n> a\n\n7) b\n8) c\n\n- [x] d\n\n- [ ] e\n\n<details open><summary>f</summary></details>\n\n"+
		"<div align=\"right\">\n\n## g\n\n</div>\n\nh\n\n```rust,ignore x y\ni\n```\n\n|j|k|l|m|\n|:-|:-:|-:|-|\n\n[^n]: o\n")
	b := d.Blocks
	if len(b) != 9 {
		t.Fatal(outline(b))
	}
	if b[0].Alert != Tip || !b[1].Ordered || !b[1].Tight || b[1].Marker != ')' || b[1].Kids[1].Number != 8 ||
		b[2].Ordered || b[2].Tight || b[2].Marker != '-' || b[2].Kids[0].Task != Done || b[2].Kids[1].Task != Todo || !b[2].Kids[1].Gap || b[2].Kids[0].Gap ||
		!b[3].Open || b[4].Align != AlignRight || b[5].Align != AlignNone || b[6].Lang != "rust,ignore" || b[6].Info != "rust,ignore x y" || b[8].Label != "n" {
		t.Error("a block has not what it was given")
	}
	if want := []Align{AlignLeft, AlignCenter, AlignRight, AlignNone}; !slices.Equal(b[7].Table.Align, want) {
		t.Errorf("the columns are %v", b[7].Table.Align)
	}
}

// TestAlertAfterTags has tags that are parsed between the quote and its use.
func TestAlertAfterTags(t *testing.T) {
	d := mustParse(t, "- <p>a</p>\n\n  > [!TIP]\n  > b\n\n  |`c\\|d`|\n  |-|\n")
	kids := d.Blocks[0].Kids[0].Kids
	if len(kids) != 3 || kids[1].Alert != Tip || kids[2].Text != "c|d" {
		t.Error(outline(d.Blocks))
	}
}

func TestTargets(t *testing.T) {
	d := mustParse(t, "# A b-c_D!\n\n# A b-c_d\n\n## 時刻の そろえ方\n\n<a id=\"One\"></a>\n\ntwo <a name=\"three\"></a>four\n\n<h2 id=\"five\">six ![x](y)</h2>\n\n<a id=\"end\"></a>")
	var slugs []string
	for _, h := range d.Headings {
		slugs = append(slugs, h.Slug)
	}
	if want := []string{"a-b-c_d", "a-b-c_d-1", "時刻の-そろえ方", "six"}; !slices.Equal(slugs, want) {
		t.Errorf("got %q, want %q", slugs, want)
	}
	for name, want := range map[string]string{"#a-b-c_d": "0 0", "A-b-c_d-1": "1 0", "%E6%99%82%E5%88%BB%E3%81%AE-そろえ方": "2 0",
		"One": "3 0", "three": "3 4", "five": "4 0", "end": "4 5", "nothing": "none"} {
		got := "none"
		if p, ok := d.Target(name); ok {
			got = fmt.Sprint(slices.Index(d.Blocks, d.Block(p.Key)), p.Off)
		}
		if got != want {
			t.Errorf("%q goes to %s, want %s", name, got, want)
		}
	}
}

func whys(d *Doc) (sources int) {
	for b := range d.All() {
		if b.Kind == Source {
			sources++
			if b.Why.String() == "" {
				return -1
			}
		}
	}
	return sources
}

// TestLimits has each limit just kept and just passed.
func TestLimits(t *testing.T) {
	table := func(rows int) string {
		return strings.Repeat("|a", 200) + "\n" + strings.Repeat("|-", 200) + "\n" + strings.Repeat("|\n", rows)
	}
	for _, tt := range []struct {
		name, ok, over string
		rest           bool // what follows is as it is written too
	}{
		{"a block", strings.Repeat("a", maxBlock), strings.Repeat("a", maxBlock+1), false},
		{"quotes", strings.Repeat("> ", maxDepth) + "a", strings.Repeat("> ", maxDepth+1) + "a", false},
		{"items", strings.Repeat("- ", maxDepth) + "a", strings.Repeat("- ", maxDepth+1) + "a", false},
		{"definitions", "a\n" + strings.Repeat(": b\n  ", 1) + strings.Repeat("> ", maxDepth-1) + "a", "a\n: b\n  " + strings.Repeat("> ", maxDepth) + "a", false},
		{"details", strings.Repeat("<details>\n", maxDepth) + "a" + strings.Repeat("\n</details>", maxDepth),
			strings.Repeat("<details>\n", maxDepth+1) + "a" + strings.Repeat("\n</details>", maxDepth+1), false},
		{"cells", table(maxCells/201 - 2), table(maxCells/201 - 1), false},
		{"link definitions", strings.Repeat("[a]: b\n", maxDefLines), strings.Repeat("[a]: b\n", maxDefLines+1), false},
	} {
		if d := mustParse(t, tt.ok+"\n\nend"); whys(d) != 0 {
			t.Errorf("%s: at the limit, %d blocks are not read", tt.name, whys(d))
		}
		d := mustParse(t, tt.over+"\n\nend")
		check(t, d)
		if whys(d) != 1 {
			t.Errorf("%s: over the limit, %d blocks are not read: %.200s", tt.name, whys(d), outline(d.Blocks))
		}
		if last := d.Blocks[len(d.Blocks)-1]; last.Text != "end" {
			t.Errorf("%s: the end is in %s", tt.name, kindNames[last.Kind])
		}
	}
}

func TestLimitsOfAll(t *testing.T) {
	for name, tt := range map[string]struct {
		src   string
		whole bool
	}{
		"bytes":      {strings.Repeat(strings.Repeat("a", 1000)+"\n\n", maxBytes/1002+1), true},
		"lines":      {strings.Repeat("a\n", maxLines+1), true},
		"containers": {strings.Repeat("- - - - a\n", maxContainers/4+1), false},
		"blocks":     {strings.Repeat(strings.Repeat("<hr>", 1000)+"\n\n", maxBlocks/1000+1), false},
		"links":      {strings.Repeat(strings.Repeat("[a]", 1000)+"\n\n", maxURLs/1000/60_000+2) + "[a]: /" + strings.Repeat("b", 60_000), false},
	} {
		d := mustParse(t, tt.src)
		if (d.Why.String() != "") != tt.whole || whys(d) != 1 {
			t.Errorf("%s: %q, %d blocks are not read", name, d.Why, whys(d))
		}
		if last := d.Blocks[len(d.Blocks)-1]; last.Kind != Source || last.Parent != nil || last.To != len(strings.TrimRight(d.src, "\n")) {
			t.Errorf("%s: the rest is not at the end", name)
		}
	}
	if d := mustParse(t, strings.Repeat("a\n", maxLines)); d.Why.String() != "" {
		t.Errorf("at the limit of lines: %s", d.Why)
	}
}

// TestRest has a document that takes too long. What is left is not in the
// <details> that are open there, which may be folded.
func TestRest(t *testing.T) {
	calls := 0
	now := func() time.Time {
		calls++
		if calls > 3 {
			return time.Time{}.Add(maxTime + 1)
		}
		return time.Time{}
	}
	d, err := parse(t.Context(), "<details>\n\na\n\nb\n\nc\n\n</details>", now)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := outline(d.Blocks), `details "Details"(para "a") source "b\n\nc\n\n</details>"`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	check(t, d)
}

// TestUndone checks that a block which is given up leaves nothing behind.
func TestUndone(t *testing.T) {
	d := mustParse(t, "<details>\n<summary>a</summary>\n\n[b](c)\n\n</details>[d](e)<a id=f></a>"+strings.Repeat("<details>", maxDepth+1)+"\n\n[g](h)\n\n</details>\n\ni")
	check(t, d)
	if len(d.Links) != 2 || d.Links[1].Dest != "h" {
		t.Errorf("the links are %+v", d.Links)
	}
	if _, ok := d.Target("f"); ok {
		t.Error("a name of a block that is not read goes somewhere")
	}
	if last := d.Blocks[len(d.Blocks)-1]; last.Text != "i" || whys(d) != 1 {
		t.Error(outline(d.Blocks))
	}
}

func TestCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if d, err := Parse(ctx, "a"); d != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, %v", d, err)
	}
}

func TestShow(t *testing.T) {
	raw := "a\tb\x1b[31m日\x00"
	s := Show(raw)
	for i := range len(raw) + 1 {
		if at := s.Screen(i); s.Raw(at) > i || i < len(raw) && raw[i] < 0x80 && s.Raw(at) != i {
			t.Errorf("byte %d is drawn at %d, which is byte %d", i, at, s.Raw(at))
		}
	}
	if s.Raw(2) != 1 || s.Raw(-1) != 0 || s.Raw(999) != len(raw) || s.Screen(999) != len(s.Line().String()) {
		t.Error("a place in a tab, or outside, is wrong")
	}
	if s := Show("日本 a"); s.Raw(3) != 3 || s.Screen(4) != 4 {
		t.Error("what is drawn as it is has moved")
	}
}

// TestUndoneText gives up the block in which a heading ends that started
// before it, with a link and a name in it.
func TestUndoneText(t *testing.T) {
	d := mustParse(t, "<h1>\n\na [b](c) <a id=d></a>e\n\n</h1>"+strings.Repeat("<details>", maxDepth+1)+"\n\n</h1>\n\nf")
	check(t, d)
	if len(d.Links) != 1 || whys(d) != 1 && !strings.Contains(outline(d.Blocks), "details") {
		t.Errorf("%d links in %s", len(d.Links), outline(d.Blocks))
	}
}

func TestListAfterHeading(t *testing.T) {
	d := mustParse(t, "<h2>\n\n- a\n- b</h2>\n- c\n")
	check(t, d)
	if got := outline(d.Blocks); !strings.Contains(got, `"c"`) {
		t.Error(got)
	}
}

// TestPassedOver has a table that goes on over blocks that are too large.
func TestPassedOver(t *testing.T) {
	d := mustParse(t, "<div><table>\n\n"+strings.Repeat("a", maxBlock+1)+"\n\n</table></div>\n\nb")
	check(t, d)
	if whys(d) != 0 || len(d.Blocks) != 2 {
		t.Errorf("%d blocks, %d as they are written", len(d.Blocks), whys(d))
	}
}

// TestTooDeepItem has an item that is one too deep even as a place for its own
// source.
func TestTooDeepItem(t *testing.T) {
	d := mustParse(t, strings.Repeat("<details>", maxDepth)+"\n\n- x\n- y\n\nz")
	check(t, d)
	if whys(d) != 2 {
		t.Errorf("%d blocks are as they are written", whys(d))
	}
}

func TestImageName(t *testing.T) {
	d := mustParse(t, "first\n[![](cat.png)](dest) ![][a]\n\n[a]: b/dog.png")
	b := d.Blocks[0]
	if b.Text != "first cat.png dog.png" {
		t.Fatalf("got %q", b.Text)
	}
	for _, word := range []string{"cat", "png", "dog"} {
		if got := d.LineOf(Place{Key: b.Key, Off: strings.Index(b.Text, word)}); got != 2 {
			t.Errorf("%s is on line %d", word, got)
		}
	}
	check(t, d)
}

// TestGatheredTooDeep has quotes and the like in a summary that is already as
// deep as can be.
func TestGatheredTooDeep(t *testing.T) {
	for _, in := range []string{"> q", "- q", "[^a]: q", "a\n: q"} {
		for _, end := range []string{"", "\n\nend"} {
			d := mustParse(t, strings.Repeat("<details>", maxDepth)+"x<summary>\n\n"+in+"\n\n</summary>"+end)
			check(t, d)
			if got := outline(d.Blocks); whys(d) == 0 || strings.Count(got, "q") != 1 {
				t.Errorf("%q: %s", in, got)
			}
		}
	}
}

// TestLongHeading has a tag around so much that it is no heading.
func TestLongHeading(t *testing.T) {
	d := mustParse(t, "<h1>\n\n"+strings.Repeat(strings.Repeat("a", 1000)+"\n\n", 100)+"</h1>\n\n<h2>b</h2>\n\n<details><summary>\n\n"+
		strings.Repeat(strings.Repeat("a", 1000)+"\n\n", 100)+"</summary>\n\nc</details>")
	check(t, d)
	if len(d.Headings) != 1 || len(d.Blocks) != 102 || d.Blocks[101].Text != "Details" || len(d.Blocks[101].Kids) != 101 {
		t.Errorf("%d headings, %d blocks", len(d.Headings), len(d.Blocks))
	}
}

// TestPassedOverInPart has a table that ends in a part which cannot be read.
func TestPassedOverInPart(t *testing.T) {
	d := mustParse(t, "<div><table>\n\n"+strings.Repeat("row\n", 3000)+"row</table> t\n"+strings.Repeat("filler filler\n", 5000)+"NEEDLE</div>\n\nend")
	check(t, d)
	rows := 0
	for b := range d.All() {
		rows += strings.Count(b.Text, "row\n")
		if at := strings.Index(b.Text, "NEEDLE"); at >= 0 {
			if got := d.LineOf(Place{Key: b.Key, Off: at}); got != 8004 {
				t.Errorf("the needle is on line %d", got)
			}
		}
	}
	if rows != 3000 {
		t.Errorf("%d rows", rows)
	}
}

// TestLongHeadingAround has the long text further in: in a <details>, in
// quotes and in a list.
func TestLongHeadingAround(t *testing.T) {
	long := strings.Repeat("a", 1000)
	for name, in := range map[string]string{
		"details": "<details>\n\n" + strings.Repeat(long+"\n\n", 80) + "</details>\n\n",
		"quotes":  strings.Repeat("> "+long+"\n\nb\n\n", 80),
		"items":   strings.Repeat("- "+long+"\n", 80) + "\n",
		"summary": "<details><summary>c</summary>\n\n" + strings.Repeat("- > "+long+"\n\n", 80) + "</details>\n\n",
	} {
		d := mustParse(t, "<h1>\n\n"+in+"</h1>\n\nz")
		check(t, d)
		n := 0
		for b := range d.All() {
			n += strings.Count(b.Text, long)
		}
		if n != 80 || len(d.Headings) != 0 || d.Blocks[len(d.Blocks)-1].Text != "z" {
			t.Errorf("%s: %d of 80 are there, and %d headings", name, n, len(d.Headings))
		}
	}
}
