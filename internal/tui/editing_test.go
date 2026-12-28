package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/editor"
	"github.com/babarot/teletext/internal/picture"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/text"
)

// lineWith is the line of src that a text is on.
func lineWith(src, s string) int { return 1 + strings.Count(src[:strings.Index(src, s)], "\n") }

// TestEditLine opens the editor from places of every kind.
func TestEditLine(t *testing.T) {
	t.Parallel()
	long := "# Start\n\n" + strings.Repeat("Words that fill a row of the screen and more. ", 3) + "\n" +
		strings.Repeat("Another line of the same paragraph, long too. ", 6) + "\n\n" +
		"```go\none()\ntwo()\nthree()\n```\n\n| a | b |\n|---|---|\n| c | d |\n| e | f |\n\n" + story(20)
	front := "---\ntitle: a\n---\n\n" + story(20)
	for _, tt := range []struct {
		name, src, at string
		want          int
	}{
		{"the top", long, "Start", 1},
		{"the second line of a paragraph", long, "same paragraph, long too", 4},
		{"the middle of code", long, "two()", lineWith(long, "two()")},
		{"a row of a table", long, "│ e", lineWith(long, "| e")},
		{"a paragraph", long, "Paragraph 9.", lineWith(long, "Paragraph 9.")},
		{"settings at the top", front, "", 1},
		{"below the settings", front, "Paragraph 3.", lineWith(front, "Paragraph 3.")},
		{"nothing", "", "", 1},
	} {
		in(t, 60, 16, tt.src, nil, func(x *world) {
			for !strings.Contains(x.lines()[0], tt.at) && !strings.Contains(x.row(0), tt.at) {
				x.keys("j")
			}
			x.keys("e")
			if want := []string{fmt.Sprint("/k/a.md:", tt.want)}; !slices.Equal(x.editor.opened, want) {
				t.Errorf("%s: opened %q, want %q", tt.name, x.editor.opened, want)
			}
			if x.m.inEditor() {
				t.Errorf("%s: the editor is still there", tt.name)
			}
		})
	}
}

// TestEdit changes the file in the editor. The paragraph that was read is at the
// same height afterwards.
func TestEdit(t *testing.T) {
	t.Parallel()
	src := story(40)
	for _, tt := range []struct {
		name, now, says string
		marked          []string
	}{
		{"nothing", src, "No changes", nil},
		{"another paragraph on the screen", strings.Replace(src, "Paragraph 21.", "Another.", 1),
			fmt.Sprintf("Changes loaded (line %d)", lineWith(src, "Paragraph 21.")), []string{"Another."}},
		{"the one that is read", strings.Replace(src, "Paragraph 19.", "Paragraph 19. More.", 1),
			fmt.Sprintf("Changes loaded (line %d)", lineWith(src, "Paragraph 19.")), []string{"Paragraph 19. More."}},
		{"added above", strings.Replace(src, "# Story\n", "# Story\n\nNew.\n\nWords.\n", 1), "Changes loaded (lines 3-6)  ↑ above", nil},
		{"taken away above", strings.Replace(src, "Paragraph 3.\n\nParagraph 4.\n\n", "", 1), "Changes loaded (line 9)  ↑ above", nil},
		{"added below", src + "New.\n", fmt.Sprintf("Changes loaded (line %d)  ↓ below", strings.Count(src, "\n")+1), nil},
	} {
		for _, ends := range []error{nil, Exited(1)} {
			in(t, 70, 20, src, with(t, "scrollbar", "never"), func(x *world) {
				for !strings.Contains(x.row(0), "Paragraph 19.") {
					x.keys("j")
				}
				x.clickOn("▸ More")
				x.editor.ends = ends
				x.editor.do = func() {
					time.Sleep(time.Minute)
					if tt.now != src {
						x.disk.write(tt.now)
					}
				}
				x.keys("e")
				if !strings.Contains(x.row(0), "Paragraph 19.") {
					t.Errorf("%s: another text is read:\n%s", tt.name, x.screen())
				}
				says := tt.says
				if ends != nil {
					says = "Editor exited with 1. " + says
				}
				x.has(says, "Hidden words.")
				if got, _ := marks(x); !slices.Equal(got, tt.marked) {
					t.Errorf("%s: %q is marked, want %q", tt.name, got, tt.marked)
				}
				if x.disk.reads != 2 {
					t.Errorf("%s: it was read %d times", tt.name, x.disk.reads)
				}
				x.pass(max(messageTime, markTime))
				if (ends != nil) != strings.Contains(x.screen(), says) { // a failure waits for a key
					t.Errorf("%s: later:\n%s", tt.name, x.screen())
				}
				x.pass(staleTime)
				if x.keys("j"); strings.Contains(x.screen(), says) {
					t.Errorf("%s: after a key:\n%s", tt.name, x.screen())
				}
				// And it is followed as before
				x.changes(tt.now + "The end.\n")
				x.has("File changed, reloaded")
			})
		}
	}
}

// TestEditFails has editors that do not start.
func TestEditFails(t *testing.T) {
	t.Parallel()
	for err, says := range map[error]string{
		editor.ErrNone:                     "No editor is set (set $EDITOR, or open.editor in config.toml)",
		errors.New("foo is not installed"): "Cannot open the editor: foo is not installed",
		errors.New("a\x1b[2Jb"):            "Cannot open the editor: a",
	} {
		in(t, 90, 16, story(9), nil, func(x *world) {
			x.editor.wrong = err
			x.keys("e")
			x.has(says)
			x.hasNot("\x1b")
			if x.m.inEditor() || x.disk.reads != 1 || !x.listens.Load() {
				t.Errorf("%v: it is not as before", err)
			}
			x.editor.wrong = nil
			x.keys("e")
			x.has("No changes")
		})
	}
	// It is there, and does not start
	in(t, 90, 16, story(9), nil, func(x *world) {
		x.editor.ends = errors.New("no more processes")
		x.keys("e")
		x.has("Cannot open the editor: no more processes. No changes")
	})
}

// TestCannotEdit has documents that no editor can open.
func TestCannotEdit(t *testing.T) {
	t.Parallel()
	add := func(src Source) func(setup) {
		return func(s setup) { s.options.Sources = append(s.options.Sources, src) }
	}
	for _, tt := range []struct {
		name  string
		more  func(setup)
		wrong error
		says  string
	}{
		{"standard input", add(Source{Name: text.Name("stdin"), Read: once("Piped.\n")}), nil, "Cannot edit standard input"},
		{"a pipe", add(Source{Path: "/k/p", File: "/k/p", Name: text.Name("p"), Read: once("Piped.\n")}), nil, "Cannot edit, this can be read only once"},
		{"never there", beside("/k/b.md", "B.\n"), errGone, "Cannot edit, the file was not found"},
		{"not to be read", beside("/k/b.md", "B.\n"), errClosed, "Cannot edit, the file cannot be read"},
	} {
		in(t, 90, 16, "The first.\n", tt.more, func(x *world) {
			if tt.wrong != nil {
				x.disks[1].lose(tt.wrong)
			}
			x.keys("tab", "e")
			x.has(tt.says)
			if len(x.editor.opened) != 0 {
				t.Errorf("%s: %q was opened", tt.name, x.editor.opened)
			}
			x.keys("tab")
			x.hasNot("Cannot edit")
			x.keys("e")
			if len(x.editor.opened) != 1 {
				t.Errorf("%s: the other document was not opened", tt.name)
			}
		})
	}
	// Deleted belongs to the document and not to the tab: another one in its
	// place can be edited
	in(t, 90, 16, "The first.\n", beside("/k/b.md", "Second.\n"), func(x *world) {
		x.disk.lose(errGone)
		x.keys("e") // before anyone noticed
		x.has("Cannot edit, the file was deleted")
		x.pass(5 * time.Second)
		x.keys("e")
		x.has("File deleted", "Cannot edit, the file was deleted", "The first.")
		x.keys("tab", "{", "e")
		if !slices.Equal(x.editor.opened, []string{"/k/b.md:1"}) {
			t.Errorf("%q was opened", x.editor.opened)
		}
		x.keys("tab")
		x.disk.back()
		x.pass(aSecond)
		x.keys("e")
		if len(x.editor.opened) != 2 {
			t.Error("it is back, and was not opened")
		}
	})
}

// TestEditBeforeThereAreRows presses the key when a file that could not be read
// has come, and nothing of it is on the screen yet.
func TestEditBeforeThereAreRows(t *testing.T) {
	t.Parallel()
	in(t, 90, 16, "The first.\n", beside("/k/b.md", "Second.\n"), func(x *world) {
		x.disks[1].lose(errGone)
		x.keys("tab")
		x.layout = func() time.Duration { return time.Second }
		x.disks[1].back()
		for d := x.m.doc(); d.err != nil || d.rows != nil; {
			x.pass(10 * time.Millisecond)
		}
		x.keys("e")
		if len(x.editor.opened) != 0 {
			t.Error("it was opened")
		}
		x.pass(2 * time.Second)
		x.keys("e")
		x.has("Second.", "No changes")
	})
}

// TestEditTakesTheFileAway deletes the file in the editor, and has it be there
// again later.
func TestEditTakesTheFileAway(t *testing.T) {
	t.Parallel()
	in(t, 90, 16, story(9), nil, func(x *world) {
		x.editor.do = func() { x.disk.lose(errGone) }
		x.keys("e")
		x.pass(5 * time.Second)
		x.has("File deleted", "Paragraph 3.")
		x.hasNot("No changes", "waiting for the file")
		x.editor.do = func() {}
		x.disk.back()
		x.pass(aSecond)
		x.has("File is back, reloaded")
	})
	// Gone for a moment, as when it is replaced
	in(t, 90, 16, story(9), nil, func(x *world) {
		x.editor.do = func() {
			x.disk.lose(errGone)
			time.AfterFunc(200*time.Millisecond, x.disk.back)
		}
		x.keys("e")
		x.pass(3 * time.Second)
		x.has("No changes")
	})
	// Still being written
	in(t, 90, 16, story(9), nil, func(x *world) {
		x.editor.do = func() {
			x.disk.write("New.\n\n" + story(9))
			x.disk.torn = true
		}
		x.keys("e")
		x.hasNot("Changes loaded")
		x.pass(2 * time.Second)
		x.has("Changes loaded (lines 1-2)", "New.")
	})
}

// TestEditGoneMeanwhile has the file go away while the terminal is waited for. An
// editor would make an empty one.
func TestEditGoneMeanwhile(t *testing.T) {
	t.Parallel()
	for _, late := range []time.Duration{2 * time.Second, 150 * time.Millisecond} {
		in(t, 90, 16, diagram+story(9), drawsAll(drawn(200, 100), 0), func(x *world) {
			x.pass(time.Second)
			images := len(x.covered())
			x.hushes = func() time.Duration { return late }
			x.editor.do = func() { t.Error("the editor got the terminal") }
			x.send(tea.KeyPressMsg(keyNamed("e")))
			x.pass(20 * time.Millisecond)
			x.disk.lose(errGone)
			if late < time.Second {
				x.m.doc().err = errGone // found out at this very moment
			}
			x.pass(late + restTime + 100*time.Millisecond)
			x.has("Cannot edit, the file was deleted")
			if x.m.inEditor() || !x.listens.Load() || !x.noisy.Load() || images == 0 || len(x.covered()) != images {
				t.Error("it is not as before")
			}
		})
	}
}

// TestEditOnce presses the key again and again, and other keys before the editor
// is there and right after it.
func TestEditOnce(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, story(40), nil, func(x *world) {
		x.to("Paragraph 9.")
		x.editor.ready = func() time.Duration { return 300 * time.Millisecond }
		x.hushes = func() time.Duration { return 100 * time.Millisecond }
		top := x.m.doc().top
		press := func() {
			for _, k := range []string{"e", "j", "tab", "G", "f", "e"} {
				x.send(tea.KeyPressMsg(keyNamed(k)))
			}
			x.send(tea.PasteMsg{Content: "ab"})
			x.send(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
			x.send(tea.MouseClickMsg{X: 69, Y: 9, Button: tea.MouseLeft})
			x.send(tea.MouseReleaseMsg{X: 69, Y: 9, Button: tea.MouseLeft})
		}
		x.editor.do = func() { // what was read for the editor before it began
			x.msgs <- tea.KeyPressMsg(keyNamed("G"))
			x.msgs <- tea.KeyPressMsg(keyNamed("q"))
			x.msgs <- tea.KeyPressMsg(keyNamed("ctrl+c"))
		}
		press()
		if !x.m.inEditor() {
			t.Error("no editor is on its way")
		}
		x.pass(250 * time.Millisecond)
		press()
		x.pass(time.Second)
		if len(x.editor.opened) != 1 || x.quit || x.m.doc().top != top || x.m.tree.focus {
			t.Errorf("%d were opened, it ended: %v, and the first row is %d:\n%s", len(x.editor.opened), x.quit, x.m.doc().top, x.screen())
		}
		x.keys("j")
		if x.m.doc().top == top {
			t.Error("it takes no keys any more")
		}
	})
}

// TestEditWithoutAnswers has a disk and a terminal that do not answer.
func TestEditWithoutAnswers(t *testing.T) {
	t.Parallel()
	end := func(x *world) {
		x.t.Helper()
		x.send(tea.KeyPressMsg(keyNamed("ctrl+c")))
		if x.settle(); !x.quit {
			t.Error("ctrl+c does not end it")
		}
	}
	for _, ends := range []bool{false, true} {
		in(t, 70, 16, story(40), nil, func(x *world) {
			x.disk.hangs(4 * time.Second)
			x.send(tea.KeyPressMsg(keyNamed("e")))
			x.pass(openTime - 100*time.Millisecond)
			if ends {
				end(x)
				return
			}
			x.hasNot("Cannot")
			x.pass(200 * time.Millisecond)
			x.has("Cannot edit, the file does not answer")
			x.pass(5 * time.Second)
			if len(x.editor.opened) != 0 {
				t.Error("it was opened later")
			}
			x.keys("e")
			x.has("No changes")
		})
		in(t, 70, 16, diagram, drawsAll(drawn(200, 100), 0), func(x *world) {
			x.pass(time.Second)
			images := len(x.covered())
			x.hushes = func() time.Duration { return hushTime + time.Second }
			x.editor.do = func() { t.Error("the editor gets the answer") }
			x.send(tea.KeyPressMsg(keyNamed("e")))
			x.pass(hushTime - 100*time.Millisecond)
			if ends {
				end(x)
				return
			}
			x.pass(200 * time.Millisecond)
			x.has("Cannot open the editor: the terminal does not answer")
			x.pass(5 * time.Second)
			if x.m.inEditor() || !x.listens.Load() || !x.noisy.Load() || len(x.covered()) != images || images == 0 {
				t.Error("it is not as before")
			}
			x.hushes = at0
			x.editor.do = func() {}
			x.keys("e")
			x.has("No changes")
		})
		// A terminal that is far away gets a rest, also after its size changed
		in(t, 70, 16, story(40), nil, func(x *world) {
			x.hushes = func() time.Duration { return 400 * time.Millisecond }
			var ran time.Time
			x.editor.do = func() { ran = time.Now() }
			began := time.Now()
			x.send(tea.KeyPressMsg(keyNamed("e")))
			x.pass(900 * time.Millisecond)
			asked := x.asked.Load()
			x.send(tea.FocusMsg{})
			if x.settle(); x.asked.Load() != asked {
				t.Error("the terminal was asked for its colors")
			}
			if ends {
				end(x)
				return
			}
			x.send(tea.WindowSizeMsg{Width: 60, Height: 16})
			x.pass(3 * time.Second)
			if d := ran.Sub(began); d != 900*time.Millisecond+restTime {
				t.Errorf("it got the terminal after %v", d)
			}
		})
	}
	// One that knows nothing of modes is not waited for
	in(t, 70, 16, story(40), func(s setup) { s.world.deaf = true }, func(x *world) {
		x.keys("e")
		x.has("No changes")
	})
}

// TestEditAnswersOfBefore tries again while the answer to the first question is
// still to come. It says nothing of the second.
func TestEditAnswersOfBefore(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, story(40), nil, func(x *world) {
		answers := 0
		x.each = func(msg tea.Msg) {
			if _, ok := msg.(tea.ModeReportMsg); ok {
				answers++
			}
		}
		x.hushes = func() time.Duration { return hushTime + 500*time.Millisecond }
		x.editor.do = func() {
			if answers != 2 {
				t.Errorf("the editor gets the terminal after %d answers", answers)
			}
		}
		x.send(tea.KeyPressMsg(keyNamed("e")))
		x.pass(hushTime + 100*time.Millisecond)
		x.hushes = func() time.Duration { return 2 * time.Second }
		x.send(tea.KeyPressMsg(keyNamed("e")))
		x.pass(5 * time.Second)
		if len(x.editor.opened) != 2 || answers != 2 || x.m.inEditor() {
			t.Errorf("opened %q after %d answers", x.editor.opened, answers)
		}
	})
}

// TestEditorStuck has the editor never be ready, as when the settings are on a
// disk that does not answer. One call is left behind.
func TestEditorStuck(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, story(9), nil, func(x *world) {
		x.editor.ready = func() time.Duration { return time.Minute }
		for range 9 {
			x.keys("e")
			x.pass(2 * openTime)
			x.has("Cannot edit, the file does not answer")
		}
		if n := x.editor.calls.Load(); n != 1 {
			t.Errorf("there were %d calls", n)
		}
	})
}

// TestEditBetween has everything arrive that was on its way while the editor was
// open, in several orders.
func TestEditBetween(t *testing.T) {
	t.Parallel()
	src := story(40) + diagram
	now := "New.\n\n" + src
	screens := map[string]bool{}
	for turn := range 8 {
		in(t, 70, 16, src, wearing(night, with(t, "theme.light", "github-light", "theme.dark", "nord")), func(x *world) {
			x.to("Paragraph 9.")
			x.layout = func() time.Duration { return 300 * time.Millisecond }
			x.disk.waits(100 * time.Millisecond)
			x.disk.write(strings.Replace(src, "Paragraph 3.", "Old news.", 1))
			for x.m.doc().next == nil && (turn%2 == 0 || x.m.doc().loading == nil) {
				x.pass(10 * time.Millisecond) // until it is read, or was and has no rows
			}
			x.easel.draw = func(render.Request) (picture.State, time.Duration) { return drawn(200, 100), time.Second }
			x.editor.do = func() {
				x.wears(day)
				x.conf.write("text.headings = \"hashes\"\n")
				time.Sleep(10 * time.Second)
				x.disk.write(now)
				x.msgs <- tea.WindowSizeMsg{Width: 64, Height: 16}
				x.msgs <- tea.FocusMsg{}
				var all []tea.Msg
				for len(x.msgs) > 0 {
					all = append(all, <-x.msgs)
				}
				for i := range all {
					x.msgs <- all[(i+turn)%len(all)]
				}
			}
			x.send(tea.KeyPressMsg(keyNamed("e")))
			x.each = func(tea.Msg) {
				if strings.Contains(x.screen(), "File changed") {
					t.Error("news from before the editor")
				}
			}
			x.pass(200 * time.Millisecond) // the editor takes longer than a pass
			x.pass(3 * time.Second)
			if x.m.theme.Name != "github-light" || x.m.w != 64 || !strings.Contains(x.row(0), "Paragraph 9.") || x.m.doc().doc.Source() != now {
				t.Errorf("turned by %d: %s, %d wide:\n%s", turn, x.m.theme.Name, x.m.w, x.screen())
			}
			if !x.listens.Load() {
				t.Error("the terminal does not tell of its colors")
			}
			x.has("Changes loaded")
			screens[x.styles()] = true
			x.keys("G")
			x.pass(2 * time.Second)
			if len(x.covered()) == 0 {
				t.Error("the diagram is not there")
			}
		})
	}
	if len(screens) != 1 {
		t.Errorf("there are %d screens in the end", len(screens))
	}
}

// TestEditTakesColors has the terminal turn while the editor is open. What was
// asked before that does not count.
func TestEditTakesColors(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, story(9), wearing(night, with(t, "theme.light", "github-light", "theme.dark", "nord")), func(x *world) {
		x.editor.do = func() { x.wears(day) }
		x.keys("e")
		if x.pass(time.Second); x.m.theme.Name != "github-light" {
			t.Errorf("it is %s", x.m.theme.Name)
		}
		// It was asked right before, and the answer is of then
		x.lag = func() time.Duration { return 100 * time.Millisecond }
		x.editor.do = func() { x.wears(night); time.Sleep(time.Second) }
		x.send(tea.FocusMsg{})
		x.keys("e")
		if x.pass(time.Second); x.m.theme.Name != "nord" {
			t.Errorf("it is %s", x.m.theme.Name)
		}
	})
}

// TestEditPictures has the images be there again.
func TestEditPictures(t *testing.T) {
	t.Parallel()
	in(t, 60, 20, diagram, drawsAll(drawn(200, 100), 0), func(x *world) {
		x.pass(time.Second)
		if len(x.covered()) == 0 {
			t.Fatal("there are none")
		}
		x.keys("e") // the editor looks whether they are gone
		x.pass(100 * time.Millisecond)
		if len(x.covered()) == 0 || len(x.editor.opened) != 1 {
			t.Error("they are not back")
		}
	})
}

// TestEditInAWindow leaves the screen to the reader.
func TestEditInAWindow(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, story(40), nil, func(x *world) {
		x.editor.window = true
		x.editor.do = func() { time.Sleep(500 * time.Millisecond) }
		x.keys("e")
		if x.m.inEditor() {
			t.Error("it has the terminal")
		}
		x.keys("j", "e")
		x.pass(time.Second)
		x.has("Opened in the editor")
		if len(x.editor.opened) != 1 || x.m.doc().top != 1 {
			t.Errorf("%d were opened, and the first row is %d", len(x.editor.opened), x.m.doc().top)
		}
		x.changes("New.\n\n" + story(40))
		x.has("File changed, reloaded")
		x.editor.ends = errors.New("no screen")
		x.keys("e")
		x.pass(time.Second)
		x.has("Cannot open the editor: no screen")
	})
}

// TestEditAnotherFile is for a file that is no document: whoever opens it says
// what is done afterwards.
func TestEditAnotherFile(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, story(9), nil, func(x *world) {
		var got []string
		e := errand{path: "/k/config.toml", line: 7,
			ready: func(context.Context) refusal { return refusal{} },
			still: func() refusal { return refusal{} },
			back: func(failed text.Line) tea.Cmd {
				got = append(got, failed.String())
				return x.m.say(text.Const("Looked at again"))
			},
		}
		x.do(x.m.openEditor(e))
		x.settle()
		x.has("Looked at again")
		x.editor.ends = Exited(3)
		x.do(x.m.openEditor(e))
		x.settle()
		if !slices.Equal(got, []string{"", "Editor exited with 3"}) || x.disk.reads != 1 {
			t.Errorf("%q, and the document was read %d times", got, x.disk.reads)
		}
		if want := []string{"/k/config.toml:7", "/k/config.toml:7"}; !slices.Equal(x.editor.opened, want) {
			t.Errorf("opened %q", x.editor.opened)
		}
		e.ready = func(context.Context) refusal { return cannotEdit(fs.ErrNotExist, true) }
		x.do(x.m.openEditor(e))
		x.settle()
		x.has("Cannot edit, the file was deleted")
	})
}

// TestEditThenSlow has the disk not answer after the editor.
func TestEditThenSlow(t *testing.T) {
	t.Parallel()
	in(t, 90, 16, story(9), nil, func(x *world) {
		x.editor.ends = Exited(1)
		x.editor.do = func() { x.disk.write("New.\n\n" + story(9)); x.disk.hangs(3 * time.Second) }
		x.keys("e")
		x.has("Editor exited with 1")
		x.pass(checkTime + 100*time.Millisecond)
		x.keys("j") // a warning comes first, until it was read
		x.has("Showing the last version read")
		x.pass(3 * time.Second)
		x.has("Editor exited with 1. Changes loaded (lines 1-2)")
		x.hasNot("Showing the last version read")
	})
}

// TestTerminalLost ends the program when no key can be read any more.
func TestTerminalLost(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, "a\n", nil, func(x *world) {
		x.send(lentMsg{errors.New("no terminal")})
		if x.settle(); !x.quit {
			t.Error("it goes on")
		}
	})
}

// TestEditGone does not read a document again that has no tab any more, as when a
// link took its place while the editor was on its way.
func TestEditGone(t *testing.T) {
	t.Parallel()
	for _, ends := range []error{nil, Exited(1)} {
		in(t, 100, 20, "[b](b.md)\n\nwords\n", all(with(t, "files.open_in", "same_tab"), linking("b.md", "# B\n")), func(x *world) {
			x.hushes = func() time.Duration { return 100 * time.Millisecond }
			x.folder.files["/k/b.md"].hangs(50 * time.Millisecond)
			x.editor.ends = ends
			x.keys("n", "enter", "e")
			x.pass(time.Second)
			if len(x.editor.opened) != 1 || x.names() != "b.md*" {
				t.Fatalf("it opened %q, and there is %s", x.editor.opened, x.names())
			}
			if x.has("B"); x.disk.reads != 1 {
				t.Errorf("it was read %d times", x.disk.reads)
			}
			if says := "Editor exited with 1"; strings.Contains(x.screen(), says) != (ends != nil) {
				t.Errorf("ended with %v:\n%s", ends, x.screen())
			}
		})
	}
}
