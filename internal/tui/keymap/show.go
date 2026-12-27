package keymap

import "strings"

// shown are the keys that are written in another way on the screen.
var shown = map[string]string{
	"up": "↑", "down": "↓", "left": "←", "right": "→", "pgup": "PgUp", "pgdown": "PgDn",
	"space": "Space", "tab": "Tab", "enter": "Enter", "esc": "Esc", "home": "Home", "end": "End",
	"backspace": "Backspace", "insert": "Insert", "delete": "Delete", "ctrl": "^", "alt": "Alt+", "shift": "⇧",
}

// Show is a key as the screen writes it: ctrl+p as ^p.
func Show(key string) string {
	if key == "enter" {
		return "⏎"
	}
	mods, base := splitKey(key, "+")
	var b strings.Builder
	for _, m := range append(mods, base) {
		switch s, ok := shown[m]; {
		case ok:
			b.WriteString(s)
		case len(m) > 1 && m[0] == 'f' && m[1] < 0x80:
			b.WriteString(strings.ToUpper(m)) // F1
		default:
			b.WriteString(m)
		}
	}
	return b.String()
}
