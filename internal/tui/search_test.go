package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/picture"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
)

// current is what is marked as the match gone to, all is what is marked at all,
// from top to bottom.
func (x *world) matches() (current, all string) {
	t := x.m.theme
	for _, l := range x.m.screen().Lines {
		for _, r := range l.Runs() {
			switch {
			case r.Ground == t.MatchCurrent.Ground && r.Ink == t.MatchCurrent.Text:
				current += r.Text.String()
				all += "[" + r.Text.String() + "]"
			case r.Ground == t.Match.Ground && r.Ink == t.Match.Text:
				all += "<" + r.Text.String() + ">"
			}
		}
	}
	return current, all
}

// bottom is the last line of the screen, with one space where there are more.
func (x *world) bottom() string {
	l := x.lines()
	return strings.Join(strings.Fields(l[len(l)-max(x.m.geometry().below, 1)]), " ")
}

// top is the first row of the text that has any.
func (x *world) top() string {
	for _, l := range x.lines()[x.m.geometry().above:] {
		if s := strings.TrimSpace(l); s != "" {
			return s
		}
	}
	return ""
}

func (x *world) searches(want string) {
	x.t.Helper()
	if got := x.bottom(); got != want {
		x.t.Errorf("the search says %q, want %q", got, want)
	}
}

func (x *world) marks(want string) {
	x.t.Helper()
	if _, got := x.matches(); got != want {
		x.t.Errorf("the marks are %q, want %q:\n%s", got, want, x.screen())
	}
}

// apart are paragraphs with blank rows between them.
func paragraphs(n int, with map[int]string) string {
	var b strings.Builder
	for i := range n {
		s, ok := with[i]
		if !ok {
			s = fmt.Sprint("line ", i)
		}
		b.WriteString(s + "\n\n")
	}
	return b.String()
}

func TestSearch(t *testing.T) {
	t.Parallel()
	src := paragraphs(100, map[int]string{2: "a Word here", 40: "word and word", 90: "the last word"})
	in(t, 100, 21, src, nil, func(x *world) {
		x.keys("space")
		top := x.m.shown.top
		x.keys("/")
		x.searches("/ ‹ › ×")
		x.types("word")
		x.searches("/ word 2/4 ‹ › ×") // the first from where one is
		x.marks("[word]<word>")
		if row, _ := x.m.shown.rows.RowOf(x.m.search.place); row-x.m.shown.top != x.m.geometry().room/3 {
			t.Errorf("the match is on row %d of the screen", row-x.m.shown.top)
		}
		x.keys("backspace", "backspace", "backspace", "backspace")
		x.searches("/ ‹ › ×")
		x.marks("")
		x.types("Wo") // which has a capital
		x.searches("/ Wo 1/1 ‹ › ×")
		x.marks("[Wo]")
		x.keys("esc")
		x.hasNot("›")
		x.marks("")

		x.keys("g", "/")
		x.types("word")
		at := x.m.shown.top
		x.keys("enter")
		x.searches("/ word 1/4 ‹ › ×")
		if x.m.shown.top != at {
			t.Error("enter moves the text")
		}
		x.keys("n")
		x.searches("/ word 2/4 ‹ › ×")
		was := x.m.shown.top
		x.keys("n")
		x.searches("/ word 3/4 ‹ › ×")
		x.marks("<word>[word]")
		if x.m.shown.top != was {
			t.Error("to go to what is on the screen moves the text")
		}
		x.keys("n", "n")
		x.searches("/ word 1/4 ‹ › ×")
		x.keys("p")
		x.searches("/ word 4/4 ‹ › ×")
		x.clickOn("‹")
		x.searches("/ word 3/4 ‹ › ×")
		x.clickOn("›")
		x.searches("/ word 4/4 ‹ › ×")
		at = x.m.shown.top
		x.clickOn("×")
		x.hasNot("›")
		if x.m.shown.top != at || at == top {
			t.Error("the end of a search moves the text")
		}
	})
}

func TestSearchFindsNothing(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, paragraphs(30, nil), nil, func(x *world) {
		x.keys("space", "/")
		top := x.m.shown.top
		x.types("nothing")
		x.searches("/ nothing 0 ‹ › ×")
		x.keys("enter")
		x.has("No matches: nothing")
		if x.m.search != nil || x.m.shown.top != top {
			t.Error("the search goes on, or the text moved")
		}
		x.keys("/", "enter") // nothing at all is no question
		x.pass(5 * time.Second)
		x.searches("")
		x.keys("/")
		x.types("line")
		x.keys("esc")
		x.searches("")
	})
}

// TestSearchLooks has the line of the search on screens of several widths.
func TestSearchLooks(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	dict, _ := dictionaries(map[string]string{"/dict": kana})
	for _, w := range []int{40, 60, 100, 150} {
		in(t, w, 10, "# 設定\n\n設定する settei\n\nmore\n", all(dict, beside("/k/b.md", "x")), func(x *world) {
			x.keys("/")
			x.types("settei")
			x.pass(time.Second)
			fmt.Fprintf(&out, "%d\n%s\n", w, x.screen())
			checkScreen(x)
			x.send(x.m.say(text.Const("A message"))())
			x.m.say(text.Const("A message"))
			out.WriteString(x.screen() + "\n")
			x.types(strings.Repeat("long ", 40))
			out.WriteString(x.lines()[10-x.m.geometry().below] + "\n")
			if c := x.m.View().Cursor; c == nil || c.Y != 10-x.m.geometry().below || c.X >= w {
				t.Errorf("width %d: the cursor is at %+v", w, c)
			}
		})
	}
	golden(t, "search", out.String())
	for w := 1; w < 90; w++ {
		in(t, w, 1+w%7, "words\n", nil, func(x *world) {
			x.keys("/")
			x.types("words")
			checkScreen(x)
			x.keys("enter")
			checkScreen(x)
		})
	}
}

// TestSearchEverywhere looks in all that can be read.
func TestSearchEverywhere(t *testing.T) {
	t.Parallel()
	src := "---\ntitle: xyz front\n---\n\n# xyz head\n\nlong words before it and then **xy**z xyz\n\n| a | xyz |\n|--|--|\n| x | y |\n\n" +
		"```\ncode xyz\n```\n\nnote[^1]\n\n[^1]: xyz note\n\n<details>\n<summary>more</summary>\n\nxyz inside\n\n</details>\n\n- xyz item\n"
	in(t, 40, 60, src, nil, func(x *world) {
		x.keys("/")
		x.types("xyz")
		x.has("1/9")
		x.marks("<xyz><xy><z><xyz><xyz><xyz><xyz><xyz>") // the first is in the summary of the settings
		x.keys("enter")
		x.has("1/9")
		if cur, _ := x.matches(); cur != "xyz" {
			t.Errorf("%q is gone to", cur)
		}
		x.hasNot("xyz inside")
		x.keys("p", "p")
		x.has("8/9", "xyz item")
		x.keys("p")
		x.has("7/9", "xyz inside") // and what was folded is open
		if cur, _ := x.matches(); cur != "xyz" {
			t.Errorf("%q is gone to", cur)
		}
		x.keys("esc", "/")
		x.types("x\ty") // no match goes from a cell to the next
		x.searches("/ x y 0 ‹ › ×")
	})
	in(t, 24, 30, "The words of this are broken into rows here\n", nil, func(x *world) {
		x.keys("/")
		x.types("this are broken into rows")
		if cur, _ := x.matches(); cur != "thisare broken into rows" {
			t.Errorf("%q is marked:\n%s", cur, x.screen())
		}
	})
}

// TestSearchFolded does not open what is folded while one types.
func TestSearchFolded(t *testing.T) {
	t.Parallel()
	src := paragraphs(40, map[int]string{30: "<details>\n<summary>more</summary>\n\nsecret\n\n</details>"})
	in(t, 60, 20, src, nil, func(x *world) {
		x.keys("/")
		x.types("sec")
		x.has("more", "1/1")
		x.hasNot("secret")
		x.keys("enter")
		x.marks("[sec]")
	})
}

// TestSearchPictures looks for what is written, and not for the source of what
// is drawn.
func TestSearchPictures(t *testing.T) {
	t.Parallel()
	src := "```mermaid\ngraph TD\nA-->needle\n```\n\n$x^2$ and $\\sqrt{needle}$\n\nneedle\n"
	wait := time.Second
	is := func(s picture.State) func(setup) {
		return func(x setup) {
			x.world.easel.draw = func(r render.Request) (picture.State, time.Duration) {
				if r.Kind == render.KindInlineMath && !s.Failed {
					return drawn(3*r.Cell.X, r.Cell.Y), wait
				}
				return s, wait
			}
		}
	}
	in(t, 80, 40, src, is(drawn(20, 20)), func(x *world) {
		x.pass(5 * time.Second)
		x.keys("/")
		x.types("needle")
		x.has("1/1")
		x.keys("esc", "/")
		x.types("x^2")
		x.marks("[x²]")
	})
	in(t, 80, 40, src, is(failed(text.Const("No"))), func(x *world) {
		x.keys("/")
		x.types("needle")
		x.has("1/2")
		x.pass(5 * time.Second) // it cannot be drawn, and its source is there
		x.has("2/3")
		x.marks("<needle>[needle]<needle>")
		x.keys("enter", "n")
		x.has("3/3")
	})
}

func TestSearchByRomaji(t *testing.T) {
	t.Parallel()
	src := paragraphs(60, map[int]string{1: "設定 settei", 50: "せっていの設定"})
	dict, _ := dictionaries(map[string]string{"/dict": kana})
	in(t, 100, 20, src, dict, func(x *world) {
		x.keys("/")
		x.types("settei")
		x.searches("/ settei 1/1 ‹ › ×")
		x.marks("[settei]")
		x.pass(time.Second) // and with the dictionary there are more, and the one that was gone to stays
		x.searches("/ settei 設定 せってい 2/4 ‹ › ×")
		x.marks("<設定>[settei]")
		x.keys("enter", "n")
		x.marks("[せってい]<設定>")
	})
	in(t, 100, 20, src, dict, func(x *world) {
		x.keys("/")
		x.types("kensaku")
		x.keys("enter") // which waits for the dictionary
		x.hasNot("No matches")
		x.pass(time.Second)
		x.has("No matches: kensaku")
	})
	broken, _ := dictionaries(nil)
	in(t, 100, 20, src, broken, func(x *world) {
		x.keys("/")
		x.types("kensaku")
		x.keys("enter")
		x.pass(time.Second)
		x.has("Romaji search is off")
		if x.m.search != nil {
			t.Error("it goes on without a dictionary and without matches")
		}
	})
}

// TestSearchWaits takes the keys of one who is faster than the search.
func TestSearchWaits(t *testing.T) {
	t.Parallel()
	src := paragraphs(100, map[int]string{10: "aa", 40: "ab", 70: "ab ab"})
	in(t, 100, 20, src, nil, func(x *world) {
		press := func(names ...string) {
			for _, n := range names {
				x.send(tea.KeyPressMsg(keyNamed(n)))
			}
		}
		press("/", "a", "b", "enter", "n")
		if x.m.shown.top != 0 {
			t.Fatal("nothing is waited for")
		}
		x.settle()
		x.searches("/ ab 2/3 ‹ › ×")
		x.marks("[ab]<ab>")
		press("esc", "g", "/", "a")
		x.settle()
		press("x", "backspace", "enter", "n") // what is on the screen is of other words
		x.settle()
		x.has("/ a ", " 2/")
		press("/", "a", "x", "enter")
		x.settle()
		x.has("No matches: ax")
		press("/", "a", "esc")
		x.settle()
		x.marks("")
	})
}

// TestSearchStays has the match that is gone to be the same words, whatever
// happens to the document.
func TestSearchStays(t *testing.T) {
	t.Parallel()
	src := paragraphs(100, map[int]string{10: "needle", 50: "the other needle stands in a sentence of several words that is broken into rows", 80: "needle"})
	in(t, 80, 20, src, nil, func(x *world) {
		x.keys("/")
		x.types("needle")
		x.keys("enter", "n")
		same := func(what, count string) {
			t.Helper()
			x.has(count, "the other")
			if cur, _ := x.matches(); cur != "needle" {
				t.Errorf("%s: %q is gone to", what, cur)
			}
		}
		x.resize(50, 20)
		same("another width", "2/3")
		x.disk.write("needle\n\n" + src)
		x.pass(time.Second)
		same("a match before it", "3/4")
		x.disk.write("")
		x.pass(time.Second)
		x.has("needle", " 0 ")
		x.disk.write(src)
		x.pass(time.Second)
		same("it was empty for a while", "2/3")
		x.disk.write(strings.Replace(src, "other needle", "other word", 1))
		x.pass(time.Second)
		x.has("2/2", "the other word") // the next one, and the text has not moved
		x.keys("O", "C")
		x.has("2/2")
	})
}

// TestSearchEnds ends with what it is about.
func TestSearchEnds(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"tab", "x", "P", ",", "/"} {
		in(t, 100, 20, "word\n", all(shown, beside("/k/b.md", "word\n")), func(x *world) {
			x.keys("/")
			x.types("word")
			x.keys("enter")
			room := x.m.geometry().room
			x.keys(key)
			if s := x.m.search; s != nil && (key != "/" || s.query != "") {
				t.Errorf("%s: it goes on", key)
			}
			if key != "/" && x.m.geometry().room != room+1 {
				t.Errorf("%s: its row stays", key)
			}
		})
	}
}

// TestSearchLastRow has no match be below the line of the search.
func TestSearchLastRow(t *testing.T) {
	t.Parallel()
	for _, space := range []bool{true, false} {
		for h := 6; h < 14; h++ {
			in(t, 60, h, "1\n\n2\n\n3\n\nlast", with(t, "end_space", space), func(x *world) {
				x.keys("/")
				x.types("last")
				x.marks("[last]")
				x.keys("esc")
				x.has("last")
			})
		}
	}
}

// TestSearchCode moves code that is cut to where the match is.
func TestSearchCode(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, "```\n"+strings.Repeat("x", 200)+"needle\n```\n", with(t, "code.wrap", false), func(x *world) {
		x.keys("/")
		x.types("needle")
		x.marks("[needle]")
	})
}

// TestSearchFromTree takes the keys from the column.
func TestSearchFromTree(t *testing.T) {
	t.Parallel()
	in(t, 120, 20, "word\n", all(kelp(), with(t, "files.view", "sidebar")), func(x *world) {
		x.keys("f", "/")
		x.types("word")
		if x.m.tree.focus {
			t.Error("the keys are still for the tree")
		}
		x.marks("[word]")
	})
}

// TestTyping writes as an input method does: what is composed is shown by the
// terminal where the cursor is, and comes at once when it is agreed to.
func TestTyping(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "読む漢字と感じ\n", nil, func(x *world) {
		x.keys("/")
		at := x.m.View().Cursor
		if at == nil || at.X != 3 || at.Y != 19 {
			t.Fatalf("the cursor is at %+v", at)
		}
		x.send(tea.KeyPressMsg{Code: tea.KeyExtended, Text: "漢字"})
		x.settle()
		x.marks("[漢字]")
		if at := x.m.View().Cursor; at.X != 7 {
			t.Errorf("the cursor is at %d", at.X)
		}
		x.keys("left")
		x.send(tea.PasteMsg{Content: "む\x1b[2J"})
		x.settle()
		if q := x.m.search.query; !strings.HasPrefix(q, "漢む") || strings.Contains(q, "\x1b") {
			t.Errorf("%q", q)
		}
		x.keys("enter")
		if x.m.View().Cursor != nil {
			t.Error("the cursor stays")
		}
	})
}

// texts are what is looked in, one block for each.
func textsOf(t testing.TB, src string) []layout.Text {
	t.Helper()
	d, err := doc.Parse(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	l, err := layout.New(t.Context(), d, layout.Options{Width: 80, Pen: draw.Pen{Widths: ansi.GraphemeWidth}})
	if err != nil {
		t.Fatal(err)
	}
	return l.Texts()
}

func TestSeek(t *testing.T) {
	t.Parallel()
	texts := textsOf(t, "aXa ax\n\naaaa\n\n"+strings.Repeat("a ", 60_000)+"\n\nend a")
	for _, tt := range []struct {
		words     string
		text, off int
		most      int
		want      string
		more      bool
	}{
		{"ax", 0, 0, 10, "0:0 0:4", false},
		{"ax", 1, 0, 10, "0:0 0:4", false},
		{"aa", 1, 1, 10, "1:0 1:2", false}, // the same ones wherever one was
		{"a", 0, 0, 3, "0:0 0:2 0:4", true},
		{"a", 1, 1, 3, "1:1 1:2 1:3", true},
		{"a", 3, 0, 3, "0:0 0:2 3:4", true}, // and from the start after the end
		{"none", 0, 0, 3, "", false},
	} {
		hits, more, err := seek(t.Context(), texts, tt.words, nil, tt.text, tt.off, tt.most)
		var got []string
		for _, h := range hits {
			got = append(got, fmt.Sprintf("%d:%d", h.text, h.from))
		}
		if s := strings.Join(got, " "); s != tt.want || more != tt.more || err != nil {
			t.Errorf("%q from %d:%d is at %s, %v, %v, want %s", tt.words, tt.text, tt.off, s, more, err, tt.want)
		}
	}

	// A long text is looked through in parts, and that is not seen
	long := strings.Repeat("x", seekPart-3) + "needle" + strings.Repeat("y", seekPart) + "needle"
	hits, _, err := seek(t.Context(), textsOf(t, long), "needle", nil, 0, 0, 10)
	if err != nil || len(hits) != 2 || int(hits[0].from) != seekPart-3 || int(hits[1].from) != 2*seekPart+3 {
		t.Errorf("%v, %v", hits, err)
	}
	ctx, end := context.WithCancel(t.Context())
	end()
	if _, _, err := seek(ctx, texts, "a", nil, 0, 0, 10); !errors.Is(err, context.Canceled) {
		t.Errorf("one that was given up ends with %v", err)
	}
}

// TestSeekMany tells that there are more than are counted.
func TestSeekMany(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "start\n\n"+strings.Repeat("a ", mostHits+5), nil, func(x *world) {
		x.keys("/")
		x.types("a")
		x.searches("/ a 1/100000+ ‹ › ×")
	})
}

// TestSearchEmptied has the text be looked through that came while there was
// nothing to look for.
func TestSearchEmptied(t *testing.T) {
	t.Parallel()
	in(t, 80, 20, "one\n", nil, func(x *world) {
		x.keys("/")
		x.types("o")
		x.settle()
		x.keys("backspace")
		x.disk.write("one\n\nfresh\n")
		x.pass(time.Second)
		x.types("fresh")
		x.settle()
		x.has("1/1")
	})
}

// TestSearchKeepsLast has the match gone to be kept when there are more before it
// than are counted.
func TestSearchKeepsLast(t *testing.T) {
	t.Parallel()
	src := "start\n\n" + strings.Repeat("a ", mostHits-5) + "\n\nthe a here\n"
	in(t, 100, 20, src, nil, func(x *world) {
		x.keys("/")
		x.types("a")
		x.settle()
		x.keys("enter", "p")
		s := x.m.search
		was := s.place
		if h := s.found.hits[s.at]; s.found.texts[h.text].Block.Text != "the a here" {
			t.Fatalf("it is at %v", h)
		}
		x.disk.write("start\n\n" + strings.Repeat("a a a\n\n", 10) + strings.TrimPrefix(src, "start\n\n"))
		x.pass(5 * time.Second)
		if !s.found.more {
			t.Fatal("all of them are counted")
		}
		if h := s.found.hits[s.at]; s.found.texts[h.text].Block.Text != "the a here" || int(h.from) != was.Off {
			t.Errorf("it is at %v of %.20q", h, s.found.texts[h.text].Block.Text)
		}
	})
}

// TestSearchFromFold begins with what is hidden there, also when more is hidden
// after it.
func TestSearchFromFold(t *testing.T) {
	t.Parallel()
	src := "word\n\n" + paragraphs(20, nil) + "<details>\n<summary>more</summary>\n\nword\n\nother\n\nothers\n\n</details>\n\n" + paragraphs(40, map[int]string{9: "word"})
	in(t, 80, 20, src, nil, func(x *world) {
		row, _ := x.m.shown.rows.RowOf(doc.Place{Key: x.m.shown.doc.Blocks[21].Key})
		x.m.shown.scroll(x.m, row)
		x.keys("/")
		if !strings.Contains(x.top(), "more") {
			t.Fatal(x.top())
		}
		x.types("word")
		x.has("2/3")
	})
}

func TestSeekHidden(t *testing.T) {
	t.Parallel()
	texts := textsOf(t, "a[^1] 1\n\n[^1]: x")
	hits, _, err := seek(t.Context(), texts, "1", nil, 0, 0, 10)
	if err != nil || len(hits) != 1 || !slices.Contains([]int32{3, 5}, hits[0].from) {
		t.Errorf("%v, %v", hits, err)
	}
}
