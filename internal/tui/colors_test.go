package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/tui/theme"
)

// both is a document with all that has a color.
func both(t *testing.T) string {
	return sample(t, blocks) + "\n> [!NOTE]\n> A note.\n\n> [!CAUTION]\n> Do not.\n\n```go\nfunc a() {\n\treturn\n}\n```\n\n```diff\n+a\n-b\n```\n"
}

// wearing has the terminal begin with some colors.
func wearing(g ground, more func(setup)) func(setup) {
	return func(s setup) {
		s.world.wears(g)
		if more != nil {
			more(s)
		}
	}
}

// TestLightAndDark turns the terminal light and dark again. Every cell has to be
// as on a terminal that was so from the start.
func TestLightAndDark(t *testing.T) {
	t.Parallel()
	src := both(t)
	try := func(t *testing.T, settings ...any) {
		t.Helper()
		settings = append(settings, "details.start", "open", "front_matter", "shown")
		var from [2]string
		for i, g := range []ground{night, day} {
			in(t, 90, 250, src, wearing(g, with(t, settings...)), func(x *world) {
				x.pass(time.Second)
				from[i] = x.styles()
			})
		}
		if from[0] == from[1] {
			t.Errorf("%v: light and dark look the same", settings)
		}
		in(t, 90, 250, src, wearing(night, with(t, settings...)), func(x *world) {
			x.lag = func() time.Duration { return 50 * time.Millisecond }
			x.pass(time.Second)
			for i, g := range []ground{day, night} {
				x.wears(g)
				x.tells(g.dark)
				for range 49 { // until all is known
					if x.pass(time.Millisecond); x.styles() != from[i] {
						x.t.Fatalf("%v: some of the screen changed before the answer", settings)
					}
				}
				if x.pass(time.Millisecond); x.styles() != from[1-i] {
					x.t.Fatalf("%v: with dark %v the screen is not that of such a terminal:\n%s", settings, g.dark, x.screen())
				}
				x.pass(time.Minute)
				if x.styles() != from[1-i] {
					x.t.Errorf("%v: it did not stay so", settings)
				}
			}
		})
	}
	for i, light := range theme.LightNames() {
		t.Run(light, func(t *testing.T) {
			dark := theme.DarkNames()
			try(t, "theme.dark", dark[i%len(dark)], "theme.light", light)
		})
	}
	for _, dark := range theme.DarkNames() {
		t.Run(dark, func(t *testing.T) { try(t, "theme.dark", dark, "theme.light", "github-light") })
	}
	for _, frame := range []string{"bar", "fill", "box", "none"} {
		for _, headings := range []string{"underline", "band", "hashes", "plain"} {
			t.Run(frame+" "+headings, func(t *testing.T) { try(t, "code.frame", frame, "text.headings", headings) })
		}
	}
}

// TestFollowing has the mode of the settings say whether the theme follows.
func TestFollowing(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ mode, onNight, onDay string }{
		{"auto", "github-dark", "github-light"}, {"dark", "github-dark", "github-dark"}, {"light", "github-light", "github-light"},
	} {
		in(t, 70, 16, "text\n", wearing(night, with(t, "theme.mode", tt.mode, "theme.dark", "github-dark", "theme.light", "github-light")), func(x *world) {
			for _, g := range []ground{day, night, day} {
				want := map[bool]string{true: tt.onNight, false: tt.onDay}[g.dark]
				x.wears(g)
				x.tells(g.dark)
				if x.pass(time.Second); x.m.theme.Name != want {
					t.Errorf("mode %s, dark %v: the theme is %s, want %s", tt.mode, g.dark, x.m.theme.Name, want)
				}
			}
		})
	}
	// The colors of the terminal are mixed anew also when the side is fixed:
	// they are those of the terminal
	in(t, 70, 16, "text\n", wearing(night, with(t, "theme.mode", "dark")), func(x *world) {
		x.wears(day)
		x.tells(false)
		if x.pass(time.Second); x.m.theme.Name != "terminal" || x.m.theme.Back != day.back {
			t.Errorf("%s is mixed with %v", x.m.theme.Name, x.m.theme.Back)
		}
	})
}

// TestFocus asks for the colors again when the window has the focus back, for a
// terminal that does not tell of a change.
func TestFocus(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, both(t), wearing(night, nil), func(x *world) {
		if !x.m.View().ReportFocus {
			t.Error("the terminal is not asked to tell of the focus")
		}
		x.pass(time.Second)
		dark, rows, asked := x.styles(), x.m.doc().rows, x.asked.Load()
		x.wears(day)
		x.send(tea.BlurMsg{})
		x.pass(time.Second)
		if x.styles() != dark || x.asked.Load() != asked {
			t.Error("it asked without the focus")
		}
		x.send(tea.FocusMsg{})
		if x.pass(time.Second); x.styles() == dark || x.m.theme.Dark {
			t.Error("the screen is still dark")
		}
		if c := x.m.terminal.known.ANSI; c[4] == nil || c[8] != nil {
			t.Errorf("it goes by colors that were not told now: %v", c)
		}
		// Nothing moves or is made again when the colors are the same
		light := x.styles()
		x.lag = func() time.Duration { return 30 * time.Millisecond }
		for range 5 {
			x.send(tea.FocusMsg{})
			for range 40 {
				if x.pass(time.Millisecond); x.styles() != light {
					x.t.Fatalf("the screen flickers:\n%s", x.screen())
				}
			}
		}
		if x.m.doc().rows != rows || x.m.doc().laying != nil {
			t.Error("the rows were made again")
		}
		if n := x.asked.Load(); n != asked+6 {
			t.Errorf("it asked %d times", n-asked)
		}
	})
}

// TestTurnsMeanwhile has the terminal turn again while its answers are on their
// way: those are of both, and none of them is used.
func TestTurnsMeanwhile(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, both(t), wearing(night, nil), func(x *world) {
		x.pass(time.Second)
		dark := x.styles()
		x.lag = func() time.Duration { return 50 * time.Millisecond }
		x.wears(day)
		x.tells(false)
		x.pass(20 * time.Millisecond)
		x.wears(night)
		x.tells(true)
		x.send(tea.FocusMsg{})
		for range 300 {
			if x.pass(time.Millisecond); x.styles() != dark {
				x.t.Fatal("the screen was light for a moment")
			}
		}
		if x.m.terminal.known.Background != night.back {
			t.Errorf("the background is %v", x.m.terminal.known.Background)
		}
	})
}

// TestTellsTooEarly has the terminal tell of the change before it has the new
// colors.
func TestTellsTooEarly(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, both(t), wearing(night, nil), func(x *world) {
		x.pass(time.Second)
		asked := x.asked.Load()
		x.tells(false)
		x.pass(100 * time.Millisecond)
		x.wears(day)
		if x.pass(150 * time.Millisecond); x.m.theme.Dark {
			t.Error("the screen is still dark")
		}
		if n := x.asked.Load() - asked; n != 2 {
			t.Errorf("it asked %d times", n)
		}
		// One whose colors do not go with what it says is not asked for ever
		x.tells(true)
		x.pass(time.Hour)
		if n := x.asked.Load() - asked; n != 4 || x.m.theme.Dark {
			t.Errorf("it asked %d times, and is dark: %v", n, x.m.theme.Dark)
		}
	})
}

// TestTellsTooEarlyAndFocus has the window get the focus between the two times it
// asks then, and the terminal answer that with the old colors.
func TestTellsTooEarlyAndFocus(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, both(t), wearing(night, nil), func(x *world) {
		x.pass(time.Second)
		x.tells(false)
		x.pass(190 * time.Millisecond)
		x.lag = func() time.Duration { return 50 * time.Millisecond }
		x.send(tea.FocusMsg{})
		x.pass(5 * time.Millisecond)
		x.wears(day)
		if x.pass(time.Second); x.m.theme.Dark {
			t.Error("the screen is still dark")
		}
	})
}

// TestTellsOnly has a terminal that says whether it is dark, and nothing of its
// colors.
func TestTellsOnly(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, both(t), func(s setup) {
		s.world.back = nil
		trying(s.world.t, s.options.Live, "theme.light", "github-light")
	}, func(x *world) {
		x.pass(5 * time.Second)
		if !x.m.theme.Dark {
			t.Error("without an answer it is not dark")
		}
		for _, dark := range []bool{false, true, false} {
			was := x.m.theme.Dark
			x.tells(dark)
			if x.pass(999 * time.Millisecond); x.m.theme.Dark != was {
				t.Error("it did not wait for the colors")
			}
			if x.pass(time.Millisecond); x.m.theme.Dark != dark {
				t.Errorf("dark is %v, and the terminal says %v", x.m.theme.Dark, dark)
			}
			if strings.TrimSpace(x.screen()) == "" {
				t.Error("nothing is drawn")
			}
		}
		// Without an answer the focus changes nothing
		x.send(tea.FocusMsg{})
		if x.pass(time.Minute); x.m.theme.Dark {
			t.Error("it is dark")
		}
	})
}

// TestListen stops the terminal from telling, and has it tell again.
func TestListen(t *testing.T) {
	t.Parallel()
	in(t, 70, 16, "a\n", wearing(night, nil), func(x *world) {
		do := func(cmd tea.Cmd) {
			x.do(cmd)
			x.pass(time.Second)
		}
		if !x.listens.Load() {
			t.Error("the terminal was not asked to tell")
		}
		if do(tea.Raw(stopListening)); x.listens.Load() {
			t.Error("it still tells")
		}
		x.wears(day)
		x.tells(false)
		if x.pass(time.Second); !x.m.theme.Dark {
			t.Error("it heard of the change")
		}
		if do(tea.Batch(x.m.listen(), x.m.ask())); !x.listens.Load() || x.m.theme.Dark {
			t.Error("it did not ask again")
		}
	})
}

// TestTurnsAnytime turns the terminal at each moment of what else goes on.
func TestTurnsAnytime(t *testing.T) {
	t.Parallel()
	src := story(40)
	for at := range 30 {
		in(t, 70, 16, src, wearing(night, with(t, "theme.light", "github-light", "theme.dark", "nord")), func(x *world) {
			x.layout = func() time.Duration { return 70 * time.Millisecond }
			for !strings.Contains(x.row(0), "Paragraph 9.") {
				x.keys("j")
			}
			x.disk.write(fmt.Sprintf("New.\n\n%s", src))
			x.pass(900 * time.Millisecond)
			x.send(tea.WindowSizeMsg{Width: 60, Height: 16})
			x.pass(time.Duration(at*10) * time.Millisecond)
			x.wears(day)
			x.tells(false)
			x.pass(5 * time.Second)
			if x.m.theme.Name != "github-light" || !strings.Contains(x.row(0), "Paragraph 9.") {
				t.Errorf("at %d: %s:\n%s", at, x.m.theme.Name, x.screen())
			}
			if x.m.doc().plan != x.m.plan() {
				t.Error("the rows are of another theme")
			}
		})
	}
}
