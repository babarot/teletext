package tui

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/popup"
)

// swipe is a finger that moves over the screen, which comes as steps of the wheel.
func (x *world) swipe(col, row int) {
	x.send(tea.MouseWheelMsg{X: col, Y: row, Button: tea.MouseWheelDown})
	x.settle()
}

// kind is the popup that is on the screen, or -1.
func (x *world) kind() popupKind {
	if x.m.over == nil {
		return -1
	}
	return x.m.over.kind
}

func TestNarrow(t *testing.T) {
	t.Parallel()
	in(t, 48, 50, sample(t, walkthrough), all(plain, ten(), manyFiles(3)), func(x *world) {
		x.pass(5 * time.Second)
		golden(t, "narrow", x.screen())
		x.clickOn(" ›")
		x.has("‹ file-number-2.md ›", " 2/10")
		x.clickOn("‹")
		x.clickOn("‹")
		x.has("‹ file-number-10.md ›", " 10/10")
		// The name, the number and the button have the list come
		for _, on := range []string{"file-number-10", "10/10", "≡ Files"} {
			if x.clickOn(on); x.kind() != filesPopup {
				t.Errorf("%s does not open the list:\n%s", on, x.screen())
			}
			x.hasNot("⋯")
			x.click(20, 0) // beside it
			if x.kind() != -1 {
				t.Errorf("a press beside it does not close it")
			}
			x.has("⋯")
		}
		x.clickOn("≡ Files")
		x.clickOn("file-number-3.md")
		if x.has("‹ file-number-3.md ›"); x.kind() != -1 {
			t.Error("the list stays")
		}
		x.clickOn("⋯")
		if x.kind() != commandsPopup {
			t.Error("⋯ does not open the commands")
		}
	})
	// All three rows of a button are the button
	in(t, 48, 50, "text\n", nil, func(x *world) {
		for y := 47; y < 50; y++ {
			if x.click(10, y); x.kind() != filesPopup {
				t.Errorf("nothing is at row %d", y)
			}
			x.keys("esc")
		}
		for col := range 48 {
			if _, none := x.m.hit(col, 48).Target.(actionPlace); !none && x.m.hit(col, 48).Target != (filesPlace{}) {
				t.Errorf("nothing is at column %d", col)
			}
		}
		x.has("‹ a.md ›", "1/1")
		x.sets("[files]\nview = \"overlay\"\n")
		x.keys("esc")
		if x.clickOn("≡ Files"); x.kind() != treePopup {
			t.Error("the button does not open the tree")
		}
	})
}

// TestNarrowLimit has the form of a narrow screen begin below 72 columns.
func TestNarrowLimit(t *testing.T) {
	t.Parallel()
	in(t, 72, 30, "text\n", ten(), func(x *world) {
		x.hasNot("⋯", "1/10")
		x.resize(71, 30)
		x.has("⋯", "1/10")
		x.resize(76, 30)
		x.hasNot("⋯", "1/10")
	})
}

// TestTitle has the name of the document at the top, whatever is told of it.
func TestTitle(t *testing.T) {
	t.Parallel()
	long := "/k/" + strings.Repeat("長い名前", 10) + ".md"
	in(t, 48, 30, "text\n", beside("/k/b.md", "Other.\n", long, "Long.\n"), func(x *world) {
		ink := func(name string) (is string) {
			for _, r := range x.m.screen().Lines[0].Runs() {
				if r.Text.String() == name {
					return fmt.Sprint(r.Ink == x.m.theme.Error, " ", r.Strike)
				}
			}
			t.Fatalf("no %s in %q", name, x.lines()[0])
			return ""
		}
		x.keys("tab", "shift+tab")
		x.disks[1].write("Changed.\n")
		x.pass(3 * time.Second)
		if l := x.lines()[0]; !strings.HasSuffix(l, "● 1/3 ") {
			t.Errorf("one in the back changed, and there is %q", l)
		}
		x.disk.lose(errGone)
		x.pass(3 * time.Second)
		if is := ink("a.md"); is != "true true" {
			t.Errorf("one that is gone is drawn as %s", is)
		}
		x.disk.lose(errClosed)
		x.pass(3 * time.Second)
		if is := ink("a.md"); is != "true false" {
			t.Errorf("one that cannot be read is drawn as %s", is)
		}
		x.keys("tab")
		x.pass(3 * time.Second)
		if l := x.lines()[0]; strings.Contains(l, "●") || ink("b.md") != "false false" {
			t.Errorf("it is read, and there is %q", l)
		}
		x.keys("tab")
		if l := x.lines()[0]; !strings.Contains(l, "‹ 長い名前長い") || !strings.Contains(l, "… ›") || !strings.HasSuffix(l, " 3/3 ") {
			t.Errorf("a long name is %q", l)
		}
		for w := 1; w < 72; w++ {
			x.resize(w, 30)
			checkScreen(x)
		}
	})
}

// TestAboveButtons has nothing of what comes and goes be on the buttons.
func TestAboveButtons(t *testing.T) {
	t.Parallel()
	in(t, 48, 30, sample(t, walkthrough)+story(30), all(ten(), with(t, "scrollbar", "always")), func(x *world) {
		buttons := func() string { return strings.Join(x.lines()[27:], "\n") }
		was := buttons()
		over := func(what string) {
			t.Helper()
			if buttons() != was {
				t.Errorf("%s is on the buttons:\n%s", what, x.screen())
			}
		}
		x.keys("s")
		if !strings.HasPrefix(x.lines()[26], " Tabs sorted by name ") {
			t.Errorf("what a key did is not above the buttons:\n%s", x.screen())
		}
		x.keys("s", "G")
		over("the bar")
		x.disk.lose(errGone)
		x.pass(3 * time.Second)
		if !strings.Contains(x.lines()[26], "╰") || !strings.Contains(x.lines()[21], "╭") {
			t.Errorf("the box is not above the buttons:\n%s", x.screen())
		}
		over("the box")
		x.keys("space", "b", "g")
		for range 40 {
			for _, r := range x.covered() {
				if r.Max.Y > 27 {
					t.Fatalf("an image is on %v", r)
				}
			}
			x.keys("j")
		}
		x.keys("P", "s")
	})
}

// TestSwipe has a finger move the text from wherever it is, and what is over it
// when it is on that.
func TestSwipe(t *testing.T) {
	t.Parallel()
	in(t, 48, 30, story(60)+strings.Repeat("\n## More\n", 30), all(ten(), manyFiles(30)), func(x *world) {
		for _, row := range []int{0, 10, 28} {
			top, at := x.m.doc().top, x.m.tabs.to
			if x.swipe(20, row); x.m.doc().top != top+wheelRows || x.m.tabs.to != at {
				t.Errorf("from row %d it moves the text by %d", row, x.m.doc().top-top)
			}
		}
		for k := range popupKinds {
			x.popup(k)
			if k == keysPopup {
				x.keys("z")
			}
			box, top := x.m.over.box, x.m.doc().top
			row, first := box.Choice.Row(), box.Choice.Sight.Top
			if x.swipe(20, 25); box.Choice.Row() == row && box.Choice.Sight.Top == first || x.m.doc().top != top {
				t.Errorf("in popup %d it does not move that, or the text", k)
			}
			x.keys("esc")
		}
	})
}

// TestNarrowSearch has the line of a search on the buttons, and what there is to
// say above both.
func TestNarrowSearch(t *testing.T) {
	t.Parallel()
	src := story(30) + "\n## A heading\n\nEnd.\n"
	for _, w := range []int{40, 48} {
		in(t, w, 30, src, ten(), func(x *world) {
			x.clickOn("Search")
			x.types("paragraph")
			x.pass(time.Second)
			if l := x.lines(); !strings.HasPrefix(l[26], " / paragraph") || !strings.Contains(l[28], "≡ Files") {
				t.Fatalf("the search is not on the buttons:\n%s", x.screen())
			}
			x.has("1/30")
			x.click(w-6, 26)
			x.has("2/30")
			x.click(w-10, 26)
			x.has("1/30")
			x.disk.lose(errGone)
			x.pass(3 * time.Second)
			if l := x.lines(); strings.Contains(l[25], "╰") != (w >= 42) || !strings.HasPrefix(l[26], " / ") { // else there is a label only
				t.Errorf("the box is on the search:\n%s", x.screen())
			}
			x.do(x.m.say(text.Const("A message")))
			if l := x.lines(); !strings.HasPrefix(l[25], " A message ") {
				t.Errorf("the message is not above the search:\n%s", x.screen())
			}
			x.disk.back()
			x.pass(3 * time.Second)
			x.click(w-2, 26)
			if x.m.search != nil {
				t.Errorf("× does not end it:\n%s", x.screen())
			}
			x.clickOn("Outline")
			if x.kind() != outlinePopup {
				t.Fatal("the button does not open the outline")
			}
			y := slices.IndexFunc(x.lines(), func(l string) bool { return strings.Contains(l, "A heading") })
			if y < 0 || strings.Trim(x.lines()[y-1], " │┃") != "" {
				t.Errorf("no space is between the headings:\n%s", x.screen())
			}
			x.clickOn("A heading")
			if x.kind() != -1 || x.m.doc().top == 0 {
				t.Error("a press on a heading does not go there")
			}
			x.clickOn("Search")
			x.clickOn("Outline") // which ends the search
			if x.m.search != nil || x.kind() != outlinePopup {
				t.Error("a button does nothing during a search")
			}
		})
	}
	// A search is always there, and the buttons only where three rows of text are too
	in(t, 48, 30, src, nil, func(x *world) {
		x.keys("/")
		x.types("par")
		for h := 1; h < 14; h++ {
			x.resize(48, h)
			checkScreen(x)
			g := x.m.geometry()
			if (g.buttons > 0) != (h >= 9) {
				t.Errorf("%d rows: %d rows of buttons", h, g.buttons)
			}
			l := x.lines()
			if !strings.HasPrefix(l[h-g.below], " / par") && h > 1 {
				t.Errorf("%d rows: no search:\n%s", h, x.screen())
			}
			if h == 1 && !strings.HasPrefix(l[0], " / par") {
				t.Errorf("the search can be pressed, and is not seen: %q", l[0])
			}
			if h > 2 && g.room < min(h-3, leastText) {
				t.Errorf("%d rows: %d of text", h, g.room)
			}
		}
	})
}

// TestSheet opens and closes one with a finger.
func TestSheet(t *testing.T) {
	t.Parallel()
	in(t, 48, 40, "text\n", ten(), func(x *world) {
		x.clickOn("≡ Files")
		if x.m.View().Cursor != nil {
			t.Error("the keyboard comes up over the list")
		}
		high := func() int { return x.m.over.box.Rect(x.m.popupScreen()).H }
		if high() != 22 {
			t.Errorf("it is %d high", high())
		}
		x.clickOn("━━━")
		if high() != 38 {
			t.Errorf("pressed on its edge it is %d high", high())
		}
		x.clickOn("━━━")
		if high() != 22 {
			t.Errorf("and again %d", high())
		}
		y := x.m.over.box.Rect(x.m.popupScreen()).Y
		x.send(tea.MouseClickMsg{X: 20, Y: y, Button: tea.MouseLeft})
		x.send(tea.MouseMotionMsg{X: 20, Y: y + 9, Button: tea.MouseLeft})
		x.send(tea.MouseReleaseMsg{X: 20, Y: y + 9, Button: tea.MouseLeft})
		if x.m.over == nil || high() != 22 {
			t.Error("to drag its edge does something")
		}
		if x.clickOn("Filter"); x.m.View().Cursor == nil {
			t.Error("nothing can be written after a press on the field")
		}
		if x.clickOn("×"); x.m.over != nil {
			t.Error("× does not close it")
		}
	})
}

// TestTouch does everything that can be done with a finger alone: each action has
// its row behind the button for all of them. What is added later has to be there.
func TestTouch(t *testing.T) {
	t.Parallel()
	without := map[keymap.Action]string{
		keymap.Copy:      "no text is chosen on a narrow screen, as a finger that moves scrolls",
		keymap.Interrupt: "there is a way to quit",
		keymap.Escape:    "what can be closed or ended has its own place to press",
	}
	in(t, 48, 50, "text\n", nil, func(x *world) {
		names := map[keymap.Action]string{}
		for _, d := range keymap.CommandDefs() {
			names[d.Action] = d.Does
		}
		for a, do := range x.m.actions {
			if without[a] != "" {
				continue
			}
			did := false
			x.m.actions[a] = func(m *model) tea.Cmd {
				did = true
				return do(m)
			}
			x.clickOn("⋯")
			for range 100 {
				if a == keymap.Commands || strings.Contains(x.screen(), " "+names[a]+" ") {
					break
				}
				x.swipe(20, 40)
			}
			if a != keymap.Commands {
				x.clickOn(" " + names[a] + " ")
			}
			if !did {
				t.Errorf("%s is not done", a)
			}
			x.m.actions[a] = do
			x.pass(time.Second)
			if x.m.over != nil {
				x.clickOn("×")
			}
			x.quit, x.m.quits = false, false
		}
	})
	for _, w := range []int{40, 48} {
		in(t, w, 50, "text\n", manyFiles(3), func(x *world) {
			for k := range popupKinds {
				x.popup(k)
				hints := 0
				for _, h := range x.m.over.box.Popup().Hints() {
					if !strings.Contains(x.screen(), h.Says.String()+" "+h.Does.String()) {
						t.Errorf("%d columns: no %q in popup %d:\n%s", w, h.Does, k, x.screen())
					}
					hints++
				}
				if hints == 0 {
					t.Errorf("popup %d tells no key", k)
				}
			}
			if x.m.over.box.Popup().Title() != text.Const("Keys") {
				t.Error("the last one is another")
			}
		})
	}
}

// TestTurn turns a phone, at every place of a document and with everything that
// can be over it.
func TestTurn(t *testing.T) {
	t.Parallel()
	turns := [][2]int{{100, 48}, {48, 100}, {40, 10}, {48, 100}, {150, 10}, {48, 100}}
	in(t, 48, 100, story(40)+sample(t, blocks), all(ten(), with(t, "details.start", "open")), func(x *world) {
		d := x.m.doc()
		for top := 0; top < d.rows.Len(); top += 3 {
			d.scroll(x.m, top)
			x.send(nil)
			if d.top == d.maxTop(x.m) {
				break
			}
			key, off := first(x)
			was := d.top
			for _, size := range turns {
				x.resize(size[0], size[1])
				checkScreen(x)
				if d.top != 0 && d.top != d.maxTop(x.m) && off >= 0 && !reads(x, key, off) {
					if row, shown := d.rows.RowOf(doc.Place{Key: key, Off: off}); shown {
						t.Fatalf("on %v row %d is the first, and what was read is on %d", size, d.top, row)
					}
				}
			}
			if d.top != was {
				t.Fatalf("back on the first screen row %d is row %d", was, d.top)
			}
		}
	})
	for _, view := range []string{"tabs", "sidebar", "overlay"} {
		in(t, 48, 100, story(40), all(ten(), manyFiles(20), with(t, "files.view", view)), func(x *world) {
			for k := range popupKinds {
				x.popup(k)
				x.keys("down", "down", "down")
				if w, ok := x.m.over.box.Popup().(popup.Writer); ok {
					if _, _, ok := w.Input(); ok {
						x.types("e")
						x.keys("down", "down")
					}
				}
				chosen := func() any {
					box := x.m.over.box
					if i := box.Choice.Row(); i >= 0 {
						return box.Popup().ID(i)
					}
					return -1
				}
				was, looks := chosen(), x.screen()
				for _, size := range turns {
					x.resize(size[0], size[1])
					checkScreen(x)
					if x.kind() != k || chosen() != was {
						t.Fatalf("%s, on %v: popup %d is %d, and %v is chosen, not %v", view, size, k, x.kind(), chosen(), was)
					}
				}
				if is := x.screen(); is != looks {
					t.Errorf("%s: popup %d is on the first screen again\n%s\nand was\n%s", view, k, is, looks)
				}
				x.keys("esc", "esc")
			}
		})
	}
}

// TestSmall has every size of a narrow screen, with anything over it.
func TestSmall(t *testing.T) {
	t.Parallel()
	in(t, 48, 30, sample(t, walkthrough), ten(), func(x *world) {
		for k := popupKind(-1); k < popupKinds; k++ {
			if k >= 0 {
				x.do(x.m.openPopup(k))
			}
			for w := 1; w <= 80; w += 3 {
				for h := range 16 {
					x.send(tea.WindowSizeMsg{Width: w, Height: h})
					checkScreen(x)
				}
			}
		}
	})
	in(t, 40, 10, story(9), ten(), func(x *world) {
		x.has("Story", "≡ Files", "⋯", "1/10")
		x.clickOn("⋯")
		x.has("Down one line")
	})
}

// besideButtons tells what is wrong with the buttons and what is near them.
func besideButtons(x *world) string {
	m, g := x.m, x.m.geometry()
	if g.buttons == 0 || m.over != nil || m.terminal.waits {
		return ""
	}
	at := image.Rect(0, m.h-g.buttons, m.w, m.h)
	for _, r := range x.covered() {
		if r.Overlaps(at) {
			return fmt.Sprintf("an image is on them, at %v", r)
		}
	}
	places := m.screen().Places
	is := false
	for _, p := range places {
		on := image.Rect(p.X, p.Y, p.X+p.W, p.Y+p.H).Overlaps(at)
		if !on {
			continue
		}
		if a, ok := p.Target.(actionPlace); ok || p.Target == (filesPlace{}) {
			is = is || a.action == keymap.Commands
			continue
		}
		return fmt.Sprintf("%T is on them", p.Target)
	}
	if !is && m.w > 0 {
		return "there is no way to the commands"
	}
	return ""
}

// TestSheetsStay has every popup of a narrow screen as it is drawn, with its
// colors. What is changed for a wide one is to leave them as they are.
func TestSheetsStay(t *testing.T) {
	t.Parallel()
	files := all(manyFiles(23), beside("/k/changed.md", "# Changed\n", "/k/gone.md", "# Gone\n", "/k/shut.md", "# Shut\n", "/k/more/a.md", "# Another of the name\n"))
	src := "# The start\n\nText.\n\n" + strings.Repeat("## 見出し of a part that is long enough to be cut\n\nText.\n\n### Deeper\n\nText.\n\n", 8)
	for _, size := range [][2]int{{71, 30}, {48, 30}, {40, 12}} {
		in(t, size[0], size[1], src, files, func(x *world) {
			x.keys("tab", "tab", "tab", "tab", "shift+tab", "shift+tab", "shift+tab", "shift+tab")
			x.disks[1].write("# Changed again\n")
			x.disks[2].lose(errGone)
			x.disks[3].lose(errors.New("permission denied"))
			x.pass(time.Minute)
			var b strings.Builder
			var styles map[draw.Style]string
			show := func(state string) {
				fmt.Fprintf(&b, "== %s\n", state)
				from := max(x.m.over.box.Rect(x.m.popupScreen()).Y-1, 0)
				for _, l := range x.m.screen().Lines[from:] {
					b.WriteString(strings.TrimRight(l.Plain(), " ") + "\t" + styleCodes(x.m.pen, l, styles) + "\n")
				}
			}
			legend := func() { // so that another color is seen here too
				var out []string
				for s, code := range styles {
					says := code + " " + hexOf(s.Ink) + " on " + hexOf(s.Ground)
					for _, is := range []struct {
						on   bool
						name string
					}{{s.Bold, " bold"}, {s.Italic, " italic"}, {s.Underline, " underline"}, {s.Strike, " strike"}} {
						if is.on {
							says += is.name
						}
					}
					out = append(out, says)
				}
				slices.Sort(out)
				b.WriteString(strings.Join(out, "\n") + "\n\n")
			}
			for k := range popupKinds {
				x.popup(k)
				styles = map[draw.Style]string{} // each has its own, so that one leaves the others alone
				name := x.m.over.box.Popup().Title().String()
				show(name)
				if size[0] != 48 && size[1] > 12 {
					legend()
					continue
				}
				x.keys("down", "down")
				if size[1] > 12 {
					show(name + ", two down")
				}
				if x.m.writing() {
					x.types("e")
					show(name + ", written")
					x.keys("esc", "down", "backspace")
					show(name + ", put away")
				}
				x.click(size[0]/2, x.m.over.box.Rect(x.m.popupScreen()).Y)
				show(name + ", in full")
				legend()
			}
			styles = map[draw.Style]string{}
			x.popup(filesPopup)
			x.keys("ctrl+o")
			show("the question")
			legend()
			golden(t, fmt.Sprint("stays-", size[0]), b.String())
		})
	}
}

func hexOf(c color.Color) string {
	if c == nil {
		return "none"
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("%02x%02x%02x", r>>8, g>>8, b>>8)
}

// styleCodes are the styles of a line, each a letter with how many cells it goes
// on for. What cannot be seen of a blank does not count.
func styleCodes(pen draw.Pen, l draw.Line, styles map[draw.Style]string) string {
	var b strings.Builder
	last, cells := "", 0
	end := func() {
		if cells > 0 {
			fmt.Fprintf(&b, "%s%d", last, cells)
		}
	}
	for _, r := range l.Runs() {
		s := r.Style
		if strings.TrimSpace(r.Text.String()) == "" {
			s.Ink, s.Bold, s.Italic = nil, false, false
		}
		code, ok := styles[s]
		if !ok {
			code = string(rune('a' + len(styles)))
			styles[s] = code
		}
		if code != last {
			end()
			last, cells = code, 0
		}
		cells += pen.Width(r.Text)
	}
	end()
	return b.String()
}

// TestSheetOpensWhatIsSeen has enter and a press open the only row there is room
// for, though the sheet gets lower as soon as nobody writes in it.
func TestSheetOpensWhatIsSeen(t *testing.T) {
	t.Parallel()
	for h := 4; h < 16; h++ {
		for _, way := range []string{"enter", "press"} {
			in(t, 71, h, "# The start\n", manyFiles(5), func(x *world) {
				x.keys("P")
				x.types("file-3")
				x.pass(time.Second)
				seen := strings.Contains(x.screen(), "file-3.md")
				if h == 9 && !seen {
					t.Fatalf("the row is not there:\n%s", x.screen())
				}
				switch {
				case way == "enter":
					x.keys("enter")
				case !seen:
					return
				default:
					x.clickOn("file-3.md")
				}
				x.pass(time.Second)
				if opened := len(x.m.docs) == 2; opened != seen {
					t.Errorf("%d rows, %s: the row is seen: %v, and opened: %v", h, way, seen, opened)
				}
			})
		}
	}
}
