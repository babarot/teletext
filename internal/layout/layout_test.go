package layout

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/highlight"
	"github.com/babarot/teletext/internal/text"
)

var update = flag.Bool("update", false, "write the expected rows again")

// cellPen measures as the screen does.
type cellPen struct{}

func (cellPen) Next(l text.Line, from int) (size, cells int) {
	c, w := ansi.FirstGraphemeCluster(l.String()[from:], ansi.GraphemeWidth)
	return len(c), w
}

func parse(t testing.TB, src string) *doc.Doc {
	t.Helper()
	d, err := doc.Parse(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func lay(t testing.TB, d *doc.Doc, o Options) *Layout {
	t.Helper()
	o.Pen = cellPen{}
	l, err := New(context.Background(), d, o)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func (r Row) String() string {
	var b strings.Builder
	for _, s := range r.Segs {
		if s.Pic != nil {
			b.WriteString(strings.Repeat("#", s.Pic.Cols))
		} else {
			b.WriteString(s.Text.String())
		}
	}
	return b.String()
}

// screen is all rows as text, without the spaces at their ends.
func screen(l *Layout) string {
	var b strings.Builder
	for _, r := range l.Rows(0, l.Len()) {
		b.WriteString(strings.TrimRight(r.String(), " ") + "\n")
	}
	return b.String()
}

// drawnAs makes pictures of the size that the name of the file says, as in
// "12x3.png", and lets the others wait.
func drawnAs(a Ask) Drawn {
	d := Drawn{}
	if a.Span < 0 && a.Block.Picture.Image < 0 {
		return d
	}
	name := ""
	if a.Span < 0 {
		name = fmt.Sprint(a.Block.Picture.Image)
	} else {
		name = a.Block.Text[a.Block.Spans[a.Span].From:a.Block.Spans[a.Span].To]
	}
	if n, _ := fmt.Sscanf(name, "%dx%d", &d.Cols, &d.Rows); n == 2 {
		d.Stage = Ready
	}
	return d
}

func read(t testing.TB, path string) string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

func compare(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want := read(t, path)
	if got == want {
		return
	}
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range max(len(g), len(w)) {
		if i >= len(g) || i >= len(w) || g[i] != w[i] {
			t.Errorf("%s:%d differs; see what changed with go test ./internal/layout -update and git diff", name, i+1)
			return
		}
	}
}

func TestScreens(t *testing.T) {
	blocks := parse(t, read(t, "testdata/blocks.md"))
	walk := parse(t, read(t, "../doc/testdata/walkthrough.md"))
	for _, width := range []int{24, 60, 100} {
		compare(t, fmt.Sprintf("blocks-%d.txt", width), screen(lay(t, blocks, Options{Width: width, Picture: drawnAs})))
		compare(t, fmt.Sprintf("walkthrough-%d.txt", width), screen(lay(t, walk, Options{Width: width})))
	}
	for name, o := range options {
		o.Width, o.Picture = 60, drawnAs
		compare(t, "blocks-"+name+".txt", screen(lay(t, blocks, o)))
	}
}

// options change all settings, each at least once.
var options = map[string]Options{
	"compact": {Spacing: Compact, Headings: Banded, Frame: Box, Numbers: true, Table: Rules, Details: AllOpen, Front: Shown},
	"relaxed": {Spacing: Relaxed, Headings: Hashed, Frame: Fill, Cut: true, Table: NoRules, Details: AllClosed, Front: Hidden, URLs: true},
	"rules":   {HeadingRules: true, Frame: NoFrame, Numbers: true, Cut: true},
	"bare":    {Headings: Bare, Frame: Box, Cut: true},
}

// TestRoles looks at what the parts of rows are said to be.
func TestRoles(t *testing.T) {
	d := parse(t, read(t, "testdata/blocks.md"))
	l := lay(t, d, Options{Width: 60, Headings: Banded, Frame: Fill, Details: AllOpen, Picture: drawnAs})
	hl := highlight.New()
	for b := range d.All() {
		if info, src, ok := Code(b); ok {
			c, err := hl.Code(context.Background(), info, src)
			if err != nil {
				t.Fatal(err)
			}
			l.Color(b, c)
		}
	}
	var b strings.Builder
	for _, r := range l.Rows(0, l.Len()) {
		fmt.Fprintf(&b, "%d", r.Block.Kind)
		if r.Fold != 0 || r.Mark != 0 || r.Gap {
			fmt.Fprintf(&b, " fold=%d mark=%d gap=%v", r.Fold, r.Mark, r.Gap)
		}
		for _, s := range r.Segs {
			fmt.Fprintf(&b, " %q role=%d", s.Text, s.Role)
			if s.Off >= 0 {
				fmt.Fprintf(&b, " at=%d+%d", s.Off, s.Len)
			}
			if s.Style != 0 || s.Ground != 0 || s.Link >= 0 {
				fmt.Fprintf(&b, " style=%d ground=%d link=%d", s.Style, s.Ground, s.Link)
			}
			b.WriteString(";")
		}
		b.WriteString("\n")
	}
	compare(t, "roles.txt", b.String())
}

// texts are what is laid out at every width.
var texts = map[string]string{
	"kinsoku":     "「（『【」」」。。、、ーーー々々ッッッ」）』】」」」」」」」」」」」」」」」」」」」」」、。「「「「「「「「「「「「「あ（い）う、え。お「か」きっっゃゅょ",
	"space marks": "あああああああああ（ ああ 、い 。う ） え （ お。日本語(English)日本語, と日本語. それから“引用”です。",
	"long words":  "a incomprehensibilities " + strings.Repeat("x", 450) + " b 日本" + strings.Repeat("y", 230) + "語",
	"emoji":       "👩‍💻👨‍👩‍👧‍👦 family 🇯🇵🇫🇷🇯 e\u0301a\u0301 한국어 텍스트 ไทยไทย हिन्दी ①②③ ﾊﾝｶｸ｡｢ｶﾅ｣ ☑️ 1️⃣ **a**\u0301",
	"controls":    "a\u202eb\x1b[31mred\x07 \u200b\u2066x\u2069 " + strings.Repeat("\u202e", 40) + " `a\u202e` \u00ad\xff\xfe",
	"accents":     "a" + strings.Repeat("\u0301", 300) + "b [a" + strings.Repeat("\u0301", 300) + "](b)",
	"nested":      "> - > 1. > - > 1. > - > text 日本語の文 in deep\n\n- - - - - - - - a\n\n1000000. b\n\n   ```go\n   x := 1\n   ```",
	"keys":        "あ<kbd>Ctrl</kbd>い<kbd>長いキーの名前</kbd>う<kbd>a **b** c</kbd>、x<sup>12**3**</sup>y<sub>あ</sub>。",
	"pictures":    "a ![5x1](a) b ![30x4](b) c ![100x2](c)![90x1](d)\n\n![3x1](a)![3x1](a)、![3x1](a)\n\n![4x3](x)<br>text<br><br>![4x3](x) ![4x3](x)\n\n|a|\n|-|\n|![6x1](a) ![9x9](b)|\n\n![block](1.png)\n\n[![8x3](a)](dest) [![8x1](a)](dest)[![8x3](a)](dest)",
	"tables":      "|a|b|\n|-|-|\n|x<br>yy|`a \\| b`|\n||\n\n|名前が長い列の見出し|" + strings.Repeat("h|", 20) + "\n|" + strings.Repeat("-|", 21) + "\n|値|" + strings.Repeat("v 値|", 20) + "\n|b|\n\n|only|" + strings.Repeat("h|", 30) + "\n|" + strings.Repeat("-|", 31),
	"code":        "```\nabcdef\u202eghijkl\n\n\t\ttabs\tand 日本語の長い行が続いていくところまで続きます " + strings.Repeat("z", 90) + "\n```\n\n> ```\n> 1234567890123456789012345\n> ```",
	"notes":       "a[^b] c[^a] d[^b] e[^x]\n\n[^a]: A[^c]\n[^b]: B\n[^c]: C\n[^d]: D[^e]\n[^e]: E\n\n<details>\n\nq[^a]\n\n[^x]: X\n\n</details>",
	"empty":       "",
	"empty parts": "-\n-\n\n>\n\n<details></details>\n\n```\n```\n\n#\n\n[^a]: \n",
	"math":        "$x$ と $a+b$、$\\frac a b$ or $5x1$ x $$8x3$$ y",
	"definitions": "T\n: d1\n\n: d2\n\nU\nV\n: e\n",
	"aligned":     "<div align=right>\n\n# right\n\n右に寄せた文章です。\n\n- item\n\n![10x2](a) text\n\n</div>",
}

func formula(s string) (string, Form) {
	switch s {
	case "x":
		return "𝑥", AsText
	case "a+b":
		return "a + b", AsText
	case "5x1", "8x3":
		return "", AsPicture
	}
	return "", AsSource
}

// TestWidths checks what is true of every document, at all widths.
func TestWidths(t *testing.T) {
	all := map[string]string{"blocks": read(t, "testdata/blocks.md"), "walkthrough": read(t, "../doc/testdata/walkthrough.md")}
	maps.Copy(all, texts)
	for name, src := range all {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := parse(t, src)
			sets := []Options{{}, options["compact"], options["relaxed"], options["rules"], options["bare"]}
			for width := 1; width <= 200; width++ {
				o := sets[width%len(sets)]
				checkAt(t, d, o, width)
				checkAt(t, d, Options{}, width)
			}
		})
	}
}

func checkAt(t testing.TB, d *doc.Doc, o Options, width int) {
	t.Helper()
	o.Width, o.Picture, o.Formula = width, drawnAs, formula
	l := lay(t, d, o)
	if t.Failed() {
		return
	}
	// The settings change every fifth width as well: width/5 is there so that all
	// rows get their turn with each of them.
	checkRows(t, l, 5, width+width/5)
	if o.Cut {
		l.Shift(8)
		checkRows(t, l, 5, width+width/5)
	}
}

// check looks at every row of a layout.
func check(t testing.TB, l *Layout) {
	t.Helper()
	checkRows(t, l, 1, 0)
}

// checkRows looks at what is on every row. Whether the places on a row lead back
// to it takes longer, so that is looked at for one row in some, from one on. Over
// many widths they are all looked at.
func checkRows(t testing.TB, l *Layout, some, from int) {
	t.Helper()
	rows := l.Rows(0, l.Len())
	if len(rows) != l.Len() {
		t.Fatalf("width %d: %d rows of %d", l.o.Width, len(rows), l.Len())
	}
	seen := map[*doc.Block][]bool{}
	for i, r := range rows {
		places := (i+from)%some == 0
		if places {
			if one := l.Rows(i, i+1)[0]; one.String() != r.String() || one.Block != r.Block || one.Off != r.Off {
				t.Fatalf("width %d: row %d is %q by itself, and %q with the rest", l.o.Width, i, one, r)
			}
		}
		cells := 0
		for _, s := range r.Segs {
			w := widthOf(s.Text, l.o.Pen)
			cells += w
			if text.Code(s.Text.String()) != s.Text {
				t.Errorf("width %d, row %d: %q is not fit to draw", l.o.Width, i, s.Text)
			}
			if s.Off < 0 {
				continue
			}
			got := seen[r.Block]
			if got == nil {
				got = make([]bool, len(r.Block.Text))
				seen[r.Block] = got
			}
			if s.Off+s.Len > len(got) {
				t.Fatalf("width %d, row %d: %q is past the end of the text", l.o.Width, i, s.Text)
			}
			if !s.Whole && r.Block.Text[s.Off:s.Off+s.Len] != s.Text.String() {
				t.Errorf("width %d, row %d: %q is said to be %q", l.o.Width, i, s.Text, r.Block.Text[s.Off:s.Off+s.Len])
			}
			for j := s.Off; j < s.Off+s.Len; j++ {
				if got[j] && !s.Whole {
					t.Fatalf("width %d, row %d: %q is there twice", l.o.Width, i, s.Text)
				}
				got[j] = true
			}
			if !places {
				continue
			}
			if row, ok := l.RowOf(doc.Place{Key: r.Block.Key, Off: s.Off}); !s.Whole && (row != i || !ok) && !l.boxes[r.Block].shut() {
				t.Fatalf("width %d: %q is on row %d, and said to be on %d", l.o.Width, s.Text, i, row)
			}
			first := s.Off // an accent on nothing takes no cell, so what follows is there
			for n, c := l.o.Pen.Next(s.Text, 0); c == 0 && w > 0 && !s.Whole; n, c = l.o.Pen.Next(s.Text, first-s.Off) {
				first += n
			}
			if h := l.At(i, cells-w); w > 0 && (!h.On || h.Place.Off != first || h.Link != s.Link) {
				t.Errorf("width %d, row %d: %q has the place %d, and is at %d", l.o.Width, i, s.Text, h.Place.Off, s.Off)
			}
		}
		if cells > l.o.Width {
			t.Errorf("width %d: row %d has %d cells: %q", l.o.Width, i, cells, r)
		}
		if !places {
			continue
		}
		p, below := l.PlaceAt(i)
		for _, s := range r.Segs {
			if s.Pic != nil && s.Pic.Rows > 1 && below != 0 {
				t.Errorf("width %d: row %d of a picture is said to be %d from the place it is at", l.o.Width, s.Pic.Row, below)
			}
		}
		if row, _ := l.RowOf(p); row+below != i || l.boxes[l.doc.Block(p.Key)] == nil {
			t.Errorf("width %d: row %d is at %d+%d", l.o.Width, i, row, below)
		}
	}
	for b, got := range seen {
		if l.o.Cut && b.Kind != doc.Paragraph {
			continue
		}
		for j, ok := range got {
			if !ok && !strings.ContainsRune(" \t\n", rune(b.Text[j])) {
				t.Errorf("width %d: %q is not shown at byte %d", l.o.Width, b.Text, j)
				break
			}
		}
	}
	checkBreaks(t, l, rows)
}

// checkBreaks looks for rows that end where they should not, by rules written
// here once more and not by those of the code.
func checkBreaks(t testing.TB, l *Layout, rows []Row) {
	t.Helper()
	const starts = "、。，．・：；？！ー々）」』】〕〉》｝］ぁぃぅぇぉっゃゅょァィゥェォッャュョ…‥ゝゞヽヾゎヮヵヶ゛゜｡､｣･ｰｧｨｩｪｫｬｭｮｯﾞﾟ〙〗"
	const ends = "（「『【〔〈《｛［｢〘〖"
	wide := func(r rune) bool { return ansi.StringWidth(string(r)) == 2 || r >= 0xff61 && r <= 0xff9f }
	can := func(a, b rune, space bool) bool {
		if strings.ContainsRune(starts, b) || strings.ContainsRune(ends, a) {
			return false
		}
		if space {
			return true
		}
		return (wide(a) || wide(b)) && !strings.ContainsRune(",.)!?:;]}”’", b) && !strings.ContainsRune("([{“‘", a)
	}
	// seen is the last that takes a cell.
	seen := func(row []rune) rune {
		for i := len(row) - 1; i > 0; i-- {
			if row[i] == 0xfe0f {
				return '漢' // what is before it is drawn as wide
			}
			if ansi.StringWidth(string(row[i])) > 0 {
				return row[i]
			}
		}
		return row[0]
	}
	for i := 1; i < len(rows); i++ {
		a, b := rows[i-1], rows[i]
		if a.Block != b.Block || a.Off < 0 || b.Off <= a.Off || a.Block.Kind != doc.Paragraph && a.Block.Kind != doc.Heading || len(a.Block.Spans) > 0 {
			continue
		}
		src := a.Block.Text[a.Off:b.Off]
		if strings.Contains(src, "\n") || !utf8.ValidString(src) {
			continue
		}
		row := []rune(strings.TrimRight(src, " "))
		next, _ := utf8.DecodeRuneInString(a.Block.Text[b.Off:])
		if len(row) == 0 || can(seen(row), next, len(src) > len(string(row))) {
			continue
		}
		for j := 1; j < len(row); j++ {
			if row[j] == ' ' || row[j] == 0x301 || row[j] == 0x200d || row[j-1] == 0x200d || row[j] >= 0x1f1e6 && row[j] <= 0x1f1ff || row[j] == 0xfe0f {
				continue
			}
			k := j - 1
			for k > 0 && row[k] == ' ' {
				k--
			}
			if row[k] != ' ' && row[k] != 0xfe0f && row[k] != 0x20e3 && can(row[k], row[j], k < j-1) {
				t.Errorf("width %d: %q goes on with %q, and could end before %q", l.o.Width, string(row), next, string(row[j:]))
				break
			}
		}
	}
}

// TestEasy checks the characters that are measured without the pen.
func TestEasy(t *testing.T) {
	var all []rune
	for r := rune(0); r <= 0x10000; r++ {
		if easy(r) > 0 {
			all = append(all, r)
			if s := string(r); text.Code(s).String() != s {
				t.Errorf("%U is not fit to draw", r)
			}
		}
	}
	beside := []rune{'a', ' ', 'é', 'щ', 'あ', '漢', '한', 'ー', '。', '！', all[len(all)-1]}
	for _, r := range all {
		for _, b := range beside {
			if size, cells := (cellPen{}).Next(text.Code(string(r)+string(b)), 0); size != utf8.RuneLen(r) || cells != easy(r) {
				t.Fatalf("%U before %U has %d bytes and %d cells, not %d and %d", r, b, size, cells, utf8.RuneLen(r), easy(r))
			}
		}
	}
}

func find(t testing.TB, d *doc.Doc, word string) doc.Place {
	t.Helper()
	for b := range d.All() {
		if at := strings.Index(b.Text, word); at >= 0 {
			return doc.Place{Key: b.Key, Off: at}
		}
	}
	t.Fatalf("there is no %q", word)
	return doc.Place{}
}

func same(t testing.TB, got, want *Layout) {
	t.Helper()
	a, b := got.Rows(0, got.Len()), want.Rows(0, want.Len())
	if !slices.EqualFunc(a, b, func(a, b Row) bool {
		return a.String() == b.String() && a.Block == b.Block && a.Fold == b.Fold && a.Gap == b.Gap && a.Off == b.Off
	}) {
		t.Errorf("got:\n%s\nwant:\n%s", screen(got), screen(want))
	}
}

func TestFold(t *testing.T) {
	d := parse(t, "one\n\n<details>\n<summary>outer</summary>\n\ntwo\n\n<details>\n<summary>inner</summary>\n\nthree\n\n</details>\n\nfour\n\n</details>\n\nfive")
	o := Options{Width: 40}
	l := lay(t, d, o)
	outer, inner := d.Block(find(t, d, "outer").Key), d.Block(find(t, d, "inner").Key)
	if row, shown := l.RowOf(find(t, d, "three")); row != 2 || shown {
		t.Errorf("what is folded away is on row %d, %v", row, shown)
	}
	was := l.State()
	if !l.Reveal(find(t, d, "three")) || !l.Open(outer) || !l.Open(inner) || l.Reveal(find(t, d, "three")) {
		t.Error("the details did not open")
	}
	open := lay(t, d, o)
	open.Adopt(l.State())
	same(t, open, l)
	o.Details = AllOpen
	same(t, l, lay(t, d, o))
	if row, shown := l.RowOf(find(t, d, "three")); !shown || l.Rows(row, row+1)[0].String() != "│ │ three" {
		t.Errorf("%q", l.Rows(row, row+1)[0])
	}
	// What is folded with the outer one closed counts when that opens again.
	l.Fold(outer, false)
	l.Fold(inner, false)
	l.Fold(outer, true)
	check(t, l)
	if strings.Contains(screen(l), "three") || !strings.Contains(screen(l), "four") {
		t.Errorf("%s", screen(l))
	}
	l.Adopt(was)
	same(t, l, lay(t, d, Options{Width: 40}))
	if l.Fold(d.Blocks[0], true) {
		t.Error("a paragraph folded")
	}
}

// TestStay reads on at the same text after everything around it changed.
func TestStay(t *testing.T) {
	d := parse(t, read(t, "../doc/testdata/walkthrough.md"))
	size := Drawn{}
	o := Options{Width: 70, Picture: func(Ask) Drawn { return size }}
	l := lay(t, d, o)
	for _, word := range []string{"narrow down when", "SELECT", "bringing", "rolled out by", "same time of", "Set a limit"} {
		if !strings.Contains(d.Source(), word) {
			continue
		}
		p := find(t, d, word)
		row, _ := l.RowOf(p)
		top, below := l.PlaceAt(row)
		stays := func(what string, l *Layout) {
			t.Helper()
			is, _ := l.RowOf(top)
			if r := l.Rows(is+below, is+below+1); len(r) != 1 || r[0].Block.Key != p.Key {
				t.Errorf("%s: %q is not at the top any more", what, word)
			}
		}
		for _, width := range []int{20, 45, 120} {
			o := o
			o.Width = width
			stays("width", lay(t, d, o))
		}
		for b := range d.All() {
			if b.Kind == doc.Details && b.Key != p.Key && !b.Open {
				l.Fold(b, true)
			}
		}
		stays("fold", l)
		size = Drawn{Stage: Ready, Cols: 30, Rows: 23}
		l.Refresh()
		stays("picture", l)
	}
}

// TestNearestPictures has as many as are asked for, those on the rows before others,
// and none that is farther than another by more than a block is high.
func TestNearestPictures(t *testing.T) {
	d := parse(t, strings.Repeat("![a](a) ![b](b) and ![c](c)\n\n![d](d)\n\n|a|b|\n|-|-|\n|![e](e)|![f](f)|\n|x|![g](g)|\n\n"+
		"<details>\n<summary>s ![h](h)</summary>\n\n![i](i)\n\n- ![j](j) k\n\n</details>\n\n", 6))
	l := lay(t, d, Options{Width: 12, Picture: func(a Ask) Drawn {
		return Drawn{Stage: Ready, Cols: 3, Rows: 1 + max(a.Span, 0)%3}
	}})
	folds := 0
	for b := range d.All() {
		if b.Kind == doc.Details {
			l.Fold(b, folds%2 == 0)
			folds++
		}
	}
	all := l.Pictures(0, 0, math.MaxInt)
	if len(all) != 6*8+3*2 {
		t.Fatalf("%d pictures", len(all))
	}
	tallest := 0
	for _, x := range l.pics {
		tallest = max(tallest, x.size())
	}
	for top := range l.Len() {
		for _, room := range []int{1, 7} {
			for most := range len(all) + 2 {
				got := l.Pictures(top, top+room, most)
				chosen, farthest, on := map[Ref]bool{}, 0, 0
				for _, p := range got {
					chosen[p.Ref] = true
					farthest = max(farthest, p.Away(top, top+room))
				}
				var want []Placed // in the order of all
				for _, p := range all {
					away := p.Away(top, top+room)
					if away == 0 {
						on++
					}
					if chosen[p.Ref] {
						want = append(want, p)
					} else if away+tallest < farthest || away == 0 && farthest > 0 {
						t.Fatalf("rows %d to %d, %d: one %d away is missing", top, top+room, most, away)
					}
				}
				if !slices.Equal(got, want) || len(got) != min(most, len(all)) {
					t.Fatalf("rows %d to %d, %d: %d pictures, %d are on the rows", top, top+room, most, len(got), on)
				}
			}
		}
	}
}

func TestRefresh(t *testing.T) {
	d := parse(t, "a ![x](x) b ![y](y)\n\n![z](z)\n\n|a|\n|-|\n|![w](w)|\n\nend")
	have := map[Ref]Drawn{}
	asked := 0
	o := Options{Width: 40, Picture: func(a Ask) Drawn { asked++; return have[a.Ref] }}
	l := lay(t, d, o)
	if asked != 4 || l.Refresh() {
		t.Errorf("asked %d times", asked)
	}
	pics := l.Pictures(0, 0, math.MaxInt)
	if len(pics) != 4 || pics[2].Span != -1 || pics[2].Height != waitingRows {
		t.Fatalf("%+v", pics)
	}
	for i, drawn := range []Drawn{
		{Stage: Ready, Cols: 4, Rows: 1},
		{Stage: Ready, Cols: 20, Rows: 5},
		{Stage: Ready, Cols: 60, Rows: 12, Old: true},
		{Stage: Ready, Cols: 9, Rows: 1},
	} {
		have[pics[i].Ref] = drawn
		asked = 0
		if !l.Refresh(pics[i].Ref) || asked != 1 {
			t.Errorf("%d: asked %d times", i, asked)
		}
		same(t, l, lay(t, d, o))
		check(t, l)
	}
	if got := l.Pictures(0, 0, math.MaxInt); got[1].Height != 5 || got[1].Row != 1 || got[2].Row != 7 || !got[2].Drawn.Old {
		t.Errorf("%+v\n%s", got, screen(l))
	}
	have[pics[2].Ref] = Drawn{Stage: Failed, Why: text.Const("File not found")}
	have[pics[0].Ref] = Drawn{Stage: Failed}
	l.Refresh()
	same(t, l, lay(t, d, o))
	if s := screen(l); !strings.Contains(s, "File not found. Showing its source\n│ ![z](z)\n") || !strings.HasPrefix(s, "a x b\n") {
		t.Error(s)
	}
	have[pics[2].Ref] = Drawn{Stage: Ready, Cols: 3, Rows: 3}
	l.Refresh()
	same(t, l, lay(t, d, o))
}

func TestPicturePlace(t *testing.T) {
	d := parse(t, "a\n\n![z](z)\n\nb")
	drawn := Drawn{Stage: Ready, Cols: 10, Rows: 10}
	l := lay(t, d, Options{Width: 40, Picture: func(Ask) Drawn { return drawn }})
	p, below := l.PlaceAt(7)
	if p.Part != 0.5 || below != 0 {
		t.Errorf("%+v %d", p, below)
	}
	drawn.Rows = 20
	l.Refresh()
	if row, _ := l.RowOf(p); row != 12 {
		t.Errorf("row %d", row)
	}
	if h := l.At(12, 3); !h.On || h.Place.Part != 0.5 {
		t.Errorf("%+v", h)
	}
}

// TestPicturePlaceInText stays at a picture that a text goes around.
func TestPicturePlaceInText(t *testing.T) {
	d := parse(t, "a [![x](x)](dest) b\n\ntail\n\ntail")
	drawn := Drawn{Stage: Ready, Cols: 20, Rows: 1000}
	l := lay(t, d, Options{Width: 80, URLs: true, Picture: func(Ask) Drawn { return drawn }})
	check(t, l)
	if pics := l.Pictures(0, 0, math.MaxInt); pics[0].Row != 1 || pics[0].Height != 1000 {
		t.Errorf("%+v", pics)
	}
	p, below := l.PlaceAt(501)
	drawn.Rows = 2
	l.Refresh()
	if row, _ := l.RowOf(p); row+below != 2 {
		t.Errorf("%+v %d: row %d", p, below, row)
	}
}

// TestFailedPlace stays at a picture that has nothing to read, drawn or not.
func TestFailedPlace(t *testing.T) {
	d := parse(t, strings.Repeat("![x](missing.png)\n\n", 5))
	drawn := Drawn{Stage: Failed}
	l := lay(t, d, Options{Width: 60, Picture: func(Ask) Drawn { return drawn }})
	check(t, l)
	if p, below := l.PlaceAt(6); p.Key != d.Blocks[2].Key || below != 0 {
		t.Errorf("%+v %d", p, below)
	}
	p, _ := l.PlaceAt(7)
	drawn = Drawn{Stage: Ready, Cols: 9, Rows: 10}
	l.Refresh()
	if row, _ := l.RowOf(p); row != 2*11+5 {
		t.Errorf("row %d", row)
	}
}

func TestMoved(t *testing.T) {
	src := "<details>\n<summary>a</summary>\n\nx\n\n</details>\n\n```go\nvar x int\n```\n\n```go\nvar y int\n```\n"
	old := parse(t, src)
	l := lay(t, old, Options{Width: 40})
	l.Fold(old.Blocks[0], true)
	c := highlight.Code{Marks: []highlight.Mark{1}}
	l.Color(old.Blocks[1], c)
	l.Color(old.Blocks[2], c)
	now := parse(t, "new\n\n"+strings.Replace(src, "var y", "var z", 1))
	s := l.State().Moved(old, doc.Match(old, now))
	if len(s.Folds) != 1 || !s.Folds[now.Blocks[1].Key] || len(s.Colors) != 1 || len(s.Colors[now.Blocks[2].Key].Marks) != 1 {
		t.Errorf("%+v", s)
	}
}

// TestMovedAcrossDetails has the text after a <details> come into it, and go out
// again. Each one stays as it was folded.
func TestMovedAcrossDetails(t *testing.T) {
	const apart = "<details><summary>a</summary>\n\nx\n\n</details>\n\n<details open><summary>b</summary>\n\ny\n\n</details>\n\nz\n"
	within := strings.Replace(apart, "x\n\n</details>\n\n", "", 1)
	open := func(d *doc.Doc, l *Layout) string {
		var out []string
		for b := range d.All() {
			if b.Kind == doc.Details {
				out = append(out, fmt.Sprint(b.Text, " ", l.Open(b)))
			}
		}
		return strings.Join(out, ", ")
	}
	for _, folds := range [][2]bool{{true, false}, {false, true}, {true, true}, {false, false}} {
		old := parse(t, apart)
		l := lay(t, old, Options{Width: 40})
		l.Fold(old.Blocks[0], folds[0])
		l.Fold(old.Blocks[1], folds[1])
		want := fmt.Sprintf("a %v, b %v", folds[0], folds[1])
		for _, src := range []string{within, apart} {
			now := parse(t, src)
			next := lay(t, now, Options{Width: 40})
			next.Adopt(l.State().Moved(old, doc.Match(old, now)))
			if got := open(now, next); got != want {
				t.Errorf("%s, want %s, in\n%s", got, want, src)
			}
			old, l = now, next
		}
	}
}

func TestShift(t *testing.T) {
	d := parse(t, "```\n01234567890123456789012345\n日本語の文字を横に動かして読む\nshort\n\n```\n\n> > ```\n> > 0123456789012345678901234\n> > ```\n\nabcdef")
	l := lay(t, d, Options{Width: 20, Cut: true})
	if !strings.HasPrefix(screen(l), "│ 01234567890123456›\n│ 日本語の文字を横 ›\n│ short\n│\n") {
		t.Errorf("%s", screen(l))
	}
	if n := l.Shift(8); n != 8 {
		t.Errorf("moved by %d", n)
	}
	if !strings.HasPrefix(screen(l), "│ ‹90123456789012345\n│ ‹ 字を横に動かし ›\n│ ‹\n│\n") {
		t.Errorf("%s", screen(l))
	}
	if n := l.Shift(1000); n != 16 || !strings.Contains(screen(l), "78901234\n") {
		t.Errorf("moved by %d:\n%s", n, screen(l))
	}
	check(t, l)

	// Nor is there anything that is never seen, wherever it is in the line.
	for width := 20; width < 40; width++ {
		for at := range 20 {
			l := lay(t, parse(t, "> > > > ```\n> > > > "+strings.Repeat("a", at)+"日"+strings.Repeat("b", 60)+"\n> > > > ```"), Options{Width: width, Cut: true})
			seen := strings.Contains(screen(l), "日")
			for by := 8; l.Shift(by) == by; by += 8 {
				seen = seen || strings.Contains(screen(l), "日")
			}
			if !seen {
				t.Errorf("width %d: what is at cell %d cannot be seen", width, at)
			}
		}
	}
	for width := 1; width < 20; width++ {
		for by := range 60 {
			l := lay(t, parse(t, "```\n12345678\tabcdef\u202e日本語の\t\n```"), Options{Width: width, Cut: true})
			l.Shift(by)
			check(t, l)
		}
	}

	// All of a sign is seen at one step or another, by cells.
	d = parse(t, "> > > ```\n> > > abcdef\u202eghijklmnopqrstuvwxyz\n> > > ```")
	for width := 20; width < 40; width++ {
		l = lay(t, d, Options{Width: width, Cut: true})
		seen := map[int]bool{}
		all := "abcdef<U+202E>ghijklmnopqrstuvwxyz"
		for by := 0; ; by += 8 {
			if by > 0 && l.Shift(by) < by {
				break
			}
			var row string
			for _, s := range l.Rows(0, 1)[0].Segs {
				if s.Off >= 0 {
					row += s.Text.String()
				}
			}
			at := strings.Index(all, row)
			if at < 0 {
				t.Fatalf("%q", row)
			}
			for i := range row {
				seen[at+i] = true
			}
		}
		if len(seen) != len(all) {
			t.Errorf("width %d: %d of %d cells can be seen", width, len(seen), len(all))
		}
	}
}

func TestFront(t *testing.T) {
	d := parse(t, "---\ntitle: a\nowner: b\n---\n\ntext")
	l := lay(t, d, Options{Width: 40})
	p := find(t, d, "owner")
	if row, shown := l.RowOf(p); row != 0 || shown {
		t.Errorf("row %d, %v", row, shown)
	}
	ends := func() string { return copied(l, Char{p, p.Off + 1}, Char{find(t, d, "ext"), 2}) }
	if got := ends(); got != "te" {
		t.Errorf("%q", got)
	}
	if !l.Reveal(p) {
		t.Error("it did not open")
	}
	if row, shown := l.RowOf(p); row != 2 || !shown {
		t.Errorf("row %d, %v", row, shown)
	}
	if got := ends(); got != "owner: b\n\nte" {
		t.Errorf("%q", got)
	}
	l = lay(t, d, Options{Width: 40, Front: Hidden})
	if _, shown := l.RowOf(p); shown || screen(l) != "text\n" {
		t.Errorf("%s", screen(l))
	}
}

func TestPart(t *testing.T) {
	d := parse(t, "`a\u202eb` word")
	r := lay(t, d, Options{Width: 40}).Rows(0, 1)[0]
	var got []string
	for _, s := range r.Segs {
		from, to := s.Part(1, 7)
		got = append(got, s.Text.String()[from:to])
	}
	if s := strings.Join(got, "|"); s != "|<U+202E>|b| w" {
		t.Errorf("%q", s)
	}
}

func TestStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New(ctx, parse(t, "a"), Options{Width: 10, Pen: cellPen{}}); err == nil {
		t.Error("no error")
	}
}

// TestNotes has the mark of a footnote be told from what is beside it, and never
// be broken into two rows.
func TestNotes(t *testing.T) {
	var many, says strings.Builder
	for i := range 12 {
		fmt.Fprintf(&many, "[^%d]", i)
		fmt.Fprintf(&says, "[^%d]: note %d\n", i, i)
	}
	for _, tt := range []struct {
		name, src string
		width     int
		want      string
	}{
		{"side by side", "a[^n][^m] b\n\n[^n]: one\n[^m]: two", 40, "a⁽¹⁾⁽²⁾ b\n\n────────────────────────────────────────\n\n⁽¹⁾ one\n⁽²⁾ two\n"},
		{"after a power", "5 m²[^n] and x<sup>2</sup>[^n]\n\n[^n]: one", 40, "5 m²⁽¹⁾ and x²⁽¹⁾\n\n────────────────────────────────────────\n\n⁽¹⁾ one\n"},
		{"in a table", "|a[^n]|b|\n|-|-|\n|1|2[^n]|\n\n[^n]: one", 40, "┌──────┬──────┐\n│ a⁽¹⁾ │ b    │\n├──────┼──────┤\n│ 1    │ 2⁽¹⁾ │\n└──────┴──────┘\n\n────────────────────────────────────────\n\n⁽¹⁾ one\n"},
		{"in a list", "- a[^n]\n\n[^n]: one", 40, "• a⁽¹⁾\n\n────────────────────────────────────────\n\n⁽¹⁾ one\n"},
		{"two rows of a note", "a[^n]\n\n[^n]: one two three four\n\n    more", 16, "a⁽¹⁾\n\n────────────────\n\n⁽¹⁾ one two\n    three four\n\n    more\n"},
	} {
		if got := screen(lay(t, parse(t, tt.src), Options{Width: tt.width})); got != tt.want {
			t.Errorf("%s:\n%s\nwant\n%s", tt.name, got, tt.want)
		}
	}
	d := parse(t, "words "+many.String()+"\n\n"+says.String())
	for width := 5; width < 60; width++ {
		text, notes, _ := strings.Cut(screen(lay(t, d, Options{Width: width})), "─")
		for row := range strings.SplitSeq(text, "\n") {
			if strings.Count(row, "⁽") != strings.Count(row, "⁾") {
				t.Errorf("%d cells: a mark is broken:\n%s", width, text)
				break
			}
		}
		for _, want := range []string{"\n⁽⁹⁾ note", "\n⁽¹²⁾ note"} {
			if width >= minText+len("(12) ") && !strings.Contains(notes, want) {
				t.Errorf("%d cells: no %q in\n%s", width, want, notes)
			}
		}
	}
	// A word stays with its mark, and where the row has nothing before the word
	// the mark goes on below it
	for src, want := range map[string]string{
		"one words[^n]\n\n[^n]: x":  "one\nwords⁽¹⁾\n",
		"longwords[^n]\n\n[^n]: x":  "longwords\n⁽¹⁾\n",
		"a longwor[^n]\n\n[^n]: x":  "a\nlongwor⁽¹⁾\n",
		"a longword[^n]\n\n[^n]: x": "a\nlongword\n⁽¹⁾\n",
	} {
		if got := screen(lay(t, parse(t, src), Options{Width: 10})); !strings.HasPrefix(got, want+"\n") {
			t.Errorf("%q:\n%s\nwant\n%s", src, got, want)
		}
	}
}

// TestLead has the blank rows at the start move all that is below by as many, and
// change nothing else.
func TestLead(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"a heading":      "# One\n\ntext\n\n![](12x3.png)\n\n```\ncode\n```\n",
		"front matter":   "---\ntitle: a\n---\n\n# One\n\ntext\n",
		"details":        "<details open><summary>more</summary>\n\nwords\n\n</details>\n\nend\n",
		"a picture":      "![](12x3.png)\n\nend\n",
		"a list":         "- one\n- two\n",
		"a note":         "[^a]\n\n[^a]: the note\n",
		"only a setting": "---\ntitle: a\n---\n",
		"nothing":        "",
	} {
		for _, front := range []Front{Folded, Shown, Hidden} {
			d := parse(t, src)
			o := Options{Width: 40, Front: front, Picture: drawnAs}
			plain := lay(t, d, o)
			for lead := range 3 {
				o.Lead = lead
				l := lay(t, d, o)
				if plain.Len() == 0 {
					if l.Len() != 0 || l.First() != 0 {
						t.Errorf("%s: %d blank rows alone, and the first is %d", name, l.Len(), l.First())
					}
					continue
				}
				if l.Len() != plain.Len()+lead || l.First() != lead {
					t.Fatalf("%s: %d rows from %d on, want %d from %d on", name, l.Len(), l.First(), plain.Len()+lead, lead)
				}
				if want := strings.Repeat("\n", lead) + screen(plain); screen(l) != want {
					t.Errorf("%s: with %d blank rows it is\n%s", name, lead, screen(l))
				}
				for i, r := range l.Rows(0, lead) {
					if !r.Gap || r.Off >= 0 || r.Fold != NoFold {
						t.Errorf("%s: row %d is %+v", name, i, r)
					}
				}
				for row := range plain.Len() {
					p, below := plain.PlaceAt(row)
					if q, n := l.PlaceAt(row + lead); q != p || n != below {
						t.Errorf("%s: row %d is at %+v and %d, want %+v and %d", name, row, q, n, p, below)
					}
				}
				for b := range d.All() {
					was, shown := plain.RowOf(doc.Place{Key: b.Key})
					if row, is := l.RowOf(doc.Place{Key: b.Key}); is != shown || shown && row != was+lead {
						t.Errorf("%s: %v is on row %d, want %d", name, b.Kind, row, was+lead)
					}
				}
				was, is := plain.Pictures(0, plain.Len(), 9), l.Pictures(0, l.Len(), 9)
				if len(was) != len(is) {
					t.Fatalf("%s: %d pictures, want %d", name, len(is), len(was))
				}
				for i := range is {
					if is[i].Row != was[i].Row+lead {
						t.Errorf("%s: a picture is on row %d, want %d", name, is[i].Row, was[i].Row+lead)
					}
				}
				check(t, l)
			}
		}
	}
}
