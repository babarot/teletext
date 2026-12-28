package keyhelp

import (
	"slices"
	"strings"
	"testing"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/theme"
)

func every(keymap.Action) bool { return true }

func keys(t *testing.T, bindings ...keymap.Binding) Keys {
	t.Helper()
	m, problems := keymap.Bind(bindings)
	k := Keys{Map: m, Does: every, Version: text.Const("v0.2.0")}
	for _, p := range problems {
		k.Mistakes = append(k.Mistakes, Mistake{keymap.Action(bindings[p.Binding].Name), text.Code(p.Reason)})
	}
	return k
}

func look(t *testing.T, w int) Look {
	t.Helper()
	th, err := theme.Choose(theme.Dark, "github-dark", "github-light", nil, theme.Terminal{})
	if err != nil {
		t.Fatal(err)
	}
	return Look{W: w, Theme: &th}
}

func open(k Keys) Folds {
	f := Folds{}
	if f.AnyShut(k) {
		f.Turn(k)
	}
	return f
}

func plain(rows []Row) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(strings.TrimRight(r.Line.Plain(), " ") + "\n")
	}
	return b.String()
}

// line is the row that tells of something.
func line(t *testing.T, rows []Row, says string) string {
	t.Helper()
	for l := range strings.Lines(plain(rows)) {
		if strings.Contains(l, says) {
			return strings.Join(strings.Fields(l), " ")
		}
	}
	return ""
}

// TestEveryKey has each key of each action be on a row, and none of an action
// that does nothing yet.
func TestEveryKey(t *testing.T) {
	for _, narrow := range []bool{false, true} {
		k := keys(t)
		k.Narrow = narrow
		has := func(k Keys, key string) bool {
			for l := range strings.Lines(plain(k.Rows(open(k), look(t, 69)))) {
				if r := []rune(l); len(r) > 23 && slices.Contains(strings.Fields(string(r[:23])), key) {
					return true
				}
			}
			return false
		}
		for _, d := range keymap.CommandDefs() {
			for _, key := range d.Keys {
				if want := !narrow || d.Action != keymap.Copy; has(k, keymap.Show(key)) != want {
					t.Errorf("narrow %v: %s of %s is there: %v", narrow, key, d.Action, !want)
				}
			}
		}
		for _, f := range keymap.Fixed() {
			if !has(k, keymap.Show(f.Key)) {
				t.Errorf("narrow %v: %s is not there", narrow, f.Key)
			}
		}
	}
	for _, g := range keymap.Listed() {
		k := keys(t)
		k.Does = func(a keymap.Action) bool { return !slices.Contains(g.Actions, a) }
		if says := line(t, k.Rows(open(k), look(t, 69)), " "+g.Does); says != "" && !strings.Contains(says, "wheel") && len(g.Actions) > 1 {
			t.Errorf("%v do nothing, and there is %q", g.Actions, says)
		}
	}
}

func TestChanged(t *testing.T) {
	bind := func(name string, keys ...string) keymap.Binding { return keymap.Binding{Name: name, Keys: keys} }
	for _, tt := range []struct {
		name     string
		bindings []keymap.Binding
		says     string // part of the row
		want     string
	}{
		{"as it is", nil, "one line", "j k ↓ ↑ Down, up one line"},
		{"one of two", []keymap.Binding{bind("down", "n1"), bind("down", "J", "down")}, "one line", "● J k ↓ ↑ Down, up one line"},
		{"fewer than the other", []keymap.Binding{bind("down", "J")}, "Down one line", "● J Down one line"},
		{"and the other", []keymap.Binding{bind("down", "J")}, "Up one line", "k ↑ Up one line"},
		{"none any more", []keymap.Binding{bind("sort_tabs")}, "order of tabs", "● none Switch the order of tabs"},
		{"none from the start", nil, "Open all other files", ""},
		{"and one now", []keymap.Binding{bind("open_all", "A")}, "Open all other files", "● A Open all other files"},
		{"and not the other", []keymap.Binding{bind("open_all", "A")}, "Close the other tabs", ""},
		{"both", []keymap.Binding{bind("open_all", "A"), bind("close_others", "D")}, "other files", "● A D Open all other files, close the other tabs"},
		{"to quit", []keymap.Binding{bind("quit")}, "Quit", "● ^c Quit"},
		{"a mistake", []keymap.Binding{bind("sort_tabs", "x")}, "is taken", `config.toml: "x" is taken by "Close the tab";`},
	} {
		k := keys(t, tt.bindings...)
		if got := line(t, k.Rows(open(k), look(t, 69)), tt.says); got != tt.want {
			t.Errorf("%s: it says %q, want %q", tt.name, got, tt.want)
		}
	}
	// A mistake stands below its row, and one that has none at the top
	k := keys(t, bind("sort_tabs", "x"), bind("nonsense", "x"))
	got := plain(k.Rows(open(k), look(t, 69)))
	want := `   s                   Switch the order of tabs
                       config.toml: "x" is taken by "Close the tab";
                       s is used
`
	if !strings.Contains(got, want) {
		t.Errorf("no\n%sin\n%s", want, got)
	}
	if first, _, _ := strings.Cut(got, "▾"); !strings.Contains(first, "config.toml: keys.nonsense: not an action") {
		t.Errorf("no place for a mistake in a name:\n%s", got)
	}
}

// TestMistakeWithoutRow has the mistake of a key that is not listed name it.
func TestMistakeWithoutRow(t *testing.T) {
	k := keys(t, keymap.Binding{Name: "copy", Keys: []string{"x"}})
	k.Narrow = true
	if got := line(t, k.Rows(Folds{}, look(t, 45)), "keys.copy"); got != `config.toml: keys.copy: "x" is taken by` {
		t.Errorf("it says %q", got)
	}
}

func TestFolds(t *testing.T) {
	k := keys(t)
	f := Folds{}
	if got := line(t, k.Rows(f, look(t, 69)), "Mouse"); got != "▸ Mouse 5" {
		t.Errorf("it begins with %q", got)
	}
	if f.Turn(k); f.AnyShut(k) || line(t, k.Rows(f, look(t, 69)), "Mouse") != "▾ Mouse" {
		t.Error("not all are open")
	}
	if f.Turn(k); !strings.Contains(plain(k.Rows(f, look(t, 69))), "▸ Move 5\n ▸ Read") {
		t.Errorf("not all are folded, and close:\n%s", plain(k.Rows(f, look(t, 69))))
	}
	f = Folds{}
	f.Press("Move", false)
	if got := line(t, k.Rows(f, look(t, 69)), "Move"); got != "▸ Move 5" {
		t.Errorf("pressed it is %q", got)
	}
	k.Narrow = true
	got := plain(k.Rows(Folds{}, look(t, 45)))
	if want := " teletext v0.2.0\n\n ▾ Touch\n   swipe             Scroll\n"; !strings.HasPrefix(got, want) || !strings.Contains(got, "\n\n ▸ Move 5\n ▸ Read 8\n") || strings.Contains(got, "Mouse") {
		t.Errorf("on a narrow screen it is\n%s", got)
	}
}

// TestNothingIsCut has every word be there on a screen of any width, and no row
// be wider than that.
func TestNothingIsCut(t *testing.T) {
	bindings := []keymap.Binding{{Name: "down", Keys: []string{"ctrl+alt+shift+up", "f1", "f2", "f3", "f4"}}, {Name: "edit", Keys: []string{"x"}}}
	words := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for _, narrow := range []bool{false, true} {
		k := keys(t, bindings...)
		k.Narrow = narrow
		letters := func(w int) int { return len(words(plain(k.Rows(open(k), look(t, w))))) }
		for w := 1; w <= 100; w++ {
			for _, r := range k.Rows(open(k), look(t, w)) {
				if r.Line.Width() > w {
					t.Fatalf("on %d cells there is %q", w, r.Line.Plain())
				}
			}
			if w >= 30 && letters(w) != letters(200) {
				t.Fatalf("on %d cells some is missing:\n%s", w, plain(k.Rows(open(k), look(t, w))))
			}
		}
	}
}

// TestNear goes from the rows of one width to those of another.
func TestNear(t *testing.T) {
	k := keys(t)
	wide := k.Rows(open(k), look(t, 69))
	k.Narrow = true
	slim := k.Rows(open(k), look(t, 30))
	for _, r := range slim {
		got := wide[Near(wide, r.ID)].ID
		if r.ID.Section == "Touch" {
			continue
		}
		if got.Section != r.ID.Section || got.Item != r.ID.Item || got.Line > r.ID.Line {
			t.Errorf("%+v comes to %+v", r.ID, got)
		}
		if again := slim[Near(slim, r.ID)].ID; again != r.ID {
			t.Errorf("%+v is %+v", r.ID, again)
		}
	}
	shut := Folds{}
	shut.Turn(k)
	shut.Turn(k)
	rows := k.Rows(shut, look(t, 30))
	if got := rows[Near(rows, ID{"Files", "Close the tab", 1})]; got.Folds != "Files" {
		t.Errorf("what is folded comes to %+v", got.ID)
	}
	if got := Near(rows, ID{"Mouse", "x", 0}); got != 0 {
		t.Errorf("what is not there comes to %d", got)
	}
}

// TestAbout has what runs and what is out be in one row, or in as many as it
// needs, and all of them lead to the release notes.
func TestAbout(t *testing.T) {
	is := func(w int, change func(*Keys)) string {
		k := keys(t)
		change(&k)
		var b strings.Builder
		for _, r := range k.Rows(Folds{}, look(t, w)) {
			if r.ID.Section != "" {
				break
			}
			if r.Line.Width() > w {
				t.Errorf("a row of %d cells on %d", r.Line.Width(), w)
			}
			if r.News != (k.FromSource || k.Out.String() != "") {
				t.Errorf("%q leads to the notes: %v", r.Line.Plain(), r.News)
			}
			b.WriteString(r.Line.Plain() + "\n")
		}
		return b.String()
	}
	out := func(k *Keys) {
		k.Out, k.How = text.Const("v0.3.0 is out"), text.Const("github.com/babarot/teletext/releases")
	}
	source := func(k *Keys) { k.Version, k.FromSource = text.Const("a1b2c3d"), true }
	for _, tt := range []struct {
		w      int
		change func(*Keys)
		want   string
	}{
		{70, func(*Keys) {}, " teletext v0.2.0\n"},
		{75, out, " teletext v0.2.0   v0.3.0 is out · github.com/babarot/teletext/releases\n"},
		{60, out, " teletext v0.2.0\n v0.3.0 is out · github.com/babarot/teletext/releases\n"},
		{40, out, " teletext v0.2.0\n v0.3.0 is out\n github.com/babarot/teletext/releases\n"},
		{45, source, " teletext a1b2c3d   built from source\n"},
		{30, source, " teletext a1b2c3d\n built from source\n"},
	} {
		if got := is(tt.w, tt.change); got != tt.want {
			t.Errorf("on %d:\n%s\nwant\n%s", tt.w, got, tt.want)
		}
	}
	for w := 1; w < 80; w++ {
		is(w, out)
		is(w, source)
	}
}
