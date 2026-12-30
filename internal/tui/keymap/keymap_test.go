package keymap

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestDefaultKeys(t *testing.T) {
	want := strings.Fields(`down=j,down up=k,up page_down=space,pgdown page_up=b,pgup code_left=h,left code_right=l,right top=g,home end=G,end
		next_heading=] prev_heading=[ file_list=P find_file=ctrl+p file_tree=f next_tab=tab prev_tab=shift+tab close_tab=x sort_tabs=s move_tab_left={
		move_tab_right=} open_all= close_others= next_link=n prev_link=p open_in_new_tab=t,ctrl+enter back=H forward=L expand_all=O collapse_all=C
		search=/ outline=o add_bookmark=m bookmarks=' copy=y edit=e settings=, narrower=< wider=> commands=: keys=? whats_new= quit=q`)
	m := Default()
	var got []string
	for _, d := range Defs() {
		got = append(got, string(d.Action)+"="+strings.Join(m.Bound(d.Action), ","))
		if d.Does == "" || strings.HasSuffix(d.Does, ".") || d.Section == "" {
			t.Errorf("%s says %q, under %q", d.Name(), d.Does, d.Section)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// The default keys, bound as if the file had them all, are no mistake.
func TestDefaultKeysAreRight(t *testing.T) {
	var bs []Binding
	for _, d := range Defs() {
		bs = append(bs, Binding{string(d.Action), d.Keys})
	}
	if m, ps := Bind(bs); len(ps) > 0 || !m.Equal(Default()) {
		t.Errorf("problems %+v", ps)
	}
}

func TestLookup(t *testing.T) {
	m, ps := Bind([]Binding{{"quit", []string{"q", "ctrl+q"}}, {"copy", nil}, {"open_all", []string{"y"}}})
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	for key, want := range map[string]Action{
		"j": Down, "down": Down, "ctrl+q": Quit, "q": Quit, "y": OpenAll, "enter": Open, "esc": Escape, "ctrl+c": Interrupt, "Y": "", "": "",
	} {
		if got, ok := m.Lookup(key); got != want || ok != (want != "") {
			t.Errorf("Lookup(%q) = %q, %t; want %q", key, got, ok, want)
		}
	}
	if !m.Changed(Quit) || !m.Changed(Copy) || m.Changed(Down) || m.Equal(Default()) {
		t.Error("what changed is not told")
	}
	if a, _ := (Map{}).Lookup("ctrl+c"); a != Interrupt {
		t.Errorf("without a map ctrl+c is %q", a)
	}
}

func TestBindProblems(t *testing.T) {
	bind := func(name string, keys ...string) Binding { return Binding{name, keys} }
	for _, tt := range []struct {
		name string
		give []Binding
		want []string // binding key taken: reason|did you mean
		keys map[Action]string
	}{
		{"unknown", []Binding{bind("close-tab", "X")}, []string{`0 -1 : not an action|keys.close_tab`}, nil},
		{"nothing like it", []Binding{bind("zzzzzz", "X")}, []string{`0 -1 : not an action|`}, nil},
		{"a fixed key", []Binding{bind("quit", "X", "esc")}, []string{`0 1 : esc closes or cancels, and cannot be changed; q is used|`}, map[Action]string{Quit: "q"}},
		{"twice", []Binding{bind("down", "J", "J")}, []string{`0 1 : "J" is in the list twice; j and down are used|`}, map[Action]string{Down: "j down"}},
		{"written in another way", []Binding{bind("quit", "ctrl-q")}, []string{`0 0 : "ctrl-q" is not how the key is written; q is used|"ctrl+q"`}, nil},

		// The one that has it by default keeps it.
		{"taken by a default", []Binding{bind("outline", "x")}, []string{`0 0 close_tab: "x" is taken by "Close the tab"; o is used|`}, map[Action]string{Outline: "o", CloseTab: "x"}},
		{"without a default", []Binding{bind("open_all", "x")}, []string{`0 0 close_tab: "x" is taken by "Close the tab"; it is left without a key|`}, map[Action]string{OpenAll: ""}},
		{"given away", []Binding{bind("outline", "x"), bind("close_tab", "X")}, nil, map[Action]string{Outline: "x", CloseTab: "X"}},
		{"swapped", []Binding{bind("outline", "x"), bind("close_tab", "o")}, nil, map[Action]string{Outline: "x", CloseTab: "o"}},
		{"both in the file", []Binding{bind("outline", "z"), bind("close_tab", "X", "z")},
			[]string{`0 0 close_tab: "z" is taken by "Close the tab"; o is used|`, `1 1 outline: "z" is taken by "Outline"; x is used|`}, map[Action]string{Outline: "o", CloseTab: "x"}},
		// close_tab goes back to x, which outline was given.
		{"a default that comes back", []Binding{bind("close_tab", "enter"), bind("outline", "x")},
			[]string{`0 0 : enter opens what is selected, and cannot be changed; x is used|`, `1 0 close_tab: "x" is taken by "Close the tab"; o is used|`}, map[Action]string{Outline: "o", CloseTab: "x"}},
		{"defaults that come back in turn", []Binding{bind("close_tab", "z"), bind("edit", "z"), bind("outline", "x"), bind("search", "o")},
			[]string{`0 0 edit: "z" is taken by "Open here in your editor"; x is used|`, `1 0 close_tab: "z" is taken by "Close the tab"; e is used|`,
				`2 0 close_tab: "x" is taken by "Close the tab"; o is used|`, `3 0 outline: "o" is taken by "Outline"; / is used|`}, map[Action]string{Search: "/", Edit: "e"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, ps := Bind(tt.give)
			var got []string
			for _, p := range ps {
				got = append(got, fmt.Sprintf("%d %d %s: %s|%s", p.Binding, p.Key, p.Taken, p.Reason, p.DidYouMean))
			}
			if tt.name == "unknown" || tt.name == "nothing like it" {
				if !m.Equal(Default()) {
					t.Error("the keys changed")
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
			for a, want := range tt.keys {
				if got := strings.Join(m.Bound(a), " "); got != want {
					t.Errorf("%s has %q, want %q", a, got, want)
				}
			}
		})
	}
}

func TestCheckKey(t *testing.T) {
	for _, tt := range []struct {
		key  string
		ok   bool
		mean string
	}{
		{"a", true, ""}, {"A", true, ""}, {"[", true, ""}, {"+", true, ""}, {"-", true, ""}, {"é", true, ""}, {"?", true, ""}, {"q", true, ""},
		{"space", true, ""}, {"f12", true, ""}, {"pgup", true, ""}, {"tab", true, ""}, {"shift+enter", true, ""},
		{"ctrl+u", true, ""}, {"alt+left", true, ""}, {"shift+tab", true, ""}, {"ctrl++", true, ""}, {"ctrl+shift+y", true, ""},

		{"", false, ""},
		{" ", false, `"space"`},
		{"PageUp", false, `"pgup"`}, {"PgDn", false, `"pgdown"`}, {"page-down", false, `"pgdown"`},
		{"shift+y", false, `"Y"`}, {"shift+Y", false, `"Y"`},
		{"ctrl+Y", false, `"ctrl+shift+y"`}, {"shift+ctrl+u", false, `"ctrl+shift+u"`},
		{"Ctrl+u", false, `"ctrl+u"`}, {"ctrl-u", false, `"ctrl+u"`}, {"ctrl--", false, `"ctrl+-"`}, {"option+x", false, `"alt+x"`},
		{"spcae", false, `"space"`},
		{"ctrl+i", false, ""}, {"ctrl+m", false, ""}, {"ctrl+[", false, ""},
		{"shift+1", false, ""}, // what it types depends on the keyboard
		{"cmd+s", false, ""}, {"ctrl+ctrl+a", false, ""}, {"gg", false, ""}, {"\t", false, ""}, {"\u0301", false, ""}, {"\xff", false, ""},

		{"enter", false, ""}, {"Escape", false, ""}, {"return", false, ""}, {"ctrl+c", false, ""},
		{"ctrl+C", false, `"ctrl+shift+c"`}, // not the fixed key
	} {
		reason, mean := checkKey(tt.key)
		if (reason == "") != tt.ok || mean != tt.mean {
			t.Errorf("checkKey(%q) = %q, %q; want ok=%v, %q", tt.key, reason, mean, tt.ok, tt.mean)
		}
	}
}
