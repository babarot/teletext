package tui

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/babarot/teletext/internal/picture"
	"github.com/babarot/teletext/internal/picture/render"
)

// turn is a step of the wheel at a cell.
func turn(b tea.MouseButton, x, y int) tea.Msg { return tea.MouseWheelMsg{X: x, Y: y, Button: b} }

// slide is the mouse at a cell with its button down.
func slide(x, y int) tea.Msg { return tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft} }

func pressAt(x, y int) tea.Msg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }

func letGoAt(x, y int) tea.Msg { return tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft} }

func typed(name string) tea.Msg { return tea.KeyPressMsg(keyNamed(name)) }

// stands is all that the wheel, the mouse and the keys move, and the screen.
func (x *world) stands() string {
	d := x.m.doc()
	is := fmt.Sprintf("top %d, code %d, tab %d, tabs at %d for %d, tree %+v", d.top, d.code, x.m.tabAt(), x.m.tabs.off, x.m.tabs.to, x.m.tree.list.Sight)
	if x.m.over != nil {
		is += fmt.Sprintf(", popup %d at %d %+v", x.m.over.kind, x.m.over.box.Choice.Row(), x.m.over.box.Choice.Sight)
	}
	return is + "\n" + x.styles()
}

// moment is something that happens a while after what was before it.
type moment struct {
	after time.Duration
	msg   tea.Msg
}

// numbers finds the mark on each tile that says a part of the number of its image, which
// is any.
var numbers = regexp.MustCompile("(" + string(kitty.Placeholder) + "..).")

// alike has the same happen with a screen for each step and without, and compares
// how all stands after each.
func alike(t *testing.T, w, h int, src string, change func(setup), all []moment) {
	t.Helper()
	var want []string
	for _, hurries := range []bool{false, true} {
		var got []string
		in(t, w, h, src, change, func(x *world) {
			x.pass(2 * time.Second)
			if hurries {
				x.hurries()
			}
			for _, a := range all {
				if a.after > 0 {
					x.pass(a.after)
				}
				x.send(a.msg)
				synctest.Wait() // else what is read in the background may be done or not when the next one ends it
				got = append(got, x.stands())
			}
			x.pass(5 * time.Second)
			got = append(got, x.stands(), numbers.ReplaceAllString(x.view.Content, "$1"), fmt.Sprint(x.quit, x.editor.opened, x.conf.clip))
		})
		if !hurries {
			want = got
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				what := "the end"
				if i < len(all) {
					what = fmt.Sprintf("%d, %+v", i, all[i])
				}
				t.Fatalf("not the same after %s:\n%s\nwant\n%s", what, got[i], want[i])
			}
		}
	}
}

// atOnce has all happen at the same moment.
func atOnce(msgs ...tea.Msg) []moment {
	var out []moment
	for _, m := range msgs {
		out = append(out, moment{msg: m})
	}
	return out
}

func times(n int, m tea.Msg) []tea.Msg {
	out := make([]tea.Msg, n)
	for i := range out {
		out[i] = m
	}
	return out
}

// TestRushIsTheSame has anything happen, much of it within one frame.
func TestRushIsTheSame(t *testing.T) {
	t.Parallel()
	const w, h = 120, 30
	texts := map[string]struct {
		src    string
		change func(setup)
		calm   bool // no other room for what is drawn
	}{
		"tabs":     {story(40), ten(), false},
		"tree":     {story(40), all(notes(24), with(t, "files.view", "sidebar", "code.wrap", false)), false},
		"pictures": {strings.Repeat(diagram+story(6), 4), drawsAll(drawn(300, 200), 0), true},
	}
	keys := []string{"j", "k", "space", "b", "G", "g", "]", "[", "h", "l", "n", "enter", "f", "tab", "?", "P", "esc", "down", "up", "/", "a", "O", "C"}
	for name, text := range texts {
		for seed := range uint64(6) {
			t.Run(fmt.Sprint(name, " ", seed), func(t *testing.T) {
				t.Parallel()
				r := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // it is to be the same again
				var all []moment
				add := func(m tea.Msg) {
					a := moment{msg: m}
					switch r.IntN(12) {
					case 0:
						a.after = time.Duration(r.IntN(200)) * time.Millisecond
					case 1, 2, 3:
						a.after = time.Duration(r.IntN(9)) * time.Millisecond
					}
					all = append(all, a)
				}
				for len(all) < 250 {
					x, y := r.IntN(w), r.IntN(h)
					switch n := r.IntN(20); {
					case n < 9:
						b := []tea.MouseButton{tea.MouseWheelUp, tea.MouseWheelDown, tea.MouseWheelDown, tea.MouseWheelLeft, tea.MouseWheelRight}[r.IntN(5)]
						if r.IntN(4) == 0 {
							y = 0
						}
						for range 1 + r.IntN(12) {
							add(turn(b, x, y))
						}
					case n < 11: // the scrollbar
						add(pressAt(w-1, y))
						for range r.IntN(8) {
							add(slide(w-1, r.IntN(h)))
						}
						add(letGoAt(w-1, y))
					case n < 13: // the text, or the edge of the tree
						add(pressAt(x, y))
						for range r.IntN(8) {
							add(slide(r.IntN(w), r.IntN(h)))
						}
						add(letGoAt(x, y))
					case n < 14 && y%2 == 0: // the tabs
						add(pressAt(x, 0))
						for range r.IntN(8) {
							add(slide(r.IntN(w), y%3))
						}
						add(letGoAt(r.IntN(w), 0))
					case n < 14 && !text.calm:
						add(tea.WindowSizeMsg{Width: w - r.IntN(20), Height: h - r.IntN(8)})
						add(tea.WindowSizeMsg{Width: w, Height: h})
					default:
						k := keys[r.IntN(len(keys))]
						for range 1 + r.IntN(4) {
							add(typed(k))
						}
					}
				}
				alike(t, w, h, text.src, text.change, all)
			})
		}
	}
}

// TestRushStopsAtTheEnds goes far past an end and one step back, which has to be
// seen at once.
func TestRushStopsAtTheEnds(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		first  []tea.Msg
		x, y   int
		change func(setup)
	}{
		"text":       {nil, 60, 10, nil},
		"code":       {nil, 60, 10, with(t, "code.wrap", false)},
		"tabs":       {nil, 60, 0, ten()},
		"tree":       {nil, 5, 10, all(notes(24), with(t, "files.view", "sidebar"))},
		"list":       {[]tea.Msg{typed("P")}, 60, 10, manyFiles(60)},
		"to be read": {[]tea.Msg{typed("?")}, 60, 10, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			there, back := tea.MouseWheelDown, tea.MouseWheelUp
			if name == "code" {
				there, back = tea.MouseWheelRight, tea.MouseWheelLeft
			}
			all := append(tt.first, times(1000, turn(there, tt.x, tt.y))...)
			all = append(all, turn(back, tt.x, tt.y), turn(back, tt.x, tt.y))
			all = append(all, times(1000, turn(back, tt.x, tt.y))...)
			alike(t, 110, 20, story(60), tt.change, atOnce(append(all, turn(there, tt.x, tt.y))...))
		})
	}
	in(t, 80, 20, story(60), nil, func(x *world) {
		x.hurries()
		for range 1000 {
			x.send(turn(tea.MouseWheelDown, 5, 5))
		}
		end := x.m.doc().top
		if x.send(turn(tea.MouseWheelUp, 5, 5)); end != x.m.doc().maxTop(x.m) || x.m.doc().top != end-wheelRows {
			t.Errorf("from the end at %d one step back is %d", end, x.m.doc().top)
		}
	})
}

// TestRushOfScreens counts the screens. However much comes at once, there are as
// many, also later when the timers of each are over.
func TestRushOfScreens(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		first []tea.Msg
		step  func(i int) tea.Msg
	}{
		"wheel":     {nil, func(int) tea.Msg { return turn(tea.MouseWheelDown, 60, 10) }},
		"list":      {[]tea.Msg{typed("P")}, func(int) tea.Msg { return turn(tea.MouseWheelDown, 60, 10) }},
		"scrollbar": {[]tea.Msg{pressAt(109, 5)}, func(i int) tea.Msg { return slide(109, 3+i%14) }},
		"selection": {[]tea.Msg{pressAt(30, 5)}, func(i int) tea.Msg { return slide(30+i%9, 5+i%7) }},
		"key":       {nil, func(int) tea.Msg { return typed("j") }},
		"page":      {nil, func(i int) tea.Msg { return typed([]string{"space", "b"}[i/3%2]) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var counts []int
			for _, n := range []int{100, 1000} {
				in(t, 110, 20, story(900), manyFiles(30), func(x *world) {
					x.pass(5 * time.Second)
					x.hurries()
					for _, m := range tt.first {
						x.send(m)
					}
					x.pass(5 * time.Second)
					was := x.views
					for i := range n {
						x.send(tt.step(i))
					}
					x.pass(3 * frameTime)
					if now := x.views - was; now > 4 {
						t.Errorf("%d steps have %d screens", n, now)
					}
					if x.view.Content != x.m.View().Content {
						t.Errorf("after %d steps the last screen is not how all stands", n)
					}
					x.pass(5 * time.Second)
					counts = append(counts, x.views-was)
				})
			}
			if counts[0] != counts[1] {
				t.Errorf("100 steps have %d screens, and 1000 have %d", counts[0], counts[1])
			}
		})
	}
}

// TestSlowStepsAreDrawnAtOnce has steps that are further from each other than the
// screens are.
func TestSlowStepsAreDrawnAtOnce(t *testing.T) {
	t.Parallel()
	in(t, 80, 20, story(60), nil, func(x *world) {
		x.hurries()
		for range 5 {
			x.pass(2 * frameTime)
			was := x.view.Content
			x.send(turn(tea.MouseWheelDown, 5, 5))
			if x.view.Content == was {
				t.Error("a step waits for its screen")
			}
		}
	})
}

// TestRushIsDrawnAfterAll has commands come between the last step and its screen.
// Bubble Tea runs them and draws nothing.
func TestRushIsDrawnAfterAll(t *testing.T) {
	t.Parallel()
	in(t, 80, 20, story(60), nil, func(x *world) {
		x.hurries()
		x.send(turn(tea.MouseWheelDown, 5, 5))
		x.send(turn(tea.MouseWheelDown, 5, 5))
		x.send(tea.BatchMsg{})
		x.pass(2 * frameTime)
		if x.view.Content != x.m.View().Content {
			t.Error("the last step was not drawn")
		}
	})
}

// TestRushOverPictures scrolls while they are drawn. Those that are on the screen
// in the end were asked for and are there, and later ones come as well.
func TestRushOverPictures(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, strings.Repeat(diagram+story(6), 20), drawsAll(drawn(300, 200), 20*time.Millisecond), func(x *world) {
		x.hurries()
		for i := range 600 {
			b := tea.MouseWheelDown
			if i > 400 {
				b = tea.MouseWheelUp
			}
			x.send(turn(b, 50, 10))
			if i%4 == 0 {
				x.pass(time.Millisecond)
			}
		}
		x.pass(time.Second)
		if x.has("Paragraph"); len(x.covered()) == 0 {
			t.Errorf("no picture is on the screen:\n%s", x.screen())
		}
		near := false
		for _, w := range x.easel.wanted() {
			near = near || w.Rows == 0
		}
		if !near {
			t.Error("what is on the screen is not asked for")
		}
		x.changes(strings.Replace(diagram, "a -->", "c -->", 1) + story(3))
		x.keys("g")
		x.pass(time.Second)
		if len(x.covered()) == 0 {
			t.Errorf("a later picture does not come:\n%s", x.screen())
		}
	})
}

// TestRushSeesWhatWasDrawn has the pictures at the end of a document be drawn while
// one scrolls there, before anybody was told. They have more rows then, and the next
// step goes as far as if each had a screen of its own.
func TestRushSeesWhatWasDrawn(t *testing.T) {
	t.Parallel()
	const wait = 5 * time.Second
	for _, by := range []tea.MouseButton{tea.MouseWheelDown, tea.MouseWheelUp} {
		var tops []int
		for _, hurries := range []bool{false, true} {
			in(t, 100, 30, story(40)+diagram, drawsAll(drawn(300, 1000), wait), func(x *world) {
				x.pass(time.Second)
				if hurries {
					x.hurries()
				}
				d := x.m.doc()
				d.scroll(x.m, d.maxTop(x.m)-4)
				x.send(turn(tea.MouseWheelUp, 5, 5))
				was := d.rows.Len()
				time.Sleep(wait) // and nothing that comes meanwhile is taken in
				for range 6 {
					x.send(turn(by, 5, 5))
				}
				if d.rows.Len() == was {
					t.Error("the picture is not there yet")
				}
				tops = append(tops, d.top)
			})
		}
		if tops[0] != tops[1] {
			t.Errorf("by %v the first row is %d, and with fewer screens %d", by, tops[0], tops[1])
		}
	}
}

// TestRushAsPicturesAreDrawn has pictures be drawn between any of the steps, and
// nobody told of it. A picture is found at the very step where it is with a screen
// for each, not before and not after: that decides which row is kept.
func TestRushAsPicturesAreDrawn(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	for i := range 6 {
		src.WriteString(strings.Replace(diagram, "b", fmt.Sprint("b", i), 1) + story(5))
	}
	src.WriteString(diagram)
	for seed := range uint64(40) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			var want []string
			for _, hurries := range []bool{false, true} {
				r := rand.New(rand.NewPCG(seed, 2)) //nolint:gosec // it is to be the same again
				var got []string
				slowly := func(x setup) {
					n := 0
					x.world.easel.draw = func(render.Request) (picture.State, time.Duration) {
						n++
						return drawn(300, 400+n*100), time.Second + time.Duration(n)*20*time.Millisecond + time.Millisecond/2 // at no step
					}
				}
				in(t, 100, 30, src.String(), slowly, func(x *world) {
					x.pass(time.Second / 2)
					if hurries {
						x.hurries()
					}
					d := x.m.doc()
					if seed%2 == 0 {
						x.send(typed("G"))
					}
					time.Sleep(time.Second / 2)
					for i := range 150 {
						msg := turn([]tea.MouseButton{tea.MouseWheelDown, tea.MouseWheelUp}[r.IntN(2)], 5, 5)
						switch r.IntN(8) {
						case 0:
							msg = frameMsg{}
						case 1:
							msg = typed([]string{"G", "g", "space", "b"}[r.IntN(4)])
						}
						x.send(msg)
						got = append(got, fmt.Sprintf("%d, %T: row %d of %d", i, msg, d.top, d.rows.Len()))
						time.Sleep(time.Duration(r.IntN(3)) * time.Millisecond)
					}
				})
				if !hurries {
					want = got
					continue
				}
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("it is at %s, want %s", got[i], want[i])
					}
				}
			}
		})
	}
}

// TestRushThereAndBack has a picture be drawn while one is elsewhere, where there was
// no screen, and comes back to where the last one was.
func TestRushThereAndBack(t *testing.T) {
	t.Parallel()
	const wait = 5 * time.Second
	in(t, 100, 30, story(40)+diagram, drawsAll(drawn(300, 1000), wait), func(x *world) {
		x.hurries()
		time.Sleep(wait - frameTime/2)
		x.settle()
		d := x.m.doc()
		was := d.rows.Len()
		x.send(turn(tea.MouseWheelDown, 5, 5))
		x.send(turn(tea.MouseWheelDown, 5, 5))
		time.Sleep(frameTime * 3 / 4) // and nothing that comes meanwhile is taken in
		x.send(turn(tea.MouseWheelUp, 5, 5))
		if d.top != wheelRows || d.rows.Len() == was {
			t.Errorf("at row %d there are %d rows, as before the picture", d.top, d.rows.Len())
		}
	})
}

// TestRushOfKeys types faster than the screen is drawn.
func TestRushOfKeys(t *testing.T) {
	t.Parallel()
	names := func(ks ...string) (out []tea.Msg) {
		for _, k := range ks {
			out = append(out, typed(k))
		}
		return out
	}
	then := func(all []tea.Msg, more ...tea.Msg) []tea.Msg { return append(all, more...) }
	for name, msgs := range map[string][]tea.Msg{
		"search":       names("/", "P", "a", "r", "a", "enter", "n", "n", "esc", "j"),
		"paste":        then(names("j", "/", "P"), append([]tea.Msg{tea.PasteMsg{Content: "aragraph"}}, names("space", "3", "backspace", "4", "enter", "n")...)...),
		"filter":       then(names("j", "P", "j", "/", "f", "i"), append([]tea.Msg{tea.PasteMsg{Content: "le"}}, names("down", "down", "enter", "j")...)...),
		"quit":         names("j", "j", "j", "q"),
		"interrupt":    names("j", "j", "/", "a", "ctrl+c"),
		"editor":       then(names("j", "j", "j", "j", "e", "j", "G"), turn(tea.MouseWheelDown, 5, 5), typed("e")),
		"never edited": names("j", "j", "e", "j", "ctrl+c"),
		"copy":         {typed("j"), pressAt(30, 5), slide(35, 7), slide(38, 8), letGoAt(38, 8), typed("j"), typed("y"), typed("j")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			alike(t, 100, 20, story(60), beside("/k/file.md", "Another.\n", "/k/filing.md", "One more.\n"), atOnce(msgs...))
		})
	}
	kept := newMemory(t)
	in(t, 80, 20, sentences(0, 90), kept.keeps, func(x *world) {
		x.pass(time.Second)
		x.hurries()
		for range 10 {
			x.send(turn(tea.MouseWheelDown, 5, 5))
		}
		if x.send(typed("q")); x.m.doc().top != 10*wheelRows {
			t.Errorf("the first row is %d", x.m.doc().top)
		}
		x.ends() // before there is another screen
		r, err := kept.Store.Load("/k/a.md")
		if err != nil || r.Reading == nil || r.Reading.Trace.Line < 10*wheelRows-leadRows {
			t.Errorf("the place is kept as %+v, %v", r.Reading, err)
		}
	})
}

// counting is a program that counts how often Bubble Tea calls it.
type counting struct {
	updates, views, ran *atomic.Int32
	began               chan struct{}
}

func (c counting) Init() tea.Cmd { return func() tea.Msg { close(c.began); return nil } }

func (c counting) Update(tea.Msg) (tea.Model, tea.Cmd) { c.updates.Add(1); return c, nil }

func (c counting) View() tea.View { c.views.Add(1); return tea.NewView("") }

// TestFilterRunsCommands is about Bubble Tea and not about what is here: a version
// of it may do otherwise.
func TestFilterRunsCommands(t *testing.T) {
	t.Parallel()
	type step struct{}
	type last struct{}
	const steps = 200
	c := counting{updates: new(atomic.Int32), views: new(atomic.Int32), ran: new(atomic.Int32), began: make(chan struct{})}
	reached := make(chan [2]int32, 1)
	done := make(chan struct{}, steps)
	ctx, end := context.WithTimeout(t.Context(), time.Minute)
	defer end()
	p := tea.NewProgram(c, tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutSignalHandler(), tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
		switch msg.(type) {
		case step:
			return tea.BatchMsg{func() tea.Msg { c.ran.Add(1); done <- struct{}{}; return nil }}
		case last:
			reached <- [2]int32{c.updates.Load(), c.views.Load()}
			return tea.QuitMsg{}
		}
		return msg
	}))
	go func() {
		<-c.began
		for range steps {
			p.Send(step{})
		}
		for range steps {
			select {
			case <-done:
			case <-ctx.Done():
			}
		}
		p.Send(last{})
	}()
	if _, err := p.Run(); err != nil {
		t.Fatalf("Bubble Tea no longer runs the commands of a BatchMsg that a filter returns (%d of %d ran): %v\nrush.filter returns those of Update that way. Have it send them in another way", c.ran.Load(), steps, err)
	}
	// Some messages of Bubble Tea itself, such as the size, come as well
	if n := <-reached; n[0] >= steps || n[1] >= steps {
		t.Errorf("Bubble Tea now calls Update (%d times) and View (%d times) for a BatchMsg that a filter returns, %d times.\nrush.filter relies on it to do neither: a step that is to have no screen has one again, and the text goes on moving after a fast scroll. Look at how eventLoop takes a BatchMsg, and have the filter return what it skips", n[0], n[1], steps)
	}
}
