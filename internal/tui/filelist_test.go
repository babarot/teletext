package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"runtime"
	"strings"
	"testing"
	"time"
	"weak"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/migemo"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
)

// kelp are the files of a small project: a.md is open.
func kelp() func(setup) {
	return among(
		"10-install.md", "# Installing\n", "2-config.md", "# The settings\n", "30-keys.md", "text\n\n## Keys\n",
		"notes.md", "No heading.\n", "設定.md", "# 設定ファイル\n", "settle.md", "# Dust\n", "adr/1.md", "# One\n", "adr/2.md", "# Two\n",
		"plan.txt", "no\n")
}

func TestFileList(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "# The start\n", all(beside("/k/b.md", "# Beside\n"), kelp()), func(x *world) {
		if x.folder.headsRead()+x.folder.listed("/k") > 0 {
			t.Error("something was read before the list was opened")
		}
		x.keys("P")
		x.pass(time.Second)
		golden(t, "files", x.screen())
		if n := x.folder.read(); n != 1 {
			t.Errorf("%d documents were read", n)
		}
		x.keys("enter") // which is the one on the screen
		x.isOpen("[a.md] b.md")
		x.keys("P", "down", "down")
		x.keys("enter")
		x.isOpen("a.md [2-config.md] b.md")
		x.has("The settings")
		x.keys("P", "enter")
		x.isOpen("a.md [2-config.md] b.md")
		x.keys("P", "down", "enter") // one that is open is gone to
		x.isOpen("a.md 2-config.md [b.md]")
	})
}

// TestNamesStay has the width of the names be that of the longest of all files, so
// that what is written moves no column, and has it be measured no more often than
// the files change.
func TestNamesStay(t *testing.T) {
	t.Parallel()
	long := "how-the-form-of-the-log-is-changed-and-what-to-see-to-before.md"
	files := among("short.md", "# Heading of short\n", "middle-of-the-names.md", "# Heading of middle\n", "名前が日本語.md", "# Heading of 名前\n")
	in(t, 100, 40, "# Heading of the start\n", files, func(x *world) {
		x.keys("P")
		x.pass(time.Second)
		column := func() int {
			t.Helper()
			at := map[int]bool{}
			for _, l := range x.lines() {
				if before, _, ok := strings.Cut(l, "Heading of "); ok && strings.Contains(l, "│") {
					at[x.m.pen.Width(text.Code(before))] = true
				}
			}
			if len(at) != 1 {
				t.Fatalf("the headings are at %v:\n%s", at, x.screen())
			}
			for col := range at {
				return col
			}
			return 0
		}
		f := x.m.over.box.Popup().(*fileList) //nolint:errcheck // it was just opened
		at, names := column(), f.names
		if names != len("middle-of-the-names.md") {
			t.Errorf("the names are %d wide", names)
		}
		f.names++ // only another measure takes it back
		x.keys("/")
		x.types("short")
		if x.has("1/4"); column() != at+1 || f.names != names+1 {
			t.Errorf("a letter moves the column from %d to %d, or has all be measured", at, column())
		}
		x.folder.put(long, "# Heading of long\n")
		x.send(tea.FocusMsg{})
		x.pass(time.Second)
		x.keys("backspace", "backspace", "backspace", "backspace", "backspace")
		if f.names != len(long) {
			t.Errorf("with another file the names are %d wide", f.names)
		}
		// Two cells before the mark, two for it, 45 of a hundred of 70 and two between
		if want := x.m.over.box.Rect(x.m.popupScreen()).X + 5 + 70*45/100 + 2; column() != want {
			t.Errorf("a long name has the headings at %d, not %d:\n%s", column(), want, x.screen())
		}
		x.has("how-the-form-of-the-log-is-cha…")
	})
}

// TestFindFile has the key to find a file have the line be there at once, and the
// key to list them only when it is asked for.
func TestFindFile(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "# The start\n", all(beside("/k/b.md", "# Beside\n"), kelp()), func(x *world) {
		x.keys("P")
		x.pass(time.Second)
		if x.m.View().Cursor != nil || x.m.writing() {
			t.Error("the line is there at once")
		}
		x.has("⏎ open   / filter   ^O open all 6")
		x.keys("j", "/")
		x.types("set")
		x.has("/ set", "2/8", "^O open these 2")
		x.keys("P")
		if x.kind() != filesPopup {
			t.Error("a letter closes it")
		}
		x.keys("backspace", "esc")
		x.has("/ filter")
		if x.keys("P"); x.kind() != -1 {
			t.Error("the key that opened it does not close it")
		}
		x.keys("ctrl+p")
		if x.m.View().Cursor == nil {
			t.Error("there is no line to write in")
		}
		x.types("settle")
		x.keys("enter")
		x.isOpen("a.md [settle.md] b.md")
	})
	// On a narrow screen both are the same, and no keyboard comes
	for _, key := range []string{"P", "ctrl+p"} {
		in(t, 48, 30, "# The start\n", kelp(), func(x *world) {
			if x.keys(key); x.kind() != filesPopup || x.m.View().Cursor != nil {
				t.Errorf("%s opens %d, with a cursor: %v", key, x.kind(), x.m.View().Cursor != nil)
			}
		})
	}
	// The question whether to open so many has its own keys
	in(t, 100, 40, "# The start\n", manyFiles(23), func(x *world) {
		x.keys("P")
		x.pass(time.Second)
		x.keys("ctrl+o", "j", "/")
		x.has("Open 23 files?")
		x.hasNot("filter")
		if x.keys("P"); x.kind() != filesPopup || x.m.View().Cursor != nil {
			t.Error("the question is left")
		}
	})
}

// TestListKeysOfFile has the lists be used by other keys, and by the fixed ones in
// any case.
func TestListKeysOfFile(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, src string
		keys      []string
		row       int // that is chosen then
		writes    bool
	}{
		{"another key for down", "down = [\"n\"]\nnext_link = []", []string{"n", "n", "j"}, 2, false},
		{"the arrows in any case", "down = [\"n\"]\nnext_link = []", []string{"down"}, 1, false},
		{"changed places", "search = [\":\"]\ncommands = [\"/\"]", []string{":"}, 0, true},
		{"which does nothing here", "search = [\":\"]\ncommands = [\"/\"]", []string{"/"}, 0, false},
		{"no key to filter", "search = []", []string{"/"}, 0, false},
		{"but one to find", "search = []", []string{"esc", "ctrl+p"}, 0, true},
		{"a key of the list", "search = [\"ctrl+x\"]", []string{"ctrl+x"}, 0, false},
		{"a key that moves", "search = [\"down\"]\ndown = [\"j\"]", []string{"down"}, 1, false},
	} {
		in(t, 100, 30, "# The start\n", kelp(), func(x *world) {
			x.sets("[keys]\n" + tt.src + "\n")
			x.keys("P")
			x.pass(time.Second)
			x.keys(tt.keys...)
			if x.m.over == nil || x.m.over.box.Choice.Row() < 0 {
				t.Fatalf("%s: it is gone", tt.name)
			}
			n := 0
			f := x.m.over.box.Popup().(*fileList) //nolint:errcheck // it was just opened
			for i := range x.m.over.box.Choice.Row() {
				if !f.Head(i) {
					n++
				}
			}
			if n != tt.row || x.m.writing() != tt.writes {
				t.Errorf("%s: row %d is chosen, and the line is there: %v", tt.name, n, x.m.writing())
			}
		})
	}
}

// TestWideList has the frame depend on the screen alone, and the rows tell what
// became of a file.
func TestWideList(t *testing.T) {
	t.Parallel()
	in(t, 200, 40, "# The start\n", all(beside("/k/gone.md", "# Gone\n", "/k/shut.md", "# Shut\n"), kelp()), func(x *world) {
		for w, want := range map[int]int{72: 64, 80: 72, 100: 74, 150: 90, 200: 100} {
			x.resize(w, 40)
			x.keys("P")
			x.pass(time.Second)
			if got := x.m.over.box.Rect(x.m.popupScreen()).W; got != want {
				t.Errorf("on %d columns it is %d wide, not %d", w, got, want)
			}
			x.keys("esc")
		}
		x.keys("tab", "tab", "tab")
		x.disks[1].lose(errGone)
		x.disks[2].lose(errors.New("permission denied"))
		x.pass(time.Minute)
		x.keys("P")
		x.pass(time.Second)
		x.has("• gone.md             Deleted", "• shut.md             Cannot be read")
	})
	// Nothing is told of that does nothing
	in(t, 100, 30, "# The start\n", nil, func(x *world) {
		x.keys("P")
		x.pass(time.Second)
		x.has("⏎ open")
		x.hasNot("^O", "^X", "Open 1", "Not open")
	})
}

func TestFilter(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "# The start\n", all(beside("/k/b.md", "# Settings of b\n"), kelp()), func(x *world) {
		x.keys("ctrl+p")
		x.pass(time.Second)
		x.types("set")
		golden(t, "filter", x.screen())
		x.keys("enter") // the first, which is open
		x.isOpen("a.md [b.md]")
		x.keys("ctrl+p")
		x.types("sttl")
		x.has("settle.md", "1/8")
		x.keys("enter")
		x.isOpen("a.md b.md [settle.md]")
		x.keys("ctrl+p")
		x.types("nothing like it")
		x.has("No matches", "0/8")
		x.keys("enter")
		if x.m.over == nil {
			t.Error("without anything found enter closes the list")
		}
	})
}

// TestFindRead has what is written come before what is read, and that before
// letters with others between them.
func TestFindRead(t *testing.T) {
	t.Parallel()
	d, err := migemo.Parse("か\t蚊\nかに\t蟹\n")
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]span{"蟹 kani": {4, 8}, "k a n i 蟹": {8, 11}, "kxani": {0, 1}, "カニ": {0, 6}} {
		if at, ok := find("kani", d.Matcher("kani"), text.Code(in)); !ok || at[0] != want {
			t.Errorf("in %q it is at %v, want %v", in, at, want)
		}
	}
}

// TestFind has letters apart from each other only where they are near.
func TestFind(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ words, in, want string }{
		{"", "abc", "abc"},
		{"set", "The settings", "The [set]tings"},
		{"stl", "settle.md", "[s]e[t]t[l]e.md"},
		{"ac", "abbbbbc", "-"},
		{"ac", "abbbbbabc", "abbbbb[a]b[c]"},
		{"abc", "aa b b b b b aabxbc", "aa b b b b b [a]a[b]xb[c]"},
		{"abc", strings.Repeat("A", 300_000) + "xxxxxxxxxxBc", "-"},
		{"Set", "the settings", "-"},
		{"設ル", "設定ファイル", "[設]定ファイ[ル]"},
		{"設ル", "設定のファイルの", "-"},
		{"e", "e\u0301t", "[e\u0301]t"},
	} {
		l := text.Code(tt.in)
		at, ok := find(tt.words, nil, l)
		got := "-"
		if ok {
			got = ""
			for _, r := range marked(draw.Pen{}, l, at, draw.Style{}, draw.Style{Bold: true}) {
				if r.Bold {
					got += "[" + r.Text.String() + "]"
				} else {
					got += r.Text.String()
				}
			}
		}
		if got != tt.want {
			t.Errorf("%q in %q is %q, want %q", tt.words, tt.in, got, tt.want)
		}
	}
}

// TestWriting writes as an input method does, pastes, and has the cursor of the
// terminal be where the text comes.
func TestWriting(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "# The start\n", kelp(), func(x *world) {
		if x.m.View().Cursor != nil {
			t.Error("there is a cursor in a document")
		}
		x.keys("ctrl+p")
		cursor := func(col int) {
			t.Helper()
			c := x.m.View().Cursor
			if c == nil || c.X != col || !strings.Contains(x.lines()[c.Y], "│  / ") {
				t.Errorf("the cursor is at %+v, want column %d", c, col)
			}
		}
		cursor(6)
		x.send(tea.KeyPressMsg{Code: tea.KeyExtended, Text: "設定"})
		x.settle()
		cursor(10)
		x.has("設定.md", "1/7")
		x.hasNot("notes.md")
		x.keys("backspace", "backspace")
		x.send(tea.PasteMsg{Content: "no\x1b[2Jt\ne\u202es"})
		x.settle()
		x.has("no[2Jt es")
		if s := x.styles(); strings.Contains(s, "\x1b[2J") || strings.Contains(s, "\u202e") {
			t.Error("the paste gets to the terminal")
		}
		x.keys("esc")
		x.send(tea.PasteMsg{Content: "sett"}) // which has the line come again
		x.settle()
		x.has("/ sett")
		cursor(10)
		x.keys("esc", "esc")
		x.send(tea.PasteMsg{Content: "q"}) // for nobody
		x.settle()
		if x.kind() != -1 {
			t.Error("the list stays")
		}
	})
}

func TestOpenAll(t *testing.T) {
	t.Parallel()
	for name, how := range map[string]struct {
		w    int
		open func(x *world)
	}{
		"the button": {71, func(x *world) { x.clickOn("Open all 6") }},
		"the key":    {100, func(x *world) { x.keys("ctrl+o") }},
		"the hint":   {100, func(x *world) { x.clickOn("open all 6") }},
	} {
		t.Run(name, func(t *testing.T) {
			in(t, how.w, 30, "# The start\n", kelp(), func(x *world) {
				x.keys("P")
				x.pass(time.Second)
				how.open(x)
				x.has("Opened 6 files", "The start")
				x.isOpen("[a.md] 2-config.md 10-install.md 30-keys.md notes.md settle.md 設定.md")
				if x.pass(time.Minute); x.folder.read() != 1 {
					t.Errorf("%d documents were read", x.folder.read())
				}
			})
		})
	}
	in(t, 100, 30, "# The start\n", kelp(), func(x *world) {
		x.keys("ctrl+p")
		x.pass(time.Second)
		x.types("set")
		x.clickOn("open these 2")
		x.has("Opened 2 files")
		x.isOpen("[a.md] settle.md 2-config.md") // by what was found
	})
}

// TestCloseOpened closes what was opened at once, and leaves the rest.
func TestCloseOpened(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "# The start\n", all(beside("/k/b.md", "# Beside\n"), kelp()), func(x *world) {
		x.keys("P")
		x.has("close others")
		x.keys("ctrl+o")
		x.isOpen("[a.md] 2-config.md 10-install.md 30-keys.md notes.md settle.md 設定.md b.md")
		x.keys("tab", "x", "P")
		x.pass(time.Second)
		x.has("close the 4 just opened") // one is closed, and one on the screen
		x.clickOn("close the 4 just opened")
		x.has("Closed 4 files", "close others", "Files") // the list stays
		x.isOpen("a.md [10-install.md] b.md")
		x.keys("ctrl+x")
		x.has("Closed 2 files")
		x.isOpen("[10-install.md]")
		x.keys("ctrl+x")
		x.isOpen("[10-install.md]")
	})
}

// manyFiles is n files that are not open.
func manyFiles(n int) func(setup) {
	var pairs []string
	for i := range n {
		pairs = append(pairs, fmt.Sprintf("file-%d.md", i+1), fmt.Sprintf("# File %d\n", i+1))
	}
	return among(pairs...)
}

func TestOpenMany(t *testing.T) {
	t.Parallel()
	in(t, 100, 40, "# The start\n", manyFiles(23), func(x *world) {
		x.keys("P", "ctrl+o")
		x.has("Open 23 files?", "Cancel")
		golden(t, "ask", x.screen())
		x.keys("esc")
		x.has("─ Files ─")
		x.keys("ctrl+o", "down", "enter")
		x.has("─ Files ─")
		x.isOpen("[a.md]")
		x.keys("ctrl+o")
		// What comes meanwhile was not agreed to
		x.folder.put("more.md", "")
		x.send(tea.FocusMsg{})
		x.pass(time.Second)
		x.types("no")
		x.has("Open 23 files?")
		x.keys("enter")
		x.has("Opened 23 files")
		if len(x.m.docs) != 24 {
			t.Errorf("%d are open", len(x.m.docs))
		}
	})
	in(t, 100, 40, "# The start\n", manyFiles(20), func(x *world) {
		x.keys("P", "ctrl+o")
		x.has("Opened 20 files")
	})
}

func TestSameTab(t *testing.T) {
	t.Parallel()
	open := func(x *world, name string) {
		x.keys("ctrl+p")
		x.types(name)
		x.keys("enter")
	}
	in(t, 100, 30, "# The start\n", all(beside("/k/b.md", "# Beside\n"), kelp(), with(t, "files.open_in", "same_tab")), func(x *world) {
		open(x, "notes")
		x.isOpen("[notes.md] b.md")
		x.has("No heading.")
		open(x, "b.md")
		x.isOpen("notes.md [b.md]")
		reads := x.disk.looks
		if x.pass(time.Minute); x.disk.looks != reads {
			t.Error("the one before is still looked at")
		}
		// What was read last is not to be lost, also while nobody knows
		x.keys("ctrl+p")
		x.types("settle")
		x.m.doc().unsure = true
		x.keys("enter")
		x.isOpen("notes.md b.md [settle.md]")
		x.keys("x")
		x.isOpen("notes.md [b.md]")
		x.disks[1].lose(errGone)
		x.pass(aSecond)
		open(x, "settle")
		x.isOpen("notes.md b.md [settle.md]")
	})
	in(t, 100, 30, "# The start\n", all(with(t, "files.open_in", "same_tab"), func(s setup) {
		s.options.Sources[0] = Source{Name: text.Const("(stdin)"), Read: once("# Piped\n")}
		s.options.Sources = append(s.options.Sources, Source{Path: "/k/b.md", Name: text.Const("b.md"), Read: s.world.disk.read, Look: s.world.disk.look})
		s.world.disks = append(s.world.disks, s.world.disk)
	}, kelp()), func(x *world) {
		x.keys("P")
		x.pass(time.Second)
		x.hasNot("Not open") // it is in no directory
		x.keys("esc", "f")
		x.pass(time.Second)
		x.clickOn("notes.md")
		x.isOpen(". [notes.md] b.md")
	})
	in(t, 100, 30, "# The start\n", all(beside("/k/b.md", "# Beside\n"), kelp(), with(t, "files.open_in", "same_tab", "tabs.sort", "name")), func(x *world) {
		open(x, "notes")
		x.isOpen("b.md [notes.md]")
		open(x, "10-")
		x.isOpen("[10-install.md] b.md")
		x.keys("s")
		x.isOpen("[10-install.md] b.md")
	})
}

// TestSameTabUnsure has the file be taken away while its tab is in the back, and
// another be opened before that is known for certain.
func TestSameTabUnsure(t *testing.T) {
	t.Parallel()
	for _, hangs := range []time.Duration{0, time.Minute} {
		in(t, 100, 30, "# The start\n", all(beside("/k/b.md", "# Beside\n"), kelp(), with(t, "files.open_in", "same_tab")), func(x *world) {
			x.pass(3 * time.Second)
			x.keys("P")
			x.pass(time.Second)
			x.keys("esc", "tab")
			x.pass(1500 * time.Millisecond)
			x.disk.lose(errGone)
			if hangs > 0 {
				x.disk.hung = time.Now().Add(hangs)
			}
			x.keys("shift+tab")
			if x.m.doc().err != nil {
				t.Fatal("it is known already")
			}
			x.do(x.m.openFile("/k/notes.md"))
			x.settle()
			x.isOpen("a.md [notes.md] b.md")
		})
	}
}

// TestOpenSorted has a file that is opened come where its name has it.
func TestOpenSorted(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "# The start\n", all(beside("/k/b.md", "# Beside\n"), kelp(), with(t, "tabs.sort", "name")), func(x *world) {
		x.keys("ctrl+p")
		x.types("notes")
		x.keys("enter")
		x.isOpen("a.md b.md [notes.md]")
		x.keys("s") // as they were given
		x.isOpen("a.md [notes.md] b.md")
	})
}

// TestOpenAllKeeps has the same text be read when the row of tabs comes and goes.
func TestOpenAllKeeps(t *testing.T) {
	t.Parallel()
	for _, end := range []bool{false, true} {
		in(t, 100, 20, story(60), all(kelp(), with(t, "end_space", false)), func(x *world) {
			x.to("Paragraph 25.")
			if end {
				x.keys("G")
			}
			x.pass(time.Minute) // the scrollbar goes
			was, lines := x.row(0), x.lines()
			x.keys("P", "ctrl+o")
			d := x.m.doc()
			if end && d.top != d.maxTop(x.m) || !end && x.row(0) != was {
				t.Errorf("at the end %v: with the tabs it reads %q and not %q", end, x.row(0), was)
			}
			x.keys("P", "ctrl+x", "esc")
			x.pass(time.Minute)
			for y, l := range x.lines() {
				if l != lines[y] {
					t.Errorf("at the end %v: without them row %d is %q and not %q", end, y, l, lines[y])
				}
			}
		})
	}
}

// TestOpenAllKey has the actions that have no keys of their own.
func TestOpenAllKey(t *testing.T) {
	t.Parallel()
	keys := func(s setup) {
		f := config.Parse([]byte("[keys]\nopen_all = [\"A\"]\nclose_others = [\"X\"]\n"))
		s.options.Live = config.NewLive(f.Settings)
	}
	in(t, 100, 30, "# The start\n", all(keys, kelp()), func(x *world) {
		x.folder.wait = func() time.Duration { return time.Second }
		x.keys("A")
		x.has("─ Files ─")
		x.isOpen("[a.md]")
		x.pass(2 * time.Second)
		x.has("Opened 6 files")
		x.keys("X")
		x.has("Closed 6 files")
		x.isOpen("[a.md]")
		// Whoever goes away meanwhile wants none of it
		x.folder.put("more.md", "")
		for _, away := range []func(){
			func() { x.keys("esc") }, func() { x.keys("/", "n") }, func() { x.keys("esc", "f") }, func() { x.click(90, 25) },
		} {
			x.keys("A")
			away()
			x.pass(10 * time.Second)
			x.isOpen("[a.md]")
			if x.m.over != nil {
				x.keys("esc")
			}
		}
	})
}

// TestSameNames tells two files of one name apart, as on their tabs.
func TestSameNames(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "# The start\n", all(beside("/k/sub/a.md", "# Below\n"), kelp()), func(x *world) {
		x.keys("P")
		x.has("• k/a.md", "sub/a.md")
	})
}

// TestMarksInLists has what is told on the tab of a file be told in every list.
func TestMarksInLists(t *testing.T) {
	t.Parallel()
	src := "# The start\n"
	for name, change := range map[string]func(setup){
		"the list":   with(t),
		"the tree":   with(t, "files.view", "overlay"),
		"the column": with(t, "files.view", "sidebar"),
	} {
		t.Run(name, func(t *testing.T) {
			in(t, 100, 30, src, all(beside("/k/b.md", "# Beside\n", "/k/c.md", "# Third\n", "/k/d.md", "# Fourth\n"), kelp(), change), func(x *world) {
				for range 4 {
					x.keys("tab")
					x.pass(time.Second)
				}
				x.disks[1].write("# Others\n")
				x.disks[2].lose(errGone)
				x.disks[3].lose(errClosed)
				x.pass(5 * time.Second)
				if x.m.side() == 0 {
					x.clickOn("Files 4")
				}
				x.pass(time.Second)
				find := func(name string) (row int, line string) {
					t.Helper()
					for y, l := range x.lines() {
						if y > 0 && strings.Contains(l, name) && strings.ContainsAny(l[:strings.Index(l, name)], "│ ") {
							return y, l
						}
					}
					t.Fatalf("no %s:\n%s", name, x.screen())
					return 0, ""
				}
				if _, l := find("b.md"); !strings.Contains(l, "● b.md") {
					t.Errorf("one that changed is %q", l)
				}
				for name, struck := range map[string]bool{"a.md": false, "c.md": true, "d.md": false} {
					y, _ := find(name)
					for _, r := range x.m.screen().Lines[y].Runs() {
						if r.Text.String() == name && (r.Strike != struck || (r.Ink == x.m.theme.Error) != (name != "a.md")) {
							t.Errorf("%s is drawn as %+v", name, r.Style)
						}
					}
				}
			})
		})
	}
}

// TestListWaits has a disk that does not answer: what can be done is done, and
// what waits does not pile up.
func TestListWaits(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, story(60), all(beside("/k/b.md", "# Beside\n"), manyFiles(200)), func(x *world) {
		x.keys("P")
		x.pass(time.Second)
		x.keys("esc")
		x.folder.hang(true)
		for range 20 {
			x.keys("ctrl+p")
			x.pass(time.Second)
			x.types("17")
			x.has("file-17.md", "File 117") // as it was
			x.send(tea.FocusMsg{})
			x.keys("esc", "esc", "j")
		}
		if x.folder.most > 2*readers {
			t.Errorf("%d are read at once", x.folder.most)
		}
	})
	in(t, 100, 30, story(60), manyFiles(9), func(x *world) {
		x.folder.hang(true)
		x.keys("P")
		x.hasNot("Loading…")
		x.pass(time.Second)
		x.has("Not open  k/", "Loading…")
		x.keys("ctrl+o", "enter")
		x.isOpen("[a.md]")
	})
}

func TestListWrong(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "# The start\n", kelp(), func(x *world) {
		x.folder.shut["/k"] = fs.ErrPermission
		x.keys("P")
		x.has("Cannot read the directory: permission denied")
		x.keys("enter", "P")
		x.folder.shut["/k"] = errors.New("odd\x1b[2J")
		x.send(tea.FocusMsg{})
		x.settle()
		x.has("Cannot read the directory: odd[2J")
	})
}

// TestLateHeadings has the headings come after the names, and what is chosen stay
// where they bring more to the list.
func TestLateHeadings(t *testing.T) {
	t.Parallel()
	in(t, 100, 40, "# The start\n", manyFiles(30), func(x *world) {
		x.keys("P")
		x.settle()
		x.folder.wait = func() time.Duration { return 0 }
		x.has("file-9.md")
		x.keys("down", "down", "down")
		at := x.m.over.box.Choice.Row()
		x.pass(time.Second)
		x.has("File 9")
		if is := x.m.over.box.Choice.Row(); is != at {
			t.Errorf("row %d is chosen and not %d", is, at)
		}
		if n := x.folder.headsRead(); n != 30 {
			t.Errorf("%d were read", n)
		}
	})
}

// TestListLate has what was read come when the list is closed, or is of another
// directory.
func TestListLate(t *testing.T) {
	t.Parallel()
	in(t, 100, 40, "# The start\n", all(beside("/k/adr/9.md", "# Nine\n"), kelp()), func(x *world) {
		x.folder.wait = func() time.Duration { return time.Second }
		x.keys("P", "esc")
		x.pass(5 * time.Second)
		if x.m.over != nil || x.folder.headsRead() > 1 { // that of the tab was on its way
			t.Errorf("a list that is closed reads %d files", x.folder.headsRead())
		}
		x.keys("P")
		x.pass(1100 * time.Millisecond) // the first are on their way
		x.keys("esc", "tab", "P")
		x.has("Nine")
		x.pass(500 * time.Millisecond)
		x.hasNot("notes.md")
		x.pass(5 * time.Second)
		x.has("Not open  k/adr/", "1.md", "One")
		x.hasNot("notes.md")
		if x.m.shelf.starts.readers != 0 || x.m.shelf.gathered {
			t.Error("something still waits for headings")
		}
	})
}

// TestListOnce leaves alone what can be read only once.
func TestListOnce(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "# The start\n", all(func(s setup) {
		s.options.Sources = append(s.options.Sources, Source{Path: "/k/pipe", Name: text.Const("pipe"), Read: once("# Piped\n")})
		s.world.disks = append(s.world.disks, newDisk("taken"))
	}, kelp()), func(x *world) {
		x.keys("P")
		x.pass(time.Second)
		x.has("pipe")
		if n := x.folder.heads["/k/pipe"]; n != 0 {
			t.Errorf("it was read %d times", n)
		}
		x.keys("down", "enter")
		x.has("Piped")
	})
}

// TestListOfMany has a hundred files open, of which one is read.
func TestListOfMany(t *testing.T) {
	t.Parallel()
	var pairs []string
	for i := range 99 {
		pairs = append(pairs, fmt.Sprintf("/k/tab-%d.md", i), "# Tab\n")
	}
	for _, view := range []string{"tabs", "sidebar", "overlay"} {
		in(t, 100, 30, "# The start\n", all(beside(pairs...), manyFiles(3), with(t, "files.view", view)), func(x *world) {
			if x.pass(time.Minute); x.folder.read() != 1 || x.folder.headsRead() != 0 {
				t.Errorf("%s: %d were read, and %d in part", view, x.folder.read(), x.folder.headsRead())
			}
			x.keys("P")
			if x.pass(time.Minute); x.folder.read() != 1 || x.folder.headsRead() != 102 {
				t.Errorf("%s: with the list %d were read, and %d in part", view, x.folder.read(), x.folder.headsRead())
			}
		})
	}
}

// TestOpenAsPressed opens no more than there was when the button was pressed.
func TestOpenAsPressed(t *testing.T) {
	t.Parallel()
	for words, w := range map[string]int{"Open all 3": 71, "open all 3": 100} {
		in(t, w, 30, "# The start\n", manyFiles(3), func(x *world) {
			x.keys("P")
			x.pass(time.Second)
			at := tea.MouseClickMsg{Button: tea.MouseLeft}
			for y, l := range x.lines() {
				if before, _, ok := strings.Cut(l, words); ok {
					at.X, at.Y = len([]rune(before)), y
				}
			}
			x.send(at)
			x.send(headsMsg{}) // which brings no other files
			x.settle()
			x.send(tea.MouseReleaseMsg(at))
			x.settle()
			x.isOpen("[a.md] file-1.md file-2.md file-3.md")
			x.keys("P", "ctrl+x")
			x.pass(time.Second)
			x.has(words)
			x.send(at)
			x.folder.put("more.md", "")
			x.send(tea.FocusMsg{})
			x.pass(time.Second)
			x.send(tea.MouseReleaseMsg(at))
			x.settle()
			x.isOpen("[a.md]")
		})
	}
}

// TestAskStays has nothing that comes later take back what is chosen there.
func TestAskStays(t *testing.T) {
	t.Parallel()
	keys := func(s setup) {
		s.options.Live = config.NewLive(config.Parse([]byte("[keys]\nopen_all = [\"A\"]\n")).Settings)
	}
	in(t, 100, 40, "# The start\n", all(keys, manyFiles(23)), func(x *world) {
		x.keys("P")
		x.pass(time.Second)
		x.keys("esc")
		x.folder.wait = func() time.Duration { return time.Second }
		x.keys("A", "ctrl+o", "down")
		x.pass(5 * time.Second)
		x.keys("enter")
		x.isOpen("[a.md]")
		x.has("─ Files ─")
	})
}

// TestAskIsNew has a press on the list be no answer to what is asked by the time
// the button is let go.
func TestAskIsNew(t *testing.T) {
	t.Parallel()
	keys := func(s setup) {
		s.options.Live = config.NewLive(config.Parse([]byte("[keys]\nopen_all = [\"A\"]\n")).Settings)
	}
	in(t, 60, 30, "# The start\n", all(keys, manyFiles(23)), func(x *world) {
		x.folder.wait = func() time.Duration { return time.Second }
		x.keys("A")
		at := tea.MouseClickMsg{Button: tea.MouseLeft}
		for y, l := range x.lines() {
			if before, _, ok := strings.Cut(l, "⏎ open"); ok {
				at.X, at.Y = len([]rune(before)), y
			}
		}
		x.send(at)
		x.pass(5 * time.Second)
		x.has("Open 23 files?", "⏎ choose")
		x.send(tea.MouseReleaseMsg(at))
		x.settle()
		x.isOpen("[a.md]")
		x.has("Open 23 files?")
	})
}

// TestOpenAsChosen opens nothing else when the file that was chosen goes away
// while the button is down.
func TestOpenAsChosen(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"P", "f"} {
		in(t, 100, 30, "# The start\n", manyFiles(4), func(x *world) {
			x.keys(key)
			x.pass(time.Second)
			x.keys("down", "down")
			if id := fmt.Sprint(x.m.over.box.Popup().ID(x.m.over.box.Choice.Row())); !strings.Contains(id, "file-2.md") {
				t.Fatalf("chosen is %s", id)
			}
			at := tea.MouseClickMsg{Button: tea.MouseLeft}
			for y, l := range x.lines() {
				if before, _, ok := strings.Cut(l, "⏎ open"); ok {
					at.X, at.Y = len([]rune(before)), y
				}
			}
			x.send(at)
			x.folder.files["/k/file-2.md"].lose(errGone)
			x.send(tea.FocusMsg{})
			x.pass(time.Second)
			x.hasNot("file-2.md")
			x.send(tea.MouseReleaseMsg(at))
			x.settle()
			x.isOpen("[a.md]")
			x.keys("enter")
			if len(x.m.docs) != 2 {
				t.Errorf("%s: the key opens nothing", key)
			}
		})
	}
}

// TestWheelOverTheList has the wheel move the list all over it, also where it is
// under a message, and the document nowhere.
func TestWheelOverTheList(t *testing.T) {
	t.Parallel()
	in(t, 110, 20, story(60), manyFiles(60), func(x *world) {
		x.popup(filesPopup)
		r := x.m.over.box.Rect(x.m.popupScreen())
		x.m.say(text.Name(strings.Repeat("news ", 20)))
		for y := r.Y; y < r.Y+r.H; y++ {
			for _, at := range []int{r.X, r.X + r.W - 1} {
				was := x.m.over.box.Choice.Row()
				if x.send(tea.MouseWheelMsg{X: at, Y: y, Button: tea.MouseWheelDown}); x.m.over.box.Choice.Row() == was {
					t.Errorf("at %d, %d the list stays", at, y)
				}
				x.send(tea.MouseWheelMsg{X: at, Y: y, Button: tea.MouseWheelUp})
			}
		}
		if x.m.doc().top != 0 {
			t.Error("the document moved")
		}
		for _, at := range [][2]int{{r.X - 1, r.Y}, {r.X + r.W, r.Y}, {r.X, r.Y - 1}, {r.X, r.Y + r.H}} {
			was := x.m.over.box.Choice.Row()
			if x.send(tea.MouseWheelMsg{X: at[0], Y: at[1], Button: tea.MouseWheelDown}); x.m.over.box.Choice.Row() != was {
				t.Errorf("beside it, at %v, the list moves", at)
			}
		}
	})
}

// TestBulkLetsGo closes one of the documents that were opened many at once, in each
// of the ways there are.
func TestBulkLetsGo(t *testing.T) {
	t.Parallel()
	for name, closes := range map[string]func(x *world){
		"its tab is closed": func(x *world) { x.keys("x") },
		"another takes its place": func(x *world) {
			x.do(x.m.openPath(x.m.shown, destination{paths: []string{"/k/d.md"}}, false))
		},
		"all are closed": func(x *world) {
			x.keys("shift+tab")
			x.do(x.m.closeMany())
		},
	} {
		in(t, 100, 20, "# A\n", all(plainBar(t), linking("b.md", far(), "c.md", "# C\n", "d.md", "# D\n")), func(x *world) {
			x.do(x.m.openAll([]string{"/k/b.md", "/k/c.md"}))
			x.keys("tab")
			x.pass(time.Second)
			d := weak.Make(x.m.shown)
			closes(x)
			x.pass(time.Minute)
			for range 9 {
				runtime.GC()
			}
			if d.Value() != nil {
				t.Errorf("%s, and it is kept", name)
			}
			runtime.KeepAlive(x.m)
		})
	}
}
