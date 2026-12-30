package tui

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/tui/popup"
)

// notes has a directory with a long run of files.
func notes(n int) func(setup) {
	pairs := []string{"README.md", "# The project\n", "guide/first.md", "# First\n", "guide/deep/er.md", "# Deeper\n", "empty/x.txt", ""}
	for i := range n {
		pairs = append(pairs, fmt.Sprintf("notes/2026-%d.md", i+1), "# Note\n")
	}
	return among(pairs...)
}

// tree is the rows of the tree, without what is around them.
func (x *world) tree() string {
	x.t.Helper()
	var b strings.Builder
	for _, r := range x.m.tree.rows {
		b.WriteString(strings.TrimRight(x.m.drawTreeRow(r, 60, x.m.theme.Popup).Plain(), " ") + "\n")
	}
	return b.String()
}

func (x *world) isTree(want string) {
	x.t.Helper()
	if got := x.tree(); got != strings.TrimPrefix(want, "\n") {
		x.t.Errorf("the tree is\n%swant%s", got, want)
	}
}

func TestSide(t *testing.T) {
	t.Parallel()
	in(t, 120, 24, "# The start\n", all(notes(24), with(t, "files.view", "sidebar")), func(x *world) {
		x.pass(time.Second)
		if n := x.folder.listed("/k"); n != 1 {
			t.Errorf("the directory was read %d times", n)
		}
		if x.folder.headsRead()+x.folder.listed("/k/notes") > 0 {
			t.Error("more was read than what is seen")
		}
		golden(t, "side", x.screen())

		// The keys are for the text until they are asked for
		x.keys("j")
		if at := x.m.tree.list.Row(); at != 3 {
			t.Errorf("row %d is chosen", at)
		}
		x.keys("f", "k", "k", "l")
		x.has("▾ guide/", "▸ deep/", "first.md")
		x.keys("down", "l", "j", "h") // on the file in it
		x.has("▸ deep/ 1", "▾ guide/")
		x.keys("j", "enter")
		x.isOpen("a.md [first.md]")
		x.has("First", "• first.md")
		if !x.m.tree.focus {
			t.Error("the keys are not for the tree any more")
		}
		x.keys("esc", "j")
		x.keys("f", "f", "tab")
		x.isOpen("[a.md] first.md")

		// And with the mouse
		x.clickOn("▾ guide/")
		x.has("▸ guide/ 1")
		x.hasNot("• first.md")
		x.clickOn("README.md")
		x.isOpen("a.md [README.md] first.md")
		if !x.m.tree.focus {
			t.Error("a press in the column leaves the keys to the text")
		}
		x.click(80, 10)
		if x.m.tree.focus {
			t.Error("a press on the text leaves the keys to the tree")
		}
		x.clickOn("P find")
		x.has("─ Files ─")
	})
}

// TestTreeRun folds a long run of files, but for those that are open.
func TestTreeRun(t *testing.T) {
	t.Parallel()
	in(t, 120, 40, "# The start\n", all(beside("/k/notes/2026-12.md", "# Open\n", "/k/notes/odd.txt", "no Markdown\n"), notes(24), with(t, "files.view", "sidebar")), func(x *world) {
		x.clickOn("▸ notes/")
		x.has("▾ notes/")
		x.isTree(`
 ▸ empty/
 ▸ guide/
 ▾ notes/
     2026-1.md
     2026-2.md
     2026-3.md
     ⋯ 8 more
   • 2026-12.md
     ⋯ 11 more
     2026-24.md
   • odd.txt
 • a.md
   README.md
`)
		x.clickOn("⋯ 11 more")
		x.has("2026-4.md", "2026-13.md", "2026-23.md")
		x.hasNot("more")
		x.clickOn("▾ notes/")
		x.has("▸ notes/ 24")
	})
	in(t, 120, 40, "# The start\n", all(notes(10), with(t, "files.view", "sidebar")), func(x *world) {
		x.clickOn("▸ notes/")
		x.hasNot("more")
	})
}

// TestTreeReveals has the file on the screen be in sight, whatever is folded.
func TestTreeReveals(t *testing.T) {
	t.Parallel()
	in(t, 120, 24, "# The start\n", all(beside("/k/guide/deep/er.md", "# Deeper\n", "/elsewhere/b.md", "# Other\n", "/k/.git/c.md", "# Hidden\n"),
		notes(24), with(t, "files.view", "sidebar")), func(x *world) {
		x.folder.wait = func() time.Duration { return 300 * time.Millisecond }
		x.keys("tab")
		x.pass(5 * time.Second)
		x.has("▾ guide/", "▾ deep/", "• er.md")
		if r := x.m.tree.rows[x.m.tree.list.Row()]; r.path != "/k/guide/deep/er.md" {
			t.Errorf("chosen is %s", r.path)
		}
		x.keys("tab", "tab") // these are in no directory of the tree
		x.pass(5 * time.Second)
		x.has("• er.md")
		if x.m.tree.want != "" {
			t.Errorf("%s is waited for", x.m.tree.want)
		}
	})
	// Whoever moves meanwhile is not taken away
	in(t, 120, 24, "# The start\n", all(beside("/k/guide/deep/er.md", "# Deeper\n"), notes(24), with(t, "files.view", "sidebar")), func(x *world) {
		x.folder.wait = func() time.Duration { return time.Second }
		x.keys("tab", "f", "k", "k", "k", "k")
		x.pass(5 * time.Second)
		if at := x.m.tree.list.Row(); at != 0 {
			t.Errorf("row %d is chosen", at)
		}
	})
}

// TestTreeAgain has the tree follow the disk, also where the terminal does not
// tell that it is looked at again.
func TestTreeAgain(t *testing.T) {
	t.Parallel()
	for name, again := range map[string]func(x *world){
		"the terminal tells": func(x *world) { x.send(tea.FocusMsg{}) },
		"the key":            func(x *world) { x.keys("esc", "f") },
		"fold and unfold":    func(x *world) { x.keys("f", "f"); x.clickOn("▾ guide/"); x.clickOn("▸ guide/") },
	} {
		t.Run(name, func(t *testing.T) {
			in(t, 120, 24, "# The start\n", all(notes(3), with(t, "files.view", "sidebar")), func(x *world) {
				x.clickOn("▸ guide/")
				x.folder.put("guide/second.md", "")
				x.pass(time.Minute)
				x.hasNot("second.md")
				again(x)
				x.pass(time.Second)
				x.has("second.md")
				x.keys("tab")
				x.folder.files["/k/guide/second.md"].lose(errGone)
				x.send(tea.FocusMsg{})
				x.pass(time.Second)
				x.hasNot("second.md")
			})
		})
	}
	// Unfolding it alone is enough
	in(t, 120, 24, "# The start\n", all(notes(3), with(t, "files.view", "sidebar")), func(x *world) {
		x.clickOn("▸ guide/")
		x.folder.put("guide/second.md", "")
		x.clickOn("▾ guide/")
		x.clickOn("▸ guide/")
		x.has("second.md")
	})
}

// TestTreeKeepsLost has a file that was taken away stay in the tree while it is
// open.
func TestTreeKeepsLost(t *testing.T) {
	t.Parallel()
	in(t, 120, 24, "# The start\n", all(notes(3), with(t, "files.view", "sidebar")), func(x *world) {
		x.disk.lose(errGone)
		x.send(tea.FocusMsg{})
		x.pass(5 * time.Second)
		x.has("• a.md")
		x.keys("P", "enter")
		x.clickOn("README.md")
		x.keys("shift+tab", "x")
		x.hasNot("a.md")
	})
}

func TestTreeNotes(t *testing.T) {
	t.Parallel()
	in(t, 120, 24, "# The start\n", all(notes(3), with(t, "files.view", "sidebar")), func(x *world) {
		x.clickOn("▸ empty/")
		x.has("No Markdown files")
		x.folder.shut["/k/notes"] = fs.ErrPermission
		x.clickOn("▸ notes/")
		x.has("Cannot read the directo")
		x.folder.hang(true)
		x.clickOn("▸ guide/")
		x.hasNot("Loading…")
		x.pass(time.Second)
		x.has("Loading…")
	})
	// A disk that does not answer has no more wait for it than there may be
	in(t, 120, 60, "# The start\n", all(func(s setup) {
		var pairs []string
		for i := range 40 {
			pairs = append(pairs, fmt.Sprintf("dir-%d/a.md", i), "")
		}
		among(pairs...)(s)
	}, with(t, "files.view", "sidebar")), func(x *world) {
		x.pass(time.Second)
		x.folder.hang(true)
		for i := range 40 {
			x.clickOn(fmt.Sprintf("▸ dir-%d/", i))
			x.send(tea.FocusMsg{})
		}
		x.pass(time.Second)
		if x.folder.listing > readers {
			t.Errorf("%d directories are read at once", x.folder.listing)
		}
	})
}

// TestSideEdge drags the edge of the column, and the same text stays the first.
func TestSideEdge(t *testing.T) {
	t.Parallel()
	in(t, 130, 20, story(60), notes(24), func(x *world) {
		x.sets("[files]\nview = \"sidebar\"\n")
		x.to("Paragraph 25.")
		drag := func(from, to, want int) {
			t.Helper()
			x.send(tea.MouseClickMsg{X: from, Y: 9, Button: tea.MouseLeft})
			step := 1
			if to < from {
				step = -1
			}
			for at := from; at != to; at += step {
				x.send(tea.MouseMotionMsg{X: at + step, Y: 9, Button: tea.MouseLeft})
			}
			x.send(tea.MouseReleaseMsg{X: to, Y: 9, Button: tea.MouseLeft})
			x.settle()
			if x.m.side() != want || x.m.tree.held {
				t.Errorf("dragged to %d the column has %d cells", to, x.m.side())
			}
			if !strings.Contains(x.lines()[x.m.geometry().above], "Paragraph 25.") {
				t.Errorf("at %d the first is %q", to, x.lines()[x.m.geometry().above])
			}
		}
		drag(30, 45, 45)
		drag(45, 3, 18)
		drag(18, 120, 65)
		// The width that it was dragged to comes back with the room for it
		x.resize(100, 20)
		if x.m.side() != 50 {
			t.Errorf("on a smaller screen it has %d cells", x.m.side())
		}
		x.resize(130, 20)
		drag(65, 30, 30)
		x.sets("[files]\nview = \"tabs\"\n")
		x.has("Paragraph 25.")
		x.pass(time.Second)
		if x.m.side() != 0 || !strings.Contains(x.row(0), "Paragraph 25.") {
			t.Errorf("without the column:\n%s", x.screen())
		}
	})
}

func TestSideNarrow(t *testing.T) {
	t.Parallel()
	in(t, 120, 40, "# The start\n", all(beside("/k/b.md", "# Beside\n"), notes(24), with(t, "files.view", "sidebar")), func(x *world) {
		x.hasNot("Files 2")
		x.keys("f")
		x.resize(60, 40)
		x.has("≡ Files", "1/2")
		x.hasNot("notes/")
		if x.m.tree.focus {
			t.Error("the keys are for a tree that is not there")
		}
		x.keys("f")
		x.has("─ k/ ─", "▸ notes/")
		x.keys("esc")
		x.clickOn("≡ Files")
		x.has("─ Files ─")
		x.keys("esc")
		x.resize(120, 40)
		x.has("▸ notes/")
	})
}

func TestSideScrolls(t *testing.T) {
	t.Parallel()
	in(t, 120, 12, story(60), all(notes(24), with(t, "files.view", "sidebar")), func(x *world) {
		x.clickOn("▸ notes/")
		x.clickOn("⋯ 19 more")
		x.has("↓ 20 more")
		top := x.m.doc().top
		at := x.m.tree.list.Row()
		x.wheel(tea.MouseWheelDown, 0)
		x.has("↓ 17 more")
		x.wheel(tea.MouseWheelDown, 0)
		if x.m.doc().top != top || x.m.tree.list.Row() != at {
			t.Error("the wheel moves more than the rows")
		}
		x.keys("k") // back to where the choice is
		x.has("↓ 15 more")
		for range 20 {
			x.wheel(tea.MouseWheelDown, 0)
		}
		x.has("README.md")
		x.hasNot("↓")
		x.send(tea.MouseWheelMsg{X: 80, Y: 5, Button: tea.MouseWheelDown})
		if x.m.doc().top == top {
			t.Error("the wheel does not move the text")
		}
	})
}

func TestOverlay(t *testing.T) {
	t.Parallel()
	in(t, 120, 24, "# The start\n", all(notes(24), with(t, "files.view", "overlay", "tabs.show", "always")), func(x *world) {
		x.clickOn("Files 1")
		x.pass(time.Second)
		golden(t, "overlay", x.screen())
		x.clickOn("▸ guide/")
		x.has("─ Files  k/ ─")
		x.clickOn("first.md")
		x.isOpen("a.md [first.md]")
		x.hasNot("─ Files  k/ ─")
		x.keys("f")
		x.has("• first.md") // that is chosen
		x.keys("h", "h")
		x.has("▸ guide/ 1")
		x.keys("right", "left", "f")
		x.hasNot("─ Files  k/ ─")
		x.keys("f")
		x.clickOn("P by name")
		x.has("─ Files ─")
		x.keys("esc", "P")
		x.has("─ Files ─")
	})
}

// TestOverlayHeight has the tree be as high as it was at most since it was opened,
// and as low as it needs to be when it is.
func TestOverlayHeight(t *testing.T) {
	t.Parallel()
	in(t, 120, 40, "# The start\n", all(notes(24), with(t, "files.view", "overlay")), func(x *world) {
		high := func() int { return x.m.over.box.Rect(x.m.popupScreen()).H }
		x.keys("f")
		x.pass(time.Second)
		folded := high()
		x.clickOn("▸ notes/")
		x.pass(time.Second)
		unfolded := high()
		if unfolded <= folded {
			t.Fatalf("it is %d high, and %d with more in it", folded, unfolded)
		}
		x.clickOn("▾ notes/")
		if x.has("▸ notes/"); high() != unfolded {
			t.Errorf("folded again it is %d high, not %d", high(), unfolded)
		}
		x.keys("esc", "f")
		x.pass(time.Second)
		if high() != folded {
			t.Errorf("opened again it is %d high, not %d", high(), folded)
		}
	})
}

// TestChooseOverlay has the setting show what it is, since nothing else changes.
func TestChooseOverlay(t *testing.T) {
	t.Parallel()
	in(t, 120, 24, "# The start\n", notes(24), func(x *world) {
		x.sets("[files]\nview = \"overlay\"\n")
		x.has("─ Files  k/ ─")
		x.keys("esc")
		x.sets("[files]\nview = \"overlay\"\n[tabs]\nsort = \"name\"\n")
		x.hasNot("─ Files  k/ ─")
		x.sets("")
		x.keys("P")
		x.sets("[files]\nview = \"overlay\"\n")
		x.has("─ Files ─")
	})
}

// TestPopups is what has to be true of every popup. There is one entry of the
// table for each that is not in the middle, with the reason.
func TestPopups(t *testing.T) {
	t.Parallel()
	apart := map[popupKind]string{
		filesPopup:    "it hangs from its button",
		treePopup:     "it hangs from the button of the list",
		menuPopup:     "it hangs from its button",
		settingsPopup: "it leaves the text in sight that it changes",
	}
	open := func(t *testing.T, w, h int, k popupKind, f func(x *world, r popup.Rect)) {
		in(t, w, h, story(60), all(beside("/k/b.md", "# Beside\n"), manyFiles(40)), func(x *world) {
			x.popup(k)
			if x.m.over == nil || x.m.over.kind != k {
				t.Fatal("it is not there")
			}
			f(x, x.m.over.box.Rect(x.m.popupScreen()))
		})
	}
	for k := range popupKinds {
		t.Run(fmt.Sprint(k), func(t *testing.T) {
			for _, w := range []int{80, 150} {
				for _, h := range []int{12, 24, 44, 70} {
					open(t, w, h, k, func(x *world, r popup.Rect) {
						checkScreen(x)
						if r.X < 0 || r.Y < 1 || r.X+r.W > w || r.Y+r.H > h {
							t.Errorf("%d by %d: %v is not on the screen", w, h, r)
						}
						if free := (h + 3) / 6; apart[k] == "" && h > 14 && (r.Y < free || h-r.Y-r.H < free) {
							t.Errorf("%d by %d: at %v it leaves less than a sixth", w, h, r)
						}
						if _, ok := x.m.over.box.Popup().(popup.Placer); ok != (apart[k] != "") {
							t.Error("it has a place of its own without a reason, or a reason without one")
						}
						if strings.ContainsFunc(x.screen(), func(r rune) bool { return r >= 0x3000 && r < 0xe000 }) {
							t.Errorf("its words are not English:\n%s", x.screen())
						}
						if _, ok := x.m.over.box.Popup().(popup.Writer); ok {
							if !x.m.writing() {
								x.keys("/")
							}
							for _, s := range []string{"1", "2", "nothing"} {
								x.types(s)
								if is := x.m.over.box.Rect(x.m.popupScreen()); is != r {
									t.Errorf("%d by %d: while one types it goes from %v to %v", w, h, r, is)
								}
							}
						}
					})
				}
			}
			for w := 1; w < 200; w += 7 {
				open(t, w, 20, k, func(x *world, _ popup.Rect) { checkScreen(x) })
			}
			for name, leave := range map[string]func(x *world, r popup.Rect){
				"esc":               func(x *world, _ popup.Rect) { x.keys("esc") },
				"a click beside it": func(x *world, r popup.Rect) { x.click(r.X+r.W+1, 0) },
			} {
				open(t, 150, 44, k, func(x *world, r popup.Rect) {
					was, first := x.open(), x.m.doc().top
					if leave(x, r); x.m.over != nil {
						t.Errorf("%s does not close it", name)
					}
					if x.open() != was || x.m.doc().top != first {
						t.Errorf("%s does more than close it", name)
					}
				})
			}
			open(t, 150, 44, k, func(x *world, r popup.Rect) {
				top := x.m.doc().top
				x.send(tea.MouseWheelMsg{X: r.X + 2, Y: r.Y + 4, Button: tea.MouseWheelDown})
				if x.m.doc().top != top {
					t.Error("the wheel on it moves the text")
				}
				x.send(tea.MouseWheelMsg{X: r.X + r.W + 3, Y: r.Y + 4, Button: tea.MouseWheelDown})
				if x.m.doc().top == top {
					t.Error("the wheel beside it does not move the text")
				}
				x.send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
				if x.settle(); !x.quit {
					t.Error("ctrl+c does not quit")
				}
			})
		})
	}
}

// TestSheets has the lists on a narrow screen.
func TestSheets(t *testing.T) {
	t.Parallel()
	in(t, 48, 30, "# The start\n", all(beside("/k/b.md", "# Beside\n"), notes(24)), func(x *world) {
		x.pass(time.Second)
		var b strings.Builder
		x.keys("P")
		x.pass(time.Second)
		if x.m.View().Cursor != nil {
			t.Error("the cursor is there before one is to write")
		}
		b.WriteString(x.screen())
		x.clickOn("Filter by")
		if x.m.View().Cursor == nil {
			t.Error("there is no cursor to write at")
		}
		x.clickOn("×")
		x.keys("f")
		x.pass(time.Second)
		b.WriteString(x.screen())
		golden(t, "sheets", b.String())
	})
}

// TestEveryWidth draws the lists on screens of every width.
func TestEveryWidth(t *testing.T) {
	t.Parallel()
	for _, view := range []string{"tabs", "sidebar", "overlay"} {
		in(t, 100, 24, sample(t, walkthrough), all(ten(), notes(24), with(t, "files.view", view)), func(x *world) {
			for _, keys := range [][]string{nil, {"P"}, {"esc", "f"}} {
				x.keys(keys...)
				for w := 1; w <= 200; w++ {
					x.send(tea.WindowSizeMsg{Width: w, Height: 24})
					checkScreen(x)
				}
				for h := range 30 {
					x.send(tea.WindowSizeMsg{Width: 100, Height: h})
					checkScreen(x)
				}
				x.resize(100, 24)
			}
		})
	}
}

// TestListNames has nothing of a name get to the terminal as anything but text.
func TestListNames(t *testing.T) {
	t.Parallel()
	name := "odd\x1b[31m\u202e\n.md"
	in(t, 100, 24, "# The start\n", all(among(name, "# Title \x1b]0;x\x07 \u009b2J\n", "dir\x1b[2J/a.md", ""), with(t, "files.view", "sidebar")), func(x *world) {
		x.keys("ctrl+p")
		x.pass(time.Second)
		x.types("odd")
		for _, s := range []string{x.styles(), x.m.View().Content} {
			if plain := ansi.Strip(s); strings.ContainsAny(plain, "\x1b\x07\u202e\u009b") {
				t.Errorf("it gets to the terminal: %q", plain)
			}
			for _, bad := range []string{"\x1b]0", "\x1b[2J", "odd\x1b[31m"} {
				if strings.Contains(s, bad) {
					t.Errorf("%q gets to the terminal", bad)
				}
			}
		}
		x.keys("enter")
		if len(x.m.docs) != 2 {
			t.Errorf("%d are open", len(x.m.docs))
		}
	})
}
