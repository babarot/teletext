// Package keymap binds keys to actions by name. The screen asks which action
// a key press is, so that it can be changed in the config file. It compares keys
// itself only where that cannot change them: for the fixed ones, and for those
// that something on it has for itself, such as the arrows in a list.
//
// A key is a string as Bubble Tea's KeyPressMsg.String gives it: "a", "A",
// "space", "ctrl+u", "shift+tab". This package needs nothing else of Bubble
// Tea, so it does not import it.
package keymap

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/babarot/teletext/internal/near"
)

// Map is the keys of every action. It does not change once made, so it can be
// copied and read from anywhere. Default makes one; the zero value has only
// the fixed keys.
type Map struct{ keys map[Action][]string }

// Default is the map with the default keys.
func Default() Map {
	m := Map{keys: map[Action][]string{}}
	for _, d := range Defs() {
		m.keys[d.Action] = d.Keys
	}
	return m
}

// Lookup tells which action the press of key is.
func (m Map) Lookup(key string) (Action, bool) {
	for _, f := range Fixed() {
		if f.Key == key {
			return f.Action, true
		}
	}
	for a, keys := range m.keys { // no two have the same key
		if slices.Contains(keys, key) {
			return a, true
		}
	}
	return "", false
}

// Bound are the keys given to an action.
func (m Map) Bound(a Action) []string { return slices.Clone(m.keys[a]) }

// KeysOf are the keys of an action, also of one that has a fixed key.
func (m Map) KeysOf(a Action) []string {
	for _, f := range Fixed() {
		if f.Action == a {
			return []string{f.Key}
		}
	}
	return m.Bound(a)
}

// Changed reports whether an action has other keys than the default ones.
func (m Map) Changed(a Action) bool { return !slices.Equal(m.keys[a], Default().keys[a]) }

// Equal reports whether both have the same keys for every action.
func (m Map) Equal(n Map) bool { return maps.EqualFunc(m.keys, n.keys, slices.Equal) }

// Binding is the keys the config file gives an action. An empty list takes
// every key away from it.
type Binding struct {
	Name string
	Keys []string
}

// Problem is a mistake in the bindings. The action keeps its default keys.
type Problem struct {
	// Binding is the index of the binding with the mistake, and Key the index
	// of the key in it, or -1 when it is the name that is wrong.
	Binding, Key int
	// Taken is the action that has the key already, or empty when that is not
	// what is wrong.
	Taken Action
	// Reason says what is wrong. DidYouMean is what to write instead, or
	// empty.
	Reason, DidYouMean string
}

// Bind is the default map with the bindings in place of the default keys.
//
// Each key does one thing. A binding with a key that another action has is
// a mistake, whether that one has it from the file, and then both are, or by
// default. An action that goes back to its default keys can take one that a
// third was given, which is then a mistake too.
func Bind(bindings []Binding) (Map, []Problem) {
	m, defs := Default(), Defs()
	from := map[Action]int{} // the binding an action has its keys from
	var problems []Problem
	for i, b := range bindings {
		at := slices.IndexFunc(defs, func(d Def) bool { return string(d.Action) == b.Name })
		if at < 0 {
			reason, mean := unknown(b.Name, defs)
			problems = append(problems, Problem{Binding: i, Key: -1, Reason: reason, DidYouMean: mean})
			continue
		}
		if p, ok := check(b.Keys); !ok {
			p.Binding = i
			p.Reason += InUse(defs[at].Keys)
			problems = append(problems, p)
			continue
		}
		m.keys[defs[at].Action], from[defs[at].Action] = slices.Clone(b.Keys), i
	}
	// The default keys do not clash with each other, so of two that clash one
	// is from the file, and this ends.
	for {
		var falls []Problem
		for _, d := range defs {
			i, ok := from[d.Action]
			if !ok {
				continue
			}
			if key, other, ok := m.clash(d.Action, defs); ok {
				falls = append(falls, Problem{
					Binding: i, Key: slices.Index(m.keys[d.Action], key), Taken: other.Action,
					Reason: fmt.Sprintf("%q is taken by %q", key, other.Does) + InUse(d.Keys),
				})
			}
		}
		if len(falls) == 0 {
			break
		}
		for _, p := range falls {
			a := Action(bindings[p.Binding].Name)
			m.keys[a] = Default().keys[a]
			delete(from, a)
		}
		problems = append(problems, falls...)
	}
	slices.SortStableFunc(problems, func(a, b Problem) int { return a.Binding - b.Binding })
	return m, problems
}

// InUse ends the reason of a mistake with the keys that the action has all the
// same.
func InUse(keys []string) string {
	switch len(keys) {
	case 0:
		return "; it is left without a key"
	case 1:
		return "; " + keys[0] + " is used"
	}
	return "; " + strings.Join(keys, " and ") + " are used"
}

// clash is the first key of an action that another has too.
func (m Map) clash(a Action, defs []Def) (key string, other Def, ok bool) {
	for _, k := range m.keys[a] {
		for _, d := range defs {
			if d.Action != a && slices.Contains(m.keys[d.Action], k) {
				return k, d, true
			}
		}
	}
	return "", Def{}, false
}

// check finds the first mistake that keys have by themselves.
func check(keys []string) (Problem, bool) {
	for i, k := range keys {
		reason, mean := checkKey(k)
		if reason == "" && slices.Contains(keys[:i], k) {
			reason = strconv.Quote(k) + " is in the list twice"
		}
		if reason != "" {
			return Problem{Key: i, Reason: reason, DidYouMean: mean}, false
		}
	}
	return Problem{}, true
}

// unknown tells what is wrong with a name that is no action.
func unknown(name string, defs []Def) (reason, didYouMean string) {
	names := make([]string, len(defs))
	for i, d := range defs {
		names[i] = string(d.Action)
	}
	if n, ok := near.Closest(name, names); ok {
		didYouMean = Table + "." + n
	}
	return "not an action", didYouMean
}
