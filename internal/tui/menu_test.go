package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/tui/popup"
)

func TestMenu(t *testing.T) {
	t.Parallel()
	in(t, 100, 40, story(60), all(shown, beside("/k/b.md", "# Beside\n")), func(x *world) {
		x.keys("m") // else there is no bookmark to list
		x.clickOn("≡")
		golden(t, "menu", x.screen())
		// Pressed again it goes, as with a press on anything beside it
		if x.clickOn("≡"); x.kind() != -1 {
			t.Error("the button does not close it")
		}
	})
	// Each row does what its key does, there and in the menu
	for _, tt := range []struct {
		row, key string
		kind     popupKind
	}{
		{"What's new", "", whatsNewPopup},
		{"Settings", ",", settingsPopup},
		{"Outline", "o", outlinePopup},
		{"Search", "/", -1},
		{"Bookmarks", "'", bookmarksPopup},
		{"All commands", ":", commandsPopup},
		{"Keys", "?", keysPopup},
		{"Quit", "q", -1},
	} {
		for way, do := range map[string]func(x *world){
			"a press": func(x *world) { x.clickOn(tt.row) },
			"the key": func(x *world) { x.keys(tt.key) },
			"enter": func(x *world) {
				for range 10 {
					x.keys("k")
				}
				for !strings.Contains(x.chosenRow(), tt.row) {
					x.keys("j")
				}
				x.keys("enter")
			},
		} {
			if way == "the key" && tt.key == "" {
				continue
			}
			in(t, 100, 40, story(60), all(shown, beside("/k/b.md", "# Beside\n")), func(x *world) {
				x.keys("m")
				x.clickOn("≡")
				do(x)
				x.pass(time.Second)
				if x.quit != (tt.row == "Quit") || !x.quit && x.kind() != tt.kind || (x.m.search != nil) != (tt.row == "Search") {
					t.Errorf("%s of %s opens %d, and quits: %v", way, tt.row, x.kind(), x.quit)
				}
			})
		}
	}
	// The keys of anything else do nothing
	in(t, 100, 40, story(60), all(shown, beside("/k/b.md", "# Beside\n")), func(x *world) {
		x.clickOn("≡")
		was := x.screen()
		x.keys("P", "x", "tab", "shift+tab", "f", "e", "ctrl+n", "ctrl+p", "w", "n")
		if x.screen() != was || len(x.editor.opened) > 0 {
			t.Errorf("another key does something:\n%s", x.screen())
		}
		if x.keys("esc"); x.kind() != -1 {
			t.Error("esc does not close it")
		}
	})
}

// chosenRow is the row of the popup that is chosen, as it is on the screen.
func (x *world) chosenRow() string {
	b := x.m.over.box
	i := b.Choice.Row()
	if i < 0 {
		return ""
	}
	l := b.Popup().Row(i, popup.Look{W: 60, Fill: x.m.theme.Popup}).Lines[0]
	return l.Plain()
}

// TestMenuKeysOfFile has the menu tell the keys that are bound, and only those
// that do what they are told for.
func TestMenuKeysOfFile(t *testing.T) {
	t.Parallel()
	in(t, 100, 40, story(60), shown, func(x *world) {
		x.sets("[keys]\noutline = []\nkeys = [\"f1\"]\nquit = [\"down\", \"Q\"]\ndown = [\"j\"]\n")
		x.clickOn("≡")
		row := func(name string) string {
			for _, l := range x.lines() {
				if _, rest, ok := strings.Cut(l, "│  "+name); ok {
					rest, _, _ = strings.Cut(rest, "│")
					return strings.TrimSpace(rest)
				}
			}
			return "no row"
		}
		for name, want := range map[string]string{"Outline": "", "Keys": "F1", "Quit": "Q", "Settings": ","} {
			if got := row(name); got != want {
				t.Errorf("the key of %s is %q, not %q", name, got, want)
			}
		}
		if x.keys("down"); x.quit || !strings.Contains(x.chosenRow(), "Settings") {
			t.Errorf("down quits, or has %q be chosen", x.chosenRow())
		}
		x.clickOn("Outline") // which is there without a key
		if x.kind() != outlinePopup {
			t.Error("a row without a key does nothing")
		}
		x.keys("esc")
		x.clickOn("≡")
		x.keys("q") // which is nothing now
		if x.kind() != menuPopup {
			t.Error("q does something")
		}
		if x.keys("Q"); !x.quit {
			t.Error("the key to quit does not")
		}
	})
}

// TestMenuTurns has a menu on a screen that gets so low or narrow that none of
// its rows is seen, where enter is for nothing.
func TestMenuTurns(t *testing.T) {
	t.Parallel()
	in(t, 100, 40, story(60), shown, func(x *world) {
		x.clickOn("≡")
		x.keys("G", "down", "down", "down", "down", "down", "down", "down")
		for _, size := range [][2]int{{71, 5}, {2, 30}, {1, 30}} {
			x.resize(size[0], size[1])
			checkScreen(x)
			if x.keys("enter"); x.quit || x.kind() != menuPopup {
				t.Fatalf("%v: enter does what is not seen", size)
			}
		}
		x.resize(71, 30)
		x.has("Quit")
		if x.keys("enter"); !x.quit {
			t.Errorf("%q is not done when it is seen", x.chosenRow())
		}
	})
}

// TestMenuUpdate has the menu tell of a version that is out where the list of keys
// does.
func TestMenuUpdate(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		change func(setup)
		has    string
	}{
		{"none", func(setup) {}, "What's new                  v0.2.0"},
		{"one", out, "Update available            v0.3.0"},
		{"not asked for", all(out, with(t, "release.check", false)), "What's new                  v0.2.0"},
		{"from source", all(out, fromSource), "What's new                 a1b2c3d"},
	} {
		in(t, 100, 40, story(60), all(shown, tt.change), func(x *world) {
			x.pass(20 * time.Second)
			x.clickOn("≡")
			x.pass(time.Second)
			row := ""
			for _, l := range x.lines() {
				if strings.Contains(l, "What's new  ") || strings.Contains(l, "Update available") {
					row = strings.Join(strings.Fields(strings.Trim(l[strings.Index(l, "│"):], "│ ")), " ")
				}
			}
			if want := strings.Join(strings.Fields(tt.has), " "); !strings.HasPrefix(row, want) {
				t.Errorf("%s: the row is %q, not %q", tt.name, row, want)
			}
			tells := strings.HasPrefix(row, "Update")
			x.keys("enter")
			x.pass(time.Second)
			if x.kind() != whatsNewPopup {
				t.Errorf("%s: it opens %d", tt.name, x.kind())
			}
			x.keys("esc", "?")
			x.pass(time.Second)
			if is := strings.Contains(x.screen(), "v0.3.0 is out"); is != tells {
				t.Errorf("%s: the list of keys tells of it: %v, and the menu: %v", tt.name, is, tells)
			}
		})
	}
}

// TestUnderButtons has each popup begin at the left of its button, below the tabs.
func TestUnderButtons(t *testing.T) {
	t.Parallel()
	for _, view := range []string{"tabs", "overlay", "sidebar"} {
		for _, w := range []int{72, 80, 100, 200} {
			in(t, w, 30, story(60), all(ten(), notes(24), with(t, "files.view", view)), func(x *world) {
				x.pass(time.Second)
				column := func(of any) int {
					for col := range w {
						if h := x.m.hit(col, 0); h.Target == of {
							return col
						}
					}
					return -1
				}
				menuAt, filesAt := column(menuPlace{}), column(filesPlace{})
				if side := x.m.geometry().x; menuAt != side+1 || (filesAt < 0) != (side > 0) || side == 0 && filesAt != menuAt+4 {
					t.Fatalf("%s, %d columns: the buttons are at %d and %d", view, w, menuAt, filesAt)
				}
				if filesAt < 0 {
					filesAt = menuAt
				}
				at := func() string {
					if x.m.over == nil {
						return "nowhere"
					}
					r := x.m.over.box.Rect(x.m.popupScreen())
					return fmt.Sprint(r.X, ",", r.Y)
				}
				x.click(menuAt+1, 0)
				if want := fmt.Sprint(menuAt, ",2"); x.kind() != menuPopup || at() != want {
					t.Errorf("%s, %d columns: the menu is at %s, not at %s", view, w, at(), want)
				}
				x.keys("esc", "P")
				r := x.m.over.box.Rect(x.m.popupScreen())
				if want := min(filesAt, w-r.W-1); r.X != want || r.Y != 2 {
					t.Errorf("%s, %d columns: the list is at %v, not at %d", view, w, r, want)
				}
				if x.keys("esc"); view == "overlay" {
					x.keys("f")
					if want := fmt.Sprint(filesAt, ",2"); at() != want {
						t.Errorf("%d columns: the tree is at %s, not at %s", w, at(), want)
					}
				}
			})
		}
	}
	// Without a row of tabs there is no button
	in(t, 100, 30, story(60), nil, func(x *world) {
		x.hasNot("≡")
		x.keys("P")
		if r := x.m.over.box.Rect(x.m.popupScreen()); r.X != 1 || r.Y != 1 {
			t.Errorf("the list is at %v", r)
		}
	})
}
