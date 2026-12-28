package doc

import (
	"strings"
	"testing"
	"unicode"
)

// seeds are a document for each thing that is read in its own way.
var seeds = []string{
	"a <script>*b ![c</script>](d)* </script> e <style> f\n\n|<style>|a</style>|\n|-|-|\n",
	"a\nb\n:-\n: c",
	"a\nb\n-|-\n: c",
	"a\nb||\n|-\n: c",
	"a![ ](b)",
	"---\na: b\n---\n# c\n\n[a]: b\n\n[a] ![x][a]\n",
	"<details>\n<summary>a <b>b</b></summary>\n\nc\n\n- d\n  <details open>\n\n  e </details>\n\n</details>\n",
	"> [!NOTE]\n> a $x$ \\(y\\)\n>\n> $$\n> z\n> $$\n\n[^1]\n\n[^1]: b\n\n    c\n",
	"|a|`b\\|c`|\n|-|:-:|\n|[[d\\|e]]|<br>f|\n|\n---\n",
	"a\nb\n: c\n\n  : d\n\n<table>\n\n</table> x\n\n<div><table>\n\n<!--\n\n</table></div>",
	"<h1 align=center>\n<a id=x href=y><img src=a alt=b></a>\n\n</h1>\n<p>1. a<p>b</div>\n<pre>\n&lt;\n\n</pre>",
	"日本\n語 `a\nb` **c\n d**\\\ne  \nf\t&amp;&nbsp;&#10;\x00\x1b[0m\r\r\n\xff",
	"1. a\n   ```diff go\n   - b\n   ```\n2. - [x] c\n\n\t\td\n",
	"<picture><source srcset=\"a b\" media=dark><img></picture>\n<script>\n\n</script><hr><style>",
	"<details><details>\n\na </details> <details> </summary>\n\n<summary><h2>b\n\n</details>",
}

func FuzzParse(f *testing.F) {
	for _, s := range seeds {
		f.Add(s)
	}
	f.Add(walkthrough)
	f.Fuzz(func(t *testing.T, src string) {
		d := mustParse(t, src)
		check(t, d)
		for b := range d.All() {
			if b.Kind == Source && b.Why == whyFailed {
				t.Errorf("the parser failed")
			}
		}
	})
}

func FuzzShow(f *testing.F) {
	f.Add("a\tb\x1b[31m日\x00\xff")
	f.Fuzz(func(t *testing.T, raw string) {
		s := Show(raw)
		line := s.Line().String()
		if strings.ContainsFunc(line, unicode.IsControl) {
			t.Fatalf("%q is drawn as %q", raw, line)
		}
		last := 0
		for i := range len(raw) + 1 {
			at := s.Screen(i)
			if at < last || at > len(line) || s.Raw(at) > i {
				t.Fatalf("byte %d of %q is at %d after %d", i, raw, at, last)
			}
			last = at
		}
		last = 0
		for i := range len(line) + 1 {
			at := s.Raw(i)
			if at < last || at > len(raw) {
				t.Fatalf("byte %d drawn is %d after %d", i, at, last)
			}
			last = at
		}
	})
}
