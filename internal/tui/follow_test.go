package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/tui/draw"
)

// linking has the links of the first document start from /k, where the files are.
func linking(pairs ...string) func(setup) {
	return func(s setup) {
		s.options.Sources[0].Dir = "/k"
		among(pairs...)(s)
	}
}

// names are the files that are open, in the order of their tabs, with a star at
// the one on the screen.
func (x *world) names() string {
	var out []string
	for _, d := range x.m.docs {
		n := strings.TrimPrefix(d.src.Path, "/k/")
		if d == x.m.shown {
			n += "*"
		}
		out = append(out, n)
	}
	return strings.Join(out, " ")
}

// selected is the text of the link or toggle that the keys are for.
func (x *world) selected() string {
	s := x.m.doc().focus.on
	switch {
	case s.Block == nil:
		return ""
	case s.Link < 0:
		return "> " + s.Block.Text
	}
	k := x.m.doc().doc.Links[s.Link]
	return s.Block.Text[k.From:k.To]
}

func TestDestinations(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("words\n\n", 40)
	src := "# Start\n\nLINK\n\n" + long + "## Below it\n\n" + long + "<details>\n<summary>more</summary>\n\n## 畳んだ\n\n</details>\n\n" + long + "[^1]: The note.\n" + strings.Repeat("\n    more\n", 30)
	for _, tt := range []struct {
		link  string
		names string // the tabs then, when that is not a.md*
		top   string // the first row, when it moves
		says  string
		opens string
	}{
		{link: "[x](#below-it)", top: "Below it"},
		{link: "[x](#Below-It)", top: "Below it"},
		{link: "[x](#%E7%95%B3%E3%82%93%E3%81%A0)", top: "│ 畳んだ"}, // which is folded away
		{link: "[x](#top)", top: "Start"},
		{link: "[x](#)", top: "Start"},
		{link: "[x](#nowhere)", says: "Heading not found: #nowhere"},
		{link: "[x](a.md#below-it)", top: "Below it"},
		{link: "[x](./a.md)", top: "Start"},
		{link: "x[^1]", top: "⁽¹⁾ The note."},

		{link: "[x](b.md)", names: "b.md*", top: "Other"},
		{link: "[x](b.md#deep)", names: "b.md*", top: "Deep"},
		{link: "[x](b.md#none)", names: "b.md*", top: "Other", says: "Heading not found: #none"},
		{link: "[x](in/c.md)", names: "in/c.md*", top: "C"},
		{link: "[x](in/../b.md)", names: "b.md*", top: "Other"},
		{link: "[x](in%2f..%2fb.md)", names: "b.md*", top: "Other"},
		{link: "[x](b.md?plain=1#deep)", names: "b.md*", top: "Deep"},
		{link: "[x](<two words.md>)", names: "two words.md*", top: "Two"},
		{link: "[x](two%20words.md)", names: "two words.md*", top: "Two"},
		{link: "[x](100%.md)", names: "100%.md*", top: "Percent"},
		{link: "[x](-a.md)", names: "-a.md*", top: "Option"},
		{link: "[[b]]", names: "b.md*", top: "Other"},
		{link: "[[b#deep]]", names: "b.md*", top: "Deep"},
		{link: "[[two words]]", names: "two words.md*", top: "Two"},
		{link: "[[my page]]", names: "my-page.md*", top: "Page"},
		{link: "[[javascript:b]]", says: "File not found: javascript:b.md"},

		{link: "[x](none.md)", says: "File not found: none.md"},
		{link: "[x](closed.md)", says: "Cannot read closed.md: permission denied"},
		{link: "[x](%00.md)", says: `File not found: "\x00.md"`},
		{link: "[x](in)", says: "Not opened, not Markdown: in"},
		{link: "[x](in/)", says: "Not opened, not Markdown: in"},
		{link: "[x](run.sh)", says: "Not opened, not Markdown: run.sh"},
		{link: "[x](../../etc/passwd)", says: "Not opened, not Markdown: /etc/passwd"},

		{link: "[x](https://example.com/a?b=$(c)#d)", says: "Opened in the browser: https://example.com/a?b=$(c)#d", opens: "https://example.com/a?b=$(c)#d"},
		{link: "<http://example.com>", says: "Opened in the browser: http://example.com", opens: "http://example.com"},
		{link: "www.example.com", says: "Opened in the browser: http://www.example.com", opens: "http://www.example.com"},
		{link: "<me@example.com>", says: "Opened in the browser: mailto:me@example.com", opens: "mailto:me@example.com"},
		{link: "[x](https://例え.jp/日)", says: "Opened in the browser: https://例え.jp/%E6%97%A5", opens: "https://例え.jp/%E6%97%A5"},
		{link: "[x](javascript:alert(1))", says: "Not opened, not a web address: javascript:alert(1)"},
		{link: "[x](file:///etc/passwd)", says: "Not opened, not a web address: file:///etc/passwd"},
		{link: "[x](data:text/html,a)", says: "Not opened, not a web address: data:text/html,a"},
		{link: "[x](x-man-page:a)", says: "Not opened, not a web address: x-man-page:a"},
		{link: "[x](<https://exa\u202emple.com>)", says: "Not opened, not a web address: https://exa<U+202E>mple.com"},
	} {
		for _, by := range []string{"enter", "click"} {
			in(t, 100, 20, strings.Replace(src, "LINK", tt.link, 1), all(with(t, "scrollbar", "never"), linking(
				"b.md", "# Other\n\n"+long+"## Deep\n\n"+long, "in/c.md", "# C\n", "two words.md", "# Two\n", "100%.md", "# Percent\n",
				"-a.md", "# Option\n", "my-page.md", "# Page\n", "run.sh", "", "closed.md", "")), func(x *world) {
				x.folder.files["/k/closed.md"].lose(errClosed)
				if x.keys("n"); by == "enter" {
					x.keys("enter")
				} else {
					x.keys("esc")
					at := slices.IndexFunc(x.m.screen().Places, func(p draw.Place) bool { _, ok := p.Target.(linkPlace); return ok })
					if at < 0 {
						t.Fatalf("%s cannot be pressed", tt.link)
					}
					p := x.m.screen().Places[at]
					x.click(p.X, p.Y)
				}
				x.pass(200 * time.Millisecond)
				names, top := tt.names, tt.top
				if names == "" {
					names = "a.md*"
				}
				if top == "" {
					top = "Start"
				}
				if x.names() != names || x.top() != top {
					t.Errorf("%s by %s: %s with %q as the first row, want %s with %q", tt.link, by, x.names(), x.top(), names, top)
				}
				if says, _ := x.m.message.line(); says.String() != tt.says {
					t.Errorf("%s by %s says %q, want %q", tt.link, by, says, tt.says)
				}
				if got := strings.Join(x.browser.opened, " "); got != tt.opens {
					t.Errorf("%s by %s opens %q, want %q", tt.link, by, got, tt.opens)
				}
			})
		}
	}
}

func TestStepAndOpen(t *testing.T) {
	t.Parallel()
	src := "[one](#a) and [two](#b)\n\n![badge](https://example.com/x.svg)\n\n<details>\n<summary>more [in it](#c)</summary>\n\n[hidden](#d)\n\n</details>\n\n" +
		"| a | b |\n|--|--|\n| [cell](#e) | [next](#f) |\n\nx[^1]\n\n" + strings.Repeat("words\n\n", 30) + "[far](#g)\n\n[^1]: note [last](#h)\n"
	in(t, 80, 24, src, nil, func(x *world) {
		step := func(key string, want ...string) {
			t.Helper()
			for _, w := range want {
				if x.keys(key); x.selected() != w {
					t.Errorf("%s goes to %q, want %q", key, x.selected(), w)
				}
			}
		}
		step("n", "one", "two", "> more in it", "in it", "cell", "next", "1")
		step("p", "next", "cell", "in it", "> more in it")
		golden(t, "chosen", x.styles())
		x.keys("enter")
		x.has("▾ more in it", "hidden")
		step("n", "in it", "hidden", "cell")
		step("p", "hidden", "in it", "> more in it")
		x.keys("enter")
		x.hasNot("hidden")
		step("p", "two", "one", "last", "far")
		if d := x.m.shown; d.top == 0 {
			t.Error("the text stays, and the link is not on the screen")
		}
		step("n", "last", "one")
		x.keys("G", "enter", "t") // it is out of sight, so nobody knows what would open
		if x.m.shown.top != x.m.shown.maxTop(x.m) {
			t.Error("one that is not seen is opened")
		}
		x.has("No link selected (n selects one)")
		x.keys("g")
		step("n", "two")
		x.keys("esc")
		step("n", "one") // from the start of the screen
		x.keys("o", "esc", "/", "esc")
		if x.selected() != "one" {
			t.Errorf("after a list %q is chosen", x.selected())
		}
	})
	in(t, 80, 24, "nothing", nil, func(x *world) {
		x.keys("n")
		x.has("No links or toggles here")
		x.keys("enter", "H")
		x.has("Nothing to go back to")
		x.keys("L")
		x.has("Nothing to go forward to")
	})
}

// TestChosenStays has the same link be chosen in the next version.
func TestChosenStays(t *testing.T) {
	t.Parallel()
	src := "[same](a.md)\n\n[same](a.md) [it](a.md) end\n\n<details>\n<summary>more</summary>\n\nx\n\n</details>\n"
	in(t, 80, 24, src, nil, func(x *world) {
		x.keys("n", "n")
		on := func(want string, line int) {
			t.Helper()
			d := x.m.shown
			if s := d.focus.on; x.selected() != want || want != "" && d.doc.Line(s.Block.From) != line {
				t.Errorf("%q is chosen, want %q on line %d", x.selected(), want, line)
			}
		}
		on("same", 3)
		write := func(s string) {
			src = s
			x.disk.write(src)
			x.pass(time.Second)
		}
		write("[same](a.md)\n\nnew\n\n" + strings.Replace(src, "[same](a.md)\n\n", "", 1))
		on("same", 5)
		x.resize(40, 24)
		on("same", 5)
		x.keys("e")
		x.pass(time.Second)
		if want := []string{"/k/a.md:5"}; !slices.Equal(x.editor.opened, want) {
			t.Errorf("opened %q, want %q", x.editor.opened, want)
		}
		write(strings.Replace(src, "[it](a.md)", "[it](b.md)", 1))
		on("same", 5)
		write(strings.Replace(src, "[same](a.md) [it]", "[same](c.md) [it]", 1)) // it leads elsewhere
		on("", 0)
		x.keys("n", "n", "n", "n")
		on("> more", 7)
		write("One more\n\n" + src)
		on("> more", 9)
		write("Nothing\n")
		on("", 0)
	})
}

// TestLinkInTheTerminal has the terminal be told of addresses, and of nothing
// that would go around what is checked here.
func TestLinkInTheTerminal(t *testing.T) {
	t.Parallel()
	in(t, 40, 20, "[a link of so many words that it takes two rows](https://example.com/日) [f](b.md) [j](javascript:a) [h](#a) [ftp](ftp://a/)", nil, func(x *world) {
		got := hyperlink.FindAllString(x.view.Content, -1)
		want := []string{"\x1b]8;id=1;https://example.com/%E6%97%A5\a", "\x1b]8;;\a", "\x1b]8;id=1;https://example.com/%E6%97%A5\a", "\x1b]8;;\a"}
		if !slices.Equal(got, want) || strings.Count(x.view.Content, "\x1b]8;") != len(want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

func TestOpenInNewTab(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "[b](b.md#deep) [c](c.md) [w](https://example.com)", linking("b.md", far()+"\n\n# Deep\n\nwords\n", "c.md", "# C\n"), func(x *world) {
		x.keys("n", "t")
		x.pass(time.Second)
		if x.names() != "a.md b.md*" {
			t.Fatal(x.names())
		}
		x.has("Deep")
		x.keys("H")
		if x.names() != "a.md* b.md" {
			t.Error(x.names())
		}
		x.keys("n", "n", "ctrl+enter")
		x.pass(time.Second)
		if x.names() != "a.md c.md* b.md" {
			t.Error(x.names())
		}
		x.keys("shift+tab", "n", "t")
		x.has("Opened in the browser")
		// With the key held, a press does the same
		x.keys("p", "p")
		x.keys("tab", "x", "g")
		if x.names() != "a.md b.md*" {
			t.Fatal(x.names())
		}
		x.keys("shift+tab")
		for _, p := range x.m.screen().Places {
			if at, ok := p.Target.(linkPlace); ok && at.link == 1 {
				x.send(tea.MouseClickMsg{X: p.X, Y: p.Y, Button: tea.MouseLeft, Mod: tea.ModCtrl})
				x.send(tea.MouseReleaseMsg{X: p.X, Y: p.Y, Button: tea.MouseLeft, Mod: tea.ModCtrl})
			}
		}
		x.pass(time.Second)
		if x.names() != "a.md c.md* b.md" {
			t.Error(x.names())
		}
	})
}

// TestFollowToTab goes to a document that is open, whatever became of its file.
func TestFollowToTab(t *testing.T) {
	t.Parallel()
	src := "[b](b.md#by-hand) [t](notes.txt)\n"
	in(t, 100, 20, src, all(with(t, "scrollbar", "never"), beside("/k/b.md", far(), "/k/notes.txt", "# Notes\n"), linking()), func(x *world) {
		x.keys("tab", "shift+tab")
		x.disks[1].lose(errGone)
		x.pass(2 * time.Second)
		x.keys("n", "enter")
		x.pass(6 * time.Second)
		if x.names() != "a.md b.md* notes.txt" || !strings.HasPrefix(x.top(), "By hand") {
			t.Errorf("%s with %q", x.names(), x.top())
		}
		x.has("Deleted")
		x.keys("H")
		if x.names() != "a.md* b.md notes.txt" || x.selected() != "" {
			t.Errorf("back to %s with %q chosen", x.names(), x.selected())
		}
		x.keys("n", "n", "enter") // it is no Markdown by its name, but open
		if x.names() != "a.md b.md notes.txt*" {
			t.Error(x.names())
		}
	})
}

// TestFollowToChanged goes to a heading that is only in the version that has yet
// to be read, however long that takes.
func TestFollowToChanged(t *testing.T) {
	t.Parallel()
	src, was := "[b](b.md#by-hand)\n", far()
	twice := strings.Replace(was, "### By hand", "### Another", 1) + strings.Repeat("\n\nmore", 30) + "\n\n### By hand\n\n" + strings.Repeat("last\n\n", 40)
	for name, first := range map[string]string{"new": strings.Replace(was, "### By hand", "### Before", 1), "moved": was} {
		for _, wait := range []time.Duration{0, 2 * time.Second, 8 * time.Second} {
			in(t, 100, 20, src, all(with(t, "scrollbar", "never"), beside("/k/b.md", first), linking()), func(x *world) {
				x.keys("tab", "shift+tab")
				x.disks[1].write(twice)
				x.disks[1].waits(wait)
				x.pass(2 * time.Second)
				x.keys("n", "enter")
				x.pass(10 * time.Second)
				if !strings.HasPrefix(strings.TrimPrefix(x.top(), "▎ "), "By hand") || !strings.Contains(x.screen(), "last") {
					t.Errorf("%s after %v: %q is the first row:\n%s", name, wait, x.top(), x.screen())
				}
				if says, _ := x.m.message.line(); strings.Contains(says.String(), "not found") {
					t.Errorf("%s after %v: %s", name, wait, says)
				}
			})
		}
	}
	// It is told once it is known, and one who has moved on is left alone
	in(t, 100, 20, "[b](b.md#nothing)\n", all(beside("/k/b.md", was), linking()), func(x *world) {
		x.keys("tab", "shift+tab", "n", "enter")
		x.pass(time.Second)
		x.has("Heading not found: #nothing")
	})
	in(t, 100, 20, src, all(with(t, "scrollbar", "never"), beside("/k/b.md", was), linking()), func(x *world) {
		x.keys("tab", "shift+tab")
		x.disks[1].write(twice)
		x.disks[1].waits(8 * time.Second)
		x.pass(2 * time.Second)
		x.keys("n", "enter")
		x.pass(6 * time.Second)
		x.keys("g")
		x.pass(10 * time.Second)
		if x.m.shown.top != 0 {
			t.Errorf("row %d is the first", x.m.shown.top)
		}
	})
}

func TestFollowSlowDisk(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "[b](b.md) [w](https://example.com) [c](c.md)", linking("b.md", "# B\n", "c.md", "# C\n"), func(x *world) {
		x.folder.files["/k/b.md"].hangs(10 * time.Second)
		x.keys("n", "enter")
		x.pass(1100 * time.Millisecond)
		x.has("Cannot open, the disk does not answer")
		x.pass(15 * time.Second)
		if x.names() != "a.md*" {
			t.Errorf("it opened late: %s", x.names())
		}
		// Whoever goes elsewhere meanwhile stays there
		x.folder.files["/k/b.md"].hangs(500 * time.Millisecond)
		x.keys("enter")
		x.do(x.m.openFile("/k/c.md"))
		x.pass(5 * time.Second)
		if x.names() != "a.md c.md*" {
			t.Error(x.names())
		}
	})
}

func TestBrowserFails(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "[w](https://example.com/secret)", nil, func(x *world) {
		x.browser.wrong, x.browser.slow = errors.New("open: no\x1b[2J browser"), 400*time.Millisecond
		x.keys("n", "enter", "enter", "enter")
		x.pass(time.Second)
		x.has("Cannot open the browser: open: no[2J browser")
		if n := len(x.browser.opened); n != 1 {
			t.Errorf("it was opened %d times at once", n)
		}
		if strings.Contains(x.log.String(), "secret") {
			t.Errorf("the address is in the log: %s", &x.log)
		}
	})
}

// TestLinksSayNothing has no destination be in the log.
func TestLinksSayNothing(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "[a](secret.md) [b](secret:x) [c](#secret) [d](https://secret.example)", linking(), func(x *world) {
		for range 4 {
			x.keys("n", "enter")
			x.pass(time.Second)
		}
		if strings.Contains(x.log.String(), "secret") {
			t.Errorf("the log says %s", &x.log)
		}
	})
}

func FuzzDestination(f *testing.F) {
	for _, s := range []string{"a.md#b", "#", "%00", "a%2f..%2fb.md", "javascript:a", "https://a", "a?b#c", "//a/b.md", "~/a.md", "\x1b]8;;a\a"} {
		f.Add(s, false)
	}
	f.Fuzz(func(t *testing.T, s string, wiki bool) {
		d := destinationOf(&doc.Link{Dest: s, Wiki: wiki}, "/k")
		for _, p := range d.paths {
			if !strings.HasPrefix(p, "/") {
				t.Errorf("%q leads to %q", s, p)
			}
		}
		set := 0
		for _, is := range []bool{d.address != "", d.other != "", len(d.paths) > 0} {
			if is {
				set++
			}
		}
		if set > 1 || d.address != "" && !strings.HasPrefix(d.address, "http") && !strings.HasPrefix(d.address, "mailto:") {
			t.Errorf("%q is %+v", s, d)
		}
	})
}

// TestPictureLink has a picture that is a link be pressed, though the keys pass
// over it.
func TestPictureLink(t *testing.T) {
	t.Parallel()
	in(t, 80, 24, "[![b](b.png)](https://example.com/b) [text](#a)\n\n<details>\n<summary>more</summary>\n\nx\n\n</details>\n", drawsAll(drawn(100, 40), 0), func(x *world) {
		if x.keys("n"); x.selected() != "text" {
			t.Errorf("%q is chosen", x.selected())
		}
		for _, p := range x.m.screen().Places {
			if at, ok := p.Target.(linkPlace); ok && at.link == 0 {
				x.click(p.X, p.Y)
				break
			}
		}
		if !slices.Equal(x.browser.opened, []string{"https://example.com/b"}) {
			t.Errorf("opened %q", x.browser.opened)
		}
		x.keys("n", "e")
		if want := []string{"/k/a.md:3"}; !slices.Equal(x.editor.opened, want) {
			t.Errorf("edited %q, want %q", x.editor.opened, want)
		}
	})
}

// TestOpenByTouch chooses a link and opens it with the list of commands alone,
// which is over the text in between, and has a finger that scrolls open nothing.
func TestOpenByTouch(t *testing.T) {
	t.Parallel()
	in(t, 48, 50, "[b](b.md#deep) and [c](c.md)\n\n"+far(), linking("b.md", far()+"\n\n# Deep\n\nwords\n", "c.md", "# See\n"), func(x *world) {
		command := func(name string) {
			t.Helper()
			x.clickOn("⋯")
			for i := 0; i < 100 && !strings.Contains(x.screen(), " "+name+" "); i++ {
				x.swipe(20, 40)
			}
			x.clickOn(" " + name + " ")
			x.pass(time.Second)
		}
		command("Next link or toggle")
		command("Next link or toggle")
		if x.selected() != "c" {
			t.Fatalf("%q is chosen", x.selected())
		}
		command("Open the selected link or toggle")
		if x.names() != "c.md*" {
			t.Fatal(x.names())
		}
		command("Back")
		if x.names() != "a.md*" {
			t.Fatal(x.names())
		}
		for _, p := range x.m.screen().Places {
			if _, ok := p.Target.(linkPlace); !ok {
				continue
			}
			x.send(tea.MouseClickMsg{X: p.X, Y: p.Y + 2, Button: tea.MouseLeft})
			x.send(tea.MouseMotionMsg{X: p.X, Y: p.Y, Button: tea.MouseLeft})
			x.send(tea.MouseReleaseMsg{X: p.X, Y: p.Y, Button: tea.MouseLeft})
			x.send(tea.MouseClickMsg{X: p.X, Y: p.Y, Button: tea.MouseLeft})
			x.send(tea.MouseMotionMsg{X: p.X, Y: p.Y + 2, Button: tea.MouseLeft})
			x.send(tea.MouseMotionMsg{X: p.X, Y: p.Y, Button: tea.MouseLeft})
			x.send(tea.MouseReleaseMsg{X: p.X, Y: p.Y, Button: tea.MouseLeft})
			break
		}
		x.pass(time.Second)
		if x.names() != "a.md*" {
			t.Errorf("a finger that scrolls opens %s", x.names())
		}
	})
}

// TestNoteByTouch presses the mark of a footnote. What it looks like is nothing
// that a search, a bookmark or the place that is read goes by.
func TestNoteByTouch(t *testing.T) {
	t.Parallel()
	src := "area 5 m²[^n][^m] end\n\n" + strings.Repeat("words\n\n", 40) + "[^n]: The first note.\n[^m]: The second note.\n\n" + strings.Repeat("    more\n\n", 20)
	in(t, 80, 20, src, plainBar(t), func(x *world) {
		x.has("area 5 m²⁽¹⁾⁽²⁾ end")
		x.clickOn("⁽²⁾")
		x.pass(time.Second)
		if x.top() != "⁽²⁾ The second note." {
			t.Errorf("it goes to %q", x.top())
		}
		x.keys("H")
		x.pass(time.Second)
		x.clickOn("⁽¹⁾")
		x.pass(time.Second)
		x.has("⁽¹⁾ The first note.")
		x.keys("g", "/")
		x.types("⁽")
		x.keys("enter")
		x.pass(time.Second)
		x.has("No matches")
	})
}
