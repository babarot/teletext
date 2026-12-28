package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/picture"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/state"
)

// memoryOf is a store on the disk, which can be slow or broken.
type memoryOf struct {
	*state.Store
	mu           sync.Mutex
	hung         bool // from now on no read comes back
	slow         time.Duration
	wrong        error // of a write
	unread       error // of a read
	saves, loads int
	tidies       int
	writing      int
	most         int // how many wrote at once
}

func newMemory(t testing.TB) *memoryOf {
	return &memoryOf{Store: state.New(filepath.Join(t.TempDir(), "documents"))}
}

func (s *memoryOf) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *memoryOf) Load(path string) (state.Record, error) {
	var hung bool
	var err error
	s.set(func() { s.loads++; hung, err = s.hung, s.unread })
	if hung {
		time.Sleep(20 * time.Second)
	}
	if err != nil {
		return state.Record{}, err
	}
	return s.Store.Load(path)
}

func (s *memoryOf) Save(ctx context.Context, path string, c state.Change) (bool, error) {
	var slow time.Duration
	var err error
	s.set(func() { s.saves++; s.writing++; s.most = max(s.most, s.writing); slow, err = s.slow, s.wrong })
	defer s.set(func() { s.writing-- })
	time.Sleep(slow)
	if err != nil {
		return false, err
	}
	return s.Store.Save(ctx, path, c)
}

func (s *memoryOf) Marked(ctx context.Context) ([]state.Record, error) {
	var slow time.Duration
	s.set(func() { slow = s.slow })
	time.Sleep(slow)
	return s.Store.Marked(ctx)
}

func (s *memoryOf) Tidy(ctx context.Context) error {
	s.set(func() { s.tidies++ })
	time.Sleep(time.Second)
	return s.Store.Tidy(ctx)
}

// marked are the bookmarks that another teletext would find for a file.
func (s *memoryOf) marked(t testing.TB, path string) []state.Bookmark {
	t.Helper()
	r, err := s.Store.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return r.Bookmarks
}

// keeps has what is known of the documents be kept there.
func (s *memoryOf) keeps(x setup) { x.options.State = s }

// ends is what the end of the program does, and gives what is said then.
func (x *world) ends() string {
	err := x.m.finishKeeping()
	x.settle()
	if err != nil {
		return err.Error()
	}
	return ""
}

// firstText is the first row with text.
func (x *world) firstText() string {
	for _, l := range x.lines()[x.m.geometry().above:] {
		if s := strings.TrimSpace(strings.TrimRight(l, " ┃│")); s != "" {
			return s
		}
	}
	return ""
}

func sentences(from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		fmt.Fprintf(&b, "Paragraph %d has words of its own.\n\n", i)
	}
	return b.String()
}

// TestReadOn closes a document and opens it again.
func TestReadOn(t *testing.T) {
	t.Parallel()
	src := "# Start\n\n" + sentences(0, 40) + "```go\n" + strings.Repeat("a line of code that is far too long for a screen of this width, by a lot\n", 5) + "```\n\n<details><summary>More</summary>\n\nHidden words\n\n</details>\n\n" + sentences(40, 80)
	for _, tt := range []struct {
		name string
		do   func(x *world)
		then string // the document meanwhile, if it is another
		w    int
		want func(x *world, was string) string
	}{
		{name: "not moved", do: func(*world) {}},
		{name: "scrolled", do: func(x *world) { x.keys("space", "space", "j", "j") }},
		{name: "at the end", do: func(x *world) { x.keys("G") }},
		{name: "code moved", do: func(x *world) { x.keys("l", "space") }, want: func(x *world, _ string) string {
			if x.m.doc().code == 0 {
				return "the code is not moved"
			}
			return ""
		}},
		{name: "unfolded", do: func(x *world) { x.keys("O", "space") }, want: func(x *world, _ string) string {
			x.keys("G", "b", "b", "b", "b", "b")
			for range 40 {
				if strings.Contains(x.screen(), "Hidden words") {
					return ""
				}
				x.keys("k")
			}
			return "it is folded again"
		}},
		{name: "narrower", do: func(x *world) { x.keys("space", "space", "j") }, w: 50},
		{name: "written above", do: func(x *world) { x.keys("space", "space", "space") }, then: "# New\n\n" + sentences(100, 130) + src},
		{name: "taken away above", do: func(x *world) { x.keys("space", "space", "space") }, then: "# Start\n\n" + src[strings.Index(src, "Paragraph 10 "):]},
		{name: "written below the end", do: func(x *world) { x.keys("G") }, then: src + sentences(200, 260)},
		{name: "written below the start", do: func(*world) {}, then: "Now first\n\n" + src, want: func(x *world, _ string) string {
			if x.firstText() != "Now first" {
				return "it is not at the start"
			}
			return ""
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kept, was := newMemory(t), ""
			in(t, 80, 20, src, all(kept.keeps, with(t, "code.wrap", false)), func(x *world) {
				tt.do(x)
				was = x.firstText()
				x.ends()
			})
			if tt.then == "" {
				tt.then = src
			}
			if tt.w == 0 {
				tt.w = 80
			}
			begin(t, tt.w, 20, tt.then, all(kept.keeps, with(t, "code.wrap", false)), func(x *world) {
				seen := map[string]bool{}
				x.each = func(tea.Msg) {
					if d := x.m.doc(); d.rows != nil && !d.coming && !x.m.terminal.waits {
						seen[x.firstText()] = true
					}
				}
				x.settle()
				x.each = nil
				if len(seen) != 1 {
					t.Errorf("before it was at its place there was something else: %v", seen)
				}
				if tt.want != nil {
					if wrong := tt.want(x, was); wrong != "" {
						t.Errorf("%s:\n%s", wrong, x.screen())
					}
				} else if is := x.firstText(); is != was {
					t.Errorf("it goes on at %q, and not at %q", is, was)
				}
			})
		})
	}
}

// TestReadOnInPicture goes on in the middle of a picture.
func TestReadOnInPicture(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	src := "Words\n\n![](a.png)\n\n" + sentences(0, 30)
	tall := func(x setup) {
		kept.keeps(x)
		x.world.easel.draw = func(render.Request) (picture.State, time.Duration) { return drawn(300, 1200), 0 }
	}
	var part float64
	in(t, 80, 20, src, tall, func(x *world) {
		x.pass(time.Second)
		x.keys("space")
		p, _ := x.m.doc().rows.PlaceAt(x.m.doc().top)
		if part = p.Part; part == 0 {
			t.Fatalf("it is not in the picture:\n%s", x.screen())
		}
		x.ends()
	})
	in(t, 80, 20, src, tall, func(x *world) {
		x.pass(time.Second)
		if p, _ := x.m.doc().rows.PlaceAt(x.m.doc().top); p.Part != part {
			t.Errorf("it is at %v of the picture, and was at %v", p.Part, part)
		}
	})
}

// TestReadOnElsewhere is for documents that are opened later, and that have a
// place of another kind to begin at.
func TestReadOnElsewhere(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	long := "[to b](b.md) [to c](b.md#there)\n\n" + sentences(0, 40)
	other := "# Other\n\n" + sentences(50, 80) + "# There\n\n" + sentences(80, 120)
	disk := all(kept.keeps, among("b.md", other), func(x setup) { x.options.Sources[0].Dir = "/k" })
	in(t, 80, 20, long, disk, func(x *world) {
		x.clickOn("to b")
		x.has("Other")
		x.keys("space", "space")
		at := x.firstText()
		x.keys("x")
		if x.keys("H"); x.firstText() != "to b to c" {
			t.Errorf("after the tab was closed it is at %q", x.firstText())
		}
		x.clickOn("to b")
		if is := x.firstText(); is != at {
			t.Errorf("from a link it goes on at %q, and not at %q", is, at)
		}
		x.keys("H")
		x.m.closeMany()
		x.settle()
		x.clickOn("to c")
		if is := x.firstText(); is != "There" && !strings.HasSuffix(is, "There") {
			t.Errorf("from a link to a heading it goes on at %q", is)
		}
	})
}

// TestNotKept has nothing be written of what cannot be found again.
func TestNotKept(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*Source){
		"standard input": func(s *Source) { s.Path, s.File, s.Look = "", "", nil },
		"read once":      func(s *Source) { s.Look = nil },
		"vague":          func(s *Source) { s.Vague = true },
	} {
		t.Run(name, func(t *testing.T) {
			kept := newMemory(t)
			in(t, 80, 20, sentences(0, 40), func(x setup) {
				kept.keeps(x)
				change(&x.options.Sources[0])
			}, func(x *world) {
				x.keys("space")
				x.pass(10 * time.Second)
				x.keys(",", "p", "esc")
				x.ends()
				if kept.saves+kept.loads > 0 {
					t.Errorf("it was written %d and read %d times", kept.saves, kept.loads)
				}
			})
		})
	}
}

// TestWhenKept looks when it is written, by what another teletext would find.
func TestWhenKept(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	line := func(path string) int {
		r, err := kept.Store.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if r.Reading == nil {
			return 0
		}
		return r.Reading.Trace.Line
	}
	in(t, 80, 20, sentences(0, 90), all(kept.keeps, beside("/k/b.md", sentences(100, 190))), func(x *world) {
		x.pass(time.Minute)
		if kept.saves != 0 {
			t.Error("it is written though nobody moved")
		}
		x.keys("space")
		x.pass(keepAfter - time.Second)
		if kept.saves != 0 {
			t.Error("it is written at once")
		}
		for range 5 { // it does not wait for the end of that
			x.keys("j")
			x.pass(time.Second)
		}
		if line("/k/a.md") == 0 {
			t.Error("it is not written while one scrolls on")
		}
		x.keys("G", "tab")
		if line("/k/a.md") < 100 {
			t.Error("it is not written when one goes to another tab")
		}
		x.keys("space", "x")
		if line("/k/b.md") == 0 {
			t.Error("it is not written when its tab is closed")
		}
		x.keys("g")
		x.ends()
		if n := line("/k/a.md"); n != 1 {
			t.Errorf("at the end line %d is written", n)
		}
		if kept.most != 1 {
			t.Errorf("%d wrote at once", kept.most)
		}
	})
}

// TestLastCloses has two teletext with one document. The one that ends last has
// the say, also when nobody moved there.
func TestLastCloses(t *testing.T) {
	t.Parallel()
	kept, src := newMemory(t), sentences(0, 90)
	at := ""
	in(t, 80, 20, src, kept.keeps, func(x *world) {
		x.keys("space")
		at = x.firstText()
		x.pass(5 * time.Second)
		// The other one
		now, err := doc.Parse(context.Background(), src)
		if err != nil {
			t.Fatal(err)
		}
		tr := now.Traces([]doc.Place{{Key: now.Blocks[60].Key}})
		if _, err := kept.Store.Save(context.Background(), "/k/a.md", state.Change{Reading: &state.Reading{Sum: state.Sum(src), Trace: tr[0]}}); err != nil {
			t.Fatal(err)
		}
		x.ends()
	})
	in(t, 80, 20, src, kept.keeps, func(x *world) {
		if x.firstText() != at {
			t.Errorf("it is at %q, and not where the last one was: %q", x.firstText(), at)
		}
	})
}

// TestSlowMemory has the disk of what is known not answer. One reads all the same,
// and what is there is not lost to a document that was only opened.
func TestSlowMemory(t *testing.T) {
	t.Parallel()
	src, at := sentences(0, 90), ""
	kept := newMemory(t)
	first := func(t *testing.T) {
		in(t, 80, 20, src, kept.keeps, func(x *world) {
			x.keys("space", "space")
			at = x.firstText()
			x.ends()
		})
	}
	first(t)
	for name, breaks := range map[string]func(bool){
		"slow":    func(is bool) { kept.hung = is },
		"no read": func(is bool) { kept.unread = nil; kept.unread = map[bool]error{true: errClosed}[is] },
	} {
		t.Run(name, func(t *testing.T) {
			kept.set(func() { breaks(true) })
			in(t, 80, 20, src, all(kept.keeps, beside("/k/b.md", sentences(100, 190))), func(x *world) {
				x.pass(recallTime)
				if x.firstText() != "Paragraph 0 has words of its own." {
					t.Errorf("it is at %q", x.firstText())
				}
				if name == "slow" { // the next one does not wait
					x.keys("tab")
					x.has("Paragraph 100 ")
					x.keys("tab")
				}
				x.pass(5 * time.Second)
				x.ends()
				x.pass(time.Minute)
				kept.set(func() { breaks(false) })
			})
			in(t, 80, 20, src, kept.keeps, func(x *world) {
				if x.firstText() != at {
					t.Errorf("then it is at %q, and not at %q", x.firstText(), at)
				}
			})
			// But to move is to know better
			kept.set(func() { breaks(true) })
			in(t, 80, 20, src, kept.keeps, func(x *world) {
				x.pass(recallTime)
				x.keys("G", "g")
				x.ends()
				x.pass(time.Minute)
				kept.set(func() { breaks(false) })
			})
			in(t, 80, 20, src, kept.keeps, func(x *world) {
				if x.m.doc().top != 0 {
					t.Errorf("it is at %q after one went to the start", x.firstText())
				}
			})
			first(t)
		})
	}
}

// TestSlowWrite goes on while it is written, and opens again what is not written
// yet.
func TestSlowWrite(t *testing.T) {
	t.Parallel()
	for name, wrong := range map[string]error{"slow": nil, "it fails": errClosed} {
		t.Run(name, func(t *testing.T) {
			kept := newMemory(t)
			in(t, 80, 20, "[b](b.md)\n\n"+sentences(0, 90), all(kept.keeps, among("b.md", sentences(100, 190)), func(x setup) { x.options.Sources[0].Dir = "/k" }), func(x *world) {
				kept.set(func() { kept.slow, kept.wrong = 8*time.Second, wrong })
				x.clickOn("b")
				x.keys("space")
				x.pass(5 * time.Second) // it is being written
				x.keys("space")
				at := x.firstText()
				x.keys("H")
				x.has("Paragraph 0 ")
				x.keys("space")
				x.has("Paragraph 10 ")
				x.keys("g")
				x.clickOn("b")
				if x.firstText() != at {
					t.Errorf("it is at %q, and not at %q", x.firstText(), at)
				}
				x.pass(time.Minute)
				if kept.most != 1 {
					t.Errorf("%d wrote at once", kept.most)
				}
			})
		})
	}
}

// TestSlowEnd does not wait for ever.
func TestSlowEnd(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	in(t, 80, 20, sentences(0, 90), kept.keeps, func(x *world) {
		kept.set(func() { kept.slow = 20 * time.Second })
		began := time.Now()
		x.keys("space")
		x.ends()
		if d := time.Since(began); d != keepWait {
			t.Errorf("it ends after %v", d)
		}
	})
}

// TestUnwritten has nothing be written. That is no word on the screen, and one in
// the log.
func TestUnwritten(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	kept.wrong = errors.New("no room")
	in(t, 80, 20, sentences(0, 90), kept.keeps, func(x *world) {
		for range 5 {
			x.keys("space")
			x.pass(5 * time.Second)
		}
		x.hasNot("no room")
		if n := strings.Count(x.log.String(), "no room"); n != 1 {
			t.Errorf("it is logged %d times", n)
		}
		kept.set(func() { kept.wrong = nil })
		x.ends()
		if r, _ := kept.Store.Load("/k/a.md"); r.Reading == nil {
			t.Error("it is not tried again at the end")
		}
	})
}

// TestEmptyAtFirst opens a file that another program writes just then.
func TestEmptyAtFirst(t *testing.T) {
	t.Parallel()
	kept, src, at := newMemory(t), sentences(0, 90), ""
	in(t, 80, 20, src, kept.keeps, func(x *world) {
		x.keys("space", "space")
		at = x.firstText()
		x.ends()
	})
	in(t, 80, 20, "", kept.keeps, func(x *world) {
		x.pass(5 * time.Second)
		x.disk.write(src)
		x.pass(5 * time.Second)
		if x.firstText() != at {
			t.Errorf("it is at %q, and not at %q", x.firstText(), at)
		}
	})
}

// held is a store that lets a write begin or end when a test says so.
type held struct {
	*memoryOf
	begins, goes chan struct{}
}

func (h held) Save(ctx context.Context, path string, c state.Change) (bool, error) {
	h.begins <- struct{}{}
	<-h.goes
	return h.memoryOf.Save(ctx, path, c)
}

// TestToldOnce tells that a bookmark is not kept that was added while the place was
// written, and that a read has looked at before.
func TestToldOnce(t *testing.T) {
	t.Parallel()
	now, err := doc.Parse(context.Background(), sentences(0, 9))
	if err != nil {
		t.Fatal(err)
	}
	h := held{newMemory(t), make(chan struct{}), make(chan struct{})}
	k := newKeeper(h)
	k.put(page{path: "a", doc: now, reading: &reading{}, folds: map[doc.Key]bool{}})
	done := make(chan written)
	go func() { is, _ := k.work(context.Background()); done <- is }()
	<-h.begins
	k.put(page{path: "a", doc: now, marks: []bookmark{{id: "x", at: doc.Place{Key: now.Blocks[3].Key}}}, asked: true})
	k.pending("a")
	h.goes <- struct{}{}
	<-h.begins
	h.set(func() { h.wrong = errClosed })
	h.goes <- struct{}{}
	if is := <-done; is.lost == nil {
		t.Error("nobody is told")
	}
}

// TestFinishWaits ends while another one writes.
func TestFinishWaits(t *testing.T) {
	t.Parallel()
	now, err := doc.Parse(context.Background(), sentences(0, 9))
	if err != nil {
		t.Fatal(err)
	}
	h := held{newMemory(t), make(chan struct{}), make(chan struct{}, 1)}
	k := newKeeper(h)
	k.put(page{path: "a", doc: now, marks: []bookmark{{id: "x"}}, asked: true})
	go func() { _, _ = k.work(context.Background()) }()
	<-h.begins
	time.AfterFunc(50*time.Millisecond, func() { h.goes <- struct{}{} })
	k.finish(context.Background())
	if n := len(h.marked(t, "a")); n != 1 {
		t.Errorf("at the end %d are written", n)
	}
}

// TestTidies has old documents be forgotten when nothing new is written before the
// end, and once at a time.
func TestTidies(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	in(t, 80, 20, sentences(0, 90), all(kept.keeps, beside("/k/b.md", "Words.\n")), func(x *world) {
		for _, tt := range []struct {
			after time.Duration
			keys  string
			want  int
		}{{100 * time.Millisecond, "", 0}, {200 * time.Millisecond, "m", 1}, {5 * time.Second, "tab", 1}, {5 * time.Second, "tab", 2}, {time.Minute, "m", 2}} {
			x.pass(tt.after)
			if tt.keys != "" {
				x.keys(tt.keys)
			}
			if kept.tidies != tt.want {
				t.Errorf("after %v and %q it was done %d times, want %d", tt.after, tt.keys, kept.tidies, tt.want)
			}
		}
	})
}

// TestFailsForAnother has the last write be tried by one that was at work already.
func TestFailsForAnother(t *testing.T) {
	t.Parallel()
	now, err := doc.Parse(context.Background(), sentences(0, 9))
	if err != nil {
		t.Fatal(err)
	}
	h := held{newMemory(t), make(chan struct{}), make(chan struct{})}
	h.wrong = errClosed
	k := newKeeper(h)
	k.put(page{path: "a", doc: now, marks: []bookmark{{id: "x"}}, asked: true})
	first, last := make(chan struct{}), make(chan written)
	go func() { _, _ = k.work(context.Background()); close(first) }()
	<-h.begins
	go func() { last <- k.finish(context.Background()) }()
	for again := false; !again; { // it is asked to do all once more
		k.mu.Lock()
		again = k.desks["a"].again
		k.mu.Unlock()
	}
	for range 2 {
		h.goes <- struct{}{}
		select {
		case <-h.begins:
		case <-first:
		}
	}
	<-last
	if why := k.unkept(errSlowDisk); !errors.Is(why, errClosed) {
		t.Errorf("it is not kept for %v", why)
	}
}

// TestNotKeptAtTheEnd tells after the end what the user has asked for and is not
// written, and nothing of what the user did not.
func TestNotKeptAtTheEnd(t *testing.T) {
	t.Parallel()
	src := sentences(0, 90)
	adds := func(x *world) { x.keys("space", "m") }
	for _, tt := range []struct {
		name          string
		before, after func(x *world) // the disk can be written until between the two
	}{
		{"added", nil, adds},
		{"taken away", func(x *world) { adds(x); x.keys("'") }, func(x *world) { x.keys("x", "esc") }},
		{"moved", adds, func(x *world) { x.changes("New.\n\n" + src) }},
		{"added a while ago", nil, func(x *world) { adds(x); x.pass(time.Minute) }},
		{"only the place", adds, func(x *world) { x.keys("space", "space") }},
	} {
		for name, how := range map[string]struct {
			breaks func(s *memoryOf)
			says   string
		}{
			"it is written": {func(*memoryOf) {}, ""},
			"it cannot be":  {func(s *memoryOf) { s.wrong = &fs.PathError{Op: "open", Path: "/state", Err: errClosed} }, "Bookmark not kept: " + errClosed.Error()},
			"it hangs":      {func(s *memoryOf) { s.slow = 2 * time.Minute }, "Bookmark not kept: the disk does not answer"},
		} {
			kept := newMemory(t)
			in(t, 80, 20, src, kept.keeps, func(x *world) {
				if tt.before != nil {
					tt.before(x)
					x.pass(time.Minute)
				}
				kept.set(func() { how.breaks(kept) })
				tt.after(x)
				want := how.says
				if tt.name == "only the place" {
					want = ""
				}
				if got := x.ends(); got != want {
					t.Errorf("%s, and %s: %q is said, want %q", tt.name, name, got, want)
				}
				x.pass(time.Hour) // what hangs is to come to its end
			})
		}
	}
}

// TestEndIsNotLate has nothing be looked through at the end that nobody could write
// so far: only what is a bookmark counts.
func TestEndIsNotLate(t *testing.T) {
	t.Parallel()
	var docs []*doc.Doc
	for range 2 { // one changes to the other, with all at the same places
		d, err := doc.Parse(context.Background(), sentences(0, 9))
		if err != nil {
			t.Fatal(err)
		}
		docs = append(docs, d)
	}
	x, y := bookmark{id: "x", at: doc.Place{Key: docs[0].Blocks[3].Key}}, bookmark{id: "y"}
	for name, tt := range map[string]struct {
		p    page
		lost bool
	}{
		"the place":           {page{doc: docs[1], reading: &reading{}, folds: map[doc.Key]bool{}}, false},
		"one that is written": {page{doc: docs[0], marks: []bookmark{x}}, false},
		"one that moved":      {page{doc: docs[0], marks: []bookmark{{id: "x"}}}, true},
		"another version":     {page{doc: docs[1], marks: []bookmark{x}}, true},
		"one that is new":     {page{doc: docs[0], marks: []bookmark{x, y}}, true},
		"one that is gone":    {page{gone: []string{"x"}}, true},
	} {
		k := newKeeper(newMemory(t))
		k.put(page{path: "a", doc: docs[0], marks: []bookmark{x}})
		if is := k.finish(context.Background()); is.err != nil {
			t.Fatal(is.err)
		}
		tt.p.path = "a"
		k.put(tt.p)
		if why := k.unkept(errSlowDisk); (why != nil) != tt.lost {
			t.Errorf("%s: %v", name, why)
		}
		if len(k.desks["a"].given) != 1 {
			t.Errorf("%s: it was looked through", name)
		}
	}
}

// TestBlindMarks opens a document twice while nothing can be looked up or
// written, and adds a bookmark in the first.
func TestBlindMarks(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	disk := all(kept.keeps, beside("/k/b.md", sentences(100, 190)), among("c.md", sentences(200, 290)))
	in(t, 80, 20, sentences(0, 90), disk, func(x *world) {
		kept.set(func() { kept.hung, kept.slow = true, 15*time.Second })
		x.keys("space", "tab")
		x.do(x.m.openFile("/k/c.md"))
		x.pass(2 * recallTime)
		x.keys("m", "x")
		x.do(x.m.openFile("/k/c.md"))
		x.pass(recallTime)
		x.keys("x")
		kept.set(func() { kept.hung, kept.slow = false, 0 })
		x.pass(time.Minute)
		if n := len(kept.marked(t, "/k/c.md")); n != 1 {
			t.Errorf("%d bookmarks are written", n)
		}
	})
}

// TestReadOnAtTheEnd has the document grow while one is at its end, and again
// while it is closed.
func TestReadOnAtTheEnd(t *testing.T) {
	t.Parallel()
	kept, was := newMemory(t), ""
	src := sentences(0, 40)
	in(t, 80, 20, src, kept.keeps, func(x *world) {
		x.keys("G")
		src += sentences(40, 100)
		x.changes(src)
		x.pass(5 * time.Second)
		was = x.firstText()
		x.ends()
	})
	in(t, 80, 20, src+sentences(100, 160), kept.keeps, func(x *world) {
		if is := x.firstText(); is != was {
			t.Errorf("it goes on at %q, and was at %q", is, was)
		}
	})
}

// TestReadOnFolded folds the section that one reads, and has another part of the
// document change while it is closed.
func TestReadOnFolded(t *testing.T) {
	t.Parallel()
	kept := newMemory(t)
	src := "# Start\n\n<details open><summary>More</summary>\n\n" + sentences(0, 40) + "</details>\n\n" + sentences(40, 80)
	in(t, 80, 20, src, kept.keeps, func(x *world) {
		x.keys("space", "C")
		x.has("▸ More")
		x.ends()
	})
	in(t, 80, 20, src+"Another end\n", kept.keeps, func(x *world) {
		x.has("▸ More")
	})
}

// TestReadOnAtTheEndOfAll has a screen that all of the document fits on between
// two that it does not.
func TestReadOnAtTheEndOfAll(t *testing.T) {
	t.Parallel()
	kept, was := newMemory(t), ""
	src := sentences(0, 20)
	in(t, 80, 20, src, kept.keeps, func(x *world) {
		x.keys("G")
		was = x.firstText()
		x.ends()
	})
	in(t, 80, 100, src, kept.keeps, func(x *world) { x.ends() })
	in(t, 80, 20, src, kept.keeps, func(x *world) {
		if is := x.firstText(); is != was {
			t.Errorf("it goes on at %q, and was at %q", is, was)
		}
	})
}

// TestReadOnAtTheEndBehind ends with a document in the back, on a screen of
// another size than it was left on.
func TestReadOnAtTheEndBehind(t *testing.T) {
	t.Parallel()
	kept, was := newMemory(t), ""
	src := sentences(0, 20)
	in(t, 80, 20, src, all(kept.keeps, beside("/k/b.md", "Words\n")), func(x *world) {
		x.keys("G")
		was = x.firstText()
		x.resize(80, 100)
		x.keys("tab")
		x.resize(80, 20)
		x.ends()
	})
	in(t, 80, 20, src, kept.keeps, func(x *world) {
		if is := x.firstText(); is != was {
			t.Errorf("it goes on at %q, and was at %q", is, was)
		}
	})
}
