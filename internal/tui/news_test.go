package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/release"
)

const (
	isOut     = "teletext v0.3.0 is out · ? w what's new"
	isUpdated = "Updated to v0.3.0 · 1 new setting · ? w what's new"
)

// out has a newer version be out.
func out(s setup) { s.world.rel.releasing(v(s.world.t, "v0.3.0")) }

// offline has one be out whose notes cannot be read, as nothing else can.
func offline(s setup) {
	out(s)
	r := s.world.rel
	r.kept.known, r.lookAt, r.down = r.kept.latest, time.Now(), true
}

func afterUpdate(s setup) {
	r := s.world.rel
	r.running = v(s.world.t, "v0.3.0")
	r.updated = release.Updated{To: r.running, Settings: []string{"scrollbar"}}
	s.options.Version = "v0.3.0"
}

func fromSource(s setup) {
	s.world.rel.running = release.Version{}
	s.options.Version = "a1b2c3d"
}

// TestWhatsNew goes from the list of keys to the release notes and back, in each
// state of the releases.
func TestWhatsNew(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name                string
		state               func(setup)
		tells               string
		keys, notes, hasNot []string
	}{
		{"latest", func(setup) {}, "", []string{"teletext v0.2.0"}, []string{"v0.2.0  2027-01-28  installed", "Add bookmarks #12"}, []string{"is out", "v0.3.0"}},
		{"out", out, isOut, []string{"v0.3.0 is out · update with Nix"}, []string{"v0.3.0  2027-02-14", "not installed · update with Nix"}, []string{"v0.4.0", "Reading the"}},
		{"offline", offline, isOut, []string{"v0.3.0 is out · update with Nix"}, []string{"Could not read the notes of v0.3.0. They are", "github.com/babarot/teletext/releases", "v0.2.0  2027-01-28  installed"}, []string{"not installed"}},
		{"updated", afterUpdate, isUpdated, []string{"teletext v0.3.0"}, []string{"New settings in v0.3.0", "scrollbar   , shows it", "v0.3.0  2027-02-14  installed"}, []string{"is out"}},
		{"source", fromSource, "", []string{"teletext a1b2c3d   built from source"}, []string{"This teletext was built from source", "v0.4.0  2027-03-20"}, []string{"installed", "is out"}},
	} {
		for _, w := range []int{48, 76, 150} {
			t.Run(fmt.Sprint(tt.name, w), func(t *testing.T) {
				in(t, w, 40, story(40), all(plain, tt.state), func(x *world) {
					x.hasNot("what's new")
					x.pass(time.Second)
					b := x.screen()
					switch {
					case tt.tells == "":
						x.hasNot("what's new")
					case w > 48:
						x.has(tt.tells)
					default:
						x.has(tt.tells[:40])
					}
					x.keys("?")
					x.has(tt.keys...)
					x.has("w what's new")
					frame := x.m.over.box.Rect(x.m.popupScreen())
					b += x.screen()
					x.pass(newsTime)
					x.keys("j", "j")
					was := x.screen()
					x.keys("w")
					x.settle()
					if got := x.m.over.box.Rect(x.m.popupScreen()); got != frame {
						t.Errorf("the frame moves from %v to %v", frame, got)
					}
					b += x.screen()
					x.has(tt.notes...)
					x.hasNot(tt.hasNot...)
					x.has("What's new", "o open on GitHub   Esc back to keys")
					x.keys("o")
					if len(x.browser.opened) != 1 || x.browser.opened[0] != "https://github.com/babarot/teletext/releases" {
						t.Errorf("opened %v", x.browser.opened)
					}
					x.has("Opened in the browser: https")
					x.pass(messageTime + time.Second)
					x.keys("esc")
					if x.screen() != was {
						t.Errorf("the keys are not as they were:\n%s\nwere\n%s", x.screen(), was)
					}
					x.keys("esc")
					if x.m.over != nil {
						t.Error("it does not close")
					}
					golden(t, fmt.Sprintf("news-%s-%d", tt.name, w), b)
				})
			})
		}
	}
}

// TestWhatsNewWays are the ways into the notes and out of them.
func TestWhatsNewWays(t *testing.T) {
	t.Parallel()
	kind := func(x *world) popupKind {
		if x.m.over == nil {
			return -1
		}
		return x.m.over.kind
	}
	for _, w := range []int{48, 150} {
		in(t, w, 40, story(40), all(plain, out), func(x *world) {
			x.keys("w")
			if kind(x) != -1 {
				t.Error("w does something in a document")
			}
			x.pass(time.Second)
			x.clickOn("teletext v0.3.0 is out")
			if kind(x) != whatsNewPopup {
				t.Fatalf("the news leads to %d", kind(x))
			}
			x.has("Esc close", "Follow links and go back #33")
			x.hasNot("is out")
			x.clickOn("Esc close")
			if kind(x) != -1 {
				t.Error("it does not close")
			}
			x.keys("?")
			x.clickOn("is out")
			x.has("Esc back to keys", "What's new")
			x.clickOn("Esc back")
			x.has("w what's new", "teletext v0.2.0")
			x.clickOn("w what's new")
			x.clickOn("#33")
			x.clickOn("o open on")
			if got := strings.Join(x.browser.opened, " "); got != "https://github.com/babarot/teletext/pull/33 https://github.com/babarot/teletext/releases" {
				t.Errorf("opened %s", got)
			}
			x.keys("q")
			if kind(x) != -1 || x.quit {
				t.Error("q does not close it, or quits")
			}
			x.keys(":")
			for _, k := range "what's new" {
				if k == ' ' {
					x.keys("space")
				} else {
					x.keys(string(k))
				}
			}
			x.keys("enter")
			if kind(x) != whatsNewPopup {
				t.Errorf("the command leads to %d", kind(x))
			}
			x.has("Esc close")
			top := x.m.doc().top
			for _, k := range []string{"?", "x", "enter", "tab", "P", ",", "O", "n", "w", "z"} {
				x.keys(k)
			}
			if kind(x) != whatsNewPopup || len(x.m.docs) != 1 || x.m.doc().top != top {
				t.Errorf("another key does something:\n%s", x.screen())
			}
			x.keys("G")
			x.has("filter by name")
			x.keys("g")
			x.has("v0.3.0  2027-02-14")
		})
	}
}

// TestWhatsNewSheet has a sheet stay as high as it was made, both ways.
func TestWhatsNewSheet(t *testing.T) {
	t.Parallel()
	in(t, 48, 40, story(40), out, func(x *world) {
		high := func() int { return x.m.over.box.Rect(x.m.popupScreen()).H }
		grow := func() { x.click(20, x.m.over.box.Rect(x.m.popupScreen()).Y) }
		x.keys("?")
		half := high()
		grow()
		full := high()
		x.keys("w")
		if full <= half || high() != full {
			t.Errorf("%d and %d rows, and then %d", half, full, high())
		}
		grow()
		x.keys("esc")
		if high() != half {
			t.Errorf("back it has %d rows, want %d", high(), half)
		}
	})
}

// TestNoNotes has none, and those of one version without the network.
func TestNoNotes(t *testing.T) {
	t.Parallel()
	in(t, 76, 30, story(40), func(s setup) { s.world.rel.running = v(t, "v0.0.1") }, func(x *world) {
		x.keys("?", "w")
		x.has("No release notes yet")
	})
}

// TestNotesFromTheVersion presses what tells the version, also when no other is out.
func TestNotesFromTheVersion(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(setup){"none is out": func(setup) {}, "one is out": out, "built from source": fromSource} {
		in(t, 76, 40, story(40), change, func(x *world) {
			x.pass(time.Second)
			x.keys("?")
			r := x.m.over.box.Rect(x.m.popupScreen())
			x.click(r.X+3, r.Y+2) // below the blank row at the top
			x.has("What's new", "v0.2.0  2027-01-28")
			if x.keys("esc"); x.m.over == nil || x.m.over.kind != keysPopup {
				t.Errorf("%s: it does not go back to the keys", name)
			}
		})
	}
}

// TestNotesComeLate reads on while those of a newer version are on their way.
func TestNotesComeLate(t *testing.T) {
	t.Parallel()
	for _, moved := range []bool{false, true} {
		in(t, 76, 24, story(40), out, func(x *world) {
			x.pass(time.Second)
			x.rel.mu.Lock()
			x.rel.lag = 5 * time.Second
			x.rel.mu.Unlock()
			x.keys("?", "w")
			x.has("Reading the notes of v0.3.0…", "v0.2.0  2027-01-28  installed")
			first := func() string { return x.lines()[x.m.over.box.Rect(x.m.popupScreen()).Y+1] }
			if moved {
				x.keys("j", "j", "j", "j")
			}
			was := first()
			x.pass(6 * time.Second)
			if moved && first() != was || !moved && !strings.Contains(first(), "v0.3.0  2027-02-14  not installed") {
				t.Errorf("moved %v: the first row is %q, was %q", moved, first(), was)
			}
			x.hasNot("Reading the")
			// They are read once
			x.keys("esc", "w", "esc", "esc", "?", "w")
			if x.rel.reads != 1 {
				t.Errorf("read %d times", x.rel.reads)
			}
		})
	}
}

// TestNotesAgain tries again when they are opened again, and not before.
func TestNotesAgain(t *testing.T) {
	t.Parallel()
	in(t, 76, 40, story(40), offline, func(x *world) {
		x.pass(time.Second)
		x.keys("?", "w")
		x.pass(time.Minute)
		x.has("Could not read the notes of v0.3.0")
		if x.rel.reads != 1 {
			t.Errorf("tried %d times", x.rel.reads)
		}
		x.rel.mu.Lock()
		x.rel.down = false
		x.rel.mu.Unlock()
		x.keys("esc", "w")
		x.has("v0.3.0  2027-02-14  not installed")
		x.hasNot("Could not")
	})
}

// TestNewsIsTold tells of each version once, for ten seconds.
func TestNewsIsTold(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, story(40), func(s setup) {
		afterUpdate(s)
		s.world.rel.releasing(v(t, "v0.4.0"))
	}, func(x *world) {
		x.pass(newsWait - time.Millisecond)
		if n := x.rel.asked(); n != 0 {
			t.Errorf("%d requests before the first screen was there for a while", n)
		}
		x.pass(newsTime - time.Second)
		x.has(isUpdated)
		if x.rel.tells() != 1 {
			t.Errorf("%d were told", x.rel.tells())
		}
		x.pass(2 * time.Second)
		x.hasNot("Updated to")
		x.has("teletext v0.4.0 is out")
		x.pass(newsTime)
		x.hasNot("is out", "what's new")
		x.pass(50 * time.Hour)
		x.hasNot("is out")
		if x.rel.tells() != 2 {
			t.Errorf("%d were told", x.rel.tells())
		}
	})
}

// TestNewsLater hears of a version that comes out while it runs for days, and of
// what another teletext found.
func TestNewsLater(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, story(40), nil, func(x *world) {
		x.pass(time.Minute)
		x.rel.releasing(v(t, "v0.3.0"))
		x.pass(22 * time.Hour)
		if x.rel.looks != 1 {
			t.Errorf("%d looks on the first day", x.rel.looks)
		}
		x.pass(3*time.Hour - 50*time.Minute)
		if x.rel.looks != 2 || x.rel.tells() != 1 {
			t.Errorf("%d looks and %d told on the second day", x.rel.looks, x.rel.tells())
		}
		x.kept(func(k *record) { k.latest, k.known = v(t, "v0.4.0"), v(t, "v0.4.0") })
		x.keys("?")
		x.has("v0.4.0 is out")
		x.keys("esc")
		x.has("teletext v0.4.0 is out")
	})
}

func (x *world) kept(change func(*record)) {
	x.rel.kept.mu.Lock()
	defer x.rel.kept.mu.Unlock()
	change(x.rel.kept)
}

// TestNewsWaits has it not come over anything else.
func TestNewsWaits(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		begins, ends func(x *world)
	}{
		"a popup":         {func(x *world) { x.keys("P") }, func(x *world) { x.keys("esc") }},
		"a search":        {func(x *world) { x.keys("/", "a") }, func(x *world) { x.keys("esc") }},
		"another message": {func(x *world) { x.keys(">") }, func(x *world) { x.pass(messageTime) }},
		"a warning":       {func(x *world) { x.sets("nonsense = 1\n") }, func(x *world) { x.keys("j") }},
		"a file that is gone": {func(x *world) { x.disk.lose(errors.New("gone")) },
			func(x *world) { x.pass(lostTime) }},
		"another window": {func(x *world) { x.send(tea.BlurMsg{}) }, func(x *world) { x.send(tea.FocusMsg{}) }},
		"an editor": {func(x *world) { x.m.editing.job = x.m.newJob() },
			func(x *world) { x.m.editing.job.end(); x.m.editing.job = nil; x.send(nil) }},
	} {
		for _, late := range []bool{false, true} {
			t.Run(fmt.Sprint(name, late), func(t *testing.T) {
				in(t, 100, 30, story(40), out, func(x *world) {
					if late { // it comes while the right to tell is asked for
						x.rel.slow = 4 * time.Second
						x.pass(500 * time.Millisecond)
					}
					tt.begins(x)
					if name == "a file that is gone" && !late {
						return // that is seen later than the news
					}
					if name == "another message" {
						x.pass(2 * time.Second)
						if late {
							x.pass(time.Second) // it is over when the right is there
							return
						}
					} else {
						x.pass(5 * time.Second)
					}
					x.hasNot("is out")
					if x.rel.tells() != 0 {
						t.Fatal("it was told")
					}
					if len(x.rel.kept.right) != 0 {
						t.Error("the right to tell is kept from the others")
					}
					tt.ends(x)
					x.pass(4500 * time.Millisecond)
					x.has(isOut)
					if x.rel.tells() != 1 {
						t.Errorf("%d were told", x.rel.tells())
					}
				})
			})
		}
	}
}

// TestNewsAndFocus tells it where one looks.
func TestNewsAndFocus(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, story(40), out, func(x *world) {
		x.send(tea.BlurMsg{})
		x.keys("j") // some terminals send the keys to several at once
		x.pass(time.Minute)
		other := &releases{running: x.rel.running, kept: x.rel.kept}
		c, err := other.ClaimNewer(x.m.ctx)
		if err != nil || c == nil || c.Told() != nil {
			t.Fatalf("the one that has the focus cannot tell it: %v", err)
		}
		x.send(tea.FocusMsg{})
		x.pass(time.Second)
		x.hasNot("is out")
		if x.rel.tells() != 1 {
			t.Errorf("%d were told", x.rel.tells())
		}
	})
	in(t, 100, 30, story(40), out, func(x *world) {
		x.pass(time.Second)
		x.send(tea.BlurMsg{}) // it does not begin again
		x.pass(newsTime)
		x.send(tea.FocusMsg{})
		x.pass(time.Second)
		x.hasNot("is out")
	})
}

// TestNewsAndLinks has news wait for a link that is on its way: what comes of that
// would take its place before anyone could read it.
func TestNewsAndLinks(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "[w](https://example.com)", out, func(x *world) {
		x.browser.slow = 3 * time.Second
		x.keys("n", "enter")
		x.pass(2 * time.Second)
		if x.rel.tells() != 0 {
			t.Error("it was told")
		}
		x.pass(2 * time.Second)
		x.has("Opened in the browser")
		x.pass(messageTime)
		x.has(isOut)
	})
	in(t, 100, 20, "[w](b.md)", all(linking(), out), func(x *world) {
		x.m.following.job = x.m.newJob()
		x.pass(5 * time.Second)
		if x.rel.tells() != 0 {
			t.Error("it was told while a file is looked for")
		}
		x.m.stopFollowing()
		x.send(nil)
		x.pass(time.Second)
		x.has(isOut)
	})
}

// TestNotesNotOpened tells over the notes that there is no browser, until the next
// key.
func TestNotesNotOpened(t *testing.T) {
	t.Parallel()
	for _, w := range []int{48, 100} {
		in(t, w, 40, story(40), out, func(x *world) {
			x.browser.wrong = errors.New("no display")
			x.pass(time.Second)
			x.keys("?", "w", "o")
			x.pass(time.Minute)
			x.has("Cannot open the browser: no display", "What's new")
			x.keys("j")
			x.hasNot("Cannot open")
		})
	}
}

// TestUpdateLater has the news of an update that nobody had the right to tell be
// tried again after the list of keys was opened.
func TestUpdateLater(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, story(40), afterUpdate, func(x *world) {
		x.breaks(errors.New("no"))
		x.pass(time.Minute)
		x.hasNot("Updated to")
		x.breaks(nil)
		x.pass(time.Minute)
		x.hasNot("Updated to")
		x.keys("?", "esc")
		x.pass(time.Second)
		x.has(isUpdated)
	})
}

func (x *world) breaks(err error) {
	x.rel.mu.Lock()
	defer x.rel.mu.Unlock()
	x.rel.broken = err
}

// TestNewsChanges presses the news of an update, and lets go of that of a version
// that is out.
func TestNewsChanges(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, story(40), func(s setup) {
		afterUpdate(s)
		s.world.rel.releasing(v(t, "v0.4.0"))
	}, func(x *world) {
		at := func() (x0, y int) {
			for _, p := range x.m.screen().Places {
				if _, ok := p.Target.(messagePlace); ok {
					return p.X, p.Y
				}
			}
			x.t.Fatal("there is none")
			return 0, 0
		}
		x.pass(time.Second)
		x.has(isUpdated)
		cx, cy := at()
		x.send(tea.MouseClickMsg{X: cx, Y: cy, Button: tea.MouseLeft})
		x.pass(newsTime)
		x.has("teletext v0.4.0 is out")
		x.send(tea.MouseReleaseMsg{X: cx, Y: cy, Button: tea.MouseLeft})
		if x.m.over != nil {
			t.Error("it opens the notes")
		}
		x.has("teletext v0.4.0 is out")
		x.click(at())
		x.has("What's new")
	})
}

// TestNotesTurnedOff has the notes of a newer version be gone with the setting,
// on the very next screen.
func TestNotesTurnedOff(t *testing.T) {
	t.Parallel()
	in(t, 100, 40, story(40), out, func(x *world) {
		x.pass(time.Second)
		x.keys("?", "w")
		x.has("v0.3.0  2027-02-14  not installed")
		n := x.m.over.box.Popup().(*whatsNew) //nolint:errcheck // it was just opened
		was := &n.rows[0]
		x.send(nil)
		x.send(tea.MouseMotionMsg{X: 3, Y: 3})
		if &n.rows[0] != was {
			x.t.Error("the rows are made again without a reason")
		}
		x.m.settings.Release.Check = false
		x.m.Update(nil)
		for _, l := range x.m.screen().Lines {
			if strings.Contains(l.Plain(), "v0.3.0") {
				x.t.Errorf("still there: %s", l.Plain())
			}
		}
	})
}

// TestNoCheck uses no network while release.check is off, in whatever way that is.
func TestNoCheck(t *testing.T) {
	t.Parallel()
	known := func(s setup) {
		out(s)
		s.world.rel.kept.known = s.world.rel.kept.latest
	}
	problem := func(src string) func(setup) {
		return func(s setup) {
			known(s)
			f := config.Parse([]byte(src))
			s.options.Live, s.options.Problems = config.NewLive(f.Settings), f.Problems
		}
	}
	for name, change := range map[string]func(setup){
		"off":                  problem("[release]\ncheck = false\n"),
		"a mistake":            problem("[release]\ncheck = \"flase\"\n"),
		"another table":        problem("release = false\n"),
		"another name":         problem("[release]\nchek = false\n"),
		"another table's name": problem("[relese]\ncheck = false\n"),
		"no TOML at all":       problem("[release\ncheck = false\n"),
	} {
		t.Run(name, func(t *testing.T) {
			in(t, 100, 40, story(40), change, func(x *world) {
				x.pass(50 * time.Hour)
				x.keys("?")
				x.hasNot("is out")
				x.keys("w")
				x.has("v0.2.0  2027-01-28  installed")
				x.hasNot("v0.3.0")
				x.pass(time.Minute)
				if n := x.rel.asked(); n != 0 || x.rel.tells() != 0 {
					t.Errorf("%d requests, %d told", n, x.rel.tells())
				}
				// Once it is on it looks at once
				x.sets("[release]\ncheck = true\n")
				x.pass(time.Second)
				x.has("v0.3.0  2027-02-14  not installed")
			})
		})
	}
	// What came with an update needs no network
	in(t, 100, 30, story(40), all(afterUpdate, with(t, "release.check", false)), func(x *world) {
		x.pass(time.Second)
		x.has(isUpdated)
		if n := x.rel.asked(); n != 0 {
			t.Errorf("%d requests", n)
		}
	})
}

// TestCheckTurnedOff stops what is on its way.
func TestCheckTurnedOff(t *testing.T) {
	t.Parallel()
	off := func(x *world) { x.sets("[release]\ncheck = false\n") }
	in(t, 100, 40, story(40), func(s setup) {
		out(s)
		s.world.rel.lag = 2 * time.Second
	}, func(x *world) {
		x.pass(time.Second)
		off(x)
		x.pass(5 * time.Second)
		if x.rel.stops != 1 {
			t.Errorf("%d looks were stopped", x.rel.stops)
		}
		x.hasNot("is out")
	})
	in(t, 100, 40, story(40), out, func(x *world) {
		x.pass(time.Second)
		x.has(isOut)
		off(x)
		x.hasNot("is out")
	})
	in(t, 100, 40, story(40), out, func(x *world) {
		x.pass(time.Second)
		x.rel.mu.Lock()
		x.rel.lag = 2 * time.Second
		x.rel.mu.Unlock()
		x.keys("?", "w")
		x.has("Reading the notes")
		off(x)
		x.hasNot("Reading the notes", "v0.3.0")
		x.pass(5 * time.Second)
		if x.hasNot("v0.3.0"); x.rel.stops != 1 {
			t.Errorf("%d reads were stopped", x.rel.stops)
		}
	})
	// Someone else turns it off while a save goes on: it is not in use before the
	// end of that, and is heard all the same
	in(t, 100, 40, story(40), func(s setup) {
		out(s)
		s.world.rel.lag = 3 * time.Second
	}, func(x *world) {
		x.conf.waits(8 * time.Second)
		x.keys(">")
		x.do(x.m.save())
		x.settle()
		if x.m.saving == nil {
			t.Fatal("nothing is being saved")
		}
		x.pass(time.Second)
		off(x)
		x.pass(5 * time.Second)
		if x.rel.stops != 1 {
			t.Errorf("%d looks were stopped", x.rel.stops)
		}
	})
}

// TestNewsAtTheEnd waits until it is written down that something was told.
func TestNewsAtTheEnd(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		takes, want time.Duration
		signal      bool
		told        int
	}{{time.Second, time.Second, false, 1}, {time.Hour, release.Patience, false, 0}, {time.Hour, 2 * time.Second, true, 0}} {
		synctest.Test(t, func(t *testing.T) {
			ctx, end := context.WithCancel(t.Context())
			defer end()
			rel := newReleases(t)
			rel.kept.known, rel.kept.telling = v(t, "v0.3.0"), tt.takes
			m := &model{ctx: ctx}
			c, err := rel.ClaimNewer(ctx)
			if err != nil || c == nil {
				t.Fatal(err)
			}
			m.news.telling = &telling{claim: c, out: true, done: make(chan struct{})}
			if tt.signal {
				time.AfterFunc(tt.want, end)
			}
			began := time.Now()
			m.finishTelling()
			if took := time.Since(began); took != tt.want || rel.tells() != tt.told {
				t.Errorf("%+v: it took %v, and %d were told", tt, took, rel.tells())
			}
			time.Sleep(2 * time.Hour)
		})
	}
}

// TestNewsKeys has the message tell the key that opens the list, if there is one.
func TestNewsKeys(t *testing.T) {
	t.Parallel()
	for conf, want := range map[string]string{
		"[keys]\nkeys = \"f1\"\n": "is out · F1 w what's new",
		"[keys]\nkeys = []\n":     "is out · what's new",
	} {
		in(t, 100, 30, story(40), out, func(x *world) {
			x.sets(conf)
			x.pass(time.Second)
			x.has(want)
		})
	}
}
