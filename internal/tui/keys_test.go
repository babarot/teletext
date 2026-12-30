package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/tui/keymap"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestKeyList(t *testing.T) {
	t.Parallel()
	for _, w := range []int{48, 76, 150} {
		in(t, w, 44, story(40), all(plain, beside("/k/b.md", "# Beside\n")), func(x *world) {
			x.keys("j", "j", "?")
			x.pass(5 * time.Second)
			b := x.screen()
			x.keys("z")
			b += x.screen()
			x.keys("G")
			b += x.screen()
			golden(t, fmt.Sprint("keys-", w), b)
			x.keys("z")
			x.hasNot("▾")
			x.has("▸ Move 5")
			x.clickOn("▸ Files")
			x.has("▸ Move 5", "▾ Files", "Close the tab")
			x.keys("?")
			if x.m.over != nil {
				t.Error("the key that opens it does not close it")
			}
			x.keys("?")
			x.has("▸ Move 5", "▾ Files") // as it was left
			for _, k := range []string{"q", "esc"} {
				if x.keys(k); x.m.over != nil || x.quit {
					t.Errorf("%s does not close it, or quits", k)
				}
				x.keys("?")
			}
			top := x.m.doc().top
			for _, k := range []string{"x", "enter", "tab", "P", ",", "O", "n"} {
				x.keys(k)
			}
			if x.m.over == nil || x.m.over.kind != keysPopup || len(x.m.docs) != 2 || x.m.doc().top != top {
				t.Errorf("another key does something:\n%s", x.screen())
			}
		})
	}
}

// TestKeyListIsWhole has all actions that do something, with the real table of
// them: a pair of which one is missing would be told as two.
func TestKeyListIsWhole(t *testing.T) {
	t.Parallel()
	in(t, 150, 200, "text\n", nil, func(x *world) {
		for _, g := range keymap.Listed() {
			n := 0
			for _, a := range g.Actions {
				if x.m.actions[a] != nil {
					n++
				}
			}
			if n != 0 && n != len(g.Actions) {
				t.Errorf("only %d of %v do something", n, g.Actions)
			}
		}
		x.keys("?", "z")
		s, _, _ := strings.Cut(x.screen(), "In a list")
		for _, d := range keymap.CommandDefs() {
			for _, k := range d.Keys {
				is := false
				for l := range strings.Lines(s) {
					_, l, _ = strings.Cut(l, "│")
					if r := []rune(l); len(r) > 23 {
						for f := range strings.FieldsSeq(string(r[:23])) {
							is = is || f == keymap.Show(k)
						}
					}
				}
				if want := x.m.actions[d.Action] != nil; is != want && d.Action != keymap.Open {
					t.Errorf("%s of %s is there: %v", k, d.Action, is)
				}
			}
		}
	})
}

// TestKeysOfLists has the keys that the lists tell of be in the list of keys.
func TestKeysOfLists(t *testing.T) {
	t.Parallel()
	other := map[string]string{
		"y": "it is there only while the settings cannot be saved, and told there",
		"z": "it is for the list of keys, and told there",
		"w": "it is for the list of keys, and told there",
		"o": "it is for the release notes, and told there",
		"P": "it is the key of an action",
		"x": "it is for the bookmarks, and told there",
	}
	in(t, 150, 200, "text\n", nil, func(x *world) {
		x.keys("?", "z")
		s := x.screen()
		_, s, _ = strings.Cut(s, "In a list")
		x.keys("esc")
		for k := range popupKinds {
			x.popup(k)
			for _, h := range x.m.over.box.Popup().Hints() {
				for says := range strings.FieldsSeq(h.Says.String()) {
					says = map[string]string{"h": "←", "l": "→"}[says] + map[bool]string{true: says}[says != "h" && says != "l"]
					if !strings.Contains(s, " "+says+" ") && other[says] == "" {
						t.Errorf("%s of popup %d is not told:\n%s", says, k, s)
					}
				}
			}
		}
	})
}

// TestKeyListFollowsTheFile has the keys and the mistakes of the config file.
func TestKeyListFollowsTheFile(t *testing.T) {
	t.Parallel()
	in(t, 100, 64, "text\n", nil, func(x *world) {
		x.keys("?")
		x.hasNot("●", "config.toml")
		x.sets("[keys]\nclose_tab = \"X\"\nedit = \"P\"\nnonsens = \"z\"\n")
		x.has("● X", `config.toml: "P" is taken by "List the files";`, `e is used`, "config.toml: keys.nonsens: not an action")
		x.sets("[keys]\nquit = \"Q\"\nkeys = \"K\"\n")
		x.has("● Q ^c", "● K")
		x.hasNot("config.toml")
		x.keys("q")
		if x.m.over == nil {
			t.Error("the key from before closes it")
		}
		x.keys("Q")
		if x.m.over != nil || x.quit {
			t.Error("the key to quit does not close it, or quits")
		}
		x.sets("keys = 1\n")
		x.keys("?")
		x.has("config.toml: keys: must be a table")
	})
}

// TestKeyListStays has the same be read in it on a screen of another width.
func TestKeyListStays(t *testing.T) {
	t.Parallel()
	in(t, 48, 30, story(40), nil, func(x *world) {
		x.keys("?", "z")
		first := func() string {
			r := x.m.over.box.Rect(x.m.popupScreen())
			return x.lines()[r.Y+1]
		}
		for range 100 {
			if strings.Contains(first(), "Close the tab") {
				break
			}
			x.keys("j")
		}
		for _, size := range [][2]int{{100, 20}, {48, 30}, {100, 100}, {48, 30}, {40, 24}, {48, 30}} {
			x.resize(size[0], size[1])
			if size[1] != 100 && !strings.Contains(first(), "Close the tab") {
				t.Errorf("on %v the first is %q", size, first())
			}
		}
	})
}

// TestLettersAreNoKeys has what an input method writes be no key, though it can
// have the name of one, and has a single character stay the key that it is.
func TestLettersAreNoKeys(t *testing.T) {
	t.Parallel()
	writes := func(x *world, s string) {
		x.send(tea.KeyPressMsg{Code: tea.KeyExtended, Text: s})
		x.settle()
	}
	names := []string{"ctrl+c", "enter", "esc", "ctrl+x", "ctrl+o", "tab", "down", "space", "日本"}
	in(t, 100, 30, story(60), all(beside("/k/b.md", "# Beside\n"), kelp()), func(x *world) {
		x.keys("j")
		text := x.screen()
		for _, name := range names {
			if writes(x, name); x.quit || x.screen() != text {
				t.Fatalf("%q does something in the text:\n%s", name, x.screen())
			}
		}
		x.keys("P")
		x.pass(time.Second)
		list := x.screen()
		for _, name := range names {
			if writes(x, name); x.quit || x.screen() != list {
				t.Fatalf("%q does something in the list:\n%s", name, x.screen())
			}
		}
		x.isOpen("[a.md] b.md")
		x.keys("/")
		for _, name := range names {
			if writes(x, name); x.quit || x.kind() != filesPopup {
				t.Fatalf("%q does something in the line", name)
			}
			x.has("/ " + name)
			x.keys("ctrl+u")
		}
		x.keys("esc", "esc", "/")
		for _, name := range names {
			if writes(x, name); x.quit || x.m.search == nil {
				t.Fatalf("%q does something in the search", name)
			}
			x.has("/ " + name)
			x.keys("ctrl+u")
		}
	})
	// One character is one key, however many code points it has and whatever else
	// the terminal tells of it
	for name, tt := range map[string]struct {
		key    tea.Key
		writes string
	}{
		"a letter":                       {tea.Key{Code: 'j', Text: "j"}, "j"},
		"with all that a terminal tells": {tea.Key{Code: 'j', ShiftedCode: 'J', BaseCode: 'j', Text: "j"}, "j"},
		"a capital":                      {tea.Key{Code: 'g', ShiftedCode: 'G', Mod: tea.ModShift, Text: "G"}, "G"},
		"space":                          {tea.Key{Code: tea.KeySpace, Text: " "}, " "},
		"a wide letter":                  {tea.Key{Code: '日', Text: "日"}, "日"},
		"with an accent":                 {tea.Key{Code: 'e', Text: "e\u0301"}, "e\u0301"},
		"an emoji of several":            {tea.Key{Code: tea.KeyExtended, Text: "👩‍💻"}, "👩‍💻"},
		"a flag":                         {tea.Key{Code: tea.KeyExtended, Text: "🇯🇵"}, "🇯🇵"},
	} {
		in(t, 100, 30, story(60), nil, func(x *world) {
			for _, width := range []ansi.Method{ansi.WcWidth, ansi.GraphemeWidth} {
				x.m.pen.Widths = width
				if got := x.m.keyName(tea.KeyPressMsg(tt.key)); got != tea.KeyPressMsg(tt.key).String() {
					t.Errorf("%s is the key %q", name, got)
				}
			}
			top := x.m.doc().top
			x.send(tea.KeyPressMsg(tt.key))
			x.settle()
			if moves := x.m.doc().top != top; moves != strings.Contains("jG ", tt.writes) {
				t.Errorf("%s moves the text: %v", name, moves)
			}
			x.keys("/")
			x.send(tea.KeyPressMsg(tt.key))
			x.settle()
			if got := x.m.search.field.Text(); got != tt.writes {
				t.Errorf("%s writes %q", name, got)
			}
		})
	}
}
