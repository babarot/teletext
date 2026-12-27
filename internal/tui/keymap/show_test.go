package keymap

import (
	"slices"
	"testing"
)

func TestShow(t *testing.T) {
	for key, want := range map[string]string{
		"j": "j", "G": "G", "f": "f", "space": "Space", "pgdown": "PgDn", "down": "↓", "shift+tab": "⇧Tab", "ctrl+p": "^p", "ctrl+enter": "^Enter",
		"enter": "⏎", "esc": "Esc", "alt+x": "Alt+x", "ctrl+alt+shift+up": "^Alt+⇧↑", "ctrl++": "^+", "+": "+", "f1": "F1", "ctrl+f12": "^F12", "あ": "あ",
	} {
		if got := Show(key); got != want {
			t.Errorf("%s is shown as %q, want %q", key, got, want)
		}
	}
	names := map[string]string{}
	for _, k := range named {
		if other, ok := names[Show(k)]; ok || Show(k) == k {
			t.Errorf("%s is shown as %q, as %q", k, Show(k), other)
		}
		names[Show(k)] = k
	}
}

// TestCommandDefs has all that can be found by name: what the config file can
// bind, and the fixed key that acts on the text.
func TestCommandDefs(t *testing.T) {
	var fixed []Action
	defs := Defs()
	for _, d := range CommandDefs() {
		if !slices.ContainsFunc(defs, func(o Def) bool { return o.Action == d.Action }) {
			fixed = append(fixed, d.Action)
			if a, _ := Default().Lookup(d.Keys[0]); a != d.Action {
				t.Errorf("%s is said to have the key %s", d.Action, d.Keys[0])
			}
		}
	}
	if len(CommandDefs()) != len(defs)+1 || !slices.Equal(fixed, []Action{Open}) {
		t.Errorf("%d, with %v", len(CommandDefs()), fixed)
	}
}
