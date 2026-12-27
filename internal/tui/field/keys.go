package field

import "slices"

// op is what a key does to the text or the cursor.
type op uint8

const (
	left op = iota
	right
	wordLeft
	wordRight
	start
	end
	deleteLeft
	deleteRight
	cutWordLeft
	cutWordRight
	cutLeft
	cutRight
	putBack
)

// key is what some keys do.
type key struct {
	op   op
	keys []string
}

// keys are the keys a field reads, by the names Bubble Tea gives them. They
// cannot be changed: they are those of the shell, and of fields elsewhere. They
// have several, since what a terminal sends for a key differs, as for the one
// with "option" or "command".
func keys() []key {
	return []key{
		{left, []string{"left", "ctrl+b", "shift+left"}},
		{right, []string{"right", "ctrl+f", "shift+right"}},
		{wordLeft, []string{"alt+left", "alt+b", "ctrl+left"}},
		{wordRight, []string{"alt+right", "alt+f", "ctrl+right"}},
		{start, []string{"ctrl+a", "home", "super+left", "ctrl+home"}},
		{end, []string{"ctrl+e", "end", "super+right", "ctrl+end"}},
		{deleteLeft, []string{"backspace", "ctrl+h", "shift+backspace"}},
		{deleteRight, []string{"delete", "ctrl+d", "shift+delete"}},
		{cutWordLeft, []string{"ctrl+w", "alt+backspace", "ctrl+backspace"}},
		{cutWordRight, []string{"alt+d", "alt+delete", "ctrl+delete"}},
		{cutLeft, []string{"ctrl+u", "super+backspace"}},
		{cutRight, []string{"ctrl+k", "super+delete"}},
		{putBack, []string{"ctrl+y"}},
	}
}

// Key does what a key does in a field, by the name Bubble Tea gives the key. It
// reports false for a key that is none of a field's, which is then for whoever
// shows it. A key that writes something is no such name: give its text to
// Insert, and do that first, since what an input method writes can be the name
// of a key.
func (f *Field) Key(name string) bool {
	i := slices.IndexFunc(keys(), func(k key) bool { return slices.Contains(k.keys, name) })
	if i < 0 {
		return false
	}
	f.do(keys()[i].op)
	return true
}

func (f *Field) do(o op) {
	last := len(f.stops) - 1
	switch o {
	case deleteLeft:
		f.remove(max(f.cursor-1, 0), false)
	case deleteRight:
		f.remove(min(f.cursor+1, last), false)
	case cutWordLeft:
		f.remove(f.wordLeft(), true)
	case cutWordRight:
		f.remove(f.wordRight(), true)
	case cutLeft:
		f.remove(0, true)
	case cutRight:
		f.remove(last, true)
	case putBack:
		f.Insert(f.taken)
	default:
		f.cutting = false
		f.goTo(map[op]int{
			left: max(f.cursor-1, 0), right: min(f.cursor+1, last),
			wordLeft: f.wordLeft(), wordRight: f.wordRight(), start: 0, end: last,
		}[o])
	}
}
