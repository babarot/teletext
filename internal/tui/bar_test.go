package tui

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// column is the last one of the rows of the text: what is there and its colors.
func column(x *world) (glyphs string, inks []color.Color) {
	g := x.m.geometry()
	for _, l := range x.m.screen().Lines[g.above : g.above+g.room] {
		r := l.Runs()[len(l.Runs())-1]
		s := []rune(r.Text.String())
		glyphs += string(s[len(s)-1])
		inks = append(inks, r.Ink)
	}
	return glyphs, inks
}

func barThere(x *world) bool {
	s, _ := column(x)
	return strings.Contains(s, "┃") && strings.Contains(s, "│") && !strings.Contains(s, " ")
}

func (x *world) mouse(kind string, row int) {
	x.t.Helper()
	at := x.m.w - 1
	switch kind {
	case "down":
		x.send(tea.MouseClickMsg{X: at, Y: row, Button: tea.MouseLeft})
	case "drag": // the hand need not stay in the column
		x.send(tea.MouseMotionMsg{X: at - 9, Y: row, Button: tea.MouseLeft})
	case "up":
		x.send(tea.MouseReleaseMsg{X: at - 9, Y: row, Button: tea.MouseLeft})
	}
	x.settle()
}

// TestBarSettings has the three of them.
func TestBarSettings(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		setting            string
		start, moved, late bool
	}{{"auto", false, true, false}, {"always", true, true, true}, {"never", false, false, false}} {
		in(t, 150, 44, sample(t, walkthrough), with(t, "scrollbar", tt.setting), func(x *world) {
			look := func(when string, want bool) {
				x.t.Helper()
				if barThere(x) != want {
					s, _ := column(x)
					t.Errorf("%s, %s: the column is %q", tt.setting, when, s)
				}
			}
			look("at the start", tt.start)
			x.keys("k") // there is nothing above
			look("after a key that moves nothing", tt.start)
			for _, k := range []string{"j", "space", "G", "g", "]"} {
				x.keys(k)
				look("after "+k, tt.moved)
				x.pass(2 * barTime)
				look("later", tt.late)
			}
			x.wheel(mouseDown, 0)
			look("after the wheel", tt.moved)
			x.pass(2 * barTime)
			// What moves the text without one asking for it does not show it
			x.resize(120, 30)
			x.keys("O", "<")
			x.sets("scrollbar = \"" + tt.setting + "\"\n[text]\nheadings = \"band\"\n")
			look("after other changes", tt.late)
			x.changes("New.\n\n" + sample(t, walkthrough))
			look("after a reload", tt.late)
		})
		// A document that fits has none
		in(t, 150, 44, "short\n", with(t, "scrollbar", tt.setting), func(x *world) {
			x.keys("j", "G")
			x.mouse("down", 20)
			if s, _ := column(x); strings.TrimSpace(s) != "" {
				t.Errorf("%s: the column is %q", tt.setting, s)
			}
		})
	}
}

// TestBarFades watches it go.
func TestBarFades(t *testing.T) {
	t.Parallel()
	for _, theme := range []string{"terminal", "github-dark"} {
		in(t, 150, 44, sample(t, walkthrough), with(t, "theme.dark", theme), func(x *world) {
			th := &x.m.theme
			ink := func() color.RGBA {
				s, inks := column(x)
				at := slices.Index([]rune(s), '┃')
				if at < 0 {
					return th.Back
				}
				return th.RGB(inks[at])
			}
			full := th.RGB(th.Thumb)
			x.keys("j")
			if x.pass(barTime + fadeStep - time.Millisecond); ink() != full {
				t.Errorf("before its time it is %v, not %v", ink(), full)
			}
			last := contrast(full, th.Back)
			for i := range fadeSteps - 1 {
				x.pass(fadeStep)
				if c := contrast(ink(), th.Back); c > last || c <= 1 {
					t.Errorf("step %d has a contrast of %v, after %v", i, c, last)
				} else {
					last = c
				}
			}
			x.pass(fadeStep)
			if s, _ := column(x); strings.TrimSpace(s) != "" {
				t.Errorf("the column is %q in the end", s)
			}
			// To move once more on its way out brings it back
			x.keys("j")
			x.pass(barTime + 5*fadeStep)
			if ink() == full || ink() == th.Back {
				t.Errorf("on its way it is %v", ink())
			}
			x.keys("j")
			if ink() != full {
				t.Errorf("after a key it is %v", ink())
			}
			if x.pass(barTime); ink() != full {
				t.Errorf("the time did not start anew: %v", ink())
			}
		})
	}
	// There is nothing to fade into when the background is not known
	in(t, 150, 44, sample(t, walkthrough), func(s setup) { s.world.back = nil }, func(x *world) {
		x.pass(time.Second)
		x.keys("j")
		_, was := column(x)
		if x.pass(barTime - time.Millisecond); !barThere(x) {
			t.Error("it is gone too early")
		}
		if _, now := column(x); !slices.Equal(was, now) {
			t.Errorf("it fades: %v", now)
		}
		if x.pass(time.Millisecond); barThere(x) {
			t.Error("it is still there")
		}
	})
}

// TestBarDrag pulls the thumb to both ends, and past them.
func TestBarDrag(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		setting string
		space   bool
	}{{"always", true}, {"always", false}, {"auto", true}} {
		in(t, 150, 44, sample(t, walkthrough), with(t, "scrollbar", tt.setting, "end_space", tt.space), func(x *world) {
			d, was := x.m.doc(), x.screen()
			x.mouse("down", 1)
			if d.top != 0 || !barThere(x) {
				t.Errorf("to take the thumb moves to %d:\n%s", d.top, x.screen())
			}
			before := 0
			for y := 2; y < 44; y++ {
				if x.mouse("drag", y); d.top < before {
					t.Errorf("down at %d it goes up from %d to %d", y, before, d.top)
				}
				before = d.top
			}
			if d.top != d.maxTop(x.m) {
				t.Errorf("at the bottom it is at %d of %d", d.top, d.maxTop(x.m))
			}
			x.mouse("drag", 400)
			if d.top != d.maxTop(x.m) {
				t.Errorf("past the bottom it is at %d", d.top)
			}
			// It does not go away in the hand
			if x.pass(time.Minute); !barThere(x) {
				t.Error("it is gone")
			}
			x.mouse("drag", -400)
			if d.top != 0 {
				t.Errorf("past the top it is at %d", d.top)
			}
			x.mouse("up", 0)
			if x.pass(barTime); !barThere(x) {
				t.Error("it is gone at once")
			}
			if x.pass(barTime); barThere(x) != (tt.setting == "always") {
				t.Error("the time does not start when it is let go")
			}
			x.mouse("drag", 30)
			if d.top != 0 || x.screen() != was {
				t.Errorf("it is moved without being held:\n%s", x.screen())
			}
		})
	}
}

// TestBarClick presses the column, whether or not the bar is seen.
func TestBarClick(t *testing.T) {
	t.Parallel()
	for _, setting := range []string{"auto", "always", "never"} {
		in(t, 150, 44, sample(t, walkthrough), with(t, "scrollbar", setting), func(x *world) {
			d := x.m.doc()
			x.mouse("down", 22)
			if setting == "never" {
				if d.top != 0 || x.m.bar.grip.Held() {
					t.Errorf("it is not there, and goes to %d", d.top)
				}
				return
			}
			if half := d.maxTop(x.m) / 2; d.top < half-10 || d.top > half+10 || !barThere(x) {
				t.Errorf("%s: the middle is %d of %d", setting, d.top, d.maxTop(x.m))
			}
			x.mouse("up", 22)
			was := d.top
			x.pass(time.Minute)
			// The thumb does not jump when it is taken by an end of it
			s, _ := column(x)
			x.mouse("down", 22)
			if d.top != was || !barThere(x) {
				t.Errorf("%s: pressed again it goes from %d to %d, %q", setting, was, d.top, s)
			}
			x.mouse("up", 22)
			x.mouse("down", 43)
			if d.top != d.maxTop(x.m) {
				t.Errorf("%s: the last row is %d of %d", setting, d.top, d.maxTop(x.m))
			}
			x.mouse("up", 43)
			x.mouse("down", 0) // above it, where there is no bar
			if d.top != d.maxTop(x.m) || x.m.bar.grip.Held() {
				t.Errorf("%s: above the bar it goes to %d", setting, d.top)
			}
			// Another button does nothing
			x.send(tea.MouseClickMsg{X: 149, Y: 5, Button: tea.MouseRight})
			if d.top != d.maxTop(x.m) || x.m.bar.grip.Held() {
				t.Errorf("%s: the other button goes to %d", setting, d.top)
			}
		})
	}
}

// TestBarWhile has the rows and the screen change while the thumb is held.
func TestBarWhile(t *testing.T) {
	t.Parallel()
	src := story(60)
	for name, change := range map[string]func(x *world){
		"shorter":  func(x *world) { x.changes(story(30)) },
		"longer":   func(x *world) { x.changes(story(90)) },
		"nothing":  func(x *world) { x.changes("") },
		"fits":     func(x *world) { x.resize(80, 400) },
		"narrow":   func(x *world) { x.resize(1, 20) },
		"no room":  func(x *world) { x.resize(80, 1) },
		"nowhere":  func(x *world) { x.resize(0, 0) },
		"folds":    func(x *world) { x.keys("O") },
		"never":    func(x *world) { x.sets("scrollbar = \"never\"\n") },
		"no space": func(x *world) { x.sets("end_space = false\n") },
	} {
		in(t, 80, 20, src, nil, func(x *world) {
			d := x.m.doc()
			x.mouse("down", 10)
			change(x)
			checkScreen(x)
			was := d.top
			x.mouse("drag", 11)
			if d.top != was {
				t.Errorf("%s: the text jumps from %d to %d", name, was, d.top)
			}
			for _, y := range []int{12, 5, 300, -300, 7} {
				x.mouse("drag", y)
				checkScreen(x)
			}
			x.mouse("drag", 1000)
			if d.bar(x.m).Shown() && name != "never" && d.top != d.maxTop(x.m) {
				t.Errorf("%s: the end is %d of %d", name, d.top, d.maxTop(x.m))
			}
			x.resize(80, 20)
			x.mouse("drag", 5)
			x.mouse("up", 5)
			if x.pass(time.Minute); x.m.bar.grip.Held() || x.m.bar.left != 0 {
				t.Errorf("%s: it does not go away", name)
			}
		})
	}
	// One that is let go out of sight, which no terminal tells of
	in(t, 80, 20, src, nil, func(x *world) {
		d := x.m.doc()
		x.mouse("down", 10)
		was := d.top
		x.send(tea.MouseMotionMsg{X: 3, Y: 3})
		x.mouse("drag", 15)
		if d.top != was || x.m.bar.grip.Held() {
			t.Errorf("it is still held, and goes from %d to %d", was, d.top)
		}
		// To take it and not to move it keeps what is read
		x.resize(50, 20)
		held := d.held
		x.mouse("down", x.m.geometry().above+slices.Index([]rune(func() string { x.m.bar.left = 1; s, _ := column(x); return s }()), '┃'))
		if d.held != held {
			t.Error("what was read is forgotten")
		}
	})
}
