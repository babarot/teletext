package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/pick"
	"github.com/babarot/teletext/internal/tui/theme"
)

// where is the cell at which s starts on the screen.
func (x *world) where(s string) (col, row int) {
	x.t.Helper()
	for y, l := range x.lines() {
		if before, _, ok := strings.Cut(l, s); ok {
			return x.m.pen.Width(text.Code(before)), y
		}
	}
	x.t.Fatalf("no %q on the screen:\n%s", s, x.screen())
	return 0, 0
}

// end is the last cell of s on the screen.
func (x *world) end(s string) (col, row int) {
	x.t.Helper()
	col, row = x.where(s)
	return col + x.m.pen.Width(text.Code(s)) - 1, row
}

func (x *world) down(col, row int) {
	x.send(tea.MouseClickMsg{X: col, Y: row, Button: tea.MouseLeft})
	x.settle()
}

func (x *world) move(col, row int) {
	x.send(tea.MouseMotionMsg{X: col, Y: row, Button: tea.MouseLeft})
	x.settle()
}

func (x *world) up(col, row int) {
	x.send(tea.MouseReleaseMsg{X: col, Y: row, Button: tea.MouseLeft})
	x.settle()
}

// drag goes with the button down from the start of one text to the end of another.
func (x *world) drag(from, to string) {
	x.t.Helper()
	col, row := x.where(from)
	x.down(col, row)
	x.move(x.end(to))
	x.up(x.end(to))
}

// copied is what was copied since it was asked last.
func (x *world) copied() string {
	x.conf.mu.Lock()
	defer x.conf.mu.Unlock()
	s := x.conf.clip
	x.conf.clip = ""
	return s
}

func (x *world) copies(want string) {
	x.t.Helper()
	if got := x.copied(); got != want {
		x.t.Errorf("copied is %q, want %q", got, want)
	}
}

// picked is what is on the ground of a choice, row by row.
func (x *world) picked() string {
	t := &x.m.theme
	ground := theme.Mix(t.Back, t.RGB(t.Accent), 0.4)
	var out []string
	for _, l := range x.m.screen().Lines {
		s := ""
		for _, r := range l.Runs() {
			if r.Ground == ground {
				s += r.Text.String()
			}
		}
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n")
}

const japanese = "ログごとに時刻の書き方が違います。並べ替える前に、すべてを同じ形に直します。時差が書かれていない行は、設定で決めた地域の時刻として扱います。English words are kept whole, even when 日本語 and English are mixed in one line."

const reader = "func (r *Reader) Next() (Line, error) {\n\tfor {  \n\t\treturn nil\n\t}\n}"

// TestDrag chooses text and copies it when the button is up, and again by a key.
func TestDrag(t *testing.T) {
	t.Parallel()
	src := japanese + "\n\n```go\n" + reader + "\n```\n\nend\n"
	in(t, 110, 30, src, with(t, "text.width", 60), func(x *world) {
		x.keys("y")
		x.has("Nothing selected (drag to select)")
		x.drag("ログ", "に")
		x.copies("ログごとに")
		x.has("Copied 5 characters")
		if got := x.picked(); got != "ログごとに" {
			t.Errorf("chosen is %q", got)
		}
		x.pass(5 * time.Second)
		x.hasNot("Copied")
		x.keys("j", "k", "y")
		x.copies("ログごとに")

		// Its rows are one again
		x.drag("ログ", "one line.")
		x.copies(japanese)
		if n := strings.Count(x.picked(), "\n"); n < 2 {
			t.Errorf("it is on %d rows", n+1)
		}
		x.drag("func (r", "(Line, error) {")
		x.copies("func (r *Reader) Next() (Line, error) {")
		col, row := x.where("func (r")
		x.down(col, row)
		x.move(col+30, row+4)
		x.up(col+30, row+4)
		x.copies(reader)

		x.drag("error", "error")
		x.copies("error")
		col, row = x.where("end")
		x.down(col, row)
		x.move(col+1, row)
		x.up(col, row)
		x.copies("e")
		x.has("Copied 1 character")
		x.hasNot("Copied 1 characters")
		x.keys("esc", "y")
		x.copies("")
		x.has("Nothing selected (drag to select)")
	})
	in(t, 80, 30, src, nil, func(x *world) {
		x.resize(72, 40)
		x.drag("ログ", "one line.")
		x.copies(japanese)
	})
}

// TestDragAfterWheel is on another tab, and scrolled.
func TestDragAfterWheel(t *testing.T) {
	t.Parallel()
	src := strings.Repeat("above\n\n", 5) + japanese + strings.Repeat("\n\nbelow", 40)
	in(t, 110, 30, "text\n", beside("/k/b.md", src), func(x *world) {
		x.clickOn("b.md")
		x.wheel(tea.MouseWheelDown, 0)
		if x.m.doc().top != 3 {
			t.Fatalf("the first row is %d", x.m.doc().top)
		}
		x.drag("ログ", "に")
		x.copies("ログごとに")
		// It is of this tab, and not there when one comes back
		x.keys("tab", "y")
		x.copies("")
		x.keys("tab", "y")
		x.copies("")
	})
}

// TestDragIsNoPress has a drag that begins on a link or a fold only choose, and a
// press do what it does, and choose nothing.
func TestDragIsNoPress(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "a [link here](http://a.b) c\n\n<details>\n<summary>sum up</summary>\n\nin\n\n</details>\n\nend\n", shown, func(x *world) {
		x.drag("link", "here")
		x.copies("link here")
		x.drag("sum", "up")
		x.copies("sum up")
		x.pass(time.Second)
		if x.hasNot("in\n"); len(x.browser.opened) > 0 {
			t.Errorf("it opened %v", x.browser.opened)
		}
		x.clickOn("sum up")
		x.has("in")
		if x.m.doc().pick.On() || x.picked() != "" {
			t.Error("a press leaves it chosen")
		}
		x.drag("link", "here")
		x.copied()
		x.clickOn("link")
		if x.pass(time.Second); len(x.browser.opened) != 1 || x.m.doc().pick.On() {
			t.Errorf("a press opens %v", x.browser.opened)
		}
		// Neither the scrollbar, nor the tabs, nor the margin of the screen
		for _, from := range [][2]int{{x.m.w - 1, 5}, {5, 0}} {
			x.down(from[0], from[1])
			x.move(20, 6)
			x.up(20, 7)
			if x.copies(""); x.m.doc().pick.On() {
				t.Errorf("a drag from %v chooses", from)
			}
		}
		x.send(tea.MouseClickMsg{X: 10, Y: 3, Button: tea.MouseRight})
		x.send(tea.MouseMotionMsg{X: 12, Y: 3, Button: tea.MouseRight})
		x.up(12, 3)
		x.copies("")
	})
	in(t, 120, 30, "one two\n", with(t, "files.view", "sidebar"), func(x *world) {
		edge := slices.IndexFunc(x.m.screen().Places, func(p draw.Place) bool { _, ok := p.Target.(edgePlace); return ok })
		if edge < 0 {
			x.t.Fatal("there is no tree")
		}
		p := x.m.screen().Places[edge]
		x.down(p.X, p.Y+3)
		x.move(p.X+6, p.Y+3)
		x.up(p.X+6, p.Y+3)
		if x.copies(""); x.m.doc().pick.On() {
			x.t.Error("a drag of the edge of the tree chooses")
		}
	})
}

func manyLines(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "line%03d\n\n", i)
	}
	return b.String()
}

// TestDragScrolls has the wheel and the edges move the text below the mouse, while
// the character that was pressed stays the other end.
func TestDragScrolls(t *testing.T) {
	t.Parallel()
	in(t, 100, 21, manyLines(200), nil, func(x *world) {
		col, row := x.where("line003")
		x.down(col, row)
		x.move(col+6, row+2)
		if x.picked() != "line003\nline004" || !x.m.selecting() {
			t.Errorf("chosen is %q", x.picked())
		}
		x.send(tea.MouseWheelMsg{X: col, Y: row, Button: tea.MouseWheelDown})
		x.send(tea.MouseWheelMsg{X: col, Y: row, Button: tea.MouseWheelDown})
		x.settle()
		x.up(col+6, row+2)
		if x.copies("line003\n\nline004\n\nline005\n\nline006\n\nline007"); x.m.selecting() {
			t.Error("it goes on after the button is up")
		}

		x.keys("g")
		d, g := x.m.doc(), x.m.geometry()
		x.down(col, row)
		x.move(col+6, x.m.h-1)
		if d.top != 1 {
			t.Errorf("at the edge the first row is %d", d.top)
		}
		x.pass(10 * edgeTime)
		if d.top != 11 {
			t.Errorf("a while later it is %d", d.top)
		}
		x.move(col+6, row) // away from it
		x.pass(time.Second)
		if d.top != 11 {
			t.Errorf("away from the edge it is %d", d.top)
		}
		x.move(col+6, g.above-1)
		x.pass(4 * edgeTime)
		if d.top != 6 {
			t.Errorf("above the text it is %d", d.top)
		}
		x.pass(time.Minute)
		x.up(col+6, g.above-1)
		if x.copies("line000\n\nline001\n\nline002\n\nl"); d.top != 0 {
			t.Errorf("at the end it is %d", d.top)
		}

		last := d.rows.Len() - g.room
		d.scroll(x.m, last-10)
		x.down(col, g.above+2)
		x.move(col, x.m.h-1)
		x.pass(time.Minute)
		if d.top != last {
			t.Errorf("it goes on to %d, and the end is seen at %d", d.top, last)
		}
		x.up(col+90, x.m.h-1)
		if s := x.copied(); !strings.HasSuffix(s, "line199") {
			t.Errorf("copied is %q", s)
		}
	})
}

// TestEdgeStops has nothing go on when the button went up where nobody told of it,
// or what was chosen is gone.
func TestEdgeStops(t *testing.T) {
	t.Parallel()
	for name, stops := range map[string]func(x *world){
		"up":     func(x *world) { x.up(20, x.m.h-1) },
		"away":   func(x *world) { x.send(tea.BlurMsg{}); x.settle() },
		"tab":    func(x *world) { x.keys("tab") },
		"closed": func(x *world) { x.keys("x") },
		"esc":    func(x *world) { x.keys("esc") },
		"popup":  func(x *world) { x.keys("?") },
		"list":   func(x *world) { x.keys(":") },
		"press":  func(x *world) { x.down(20, 5) },
		"none":   func(x *world) { x.send(tea.MouseMotionMsg{X: 20, Y: x.m.h - 1}); x.settle() },
		"narrow": func(x *world) { x.resize(71, 21) },
		"editor": func(x *world) { x.keys("e") },
		"gone":   func(x *world) { x.disk.write("other\n"); x.pass(2 * time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in(t, 100, 21, manyLines(900), beside("/k/b.md", manyLines(300)), func(x *world) {
				d := x.m.doc()
				col, row := x.where("line003")
				x.down(col, row)
				x.move(col+6, x.m.h-1)
				x.pass(4 * edgeTime)
				if d.top != 5 || !x.m.drag.edge.runs() {
					t.Fatalf("the first row is %d", d.top)
				}
				x.copied()
				stops(x)
				if x.m.drag.edge.runs() {
					t.Error("the time still runs")
				}
				was := d.top
				if x.pass(3 * time.Second); d.top != was {
					t.Errorf("it goes on from %d to %d", was, d.top)
				}
				switch name {
				case "up", "press":
				case "away": // it can still be there when one comes back
					x.send(tea.FocusMsg{})
					if x.pass(time.Second); d.top != was {
						t.Error("it goes on by itself")
					}
					x.move(col+7, x.m.h-1)
					if x.pass(time.Second); d.top == was {
						t.Error("it does not go on with the mouse")
					}
					x.up(col+7, x.m.h-1)
				default:
					x.up(col+6, 8)
					x.copies("")
				}
			})
		})
	}
}

// TestChoiceStays has the same text be chosen whatever changes the rows.
func TestChoiceStays(t *testing.T) {
	t.Parallel()
	src := "above\n\n<details open>\n<summary>sum</summary>\n\nin it\n\n</details>\n\n" + japanese + "\n\n" + manyLines(60)
	in(t, 120, 40, src, nil, func(x *world) {
		x.drag("並べ替え", "時刻として")
		want := x.copied()
		if !strings.HasPrefix(want, "並べ替え") || !strings.HasSuffix(want, "時刻として") {
			t.Fatalf("%q", want)
		}
		for _, step := range []struct {
			name string
			do   func()
		}{
			{"width", func() { x.resize(76, 40) }},
			{"narrower text", func() { x.keys("<", "<") }},
			{"fold", func() { x.keys("C") }},
			{"unfold", func() { x.keys("O") }},
			{"scroll", func() { x.keys("space", "space") }},
			{"search", func() { x.keys("/", "l", "i", "enter", "n", "esc") }},
			{"written above", func() { x.disk.write("new\n\nnew\n\n" + src); x.pass(2 * time.Second) }},
			{"empty for a while", func() {
				x.disk.write("")
				x.pass(2 * time.Second)
				x.keys("y")
				x.copies("")
				x.disk.write(src)
				x.pass(2 * time.Second)
			}},
			{"gone", func() { x.disk.lose(errGone); x.pass(2 * time.Second) }},
		} {
			step.do()
			x.keys("y")
			if got := x.copied(); got != want {
				t.Errorf("after %s %q is copied, want %q", step.name, got, want)
			}
		}
	})
}

// TestChoiceInFold has what is folded away be chosen no more until it is there
// again.
func TestChoiceInFold(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "one\n\n<details open>\n<summary>sum</summary>\n\nin it\n\n</details>\n\ntwo\n", nil, func(x *world) {
		x.drag("one", "in")
		x.copies("one\n\nsum\n\nin")
		x.keys("C", "y")
		x.copies("one")
		x.keys("O", "y")
		x.copies("one\n\nsum\n\nin")
		x.drag("in", "two")
		x.keys("C")
		x.copied()
		x.keys("y")
		x.copies("sum\n\ntwo")
		x.has("▸ sum")
	})
}

// TestChoiceChanged has a choice be dropped with one of its ends.
func TestChoiceChanged(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "one two\n\nmiddle\n\nthree four\n", nil, func(x *world) {
		x.drag("two", "three")
		x.copies("two\n\nmiddle\n\nthree")
		x.disk.write("one two\n\nchanged\n\nand more\n\nthree four\n")
		x.pass(2 * time.Second)
		if got := x.picked(); got != "two\nchanged\nand more\nthree" {
			t.Errorf("chosen is %q", got)
		}
		x.keys("y")
		x.copies("two\n\nchanged\n\nand more\n\nthree")
		x.disk.write("one two\n\nchanged\n\nand more\n")
		x.pass(2 * time.Second)
		x.keys("y")
		x.copies("")

		// The same while the button is down
		col, row := x.where("changed")
		x.down(col, row)
		x.move(col+2, row)
		x.disk.write("one two\n\nand more\n")
		x.pass(2 * time.Second)
		if x.m.selecting() || x.picked() != "" {
			t.Errorf("chosen is %q", x.picked())
		}
		x.up(col+3, row)
		x.copies("")

		// and with the other end, that is below the mouse
		x.disk.write("one two\n\nmiddle\n\nlast\n")
		x.pass(2 * time.Second)
		col, row = x.where("one")
		x.down(col, row)
		x.move(x.end("middle"))
		x.disk.write("one two\n\nlast\n")
		x.pass(2 * time.Second)
		if x.m.selecting() || x.picked() != "" {
			t.Errorf("chosen is %q", x.picked())
		}
		x.up(col+3, row+2)
		x.copies("")
	})
	const notes = "\n\n[^a]: alph\n[^b]: bravo\n"
	in(t, 100, 30, "A[^a] B[^b]"+notes, nil, func(x *world) {
		x.drag("ph", "bra")
		x.copies("ph\nbra")
		x.disk.write("B[^b] A[^a]" + notes)
		x.pass(2 * time.Second)
		x.keys("y")
		x.copies("")
	})
}

// TestChoiceEnds has what is chosen be so until one is done with it.
func TestChoiceEnds(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "one [two](#a) three\n\n# a\n", beside("/k/b.md", "b\n"), func(x *world) {
		for name, tt := range map[string]struct {
			do    func()
			stays bool
		}{
			"the keys":     {func() { x.keys("?", "esc") }, false},
			"the settings": {func() { x.keys(",", "esc") }, false},
			"the outline":  {func() { x.keys("o", "esc") }, false},
			"the commands": {func() { x.keys(":", "esc") }, true},
			"a search":     {func() { x.keys("/", "o", "esc") }, true},
			"a link":       {func() { x.keys("n") }, true},
			"an editor":    {func() { x.keys("e"); x.pass(2 * time.Second) }, false},
			"a tab":        {func() { x.keys("tab", "tab"); x.pass(time.Second) }, false},
			"a press":      {func() { x.click(50, 20) }, false},
			"the tree":     {func() { x.keys("f", "f", "esc") }, false},
		} {
			x.drag("one", "one")
			x.copied()
			tt.do()
			if name == "the tree" {
				x.keys("esc")
			}
			x.copied()
			if x.keys("y"); (x.copied() == "one") != tt.stays {
				t.Errorf("after %s it is chosen: %v", name, !tt.stays)
			}
			x.keys("esc", "esc")
		}

		// One thing at a time
		x.keys("n")
		x.drag("three", "three")
		x.keys("/", "o", "n")
		x.keys("esc")
		if x.m.search != nil || !x.m.doc().pick.On() {
			t.Error("the search does not end first")
		}
		if x.keys("esc"); x.m.doc().pick.On() || x.m.doc().focus.on.Block == nil {
			t.Error("the choice does not end before the link")
		}
		if x.keys("esc"); x.m.doc().focus.on.Block != nil {
			t.Error("the link is still chosen")
		}
	})
}

// TestCopyByName finds the action in the list of commands, and has what was chosen
// be there for it.
func TestCopyByName(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "one two three\n", nil, func(x *world) {
		x.drag("two", "two")
		x.copied()
		x.keys(":", "c", "o", "p", "y", "enter")
		x.copies("two")
		x.keys("?", "z")
		for !strings.Contains(x.screen(), "Select text, copied when you let go") {
			was := x.screen()
			if x.keys("space"); x.screen() == was {
				t.Fatal("the mouse is not told of")
			}
		}
	})
}

// TestNarrowChoosesNothing has a screen without room neither choose nor tell of it.
func TestNarrowChoosesNothing(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "one two three\n", nil, func(x *world) {
		x.drag("two", "two")
		x.copies("two")
		x.resize(71, 30)
		if x.picked() != "" {
			t.Error("it is still chosen")
		}
		x.pass(5 * time.Second)
		was := x.screen()
		if x.keys("y"); x.screen() != was {
			t.Errorf("the key says something:\n%s", x.screen())
		}
		x.drag("one", "two")
		x.copies("")
		x.keys(":", "c", "o", "p", "y")
		x.hasNot("Copy the selected text")
		x.keys("esc")
		x.resize(100, 30)
		x.keys("y")
		x.copies("")

		// While the button is down
		col, row := x.where("one")
		x.down(col, row)
		x.move(col+5, row)
		x.resize(60, 30)
		x.up(col+5, row)
		x.copies("")
	})
}

// TestCopyIsPlain has nothing of a document go to the terminal as it is, nor what
// could run anything into the clipboard, and tells what was left out.
func TestCopyIsPlain(t *testing.T) {
	t.Parallel()
	const evil = "a\x1b[201~rm\x07\u202e b\tc"
	in(t, 100, 30, "```\n"+evil+"\n```\n\nx\x1by\n", nil, func(x *world) {
		x.each = func(tea.Msg) { checkScreen(x) }
		col, row := x.where("a")
		x.down(col, row)
		x.move(90, row)
		x.up(90, row)
		x.copies("a[201~rm b\tc")
		x.has("Copied 12 characters, left out 3 hidden ones")
		if s := x.log.String(); strings.Contains(s, "201~") {
			t.Errorf("the log has it: %s", s)
		}
		_, row = x.where("y")
		x.down(col-2, row)
		x.move(90, row)
		x.up(90, row)
		x.copies("xy")
		x.has("Copied 2 characters, left out 1 hidden one")
		x.hasNot("hidden ones")
	})
}

func TestCopyTooLong(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, strings.Repeat(strings.Repeat("word ", 99)+"word\n\n", pick.Most/490), nil, func(x *world) {
		x.down(10, 3)
		x.move(20, 4)
		x.keys("G")
		x.up(90, 28)
		x.copies("")
		x.has("Not copied, the selection is over 700 KB")
		if !x.m.doc().pick.On() {
			t.Error("it is not chosen any more")
		}
	})
}

// TestDragOverPictures has a picture be one character, that stands for its source.
func TestDragOverPictures(t *testing.T) {
	t.Parallel()
	in(t, 100, 40, "one\n\n```mermaid\ngraph TD\nA-->B\n```\n\ntwo $x$ three\n", drawsAll(drawn(200, 100), 0), func(x *world) {
		x.pass(3 * time.Second)
		if len(x.covered()) == 0 {
			t.Fatal("there is no picture")
		}
		x.drag("one", "three")
		x.copies("one\n\ngraph TD\nA-->B\n\ntwo x three")
	})
}

// TestCopyBeforeThereIsText has the key and the mouse do no harm until a document
// is laid out.
func TestCopyBeforeThereIsText(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "text\n", beside("/k/b.md", "other\n"), func(x *world) {
		x.layout = func() time.Duration { return time.Second }
		x.send(tea.KeyPressMsg(keyNamed("tab")))
		if d := x.m.doc(); d.rows != nil && !d.coming {
			x.t.Fatal("it is there at once")
		}
		x.send(tea.KeyPressMsg(keyNamed("y")))
		x.send(tea.MouseClickMsg{X: 10, Y: 4, Button: tea.MouseLeft})
		x.send(tea.MouseMotionMsg{X: 20, Y: 6, Button: tea.MouseLeft})
		x.send(tea.MouseReleaseMsg{X: 20, Y: 6, Button: tea.MouseLeft})
		x.copies("")
		x.pass(5 * time.Second)
		if x.has("other"); x.m.doc().pick.On() {
			x.t.Error("something is chosen")
		}
	})
}

// TestScriptsAreNowhere has what a script in a line says be neither read, found,
// copied nor in the list of headings.
func TestScriptsAreNowhere(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "# One <script>secret</script> two\n\nbefore <script>secret</script> after <style>secret{}</style> end\n", nil, func(x *world) {
		x.has("One two", "before after end")
		x.hasNot("secret")
		x.drag("before", "end")
		x.copies("before after end")
		x.keys("esc", "/")
		x.types("secret")
		x.has("/ secret", " 0  ‹")
		x.keys("esc", "o")
		x.has("─ Outline")
		if n := strings.Count(x.screen(), "One two"); n != 2 || strings.Contains(x.screen(), "secret") {
			t.Errorf("the heading is there %d times:\n%s", n, x.screen())
		}
	})
}
