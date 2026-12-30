// Package keyhelp makes the rows of the list of every key. It takes what the keys
// do from the table of the actions, so that none can be forgotten, and has only
// the words for what is no action: the mouse, and the keys of a list.
package keyhelp

import (
	"slices"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/keymap"
)

// Keys is what there is to tell.
type Keys struct {
	Map keymap.Map
	// Does reports whether an action does something. One that does not is left out.
	Does     func(keymap.Action) bool
	Mistakes []Mistake // those in the keys of the config file
	Version  text.Line // which one runs
	// FromSource tells that it is no release. Out says that a newer version is out,
	// or is empty, and How is the way to get it.
	FromSource bool
	Out, How   text.Line
	Narrow     bool
}

// Mistake is what is wrong with the keys of an action, or with a name that is no
// action.
type Mistake struct {
	Of   keymap.Action
	Says text.Line
}

// The sections that have no actions.
const (
	touch  = "Touch"
	inList = "In a list"
	mouse  = "Mouse"
)

type section struct {
	title string
	items []item
}

// item is what a key does, or several.
type item struct {
	keys     []string // as they are shown
	does     string
	same     string // what it is told as on a screen of the other form, or empty
	changed  bool   // the keys are not the default ones
	mistakes []text.Line
}

// other is what is no action. It is there only while the action with does
// something, or unless does nothing.
type other struct {
	keys         []string
	does         string
	same         string // as in item
	with, unless keymap.Action
}

// filterKeys are those that ask for the line of a list. On a narrow screen it is
// there from the start.
func (k Keys) filterKeys() []string {
	if k.Narrow {
		return nil
	}
	var out []string
	for _, key := range k.Map.KeysOf(keymap.Search) {
		out = append(out, keymap.Show(key))
	}
	return out
}

func (k Keys) others(title string) section {
	s := section{title: title}
	for _, o := range map[string][]other{
		touch: {
			{keys: []string{"swipe"}, does: "Scroll"},
			{keys: []string{"press"}, does: "Open a link, or fold a section", with: keymap.Open},
			{keys: []string{"press"}, does: "Fold or unfold a section", unless: keymap.Open},
			{keys: []string{"‹", "›"}, does: "Previous, next tab"},
			{keys: []string{"≡ Files"}, does: "Open or switch files"},
			{keys: []string{"⋯"}, does: "Every command, by name"},
			{keys: []string{"Deleted"}, does: "What happened to the file"},
		},
		inList: {
			{keys: k.filterKeys(), does: "Filter, in Files and Outline"},
			{keys: []string{"type"}, does: map[bool]string{true: "Filter", false: "Filter the commands"}[k.Narrow], same: "Filter"},
			{keys: []string{"↓", "↑", "^n", "^p"}, does: "Next, previous row"},
			{keys: []string{"⏎"}, does: "Open or run it"},
			{keys: []string{"^O", "^X"}, does: "In Files: open all, close others"},
			{keys: []string{"←", "→"}, does: "In Settings: change the value; in the tree: fold"},
			{keys: []string{"s", "r", "p", "e"}, does: "In Settings: save, revert, sample, edit the file"},
			{keys: []string{"Esc"}, does: "Close"},
		},
		mouse: {
			{keys: []string{"wheel"}, does: "Scroll; over the tabs, move them"},
			{keys: []string{"⇧wheel"}, does: "Scroll code that is not wrapped"},
			{keys: []string{"click"}, does: "Open a link, fold a section, pick a tab", with: keymap.Open},
			{keys: []string{"click"}, does: "Fold a section, pick a tab", unless: keymap.Open},
			{keys: []string{"^click"}, does: "Open the link in a new tab", with: keymap.OpenInNewTab},
			{keys: []string{"drag"}, does: "Select text, copied when you let go", with: keymap.Copy},
			{keys: []string{"drag"}, does: "Move the tabs"},
		},
	}[title] {
		if len(o.keys) > 0 && (o.with == "" || k.Does(o.with)) && (o.unless == "" || !k.Does(o.unless)) {
			s.items = append(s.items, item{keys: o.keys, does: o.does, same: o.same})
		}
	}
	return s
}

// sections are all there is to tell, and the mistakes that belong to nothing of
// that.
func (k Keys) sections() (all []section, rest []text.Line) {
	if k.Narrow {
		all = append(all, k.others(touch))
	}
	told := map[keymap.Action]bool{}
	for _, g := range keymap.Listed() {
		items := k.group(g, told)
		if len(items) == 0 {
			continue
		}
		if title := string(g.Section); len(all) == 0 || all[len(all)-1].title != title {
			all = append(all, section{title: title})
		}
		s := &all[len(all)-1]
		s.items = append(s.items, items...)
	}
	all = append(all, k.others(inList))
	if !k.Narrow { // a finger is no mouse
		all = append(all, k.others(mouse))
	}
	for _, m := range k.Mistakes {
		switch {
		case told[m.Of]:
		case m.Of == "":
			rest = append(rest, m.Says)
		default:
			rest = append(rest, text.Concat(text.Code(keymap.Table+"."+string(m.Of)), text.Const(": "), m.Says))
		}
	}
	return all, rest
}

// group is what there is to tell of some actions, on one row if it can be seen
// there which key is whose. told gets those that are.
func (k Keys) group(g keymap.Group, told map[keymap.Action]bool) []item {
	var out []item
	is := slices.DeleteFunc(slices.Clone(g.Actions), func(a keymap.Action) bool {
		return !k.Does(a) || k.Narrow && a == keymap.Copy // no text is chosen there
	})
	if len(is) == 0 {
		return nil
	}
	n := len(k.Map.KeysOf(is[0]))
	if len(is) == len(g.Actions) && !slices.ContainsFunc(is, func(a keymap.Action) bool { return len(k.Map.KeysOf(a)) != n }) {
		if it, ok := k.item(g.Does, is, told); ok {
			out = append(out, it)
		}
		return out
	}
	for _, d := range keymap.CommandDefs() {
		if !slices.Contains(is, d.Action) {
			continue
		}
		if it, ok := k.item(d.Does, []keymap.Action{d.Action}, told); ok {
			out = append(out, it)
		}
	}
	return out
}

// item is the row of some actions that have as many keys each. There is none for
// what never had a key: that is found by its name.
func (k Keys) item(does string, actions []keymap.Action, told map[keymap.Action]bool) (item, bool) {
	it := item{does: does}
	for i := range k.Map.KeysOf(actions[0]) { // the first of each, then the second
		for _, a := range actions {
			it.keys = append(it.keys, keymap.Show(k.Map.KeysOf(a)[i]))
		}
	}
	for _, a := range actions {
		it.changed = it.changed || a != keymap.Open && k.Map.Changed(a)
	}
	if slices.Contains(actions, keymap.Quit) {
		for _, f := range keymap.Fixed() {
			if f.Action == keymap.Interrupt {
				it.keys = append(it.keys, keymap.Show(f.Key))
			}
		}
	}
	if len(it.keys) == 0 {
		if !it.changed {
			return item{}, false
		}
		it.keys = []string{"none"}
	}
	for _, a := range actions {
		told[a] = true
		for _, m := range k.Mistakes {
			if m.Of == a {
				it.mistakes = append(it.mistakes, m.Says)
			}
		}
	}
	return it, true
}

// Folds is which sections are folded, by their titles, of those that somebody
// folded or unfolded. The others are as the screen has them at first.
type Folds map[string]bool

func (f Folds) shut(title string, narrow bool) bool {
	if is, ok := f[title]; ok {
		return is
	}
	if narrow {
		return title != touch
	}
	return title == inList || title == mouse
}

// AnyShut reports whether some section is folded.
func (f Folds) AnyShut(k Keys) bool {
	all, _ := k.sections()
	return slices.ContainsFunc(all, func(s section) bool { return f.shut(s.title, k.Narrow) })
}

// Turn unfolds all sections when one is folded, or else folds them all.
func (f Folds) Turn(k Keys) {
	shut := !f.AnyShut(k)
	all, _ := k.sections()
	for _, s := range all {
		f[s.title] = shut
	}
}

// Press folds a section, or unfolds it.
func (f Folds) Press(title string, narrow bool) { f[title] = !f.shut(title, narrow) }
