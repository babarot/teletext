package keymap

import "testing"

// TestListed has every action be in the list of keys once, and with others of its
// own section only.
func TestListed(t *testing.T) {
	section, times := map[Action]Section{}, map[Action]int{}
	for _, d := range CommandDefs() {
		section[d.Action] = d.Section
	}
	var before []Section
	for _, g := range Listed() {
		if g.Does == "" {
			t.Errorf("%v says nothing", g.Actions)
		}
		for _, a := range g.Actions {
			times[a]++
			if section[a] != section[g.Actions[0]] || section[a] == "" {
				t.Errorf("%s is under %q, with %v", a, section[a], g.Actions)
			}
		}
		if s := section[g.Actions[0]]; len(before) == 0 || before[len(before)-1] != s {
			for _, b := range before {
				if b == s {
					t.Errorf("%s has two places", s)
				}
			}
			before = append(before, s)
		}
		if g.Section != section[g.Actions[0]] {
			t.Errorf("%v is said to be under %s", g.Actions, g.Section)
		}
	}
	for a := range section {
		if times[a] != 1 {
			t.Errorf("%s is listed %d times", a, times[a])
		}
	}
	if len(times) != len(section) {
		t.Errorf("%d are listed, of %d", len(times), len(section))
	}
}
