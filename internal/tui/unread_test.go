package tui

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"weak"

	tea "charm.land/bubbletea/v2"
)

// dots are the names of the documents that are marked as changed.
func (x *world) dots() string {
	var out []string
	for _, d := range x.m.docs {
		if x.m.marked(d) {
			out = append(out, d.src.Name.String())
		}
	}
	return strings.Join(out, " ")
}

func (x *world) hasDots(when, want string) {
	x.t.Helper()
	if got := x.dots(); got != want {
		x.t.Errorf("%s: %q is marked, want %q", when, got, want)
	}
}

// stuck is how many looks wait for a disk.
func (x *world) stuck() int {
	x.m.rounds.mu.Lock()
	defer x.m.rounds.mu.Unlock()
	return len(x.m.rounds.stuck)
}

// rounds reports whether anyone looks at files that were not on the screen.
func (x *world) rounds() bool {
	x.m.rounds.mu.Lock()
	defer x.m.rounds.mu.Unlock()
	return x.m.rounds.runs
}

// TestUnread has a tab that was never chosen be marked once its file changes,
// without that being read.
func TestUnread(t *testing.T) {
	t.Parallel()
	in(t, 100, 12, "First.\n", beside("/k/b.md", "Second.\n", "/k/c.md", "Third.\n"), func(x *world) {
		x.pass(time.Minute)
		x.hasDots("at first", "")
		b := x.disks[1]
		b.write("New.\n")
		x.pass(aSecond)
		x.hasDots("written", "b.md")
		if !strings.Contains(x.lines()[0], "b.md ●") {
			t.Errorf("the tab has no mark: %q", x.lines()[0])
		}
		b.lose(errGone)
		x.pass(aSecond)
		x.hasDots("gone", "")
		b.back()
		x.pass(aSecond)
		x.hasDots("back", "b.md")
		x.disks[2].writing(true)
		x.pass(time.Minute)
		x.hasDots("while one is written", "b.md")
		x.disks[2].writing(false)
		x.pass(aSecond)
		x.hasDots("that is done", "b.md c.md")
		if b.wasRead()+x.disks[2].wasRead() != 0 {
			t.Error("they were read")
		}
		x.keys("tab")
		x.has("New.")
		x.hasDots("chosen", "c.md")
		if got, _ := marks(x); got != nil {
			t.Errorf("%q is marked in what was never seen", got)
		}
		x.keys("shift+tab")
		x.pass(time.Minute)
		x.hasDots("left", "c.md")
		b.write("Newer.\n")
		x.pass(aSecond)
		x.hasDots("written once more", "b.md c.md")
	})
}

// TestUnreadComes has a file be there that was not.
func TestUnreadComes(t *testing.T) {
	t.Parallel()
	in(t, 100, 12, "First.\n", linking("b.md", "Second.\n", "c.md", "Third.\n"), func(x *world) {
		b, c := x.folder.files["/k/b.md"], x.folder.files["/k/c.md"]
		b.lose(errGone)
		x.do(x.m.openAll([]string{"/k/b.md", "/k/c.md"}))
		x.keys("j")
		c.write("At once.\n") // which is a change too
		x.pass(aSecond)
		x.hasDots("opened", "c.md")
		b.back()
		x.pass(aSecond)
		x.hasDots("it is there", "b.md c.md")
	})
}

// TestUnreadLeft chooses a document and leaves it before there is anything to see.
// It is as new as before.
func TestUnreadLeft(t *testing.T) {
	t.Parallel()
	in(t, 100, 12, "First.\n", beside("/k/b.md", "Second.\n"), func(x *world) {
		x.pass(aSecond)
		x.disks[1].write("New.\n")
		x.pass(aSecond)
		x.disks[1].waits(time.Minute)
		x.keys("tab")
		x.hasDots("on its way", "")
		x.pass(50 * time.Millisecond)
		x.keys("tab")
		x.hasDots("left", "b.md")
		x.pass(5 * time.Minute)
		x.hasDots("later", "b.md")
	})
}

// TestUnreadIsQuiet has nothing be drawn while nothing changes, and nobody look
// once there is nothing to look at.
func TestUnreadIsQuiet(t *testing.T) {
	t.Parallel()
	var many []string
	for i := range 100 {
		many = append(many, fmt.Sprintf("/k/%d.md", i), "Words.\n")
	}
	in(t, 100, 12, "First.\n", beside(many...), func(x *world) {
		x.pass(15 * time.Second)
		n := 0
		x.each = func(tea.Msg) { n++ }
		was := x.disks[80].asked()
		x.pass(10 * time.Second)
		if n != 0 {
			t.Errorf("%d messages came", n)
		}
		if n := x.disks[80].asked() - was; n < 15 || n > 25 {
			t.Errorf("it was looked at %d times in ten seconds", n)
		}
		x.disks[80].write("New.\n")
		x.pass(aSecond)
		x.hasDots("one of many", "79.md")
		gone := weak.Make(x.m.docs[7])
		x.do(x.m.closeMany())
		x.keys("j")
		x.pass(aSecond)
		was = x.disks[7].asked()
		x.pass(10 * time.Second)
		if x.disks[7].asked() != was || x.rounds() {
			t.Error("one that is closed is looked at")
		}
		for range 9 {
			runtime.GC()
		}
		if gone.Value() != nil {
			t.Error("one that is closed is kept")
		}
		runtime.KeepAlive(x.m)
	})
}

// TestUnreadOfThousands has few looks at each of very many files, and a mark come
// within one round all the same.
func TestUnreadOfThousands(t *testing.T) {
	t.Parallel()
	const n = 4000
	var many []string
	for i := range n {
		many = append(many, fmt.Sprintf("/k/%d.md", i), "Words.\n")
	}
	in(t, 100, 12, "First.\n", beside(many...), func(x *world) {
		x.pass(15 * time.Second)
		looks := func() (sum int) {
			for _, d := range x.disks[1:] {
				sum += d.asked()
			}
			return sum
		}
		was := looks()
		x.pass(time.Minute)
		if a := (looks() - was) / 60; a > 1100 || a < 900 {
			t.Errorf("%d looks a second", a)
		}
		for _, i := range []int{1, n / 2, n} {
			x.pass(1300 * time.Millisecond)
			x.disks[i].write("New.\n")
			x.pass(n*perLook + roundEvery + 100*time.Millisecond)
			if name := x.m.docs[i].src.Name.String(); !slices.Contains(strings.Fields(x.dots()), name) {
				t.Errorf("%s is not marked, but %q", name, x.dots())
			}
		}
	})
}

// TestUnreadOnSlowDisks opens and closes documents while a round takes minutes.
func TestUnreadOnSlowDisks(t *testing.T) {
	t.Parallel()
	var many []string
	for i := range 200 {
		many = append(many, fmt.Sprintf("/k/%d.md", i), "Words.\n")
	}
	in(t, 100, 12, "First.\n", all(beside(many...), among("new.md", "Words.\n", "newer.md", "Words.\n")), func(x *world) {
		for _, d := range x.disks[1:] {
			d.lag = 900 * time.Millisecond
		}
		opens := func(path string) {
			x.do(x.m.openAll([]string{path}))
			x.keys("j")
			x.pass(2 * time.Second)
			x.folder.files[path].write("New.\n")
		}
		looks := func() (n int) {
			for _, d := range x.disks[1:] {
				n += d.asked()
			}
			return n
		}
		x.pass(4 * time.Minute) // all were found once, and a round goes on
		quick := x.disks[1]
		quick.lag = 0
		quick.write("New.\n")
		x.pass(3*time.Minute + 5*time.Second) // a round, but not two
		x.hasDots("written in a round", "0.md")
		opens("/k/new.md")
		x.pass(7 * time.Minute)
		x.hasDots("opened in a round", "new.md 0.md")
		x.m.bulk = nil
		x.do(x.m.closeMany())
		x.keys("j")
		x.pass(time.Second)
		was := looks()
		opens("/k/newer.md")
		x.pass(3 * time.Second)
		x.hasDots("the others are closed", "newer.md")
		if n := looks(); n != was {
			t.Errorf("those that are closed were looked at %d times", n-was)
		}
	})
}

// TestUnreadWhileOthersAreWritten has a round come to its end though most files are
// another whenever they are looked at.
func TestUnreadWhileOthersAreWritten(t *testing.T) {
	t.Parallel()
	const n = 60
	var many []string
	for i := range n {
		many = append(many, fmt.Sprintf("/k/%d.md", i), "Words.\n")
	}
	in(t, 100, 12, "First.\n", beside(append(many, "/k/z.md", "Last.\n")...), func(x *world) {
		for _, d := range x.disks[1:] {
			d.lag = 900 * time.Millisecond
		}
		x.pass(2 * time.Minute)
		for _, d := range x.disks[1 : n+1] {
			d.writing(true)
		}
		x.disks[n+1].write("New.\n")
		x.pass(5 * time.Minute) // two rounds, each twice as long, and what is left of one
		x.hasDots("the last", "z.md")
	})
}

// TestUnreadOnDeadDisks has disks not answer: the others are looked at, and only
// few looks wait.
func TestUnreadOnDeadDisks(t *testing.T) {
	t.Parallel()
	var files []string
	for i := range 40 {
		files = append(files, fmt.Sprintf("/k/%d/a.md", i%4), "Words.\n", fmt.Sprintf("/k/%d/b.md", i), "Words.\n")
	}
	files = append(files, "/k/z.md", "Last.\n")
	in(t, 100, 12, "First.\n", beside(files...), func(x *world) {
		x.pass(aSecond)
		last := x.disks[len(x.disks)-1]
		dead := func(dirs int) {
			for i, d := range x.disks[1 : len(x.disks)-1] {
				if i%2 == 0 || i/2 < dirs {
					d.hangs(time.Minute)
				}
			}
		}
		dead(4)
		x.pass(20 * time.Second)
		if n := x.stuck(); n != 4 {
			t.Errorf("%d looks wait", n)
		}
		last.write("New.\n")
		x.pass(aSecond)
		x.hasDots("beside dead disks", "z.md")
		dead(40)
		x.pass(30 * time.Second)
		if n := x.stuck(); n != mostStuck {
			t.Errorf("%d looks wait", n)
		}
		x.disks[2].write("New.\n")
		x.pass(time.Minute)
		if n := x.stuck(); n != 0 {
			t.Errorf("%d looks still wait", n)
		}
		if got := strings.Fields(x.dots()); len(got) != 2 || !slices.Contains(got, "z.md") {
			t.Errorf("they answer again, and %q are marked", got)
		}
	})
}
