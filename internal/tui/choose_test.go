package tui

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
)

// row is the first row of the text.
func (x *world) row(i int) string { return x.lines()[x.m.geometry().above+i] }

// to scrolls down to where a text is the first on the screen.
func (x *world) to(s string) {
	x.t.Helper()
	for range 1000 {
		if strings.Contains(x.row(0), s) {
			return
		}
		x.keys("j")
	}
	x.t.Fatalf("no %q:\n%s", s, x.screen())
}

// empty reports whether nothing of a text is seen.
func (x *world) empty() bool {
	g := x.m.geometry()
	return strings.TrimSpace(strings.Join(x.lines()[g.above:g.above+g.room], "")) == ""
}

// TestReadWhenShown has no file be read before it is on the screen, nor looked
// at.
func TestReadWhenShown(t *testing.T) {
	t.Parallel()
	in(t, 100, 12, "First.\n", beside("/k/b.md", "Second.\n", "/k/c.md", "Third.\n"), func(x *world) {
		x.pass(time.Minute)
		reads := func() (n []int) {
			for _, d := range x.disks {
				n = append(n, d.reads)
			}
			return n
		}
		if got := reads(); !slices.Equal(got, []int{1, 0, 0}) || x.disks[1].looks != 0 {
			t.Errorf("they were read %v times, and looked at %d", got, x.disks[1].looks)
		}
		x.keys("tab", "tab", "tab", "tab")
		if got := reads(); !slices.Equal(got, []int{1, 1, 1}) {
			t.Errorf("they were read %v times", got)
		}
		// One that is closed is not looked at any more
		x.keys("x")
		x.pass(time.Second)
		was := x.disks[1].looks
		if x.pass(time.Minute); x.disks[1].looks != was {
			t.Error("a closed one is looked at")
		}
	})
}

// TestInTheBack has a document that is not on the screen be read again when it
// is, once and not before.
func TestInTheBack(t *testing.T) {
	t.Parallel()
	src := story(40)
	in(t, 70, 16, src, beside("/k/b.md", "The other.\n"), func(x *world) {
		d := x.m.docs[0]
		x.to("Paragraph 9.")
		x.keys("O", "tab")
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
		x.hasNot("File ")
		x.keys("tab")
		x.has("File is back, reloaded")
		for b := range d.doc.All() {
			if !d.rows.Open(b) {
				t.Errorf("%q is folded", b.Text)
			}
		}
		if x.disk.reads != 2 || !strings.Contains(x.row(0), "Paragraph 9.") || d.due() {
			t.Errorf("after %d reads:\n%s", x.disk.reads, x.screen())
		}
		// Changes that came one after the other are told as one
		x.keys("tab")
		x.disk.write("One.\n\n" + src)
		x.pass(aSecond)
		x.disk.write("One.\n\nTwo.\n\n" + strings.Replace(src, "Paragraph 3.", "Three.", 1))
		x.pass(aSecond)
		x.keys("tab")
		x.has("File changed, reloaded (lines 1-13)  ↑ above")
		if !strings.Contains(x.row(0), "Paragraph 9.") || x.disk.reads != 3 {
			t.Errorf("after %d reads:\n%s", x.disk.reads, x.screen())
		}
		// What is said of one is not said of another
		x.keys("tab")
		x.hasNot("File changed")
	})
}

// TestNeverStale chooses a tab whose file has changed, at any moment and while
// anything takes long, and looks at every screen until its text is there.
func TestNeverStale(t *testing.T) {
	t.Parallel()
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	for _, read := range []time.Duration{0, ms(120), ms(700)} {
		for _, layout := range []time.Duration{0, ms(90), ms(900)} {
			for _, wait := range []time.Duration{0, ms(30), ms(300), ms(499), ms(501), ms(1200), ms(1700), 5 * time.Second} {
				src := "Version 0.\n\n" + story(40)
				in(t, 70, 16, src, beside("/k/b.md", "The other.\n"), func(x *world) {
					x.to("Paragraph 9.")
					x.keys("tab")
					x.disk.waits(read)
					x.layout = func() time.Duration { return layout }
					n := 0
					x.each = func(tea.Msg) {
						if x.m.shown == x.m.docs[0] && !x.m.shown.coming && x.m.shown.doc.Source() != x.disk.says() {
							x.t.Fatalf("read %v, layout %v, wait %v: version %d is not what is shown", read, layout, wait, n)
						}
					}
					for n = 1; n <= 3; n++ { // and away while it is on its way
						x.disk.write(strings.Replace(src, "Version 0", fmt.Sprint("Version ", n), 1))
						x.pass(wait)
						x.send(tea.KeyPressMsg{Code: tea.KeyTab})
						x.pass(time.Duration(n) * ms(70))
						x.send(tea.KeyPressMsg{Code: tea.KeyTab})
						x.pass(ms(10))
					}
					n = 4
					x.disk.write(strings.Replace(src, "Version 0", "Version 4", 1))
					x.pass(wait)
					x.send(tea.KeyPressMsg{Code: tea.KeyTab})
					if x.pass(4 * time.Second); x.m.shown.coming || !strings.Contains(x.row(0), "Paragraph 9.") {
						t.Errorf("read %v, layout %v, wait %v:\n%s", read, layout, wait, x.screen())
					}
				})
			}
		}
	}
}

// TestPlaceOfWhatWasGone has the text that is read be gone in a version that
// never got on the screen, and be there again in the next.
func TestPlaceOfWhatWasGone(t *testing.T) {
	t.Parallel()
	src := story(40)
	in(t, 70, 16, src, beside("/k/b.md", "The other.\n"), func(x *world) {
		x.to("Paragraph 19.")
		x.keys("O", "tab")
		x.disk.write("# Story\n")
		x.pass(3 * time.Second)
		x.layout = func() time.Duration { return time.Second }
		x.send(tea.KeyPressMsg{Code: tea.KeyTab})
		x.pass(500 * time.Millisecond) // it was read, and has no rows
		if x.m.shown.next == nil {
			t.Fatal("the version is not on its way")
		}
		x.keys("tab")
		x.disk.write("New.\n\n" + src)
		x.pass(3 * time.Second)
		x.keys("tab")
		x.pass(3 * time.Second)
		if !strings.Contains(x.row(0), "Paragraph 19.") {
			t.Errorf("another text is read:\n%s", x.screen())
		}
		x.has("Hidden words.", "File changed, reloaded (lines 1-2)")
	})
}

// TestNoFlicker has the text of the tab before stay until that of the next is
// there, unless that takes long.
func TestNoFlicker(t *testing.T) {
	t.Parallel()
	first, second := story(40), strings.ReplaceAll(story(40), "Paragraph", "Section")
	for _, changes := range []bool{false, true} {
		for _, late := range []time.Duration{0, 30 * time.Millisecond, 400 * time.Millisecond} {
			in(t, 80, 16, first, beside("/k/b.md", second), func(x *world) {
				var since time.Time
				x.each = func(tea.Msg) {
					d := x.m.shown
					if x.empty() && time.Since(since) < patience {
						x.t.Fatalf("changes %v, late %v: nothing is on the screen after %v", changes, late, time.Since(since))
					}
					if d.coming && !x.empty() && time.Since(since) > patience && !strings.Contains(x.row(0), "Loading…") {
						x.t.Fatalf("changes %v, late %v: the other text is there after %v", changes, late, time.Since(since))
					}
				}
				x.to("Paragraph 9.")
				for range 4 { // the second is new the first time
					x.disks[0].waits(late)
					x.disks[1].waits(late)
					if changes {
						x.disk.write("New.\n\n" + x.disk.says())
						x.disks[1].write("New.\n\n" + x.disks[1].says())
						x.pass(1200 * time.Millisecond)
					}
					since = time.Now()
					was := strings.TrimRight(x.row(0), " │┃")
					x.send(tea.KeyPressMsg{Code: tea.KeyTab})
					if strings.TrimRight(x.row(0), " ") != was || x.chosen() != []string{"a.md", "b.md"}[slices.Index(x.m.docs, x.m.shown)] {
						t.Errorf("%q becomes %q with the tab %s", was, x.row(0), x.chosen())
					}
					x.pass(time.Second)
				}
			})
		}
	}
	// It is a picture: nothing in it can be pressed, and it goes when it does not
	// fit any more
	in(t, 80, 16, "<details><summary>More</summary>\n\nHidden.\n\n</details>\n", beside("/k/b.md", second), func(x *world) {
		x.disks[1].waits(150 * time.Millisecond)
		x.send(tea.KeyPressMsg{Code: tea.KeyTab})
		for _, p := range x.m.screen().Places {
			if p.Y > 0 {
				t.Errorf("%T can be pressed", p.Target)
			}
		}
		if !strings.Contains(x.row(0), "More") {
			t.Errorf("it is not there:\n%s", x.screen())
		}
		x.send(tea.WindowSizeMsg{Width: 70, Height: 16})
		if !x.empty() {
			t.Errorf("it is there on a screen of another size:\n%s", x.screen())
		}
		x.pass(time.Second)
		x.keys("tab")
		x.disks[1].write(first)
		x.pass(2 * time.Second)
		x.send(tea.KeyPressMsg{Code: tea.KeyTab})
		x.sets("[theme]\ndark = \"nord\"\n")
		if x.m.shown.coming && !x.empty() {
			t.Errorf("it is there in other colors:\n%s", x.screen())
		}
	})
}

// TestChangedMeanwhile has all that a screen depends on change while a document
// is in the back.
func TestChangedMeanwhile(t *testing.T) {
	t.Parallel()
	src := story(60)
	for name, change := range map[string]func(x *world){
		"narrower":  func(x *world) { x.resize(50, 16) },
		"wider":     func(x *world) { x.resize(150, 16) },
		"higher":    func(x *world) { x.resize(80, 40) },
		"lower":     func(x *world) { x.resize(80, 9) },
		"settings":  func(x *world) { x.sets("end_space = false\n[code]\nframe = \"box\"\n[text]\nspacing = \"relaxed\"\n") },
		"end space": func(x *world) { x.sets("end_space = false\n") },
		"details":   func(x *world) { x.sets("[details]\nstart = \"open\"\n") },
		"theme":     func(x *world) { x.sets("[theme]\ndark = \"github-dark\"\n") },
		"emoji": func(x *world) {
			x.send(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeReset})
			x.settle()
		},
	} {
		for _, at := range []string{"Story", "Paragraph 9.", "Paragraph 45."} {
			in(t, 80, 16, src, all(shown, beside("/k/b.md", src)), func(x *world) {
				x.to(at)
				x.keys("tab")
				change(x)
				x.pass(time.Second)
				x.keys("shift+tab")
				x.pass(time.Second)
				if !strings.Contains(x.row(0), at) {
					t.Errorf("%s: %q is not the first:\n%s", name, at, x.screen())
				}
				checkScreen(x)
				is := x.styles()
				if x.m.shown.plan != x.m.plan() {
					t.Errorf("%s: it has the rows of before", name)
				}
				x.m.shown.held = nil // where it is stays the same when read anew
				if x.resize(x.m.w, x.m.h); x.styles() != is {
					t.Errorf("%s: it is drawn in another way", name)
				}
			})
		}
	}
}

// TestEndMeanwhile has the end of a document be on the screen when it is left, and
// room for more or less of it when it is back.
func TestEndMeanwhile(t *testing.T) {
	t.Parallel()
	for _, space := range []bool{false, true} {
		for _, h := range []int{8, 16, 30, 200} {
			in(t, 80, 16, story(40), all(with(t, "end_space", space), beside("/k/b.md", "The other.\n")), func(x *world) {
				x.keys("G", "tab")
				x.resize(80, h)
				x.keys("tab")
				x.has("Paragraph 39.")
				if d := x.m.shown; d.top != d.maxTop(x.m) {
					t.Errorf("%d rows: row %d is the first, and not %d", h, d.top, d.maxTop(x.m))
				}
			})
		}
	}
}

// TestTriedOnce has a file that nobody may open be tried again after a while, and
// not each time that something else is ready.
func TestTriedOnce(t *testing.T) {
	t.Parallel()
	in(t, 80, 16, story(40), nil, func(x *world) {
		x.disk.closed = errClosed
		x.disk.write("New.\n")
		x.pass(1100 * time.Millisecond)
		was := x.disk.tries
		for w := 60; w < 80; w++ {
			x.resize(w, 16)
		}
		if x.disk.tries != was || was != 2 {
			t.Errorf("it was tried %d times, and then %d", was, x.disk.tries)
		}
		x.disk.closed = nil
		x.pass(aSecond)
		x.has("New.")
	})
}

// TestCannotTell has the file be written, or its disk not answer, when its tab
// is chosen. What was read is there, and one is told that it may be old.
func TestCannotTell(t *testing.T) {
	t.Parallel()
	const says = "Showing the last version read, waiting for the file"
	src := story(40)
	setup := func(f func(x *world)) {
		in(t, 80, 16, src, beside("/k/b.md", "The other.\n"), func(x *world) {
			x.to("Paragraph 9.")
			x.keys("tab")
			f(x)
		})
	}
	setup(func(x *world) { // it does not even tell what is there
		x.disk.write("New.\n\n" + src)
		x.pass(2 * time.Second)
		x.disk.hangs(20 * time.Second)
		x.keys("tab")
		x.pass(500 * time.Millisecond)
		x.has("Loading…")
		x.pass(700 * time.Millisecond)
		x.has("Paragraph 9.", says)
		x.keys("j", "k")
		x.has(says)
		x.disk.hangs(0)
		x.pass(time.Minute)
		x.hasNot(says)
		if x.m.shown.doc.Source() != x.disk.says() || !strings.Contains(x.row(0), "Paragraph 9.") {
			t.Errorf("it is not there when the disk is back:\n%s", x.screen())
		}
	})
	setup(func(x *world) { // it does, and gives nothing of it
		x.disk.write("New.\n\n" + src)
		x.pass(2 * time.Second)
		x.disk.waits(20 * time.Second)
		x.keys("tab")
		x.pass(4 * time.Second)
		x.has("Loading…")
		x.pass(1100 * time.Millisecond)
		x.has("Paragraph 9.", says)
		x.pass(16 * time.Second)
		x.hasNot(says)
		x.has("File changed, reloaded (lines 1-2)")
	})
	setup(func(x *world) { // the rows take longer than the disk is waited for
		x.resize(60, 16)
		x.layout = func() time.Duration { return 7 * time.Second }
		x.disk.hangs(20 * time.Second)
		x.keys("tab")
		x.pass(6 * time.Second)
		x.has("Loading…") // and not the rows for another width
		x.pass(1100 * time.Millisecond)
		x.has("Paragraph 9.", says)
	})
	setup(func(x *world) { // it changes once that took long, and is not given
		x.resize(60, 16)
		x.layout = func() time.Duration { return 8 * time.Second }
		x.keys("tab")
		x.pass(5200 * time.Millisecond)
		x.disk.write("New.\n\n" + src)
		x.disk.waits(20 * time.Second)
		x.pass(2 * time.Second)
		if x.m.shown.loading == nil {
			t.Fatal("it is not read")
		}
		x.pass(time.Second)
		x.has("Paragraph 9.", says)
		x.pass(40 * time.Second)
		x.hasNot(says)
	})
	setup(func(x *world) { // it is written all the time
		x.keys("tab", "tab")
		writes := true
		x.each = func(tea.Msg) {
			if d := x.m.shown; writes && d == x.m.docs[0] && !d.coming && !d.unsure {
				x.t.Fatal("it is taken to be the version of now")
			}
		}
		x.disk.writing(true)
		x.keys("tab")
		x.pass(100 * time.Millisecond)
		x.has("Paragraph 9.", says)
		x.pass(5 * time.Second)
		x.has(says)
		writes = false
		x.disk.writing(false)
		x.pass(2 * time.Second)
		x.hasNot(says)
	})
	setup(func(x *world) { // it goes at the moment that it is read
		x.disk.write("New.\n\n" + src)
		x.pass(2 * time.Second)
		x.disk.waits(100 * time.Millisecond)
		x.send(tea.KeyPressMsg{Code: tea.KeyTab})
		x.pass(90 * time.Millisecond)
		x.disk.lose(errGone)
		x.pass(100 * time.Millisecond)
		x.has("Paragraph 9.", says)
		x.pass(2 * time.Second)
		x.hasNot(says)
		if !x.m.shown.gone() {
			t.Error("it is not known to be gone")
		}
	})
	setup(func(x *world) { // it is as it was
		x.keys("tab")
		x.hasNot(says)
		if x.disk.reads != 1 {
			t.Errorf("%d reads", x.disk.reads)
		}
	})
}

// TestChangesForEver has a file that never stays as it is, which is seen all the
// same.
func TestChangesForEver(t *testing.T) {
	t.Parallel()
	in(t, 80, 16, "# 0\n", beside("/k/b.md", "The other.\n"), func(x *world) {
		x.layout = func() time.Duration { return 900 * time.Millisecond }
		x.keys("tab")
		x.pass(time.Second)
		x.send(tea.KeyPressMsg{Code: tea.KeyTab})
		at := time.Now()
		for i := range 40 {
			x.disk.write(fmt.Sprintf("# %d\n", i))
			x.pass(1050 * time.Millisecond)
			if !x.m.shown.coming {
				break
			}
		}
		if took := time.Since(at); took > 5*time.Second {
			t.Errorf("it is there after %v", took)
		}
	})
}

// TestCloseMeanwhile closes a tab while anything goes on for it.
func TestCloseMeanwhile(t *testing.T) {
	t.Parallel()
	for wait := time.Duration(0); wait < 1500*time.Millisecond; wait += 50 * time.Millisecond {
		in(t, 80, 16, "The other.\n", beside("/k/b.md", story(40), "/k/c.md", "Third.\n"), func(x *world) {
			x.keys("tab", "tab", "tab")
			x.disks[1].write("New.\n\n" + story(40))
			x.disks[1].waits(300 * time.Millisecond)
			x.layout = func() time.Duration { return 300 * time.Millisecond }
			x.colors.wait = func() time.Duration { return 300 * time.Millisecond }
			x.resize(70, 16)
			x.pass(time.Second)
			d := x.m.docs[1]
			x.send(tea.KeyPressMsg{Code: tea.KeyTab})
			x.pass(wait)
			x.send(tea.KeyPressMsg{Code: 'x', Text: "x"})
			x.pass(10 * time.Second)
			x.has("Third.")
			if d.checking != nil || d.loading != nil || d.laying != nil || d.finding != nil || d.looking != nil {
				t.Errorf("after %v: something goes on for it: %+v", wait, d)
			}
			checkScreen(x)
		})
	}
}

// TestOnceOnly has what can be read only once be left before it was there.
func TestOnceOnly(t *testing.T) {
	t.Parallel()
	in(t, 80, 16, "The other.\n", func(s setup) {
		d := newDisk(story(40))
		s.world.disks = append(s.world.disks, d)
		s.options.Sources = append(s.options.Sources, Source{Name: text.Const("(stdin)"), Read: d.read, Heading: "nope"})
	}, func(x *world) {
		x.disks[1].waits(2 * time.Second)
		x.keys("tab")
		x.pass(time.Second)
		x.has("Loading…")
		x.keys("tab")
		x.pass(5 * time.Second)
		x.has("The other.")
		x.hasNot("Heading not found")
		x.resize(60, 16)
		x.keys("tab")
		x.has("Paragraph 1.", "Heading not found: #nope")
		x.to("Paragraph 9.")
		x.keys("tab", "tab")
		x.hasNot("Heading not found")
		if x.disks[1].reads != 1 || !strings.Contains(x.row(0), "Paragraph 9.") {
			t.Errorf("after %d reads:\n%s", x.disks[1].reads, x.screen())
		}
	})
}

// TestNotThereAtFirst has a file that cannot be read when its tab is chosen for
// the first time, and can later.
func TestNotThereAtFirst(t *testing.T) {
	t.Parallel()
	for _, err := range []error{errGone, errClosed} {
		in(t, 80, 16, "The other.\n", beside("/k/b.md", "Second.\n"), func(x *world) {
			b := x.disks[1]
			b.lose(err)
			x.keys("tab")
			x.has(strings.TrimSpace(WhyNot(text.Const("b.md"), err).String()))
			x.keys("tab")
			x.has("The other.")
			x.pass(3 * time.Second)
			b.back()
			b.write("Second, once more.\n") // nobody noticed yet
			x.keys("tab")
			x.pass(100 * time.Millisecond)
			x.has("Second, once more.")
			if b.reads != 2 { // with the one that failed
				t.Errorf("it was read %d times", b.reads)
			}
			x.keys("tab")
			b.lose(err)
			x.pass(3 * time.Second)
			b.back()
			x.keys("tab")
			x.pass(100 * time.Millisecond)
			x.has("Second, once more.")
		})
	}
	// It is there, and nobody may open it
	in(t, 80, 16, "The other.\n", beside("/k/b.md", "Second.\n"), func(x *world) {
		x.disks[1].closed = &fs.PathError{Op: "open", Path: "/k/b.md", Err: fs.ErrPermission}
		x.keys("tab")
		x.has("Cannot read b.md: permission denied")
		x.keys("tab", "tab")
		x.pass(100 * time.Millisecond)
		x.has("Cannot read b.md: permission denied")
		if d := x.m.shown; d.there == (files.Found{}) || d.coming {
			t.Errorf("%+v", d.there)
		}
	})
}
