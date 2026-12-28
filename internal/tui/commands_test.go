package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/tui/keymap"
)

// TestCommands finds what there is to do by its name, and does it.
func TestCommands(t *testing.T) {
	t.Parallel()
	in(t, 100, 40, story(60), all(beside("/k/b.md", "# Beside\n"), manyFiles(3)), func(x *world) {
		x.keys(":")
		golden(t, "commands", x.screen())
		x.types("next t")
		x.has("Next tab", "Tab")
		x.hasNot("Previous tab", "Find a command")
		x.keys("enter")
		if x.m.over != nil || x.m.shown != x.m.docs[1] {
			t.Errorf("it does not go to the next tab:\n%s", x.screen())
		}
		x.keys(":")
		x.types("previous t")
		x.clickOn("Previous tab")
		if x.m.over != nil || x.m.shown != x.m.docs[0] {
			t.Errorf("a press does not go back:\n%s", x.screen())
		}
		x.keys(":")
		x.types("nothing of the kind")
		x.has("No matches")
		x.keys("enter")
		if x.m.over == nil {
			t.Error("without a command it is closed")
		}
		x.keys("esc", ":")
		x.types("settings")
		x.keys("enter")
		if !x.m.trying() {
			t.Error("another screen does not come after it")
		}
		x.keys("esc", ":")
		x.types("other files")
		x.keys("enter")
		x.pass(time.Second)
		if len(x.m.docs) != 5 {
			t.Errorf("%d are open", len(x.m.docs))
		}
		x.keys(":")
		x.types("quit")
		if x.keys("enter"); !x.quit {
			t.Error("it does not quit")
		}
	})
}

// TestCommandKeys has the keys of the config file beside the names.
func TestCommandKeys(t *testing.T) {
	t.Parallel()
	in(t, 100, 44, "text\n", nil, func(x *world) {
		x.keys(":")
		x.sets("[keys]\nclose_tab = [\"ctrl+w\", \"X\"]\nopen_all = \"A\"\nquit = []\n")
		for _, l := range x.lines() {
			for name, keys := range map[string]string{"Close the tab": "^w X", "Open all other files": "A", "Quit": ""} {
				if _, after, ok := strings.Cut(l, "│ "+name+" "); ok && strings.Trim(after, " │┃") != keys {
					t.Errorf("%s has the keys %q, want %q", name, after, keys)
				}
			}
		}
		x.has("Open all other files")
	})
}

// TestCommandsAreWhole has every action that does something be in the list.
func TestCommandsAreWhole(t *testing.T) {
	t.Parallel()
	in(t, 100, 60, "text\n", nil, func(x *world) {
		x.keys(":")
		is := map[keymap.Action]bool{}
		c, _ := x.m.over.box.Popup().(*commandList)
		for _, r := range c.rows {
			is[r.action] = true
		}
		for a := range x.m.actions {
			if other := a == keymap.Commands || a == keymap.Interrupt || a == keymap.Escape; is[a] == other {
				t.Errorf("%s is in the list: %v", a, is[a])
			}
		}
	})
	// The keyboard of a phone comes only once the line is pressed
	in(t, 48, 50, "text\n", nil, func(x *world) {
		x.keys(":")
		if x.m.View().Cursor != nil {
			t.Error("there is a cursor at first")
		}
		x.clickOn("Type to find")
		if x.m.View().Cursor == nil {
			t.Error("there is none after a press")
		}
		x.send(tea.PasteMsg{Content: "quit"})
		x.has("Quit")
	})
}
