package tui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io/fs"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
)

const (
	mouseDown = tea.MouseWheelDown
	mouseUp   = tea.MouseWheelUp
)

func failing(err error) func(context.Context) (string, files.Stamp, error) {
	return func(context.Context) (string, files.Stamp, error) { return "", files.Stamp{}, err }
}

// TestSideways moves code that is not wrapped.
func TestSideways(t *testing.T) {
	t.Parallel()
	src := "# a\n\nsome text\n\n```sh\nkelp web.log --since 13:00 --until 14:00 --where 'took > 1s' --sort took --format table\nshort 日本語の長い行も、右の端で切れて、横に動かすと読めるようになるので、途中の文字が消えることはありません\n```\n"
	in(t, 76, 20, src, with(t, "code.wrap", false), func(x *world) {
		x.has("›", "kelp web.log")
		x.hasNot("--format table")
		start, seen, ended := x.screen(), false, 0
		for i := range 40 {
			x.keys("l")
			checkScreen(x)
			seen = seen || strings.Contains(x.screen(), "--format table")
			if strings.Contains(x.screen(), "End of the code") {
				ended = i
				break
			}
		}
		if !seen || ended < 2 {
			t.Errorf("the end was seen: %v, after %d steps:\n%s", seen, ended, x.screen())
		}
		x.has("some text", "‹")
		x.pass(messageTime)
		for range ended {
			x.keys("left")
		}
		if got := x.screen(); got != start {
			t.Errorf("back at the start it is\n%s", got)
		}
		x.keys("h")
		x.hasNot("End of the code")
		// The wheel does the same
		x.wheel(tea.MouseWheelRight, 0)
		x.hasNot("kelp web.log")
		x.wheel(tea.MouseWheelUp, tea.ModShift)
		x.has("kelp web.log")
		// It is not lost to another width
		x.keys("l", "l")
		x.resize(70, 20)
		x.hasNot("kelp web.log")
		x.keys("h") // one step of the two
		x.hasNot("kelp web.log")
	})
	in(t, 76, 20, src, nil, func(x *world) {
		x.wheel(tea.MouseWheelRight, 0)
		x.hasNot("Code is wrapped")
		x.keys("l")
		x.has("Code is wrapped (code.wrap)")
	})
}

// TestSixteen has the terminal tell its 16 colors, and some things that are none.
func TestSixteen(t *testing.T) {
	t.Parallel()
	in(t, 80, 20, "a\n", func(s setup) {
		s.world.sixteen = [16]string{1: "rgb:ff/00/00", 4: "rgb:1212/3434/5656", 15: "nonsense"}
	}, func(x *world) {
		if got := x.m.theme.RGB(ansi.Blue); got != (color.RGBA{0x12, 0x34, 0x56, 0xff}) {
			t.Errorf("blue is %v", got)
		}
		if got := x.m.terminal.known.ANSI; got[1] == nil || got[2] != nil || got[15] != nil {
			t.Errorf("the colors are %v", got)
		}
		for _, s := range []string{"\x1b]4;16;rgb:00/00/00\x07", "\x1b]4;-1;rgb:00/00/00\x07", "\x1b]4;;\x07", "\x1b]4;", "\x1b]52;c;aa\x07", ""} {
			x.send(uv.UnknownOscEvent(s))
		}
	})
}

func TestFreshStart(t *testing.T) {
	t.Parallel()
	in(t, 100, 20, "a\n\n---\n\nb\n", shown, func(x *world) {
		if n := x.m.theme.Name; n != "terminal" {
			t.Errorf("the theme is %s", n)
		}
		if c := x.m.live.Unsaved(); len(c) > 0 {
			t.Errorf("%v is not saved", c)
		}
		lines := x.lines()
		if strings.TrimSpace(x.tabRow()) != "a.md" || strings.Trim(lines[1]+lines[19], "▔ ") != "" {
			t.Errorf("something is said:\n%s", x.screen())
		}
		x.has(strings.Repeat("─", 92))
		if g := grounds(x); len(g) != 3 || g[0] != nil || g[2] != ansi.Blue { // and the button and the chosen tab
			t.Errorf("the screen is filled with %v", g)
		}
	})
}

// TestTerminalColors has the text follow the colors of the terminal, and a theme
// take their place.
func TestTerminalColors(t *testing.T) {
	t.Parallel()
	src := "```go\nfunc a\n```\n"
	solarized := color.RGBA{0x00, 0x2b, 0x36, 0xff}
	in(t, 80, 20, src, with(t, "code.frame", "fill"), func(x *world) {
		before := x.m.theme.CodeBlock.Ground
		x.send(tea.ForegroundColorMsg{Color: color.RGBA{0x93, 0xa1, 0xa1, 0xff}})
		if x.m.theme.CodeBlock.Ground != before {
			t.Error("half of the answers were used")
		}
		x.send(tea.BackgroundColorMsg{Color: solarized})
		if x.m.theme.CodeBlock.Ground == before || x.m.theme.Back != solarized {
			t.Error("the ground of code is as before")
		}
		if g := grounds(x); g[0] != nil {
			t.Errorf("the screen is filled with %v", g[0])
		}
		x.sets("[theme]\ndark = \"github-dark\"\n")
		if g := grounds(x); g[0] != color.Color(color.RGBA{0x0d, 0x11, 0x17, 0xff}) {
			t.Errorf("the screen is filled with %v", g[0])
		}
	})
}

// TestAnswers has the first screen wait for the colors, but not for long, and a
// late answer move nothing.
func TestAnswers(t *testing.T) {
	t.Parallel()
	src := sample(t, walkthrough)
	blank := func(x *world) bool { return strings.TrimSpace(x.screen()) == "" }
	begin(t, 80, 20, src, func(s setup) { s.world.lag = func() time.Duration { return 30 * time.Millisecond } }, func(x *world) {
		if x.pass(29 * time.Millisecond); !blank(x) {
			t.Errorf("it did not wait:\n%s", x.screen())
		}
		if x.pass(time.Millisecond); blank(x) {
			t.Error("the answer is there, and nothing is drawn")
		}
	})
	begin(t, 80, 20, src, func(s setup) { s.world.back = nil }, func(x *world) {
		if x.pass(99 * time.Millisecond); !blank(x) {
			t.Error("it did not wait")
		}
		if x.pass(time.Millisecond); blank(x) {
			t.Error("it still waits")
		}
	})
	begin(t, 80, 20, src, func(s setup) {
		s.world.back = color.RGBA{0xff, 0xff, 0xff, 0xff}
		s.world.lag = func() time.Duration { return time.Second }
		trying(s.world.t, s.options.Live, "theme.dark", "nord")
		trying(s.world.t, s.options.Live, "theme.light", "gruvbox-light")
	}, func(x *world) {
		x.pass(500 * time.Millisecond)
		x.keys("space", "j")
		was, top, dark := x.screen(), x.m.doc().top, x.m.theme.Name
		x.pass(time.Second)
		if dark != "nord" || x.m.theme.Name != "gruvbox-light" {
			t.Errorf("the theme was %s and is %s", dark, x.m.theme.Name)
		}
		if x.screen() != was || x.m.doc().top != top {
			t.Errorf("the late answer moved the text:\n%s", x.screen())
		}
	})
	// Also when the other theme has rows of its own
	begin(t, 80, 20, src, func(s setup) {
		s.world.back = color.RGBA{0xff, 0xff, 0xff, 0xff}
		s.world.lag = func() time.Duration { return time.Second }
		trying(s.world.t, s.options.Live, "theme.light", "github-light")
	}, func(x *world) {
		x.pass(500 * time.Millisecond)
		x.keys("space", "space")
		key, off := first(x)
		x.pass(time.Second)
		if x.m.theme.Name != "github-light" || !reads(x, key, off) {
			t.Errorf("with %s the text moved:\n%s", x.m.theme.Name, x.screen())
		}
	})
}

func TestLoading(t *testing.T) {
	t.Parallel()
	slow := func(s setup) {
		read := s.options.Sources[0].Read
		s.options.Sources[0].Read = func(ctx context.Context) (string, files.Stamp, error) {
			time.Sleep(time.Second)
			return read(ctx)
		}
	}
	begin(t, 80, 20, "words\n", slow, func(x *world) {
		x.pass(patience - time.Millisecond)
		x.hasNot("Loading")
		x.pass(time.Millisecond)
		x.has("Loading…")
		x.keys("j", "O", "l", "]", "G", "<") // there is nothing to do it to yet
		x.resize(60, 10)
		x.pass(time.Second)
		x.has("words")
		x.hasNot("Loading")
	})
}

// TestReadOnce has a document that can be read once only, as one from a pipe, be
// there though the screen changes meanwhile.
func TestReadOnce(t *testing.T) {
	t.Parallel()
	begin(t, 80, 20, "", func(s setup) {
		reads := 0
		s.options.Sources[0].Look = nil
		s.options.Sources[0].Read = func(context.Context) (string, files.Stamp, error) {
			if reads++; reads > 1 {
				return "", files.Stamp{}, errors.New("read again")
			}
			time.Sleep(time.Second)
			return "from a pipe\n", files.Stamp{}, nil
		}
	}, func(x *world) {
		for w := range 10 {
			x.pass(150 * time.Millisecond)
			x.resize(60+w, 20)
		}
		x.has("from a pipe")
	})
}

func TestCannotRead(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		err  error
		want string
	}{
		{&fs.PathError{Op: "open", Path: "/x/a.md", Err: fs.ErrNotExist}, "File not found: a.md\n"},
		{&fs.PathError{Op: "open", Path: "/x/a.md", Err: fs.ErrPermission}, "Cannot read a.md: permission denied\n"},
		{errors.New("larger than 64 MB"), "Cannot read a.md: larger than 64 MB\n"},
	} {
		in(t, 80, 10, "", func(s setup) { s.options.Sources[0].Read = failing(tt.err) }, func(x *world) {
			x.has(tt.want)
			x.keys("j", "O", "l", "G", "<")
			x.has(tt.want)
			if strings.Contains(x.log.String(), "/x/") {
				t.Logf("the log has the path: %s", x.log.String())
			}
		})
	}
}

func TestMessages(t *testing.T) {
	t.Parallel()
	in(t, 80, 10, "words\n", nil, func(x *world) {
		last := func() string { return strings.TrimSpace(x.lines()[9]) }
		x.keys("<")
		if last() != "Text width: 80" {
			t.Errorf("it says %q", last())
		}
		x.pass(2 * time.Second)
		x.keys("<") // the time starts anew
		x.pass(2 * time.Second)
		if last() != "Text width: 60" {
			t.Errorf("it says %q", last())
		}
		if x.pass(time.Second); last() != "" {
			t.Errorf("after its time it says %q", last())
		}
		// What is wrong stays, and a result does not hide it
		x.sets("[text]\nwidth = 1\nalign = 2\n")
		const wrong = "config.toml has 2 mistakes (teletext config check lists them)"
		x.do(x.m.say(text.Const("a result")))
		if last() != wrong {
			t.Errorf("it says %q", last())
		}
		if x.pass(time.Hour); last() != wrong {
			t.Errorf("it says %q", last())
		}
		x.sets("[text]\nwidth = 1\n")
		if last() != "config.toml has 1 mistake (teletext config check lists them)" {
			t.Errorf("it says %q", last())
		}
		if x.sets(""); last() != "" {
			t.Errorf("without a mistake it says %q", last())
		}
		x.sets("[text]\nwidth = 1\n")
		if x.keys("j"); last() != "" {
			t.Errorf("after a key it says %q", last())
		}
		x.sets("[text]\nwidth = 2\n")
		if x.clickOn("config.toml"); last() != "" {
			t.Errorf("after a press it says %q", last())
		}
	})
	// Several at the start are all told
	in(t, 150, 10, "# a\n", func(s setup) {
		o := s.options
		o.Problems = make([]config.Problem, 3)
		o.Sources[0].Heading = "b"
	}, func(x *world) {
		x.has("config.toml has 3 mistakes (teletext config check lists them) · Heading not found: #b")
	})
	// Why a document is not formatted is told above its text, and only there
	in(t, 100, 10, strings.Repeat("a\n", 60_000), nil, func(x *world) {
		if n := strings.Count(x.screen(), "Document too large to format, shown as written"); n != 1 {
			t.Errorf("it is told %d times:\n%s", n, x.screen())
		}
	})
}

func TestStepWidth(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		from int
		key  string
		want string
	}{
		{100, "<", "80"}, {100, ">", "120"}, {120, ">", "full"}, {config.FullWidth, ">", "full"}, {config.FullWidth, "<", "120"},
		{60, "<", "60"}, {40, "<", "40"}, {40, ">", "60"}, {90, "<", "80"}, {90, ">", "100"}, {130, "<", "120"}, {130, ">", "full"},
	} {
		in(t, 200, 10, strings.Repeat("words ", 200), with(t, "text.width", tt.from), func(x *world) {
			if x.keys(tt.key); !strings.Contains(x.lines()[9], " Text width: "+tt.want+" ") {
				t.Errorf("%s from %d says %q", tt.key, tt.from, strings.TrimSpace(x.lines()[9]))
			}
			if tt.want != "full" && fmt.Sprint(x.m.doc().plan.width) != tt.want {
				t.Errorf("%s from %d has %d columns", tt.key, tt.from, x.m.doc().plan.width)
			}
		})
	}
}

func TestConfigChange(t *testing.T) {
	t.Parallel()
	in(t, 80, 20, "# Title\n\nwords\n", nil, func(x *world) {
		x.sets("[text]\nheadings = \"hashes\"\n[keys]\ndown = \"d\"\n")
		x.has("# Title")
		x.sets("[theme]\ndark = \"nord\"\n")
		x.hasNot("# Title")
		if x.m.theme.Name != "nord" {
			t.Errorf("the theme is %s", x.m.theme.Name)
		}
	})
}

// TestQuit has every way out of the keys.
func TestQuit(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"q", "ctrl+c"} {
		in(t, 80, 20, "a\n", nil, func(x *world) {
			if x.keys("j", "z", "esc"); x.quit {
				t.Error("it quit too early")
			}
			if x.keys(k); !x.quit {
				t.Errorf("%s does not quit", k)
			}
		})
	}
}

// TestWhileLayingOut does things while rows for another width are on their way.
func TestWhileLayingOut(t *testing.T) {
	t.Parallel()
	src := "<details><summary>more</summary>\n\ninside\n\n</details>\n\n```go\nfunc a() { return 1 } // and so much more of it that it does not fit on the row it is on, however wide that may be\n```\n\n" + strings.Repeat("words\n\n", 40)
	in(t, 100, 20, src, with(t, "code.wrap", false), func(x *world) {
		m, d := x.m, x.m.doc()
		// Nothing of what follows comes back before it is asked for
		_, cmd := m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
		if d.laying == nil {
			x.t.Fatal("nothing is laid out")
		}
		x.has("words")
		x.keys("O", "l")
		x.has("inside")
		plan := d.plan
		// Another width meanwhile begins nothing, and ends what goes on
		first := d.laying
		m.Update(tea.WindowSizeMsg{Width: 55, Height: 20})
		m.Update(tea.WindowSizeMsg{Width: 50, Height: 20})
		if d.laying != first || first.ctx.Err() == nil {
			t.Error("two layouts go on at once")
		}
		x.do(cmd)
		x.settle()
		if d.plan == plan || d.plan.width != 46 {
			t.Errorf("the text is %d columns wide", d.plan.width)
		}
		x.has("inside", "‹")
		// One that is ready is not shown when another width is wanted by then
		_, cmd = m.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
		m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
		late := laidMsg{of: d, job: d.laying, rows: d.rows}
		was := d.plan
		_, next := m.Update(late)
		if d.plan != was || d.laying == nil {
			t.Error("rows for a width that is over were shown")
		}
		x.do(cmd)
		x.do(next)
		x.settle()
		if d.plan.width != 56 {
			t.Errorf("the text is %d columns wide", d.plan.width)
		}
		// One that nobody waits for any more is dropped
		m.Update(laidMsg{of: d, job: first, rows: nil})
		x.has("inside")
	})
}

// TestSyntax colors the code that is on the screen, one piece after the other,
// and does not ask for the same twice.
func TestSyntax(t *testing.T) {
	t.Parallel()
	src := strings.Repeat("```go\nfunc a\n```\n\n", 200)
	in(t, 80, 20, src, func(s setup) { s.world.colors.wait = func() time.Duration { return 10 * time.Millisecond } }, func(x *world) {
		keywords := func() (n int) {
			for _, l := range x.m.screen().Lines {
				for _, r := range l.Runs() {
					if r.Text.String() == "func" && r.Ink == x.m.theme.Syntax.Keyword {
						n++
					}
				}
			}
			return n
		}
		if keywords() != 0 || !strings.Contains(x.screen(), "func a") {
			t.Error("the screen waits for the colors")
		}
		x.pass(time.Second)
		if n := keywords(); n < 9 {
			t.Errorf("%d pieces are colored:\n%s", n, x.screen())
		}
		asked := x.colors.asked.Load()
		if asked > 25 {
			t.Errorf("%d pieces were looked at for one screen", asked)
		}
		x.resize(60, 20)
		x.sets("[code]\nframe = \"box\"\n")
		x.pass(time.Second)
		if n := keywords(); n < 4 {
			t.Errorf("%d pieces are colored after a change", n)
		}
		if x.colors.asked.Load() != asked {
			t.Errorf("%d pieces more were looked at", x.colors.asked.Load()-asked)
		}
	})
}

// TestEmoji measures as the terminal does once it has told how.
func TestEmoji(t *testing.T) {
	t.Parallel()
	in(t, 60, 10, "| 👩‍💻 | b |\n|--|--|\n| c | d |\n", nil, func(x *world) {
		apart := x.screen()
		x.send(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeReset})
		x.settle()
		if x.m.pen.Widths != ansi.GraphemeWidth || x.screen() == apart {
			t.Errorf("it is measured as before:\n%s", x.screen())
		}
		checkScreen(x)
	})
}

// TestPanic has a panic say nothing of the document, in the log and to Bubble
// Tea, which prints it to the terminal.
func TestPanic(t *testing.T) {
	t.Parallel()
	const secret = "the words of a document"
	in(t, 60, 10, "a\n", nil, func(x *world) {
		for name, f := range map[string]func(){
			"background": func() { x.m.background(func() tea.Msg { panic(errors.New(secret)) })() },
			"view":       func() { x.m.h = -1; x.m.View() },
			"update":     func() { x.m.docs[0].src.Name = text.Code(secret); x.m.shown = nil; x.m.Update(nil) },
		} {
			func() {
				defer func() {
					r := recover()
					if s, ok := r.(string); !ok || strings.Contains(s, secret) {
						t.Errorf("%s: it panics with %v", name, r)
					}
				}()
				f()
			}()
		}
		if log := x.log.String(); strings.Count(log, `"msg":"panic"`) != 3 || strings.Contains(log, secret) {
			t.Errorf("the log is %s", log)
		}
		x.m.h, x.m.shown = 10, x.m.docs[0]
	})
}
