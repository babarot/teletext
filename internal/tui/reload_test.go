package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
)

// aSecond is how long it takes at most until a change is on the screen, when
// nothing of it takes time.
const aSecond = time.Second

// story has a paragraph for each number, and a fold and code that is too wide
// among them.
func story(n int) string {
	var b strings.Builder
	b.WriteString("# Story\n\n")
	for i := range n {
		fmt.Fprintf(&b, "Paragraph %d.\n\n", i)
		if i == n/2 {
			b.WriteString("<details><summary>More</summary>\n\nHidden words.\n\n</details>\n\n")
			b.WriteString("```go\nfunc a() { return 1 } // and so much more of it that it does not fit on the row it is on, however wide that may be\n```\n\n")
		}
	}
	return b.String()
}

// changes writes the file, and waits until that is on the screen.
func (x *world) changes(src string) {
	x.t.Helper()
	x.disk.write(src)
	x.pass(aSecond)
	if got := x.m.doc().doc.Source(); got != src {
		x.t.Fatalf("a second later the screen is that of %q", got)
	}
}

// TestReload changes the file around what is read, which stays.
func TestReload(t *testing.T) {
	src := story(40)
	for _, tt := range []struct{ name, now, says string }{
		{"added above", strings.Replace(src, "# Story\n", "# Story\n\nNew.\n\nWords.\n", 1), "File changed, reloaded (lines 3-6)  ↑ above"},
		{"taken away above", strings.Replace(src, "Paragraph 3.\n\nParagraph 4.\n\n", "", 1), "File changed, reloaded (line 9)  ↑ above"},
		{"another text above", strings.Replace(src, "Paragraph 3.", strings.Repeat("Long words. ", 40), 1), "File changed, reloaded (line 9)  ↑ above"},
		{"on the screen", strings.Replace(src, "Paragraph 21.", "Another.", 1), "File changed, reloaded (line 55)"},
		{"added below", src + "New.\n", "File changed, reloaded (line 93)  ↓ below"},
		{"what cannot be seen", src + "<!-- a -->\n", "File changed, reloaded (line 93)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in(t, 70, 16, src, with(t, "code.wrap", false), func(x *world) {
				d := x.m.doc()
				for !strings.Contains(x.lines()[1], "Paragraph 19.") {
					x.keys("j")
				}
				x.clickOn("▸ More")
				x.keys("l")
				x.has("Hidden words.", "‹")
				x.pass(2 * barTime) // until the scrollbar is gone
				key, off := first(x)
				was, code := x.screen(), d.code
				x.changes(tt.now)
				if !strings.Contains(x.lines()[1], "Paragraph 19.") || !reads(x, key, off) {
					t.Errorf("another text is read:\n%s", x.screen())
				}
				x.has("Hidden words.", "‹", tt.says+"\n")
				if d.code != code {
					t.Errorf("the code is moved by %d, and was by %d", d.code, code)
				}
				x.pass(messageTime)
				if tt.name != "on the screen" && x.screen() != was {
					t.Errorf("the screen is not as it was:\n%s", x.screen())
				}
				if n := x.disk.reads; n != 2 {
					t.Errorf("it was read %d times", n)
				}
			})
		})
	}
}

// TestReloadOfWhatIsRead changes or takes away the very paragraph.
func TestReloadOfWhatIsRead(t *testing.T) {
	src := story(40)
	for now, want := range map[string]string{
		strings.Replace(src, "Paragraph 19.", "Changed 19.", 1):                        "Changed 19.",
		strings.Replace(src, "Paragraph 19.\n\n", "", 1):                               "Paragraph 20.",
		strings.Replace(src, "Paragraph 19.", "Before.\n\nParagraph 19.\n\nAfter.", 1): "Paragraph 19.",
	} {
		in(t, 70, 16, src, nil, func(x *world) {
			for !strings.Contains(x.lines()[1], "Paragraph 19.") {
				x.keys("j")
			}
			x.changes(now)
			if !strings.Contains(x.lines()[1], want) {
				t.Errorf("%s is not the first:\n%s", want, x.screen())
			}
		})
	}
}

// TestReloadBeforeWhatIsRead adds lines right before the first on the screen, in
// the same block: a few, and more than the screen has room for.
func TestReloadBeforeWhatIsRead(t *testing.T) {
	var code, words strings.Builder
	for i := range 60 {
		fmt.Fprintf(&code, "    call%d()\n", i)
		fmt.Fprintf(&words, "Sentence %d of a paragraph that goes on for long.  \n", i)
	}
	for _, tt := range []struct{ src, at, more string }{
		{"```go\n" + code.String() + "```\n", "    call20()\n", "    other%d()\n"},
		{"```go\n" + code.String() + "```\n", "    call20()\n", "    call20()\n"},
		{words.String(), "Sentence 20 of a paragraph that goes on for long.  \n", "Sentence %d is new, and says other things.  \n"},
	} {
		for _, n := range []int{1, 3, 50} {
			in(t, 70, 16, tt.src, with(t, "code.frame", "none", "scrollbar", "never"), func(x *world) {
				d := x.m.doc()
				want := strings.TrimSpace(tt.at)
				for !strings.Contains(x.lines()[1], want) {
					x.keys("j")
				}
				row := x.lines()[1]
				follows := x.lines()[2:12]
				var more strings.Builder
				for i := range n {
					more.WriteString(strings.ReplaceAll(tt.more, "%d", fmt.Sprint(100+i)))
				}
				was := d.top
				x.changes(strings.Replace(tt.src, tt.at, more.String()+tt.at, 1))
				if !strings.Contains(x.lines()[1], want) || d.top <= was {
					t.Errorf("%d more: %q was the first:\n%s", n, row, x.screen())
				}
				if !slices.Equal(x.lines()[2:12], follows) {
					t.Errorf("%d more: another text follows:\n%s", n, x.screen())
				}
			})
		}
	}
}

// TestReloadInSeveralPlaces adds lines before what is read and after it, in the
// same block at once.
func TestReloadInSeveralPlaces(t *testing.T) {
	var code, words, table strings.Builder
	table.WriteString("| a | b |\n|---|---|\n")
	for i := range 100 {
		fmt.Fprintf(&code, "    call%d()\n", i)
		fmt.Fprintf(&words, "Sentence %d of a paragraph that is too long for one row of so narrow a screen.  \n", i)
		fmt.Fprintf(&table, "| row %d | x |\n", i)
	}
	for _, tt := range []struct{ src, line, more, at string }{
		{"```go\n" + code.String() + "```\n", "    call%d()\n", "    new()\n", "call50()"},
		{words.String(), "Sentence %d of", "A new one.  \n", "Sentence 50 "},
		{words.String(), "Sentence %d of", "A new one.  \n", ""}, // the second row of one
		{table.String(), "| row %d |", "| new | x |\n", "row 50 "},
	} {
		in(t, 70, 16, tt.src, with(t, "scrollbar", "never"), func(x *world) {
			for !strings.Contains(x.lines()[1], cmp.Or(tt.at, "Sentence 50 ")) {
				x.keys("j")
			}
			if tt.at == "" {
				x.keys("j")
			}
			was, now := x.lines()[1:12], tt.src
			for _, i := range []int{10, 98} {
				at := fmt.Sprintf(tt.line, i)
				now = strings.Replace(now, at, strings.Repeat(tt.more, 20)+at, 1)
			}
			x.changes(now)
			if !slices.Equal(x.lines()[1:12], was) {
				t.Errorf("%q was the first:\n%s", was[0], x.screen())
			}
		})
	}
}

// TestReloadBeforeARow is TestReloadBeforeWhatIsRead where rows end at any word.
func TestReloadBeforeARow(t *testing.T) {
	src := strings.Repeat("Some words of a paragraph that goes on for long. ", 60) + "The end.\n"
	for _, n := range []int{1, 80} {
		in(t, 70, 16, src, nil, func(x *world) {
			x.keys("space", "j", "j")
			key, off := first(x)
			more := strings.Repeat("And some that are new. ", n)
			x.changes(src[:off] + more + src[off:])
			if key.Kind != doc.Paragraph || !reads(x, x.m.doc().doc.Blocks[0].Key, off+len(more)) {
				t.Errorf("%d more: another text is read:\n%s", n, x.screen())
			}
		})
	}
}

// TestReloadAtTheEnds stays at the start and at the end.
func TestReloadAtTheEnds(t *testing.T) {
	src := story(40)
	in(t, 70, 16, src, nil, func(x *world) {
		x.changes("Before all.\n\n" + src)
		if !strings.Contains(x.lines()[1], "Before all.") {
			t.Errorf("not at the start:\n%s", x.screen())
		}
		x.keys("G")
		d := x.m.doc()
		x.changes(src + "Even more.\n\nThe end.\n")
		if x.has("The end."); d.top != d.maxTop(x.m) {
			t.Errorf("at %d of %d", d.top, d.maxTop(x.m))
		}
		x.changes("short\n") // and all of it is on the screen
		if x.has("short"); d.top != 0 {
			t.Errorf("at %d", d.top)
		}
		x.changes("") // as one who writes it anew may leave it for a moment
		x.changes(src)
		if x.has("Paragraph 39."); d.top != d.maxTop(x.m) {
			t.Errorf("at %d of %d", d.top, d.maxTop(x.m))
		}
	})
}

// TestEmptied has the file be empty for a while, as one who writes it anew can
// leave it.
func TestEmptied(t *testing.T) {
	src := story(40)
	for _, now := range []string{src, "New.\n\n" + src} {
		in(t, 70, 16, src, with(t, "code.wrap", false), func(x *world) {
			for !strings.Contains(x.lines()[1], "Paragraph 19.") {
				x.keys("j")
			}
			x.clickOn("▸ More")
			x.keys("l", "l")
			x.pass(2 * barTime)
			was, asked := x.screen(), x.colors.asked
			x.changes("")
			x.hasNot("Paragraph")
			x.keys("j", "O", "h", "G")
			x.resize(50, 16)
			x.changes("<!-- soon -->\n")
			x.changes("\n")
			x.resize(70, 16)
			x.changes(now)
			if x.pass(messageTime); x.screen() != was {
				t.Errorf("the screen is\n%s\nand was\n%s", x.screen(), was)
			}
			if x.colors.asked != asked {
				t.Errorf("%d pieces were looked at again", x.colors.asked-asked)
			}
			// Later it is as ever
			x.keys("j", "j")
			key, off := first(x)
			x.changes("Newer.\n\n" + now)
			if !reads(x, key, off) {
				t.Errorf("another text is read:\n%s", x.screen())
			}
		})
	}
}

// TestEmptiedWhileLooking has the file become empty while the syntax of its code
// is looked for.
func TestEmptiedWhileLooking(t *testing.T) {
	src := "```go\nfunc a\n```\n"
	in(t, 70, 16, src, func(s setup) { s.world.colors.wait = func() time.Duration { return 1500 * time.Millisecond } }, func(x *world) {
		x.changes("")
		x.changes(src)
		x.pass(10 * time.Second)
		if s := styledScreen(x); !strings.Contains(s, "{key|func} a") {
			t.Errorf("the code has no colors:\n%s", s)
		}
	})
}

// TestReloadAndColors does not look for the syntax again that it knows.
func TestReloadAndColors(t *testing.T) {
	src := "```go\nfunc a\n```\n\ntext\n\n```go\nfunc b\n```\n"
	in(t, 70, 30, src, nil, func(x *world) {
		colored := func(want string) {
			x.t.Helper()
			if s := styledScreen(x); !strings.Contains(s, want) {
				x.t.Errorf("no %q in\n%s", want, s)
			}
		}
		asked := x.colors.asked
		x.changes("New.\n\n" + src)
		colored("{key|func} a")
		colored("{key|func} b")
		if x.colors.asked != asked {
			t.Errorf("%d pieces were looked at again", x.colors.asked-asked)
		}
		x.changes(strings.Replace(src, "func b", "return b", 1))
		colored("{key|return} b")
		if x.colors.asked != asked+1 {
			t.Errorf("%d pieces were looked at again", x.colors.asked-asked)
		}
	})
	// One that is on its way goes to where the code is now, or nowhere
	for now, want := range map[string]string{
		"New.\n\n```go\nfunc a\n```\n": "{key|func} a",
		"```go\nreturn a\n```\n":       "{key|return} a",
		"Nothing.\n":                   "Nothing.",
		"```go\nfunc a\nfunc b\n```\n": "{key|func} b",
	} {
		in(t, 70, 30, "```go\nfunc a\n```\n", func(s setup) {
			s.world.colors.wait = func() time.Duration { return 1500 * time.Millisecond }
		}, func(x *world) {
			x.changes(now)
			x.pass(10 * time.Second)
			if s := styledScreen(x); !strings.Contains(s, want) {
				x.t.Errorf("no %q in\n%s", want, s)
			}
		})
	}
}

// styledScreen is the screen with the keywords marked.
func styledScreen(x *world) string {
	var b strings.Builder
	for _, l := range x.m.screen().Lines {
		for _, r := range l.Runs() {
			if s := r.Text.String(); r.Ink == x.m.theme.Syntax.Keyword && strings.TrimSpace(s) != "" {
				b.WriteString("{key|" + s + "}")
				continue
			}
			b.WriteString(r.Text.String())
		}
		b.WriteByte('\n')
	}
	return b.String()
}

var (
	errGone   = &fs.PathError{Op: "stat", Path: "/x/a.md", Err: fs.ErrNotExist}
	errClosed = &fs.PathError{Op: "open", Path: "/x/a.md", Err: fs.ErrPermission}
)

// TestGone has the file be taken away and come back.
func TestGone(t *testing.T) {
	src := story(40)
	in(t, 70, 16, src, nil, func(x *world) {
		d := x.m.doc()
		x.keys("space")
		x.pass(2 * barTime)
		was := x.screen()
		x.disk.lose(errGone)
		x.pass(400 * time.Millisecond)
		x.disk.back() // it was gone for a moment only
		x.pass(5 * time.Second)
		if d.err != nil || x.disk.reads != 1 {
			t.Errorf("it is gone with %v, and was read %d times", d.err, x.disk.reads)
		}
		x.disk.lose(errGone)
		x.pass(aSecond)
		if !d.gone() || !errors.Is(d.err, fs.ErrNotExist) || x.screen() != was {
			t.Errorf("it is gone with %v:\n%s", d.err, x.screen())
		}
		x.pass(time.Hour)
		x.keys("j", "k") // one can go on reading
		x.pass(2 * barTime)
		x.resize(60, 16)
		x.resize(70, 16)
		if x.screen() != was {
			t.Errorf("without the file the screen is\n%s", x.screen())
		}
		x.disk.back()
		x.pass(aSecond)
		x.has("File is back, reloaded")
		if x.pass(messageTime); d.err != nil || x.screen() != was {
			t.Errorf("it is back with %v:\n%s", d.err, x.screen())
		}
		x.disk.lose(errGone)
		x.pass(aSecond)
		x.changes("New.\n\n" + src)
		x.has("File is back, reloaded")
		if x.pass(messageTime); x.screen() != was {
			t.Errorf("back and changed, the screen is\n%s", x.screen())
		}
	})
}

// TestClosed has the file be there and not to be read.
func TestClosed(t *testing.T) {
	in(t, 70, 16, "words\n", nil, func(x *world) {
		d := x.m.doc()
		x.disk.write("other words\n")
		x.disk.mu.Lock()
		x.disk.closed = errClosed
		x.disk.mu.Unlock()
		x.pass(time.Minute)
		if x.has("words"); !errors.Is(d.err, fs.ErrPermission) || d.gone() {
			t.Errorf("it is not to be read, with %v", d.err)
		}
		if n := strings.Count(x.log.String(), "cannot read"); n != 1 {
			t.Errorf("that is in the log %d times", n)
		}
		x.disk.mu.Lock()
		x.disk.closed = nil // nothing that a look finds tells of it
		x.disk.mu.Unlock()
		x.pass(aSecond + 500*time.Millisecond)
		if x.has("other words", "File changed, reloaded (line 1)"); d.err != nil {
			t.Error(d.err)
		}
	})
}

// TestGoneAtTheRead has the file be gone just when it is read, as one that is
// replaced can be. That is no reason to call it gone.
func TestGoneAtTheRead(t *testing.T) {
	in(t, 70, 16, "one\n", nil, func(x *world) {
		d := x.m.doc()
		x.disk.write("two\n")
		x.disk.mu.Lock()
		x.disk.closed = errGone
		x.disk.mu.Unlock()
		x.pass(aSecond)
		if d.err != nil {
			t.Errorf("it is gone with %v", d.err)
		}
		x.disk.mu.Lock()
		x.disk.closed = nil
		x.disk.mu.Unlock()
		x.pass(aSecond)
		x.has("two", "File changed, reloaded (line 1)")
	})
}

// TestComes begins without the file.
func TestComes(t *testing.T) {
	in(t, 70, 16, story(40)+"## Late\n\n"+strings.Repeat("late\n\n", 20), func(s setup) {
		s.world.disk.lose(errGone)
		s.options.Sources[0].Heading = "late"
	}, func(x *world) {
		x.has("File not found: a.md")
		x.pass(time.Minute)
		x.has("File not found: a.md")
		x.disk.back()
		x.pass(aSecond)
		if !strings.Contains(x.lines()[1], "Late") {
			t.Errorf("not at the heading:\n%s", x.screen())
		}
		x.hasNot("File")
	})
}

// TestHalfWritten does not show what is still being written.
func TestHalfWritten(t *testing.T) {
	in(t, 70, 16, "one\n", nil, func(x *world) {
		var src strings.Builder
		for i := range 30 {
			fmt.Fprintf(&src, "Part %d.\n\n", i)
			x.disk.write(src.String())
			x.pass(300 * time.Millisecond)
			x.has("one")
		}
		x.pass(aSecond)
		x.has("Part 5.")
		// A read that meets with a write is done again
		x.disk.write("two and more\n")
		x.disk.mu.Lock()
		x.disk.torn = true
		x.disk.mu.Unlock()
		x.pass(aSecond)
		x.has("Part 5.")
		x.pass(aSecond)
		x.has("two and more")
	})
	// The first one is shown, and then the whole
	in(t, 70, 16, "one and two\n", func(s setup) { s.world.disk.torn = true }, func(x *world) {
		x.has("one")
		x.hasNot("two")
		x.pass(aSecond)
		x.has("one and two")
	})
}

// TestSameAgain saves the file as it was.
func TestSameAgain(t *testing.T) {
	src := story(40)
	in(t, 70, 16, src, nil, func(x *world) {
		x.keys("space")
		was, rows := x.screen(), x.m.doc().rows
		x.changes(src)
		if x.screen() != was || x.m.doc().rows != rows || x.disk.reads != 2 {
			t.Errorf("after %d reads the screen is\n%s", x.disk.reads, x.screen())
		}
		x.pass(time.Minute)
		if x.disk.reads != 2 {
			t.Errorf("it was read %d times", x.disk.reads)
		}
	})
}

// TestNothingHappens has a program that nobody uses do nothing: no message comes,
// so nothing is drawn.
func TestNothingHappens(t *testing.T) {
	in(t, 70, 16, story(40), nil, func(x *world) {
		x.pass(time.Minute)
		n := 0
		x.each = func(tea.Msg) { n++ }
		x.pass(time.Hour)
		if n > 0 {
			t.Errorf("%d messages came", n)
		}
	})
}

// TestReadAgain reads only what can be read again.
func TestReadAgain(t *testing.T) {
	in(t, 70, 16, "one\n", func(s setup) { s.options.Sources[0].Look = nil }, func(x *world) {
		x.disk.write("two\n")
		x.pass(time.Minute)
		if x.has("one"); x.disk.reads != 1 || x.m.doc().looking != nil {
			t.Errorf("it was read %d times", x.disk.reads)
		}
	})
}

// TestWhileReloading does things while the next version is read and laid out.
func TestWhileReloading(t *testing.T) {
	src := story(40)
	now := "New.\n\n" + strings.Replace(src, "Paragraph 30.", "Changed 30.", 1)
	for name, do := range map[string]func(x *world){
		"nothing": func(*world) {},
		"width":   func(x *world) { x.send(tea.WindowSizeMsg{Width: 50, Height: 16}) },
		"setting": func(x *world) { x.do(x.m.try("text.headings", "hashes")) },
		"fold":    func(x *world) { x.keys("O") },
		"code":    func(x *world) { x.keys("l") },
		"scroll":  func(x *world) { x.keys("j", "j") },
		"end":     func(x *world) { x.keys("G") },
		"colors":  func(x *world) { x.send(tea.BackgroundColorMsg{Color: x.back}) },
		"change":  func(x *world) { x.disk.write("Newer.\n\n" + now) },
		"gone":    func(x *world) { x.disk.lose(errGone) },
	} {
		for _, laying := range []bool{false, true} {
			t.Run(fmt.Sprint(name, " ", laying), func(t *testing.T) {
				in(t, 70, 16, src, with(t, "code.wrap", false), func(x *world) {
					d := x.m.doc()
					for !strings.Contains(x.lines()[1], "Paragraph 19.") {
						x.keys("j")
					}
					// The read takes a second, and what is laid out is held back
					x.disk.write(now)
					var late tea.Cmd
					cmd := d.follow(x.m, files.Found{Stamp: d.stamp})
					late = d.onFound(x.m, cmd().(foundMsg)) //nolint:errcheck // it gives no other
					if d.loading == nil {
						x.t.Fatal("it is not read")
					}
					if laying {
						late = d.onLoaded(x.m, late().(loadedMsg)) //nolint:errcheck // it gives no other
						if d.next == nil || d.laying == nil {
							x.t.Fatal("it is not laid out")
						}
					}
					x.has("Paragraph 19.")
					do(x)
					key, off := first(x)
					block := d.doc.Block(key).Text
					ends := d.top == d.maxTop(x.m)
					x.do(late)
					x.pass(5 * time.Second)
					switch name {
					case "change":
						x.disk.write("Newer.\n\n" + now) // it is there already
					case "gone":
						if !d.gone() {
							t.Errorf("it is gone with %v", d.err)
						}
						x.disk.back()
					case "fold":
						x.has("Hidden words.")
					case "code":
						x.has("‹")
					}
					x.pass(5 * time.Second)
					if got := d.doc.Source(); got != x.disk.says() || d.err != nil {
						t.Errorf("the screen is that of %q, with %v", got, d.err)
					}
					if d.plan != x.m.plan() || d.next != nil || d.laying != nil {
						t.Errorf("rows for %+v", d.plan)
					}
					if ends {
						if d.top != d.maxTop(x.m) {
							t.Errorf("at %d of %d", d.top, d.maxTop(x.m))
						}
						return
					}
					if k, o := first(x); d.doc.Block(k).Text != block || o != off {
						t.Errorf("%q is read, and was %q:\n%s", d.doc.Block(k).Text, block, x.screen())
					}
				})
			})
		}
	}
}

// TestWidthsAndReload has the place survive a version that comes while the
// window is narrow for a while.
func TestWidthsAndReload(t *testing.T) {
	src := sample(t, walkthrough)
	in(t, 110, 30, src, with(t, "details.start", "open"), func(x *world) {
		d := x.m.doc()
		for row := 3; row < d.maxTop(x.m); row += 5 {
			d.scroll(x.m, row)
			key, off := first(x)
			if off < 0 {
				continue
			}
			words := d.doc.Block(key).Text
			x.resize(47, 30)
			now := src + "\n" + strings.Repeat("Last.\n\n", 1+row%3)
			x.disk.write(now)
			x.pass(aSecond)
			x.resize(110, 30)
			if d.top != row {
				x.t.Fatalf("row %d is row %d:\n%s", row, d.top, x.screen())
			}
			if k, _ := first(x); d.doc.Block(k).Text != words {
				x.t.Fatalf("row %d is another text:\n%s", row, x.screen())
			}
		}
	})
}

// TestInTheBack has a document that is not on the screen be read again when it
// is, and not before.
func TestInTheBack(t *testing.T) {
	src := story(40)
	in(t, 70, 16, src, func(s setup) {
		other := func(context.Context) (string, files.Stamp, error) { return "The other.\n", files.Stamp{}, nil }
		s.options.Sources = append(s.options.Sources, Source{Name: text.Const("b.md"), Read: other})
	}, func(x *world) {
		d, b := x.m.docs[0], x.m.docs[1]
		for !strings.Contains(x.lines()[1], "Paragraph 9.") {
			x.keys("j")
		}
		to := func(n int) {
			x.m.shown = n
			if d := x.m.doc(); d.doc == nil {
				x.do(d.open(x.m))
			} else {
				x.do(tea.Batch(d.layOut(x.m), d.catchUp(x.m)))
			}
			x.settle()
		}
		to(1)
		x.has("The other.")
		for i := range 5 {
			x.disk.write(fmt.Sprint("New ", i, ".\n\n", src))
			x.pass(3 * time.Second)
		}
		if !d.due() || x.disk.reads != 1 || d.doc.Source() != src {
			t.Errorf("due %v after %d reads", d.due(), x.disk.reads)
		}
		x.disk.lose(errGone)
		if x.pass(aSecond); !d.gone() || d.due() {
			t.Errorf("gone %v, due %v", d.gone(), d.due())
		}
		x.disk.back()
		if x.pass(aSecond); !d.due() || x.disk.reads != 1 {
			t.Errorf("back, and due %v after %d reads", d.due(), x.disk.reads)
		}
		x.has("The other.")
		x.hasNot("File")
		to(0)
		if x.disk.reads != 2 || !strings.Contains(x.lines()[1], "Paragraph 9.") || d.due() {
			t.Errorf("after %d reads:\n%s", x.disk.reads, x.screen())
		}
		// One that goes to the back while it is laid out keeps its own place
		x.disk.write("Newest.\n\n" + src)
		late := d.onFound(x.m, d.follow(x.m, files.Found{Stamp: d.stamp})().(foundMsg)) //nolint:errcheck // it gives no other
		late = d.onLoaded(x.m, late().(loadedMsg))                                      //nolint:errcheck // it gives no other
		x.m.message.clear()
		to(1)
		x.do(late)
		x.pass(aSecond)
		if b.top != 0 || b.held != nil || d.next != nil || !strings.HasPrefix(d.doc.Source(), "Newest.") {
			t.Errorf("the other is at %d, held %v", b.top, b.held)
		}
		x.hasNot("File")
		to(0)
		if !strings.Contains(x.lines()[1], "Paragraph 9.") {
			t.Errorf("another text is read:\n%s", x.screen())
		}
	})
}

// TestReloadPress has a press that began on another version do nothing.
func TestReloadPress(t *testing.T) {
	src := "<details><summary>More</summary>\n\nHidden.\n\n</details>\n"
	in(t, 70, 16, src, nil, func(x *world) {
		x.send(tea.MouseClickMsg{X: 5, Y: 1, Button: tea.MouseLeft})
		x.changes(src + "\nNew.\n")
		x.send(tea.MouseReleaseMsg{X: 5, Y: 1, Button: tea.MouseLeft})
		x.hasNot("Hidden.")
		x.clickOn("More")
		x.has("Hidden.")
	})
}

// TestVersionsInARow has a version come while the one before is laid out, and
// one while rows for another width are on their way.
func TestVersionsInARow(t *testing.T) {
	read := 3 * time.Second
	for _, pauses := range [][]time.Duration{
		slices.Repeat([]time.Duration{1100 * time.Millisecond}, 4),
		{4100 * time.Millisecond, 0}, // the second is read when the first gets its rows
	} {
		src := story(40)
		in(t, 70, 16, src, nil, func(x *world) {
			d := x.m.doc()
			for !strings.Contains(x.lines()[1], "Paragraph 9.") {
				x.keys("j")
			}
			x.keys("O")
			x.layout = func() time.Duration { return 2 * time.Second }
			x.disk.mu.Lock()
			x.disk.wait = func() time.Duration { return read }
			x.disk.mu.Unlock()
			for i, pause := range pauses {
				src = fmt.Sprintf("Paragraph 9.\n\nNew %d.\n\n", i) + src
				x.disk.write(src)
				x.pass(pause)
				if i == 1 {
					x.resize(50, 16)
				}
			}
			x.pass(30 * time.Second)
			if d.doc.Source() != src || d.next != nil || d.plan != x.m.plan() {
				t.Errorf("it stopped at %.60q", d.doc.Source())
			}
			if l := x.lines(); !strings.Contains(l[1], "Paragraph 9.") || !strings.Contains(l[3], "Paragraph 10.") {
				t.Errorf("another text is read:\n%s", x.screen())
			}
			for b := range d.doc.All() {
				if !d.rows.Open(b) {
					t.Errorf("%q is folded", b.Text)
				}
			}
		})
	}
}
