package picture

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/babarot/teletext/internal/picture/fetch"
	"github.com/babarot/teletext/internal/picture/render"
)

// pictures draws for real. Nothing runs before the test starts it.
func pictures(t *testing.T) *Pictures {
	t.Helper()
	p := newPictures(Options{Changed: func(render.Request) {}}, newDrawer(t))
	p.fetch = func(context.Context, string) ([]byte, error) { return nil, errors.New("no network here") }
	t.Cleanup(p.Close)
	return p
}

func box(w, h int, more string) render.Source {
	return render.Source{Data: fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d"><!--%s--></svg>`, w, h, more)}
}

func need(s render.Source) Want {
	return Want{Kind: render.KindImage, Source: s, Scale: 1, Max: image.Pt(1000, 1000)}
}

func ready(p *Pictures, w Want) bool {
	s := p.Get(w.Request)
	return s.Failed || s.Picture != nil && !s.Old
}

// names are the pictures that will be drawn, in their order, by the text in
// each source.
func names(p *Pictures) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, i := range p.local {
		if !p.needed(i) {
			continue
		}
		_, name, _ := strings.Cut(i.request.Source.Data, "<!--")
		name, _, _ = strings.Cut(name, "-->")
		out = append(out, name)
	}
	return strings.Join(out, " ")
}

// drawAll draws all that is needed, without a process, and tells how many that
// were.
func drawAll(t *testing.T, p *Pictures, draw func(render.Request) render.Picture) (n int) {
	t.Helper()
	for {
		r, _, _, ok := p.next()
		if !ok {
			return n
		}
		if n++; n > 100_000 {
			t.Fatal("it draws without end")
		}
		p.store(r, draw(r), nil)
	}
}

func TestOrder(t *testing.T) {
	t.Parallel()
	p := pictures(t)
	at := func(name string, rows int, behind bool) Want {
		w := need(box(1, 1, name))
		w.Rows, w.Behind = rows, behind
		return w
	}
	p.Want([]Want{at("tab", 0, true), at("far", 50, false), at("near", 3, false), at("here", 0, false), at("here2", 0, false), at("far", 90, false)})
	if got := names(p); got != "here here2 near far tab" {
		t.Errorf("got %q", got)
	}
	p.Want([]Want{at("far", 0, false), at("here", 40, false)})
	if got := names(p); got != "far here" {
		t.Errorf("after a scroll got %q", got)
	}
}

func TestDraws(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	told := map[render.Request]int{}
	p := pictures(t)
	p.changed = func(r render.Request) { mu.Lock(); told[r]++; mu.Unlock() }
	p.start()
	good, bad, endless := need(box(30, 20, "")), need(render.Source{Data: "no"}), need(render.Source{Data: "x"})
	endless.Kind = "crash"
	wants := []Want{endless, bad, good}
	if s := p.Get(good.Request); s != (State{}) {
		t.Errorf("before it is wanted: %+v", s)
	}
	p.Want(wants)
	for _, w := range wants {
		waitFor(t, "drawn", func() bool { return ready(p, w) })
	}
	if s := p.Get(good.Request); s.Size != image.Pt(30, 20) || s.Picture.Image.Rect.Size() != s.Size {
		t.Errorf("got %+v", s)
	}
	if s := p.Get(bad.Request); s.Reason.String() != "Not a PNG, JPEG, GIF, WebP or SVG image" {
		t.Errorf("got %+v", s)
	}
	waitFor(t, "told of each", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(told) == 3 && told[good.Request] == 1 && told[bad.Request] == 1 && told[endless.Request] == 1
	})

	// A failure is not tried again while it is wanted
	p.Want(wants)
	if got := names(p); got != "" {
		t.Errorf("to draw again: %q", got)
	}
	p.Want(nil)
	if s := p.Get(bad.Request); s != (State{}) {
		t.Errorf("not wanted any more: %+v", s)
	}
}

func TestFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a.svg")
	write := func(w int) {
		if err := os.WriteFile(path, []byte(box(w, 10, "").Data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := pictures(t)
	p.start()
	write(10)
	w := need(render.Source{File: path})
	p.Want([]Want{w})
	waitFor(t, "drawn", func() bool { return ready(p, w) })
	write(20)
	w.Source.Reading++
	p.Want([]Want{w})
	waitFor(t, "drawn again", func() bool { return ready(p, w) })
	if s := p.Get(w.Request); s.Size.X != 20 {
		t.Errorf("got %+v", s)
	}
}

func TestOldUntilNew(t *testing.T) {
	t.Parallel()
	p := pictures(t)
	w := need(box(100, 100, ""))
	p.Want([]Want{w})
	p.store(w.Request, drawnAt(100, 100), nil)
	first := p.Get(w.Request)

	smaller := w
	smaller.Max = image.Pt(50, 50)
	// Also before it is wanted: what is laid out first asks first
	if s := p.Get(smaller.Request); !s.Old || s.Picture != first.Picture || s.Size != image.Pt(100, 100) {
		t.Errorf("before it is wanted: %+v", s)
	}
	p.Want([]Want{smaller})
	if s := p.Get(smaller.Request); !s.Old || s.Picture != first.Picture || s.Size != image.Pt(100, 100) {
		t.Errorf("before it is drawn: %+v", s)
	}
	p.store(smaller.Request, drawnAt(50, 50), nil)
	if s := p.Get(smaller.Request); s.Old || s.Size != image.Pt(50, 50) {
		t.Errorf("when it is drawn: %+v", s)
	}
	if len(p.old) != 0 || p.held != 50*50*4 {
		t.Errorf("kept %d old ones, and %d bytes in all", len(p.old), p.held)
	}

	// One that comes too late for its size still does until the next
	late := smaller.Request
	p.Want(nil)
	p.Want([]Want{w})
	p.store(late, drawnAt(50, 50), nil)
	if s := p.Get(w.Request); !s.Old || s.Size != image.Pt(50, 50) {
		t.Errorf("one that came late: %+v", s)
	}
	p.Want(nil)
	p.store(late, drawnAt(50, 50), nil)
	if len(p.old) != 0 || len(p.items) != 0 || p.held != 0 {
		t.Errorf("with nothing wanted, kept %d old and %d new, %d bytes", len(p.old), len(p.items), p.held)
	}
}

func drawnAt(w, h int) render.Picture {
	return render.Picture{Image: image.NewRGBA(image.Rect(0, 0, w, h)), Size: image.Pt(w, h)}
}

// TestMemory has room for two and a half pictures.
func TestMemory(t *testing.T) {
	t.Parallel()
	p := pictures(t)
	p.keep = 10*10*4*2 + 10*10*2
	var wants []Want
	for i := range 6 {
		w := need(box(10, 10, fmt.Sprint(i)))
		w.Rows = i
		wants = append(wants, w)
	}
	small := func(render.Request) render.Picture { return drawnAt(10, 10) }
	check := func(when string, drew, want int, held ...int) {
		t.Helper()
		if drew != want {
			t.Errorf("%s: drew %d, want %d", when, drew, want)
		}
		var got []int
		for i, w := range wants {
			s := p.Get(w.Request)
			if s.Picture != nil {
				got = append(got, i)
			}
			if s.Size != image.Pt(10, 10) {
				t.Errorf("%s: the size of %d is lost", when, i)
			}
		}
		if !slices.Equal(got, held) {
			t.Errorf("%s: held %v, want %v", when, got, held)
		}
		if p.held != len(held)*10*10*4 {
			t.Errorf("%s: counts %d bytes for %d pictures", when, p.held, len(held))
		}
	}
	p.Want(wants)
	check("each once", drawAll(t, p, small), 6, 0, 1)
	p.Want(wants)
	check("again", drawAll(t, p, small), 0, 0, 1)
	for i := range wants {
		wants[i].Rows = 5 - i
	}
	p.Want(wants)
	check("after a scroll", drawAll(t, p, small), 2, 4, 5)

	// What is on the screen is kept, however large it all is
	p.keep = 1
	p.Want(wants)
	check("with no room", drawAll(t, p, small), 0, 5)
	for i := range wants {
		wants[i].Rows = max(3-i, 0)
	}
	p.Want(wants)
	check("three on the screen", drawAll(t, p, small), 2, 3, 4, 5)
	for i := range wants {
		wants[i].Rows = i + 1
	}
	p.Want(wants)
	check("none on the screen", drawAll(t, p, small), 1, 0)

	// And what is in another tab is not on it
	for i := range wants {
		wants[i].Rows, wants[i].Behind = 0, i != 2
	}
	p.Want(wants)
	check("the others behind", drawAll(t, p, small), 1, 2)
}

// TestFailsAfterItWasLetGo has a picture fail that was drawn before.
func TestFailsAfterItWasLetGo(t *testing.T) {
	t.Parallel()
	p := pictures(t)
	p.keep = 1
	wants := []Want{need(box(10, 10, "a")), need(box(10, 10, "b"))}
	turn := func(first int) {
		wants[first].Rows, wants[1-first].Rows = 0, 1
		p.Want(wants)
	}
	for n := range 3 { // whichever place it had
		turn(0)
		drawAll(t, p, func(render.Request) render.Picture { return drawnAt(10, 10) })
		turn(1)
		p.store(wants[1].Request, render.Picture{}, render.Failure("gone"))
		if s := p.Get(wants[1].Request); !s.Failed {
			t.Errorf("%d: it did not fail: %+v", n, s)
		}
		p.Want(nil)
	}
	if p.held != 0 {
		t.Errorf("counts %d bytes for nothing", p.held)
	}
}

// TestWantsKeepNoText looks that the text of a request goes with the request. It
// can be a part of a whole document.
func TestWantsKeepNoText(t *testing.T) {
	t.Parallel()
	p := pictures(t)
	was, now := need(box(10, 10, "a")), need(box(10, 10, "a"))
	p.Want([]Want{was})
	p.Want([]Want{now})
	if got := p.items[now.Request].request.Source.Data; unsafe.StringData(got) != unsafe.StringData(now.Source.Data) {
		t.Error("the text of the first request is still there")
	}
}

// Old pictures take room too.
func TestMemoryOfOld(t *testing.T) {
	t.Parallel()
	p := pictures(t)
	p.keep = 10 * 10 * 4 * 3
	var wants []Want
	for i := range 3 {
		w := need(box(10, 10, fmt.Sprint(i)))
		w.Rows = i
		wants = append(wants, w)
	}
	p.Want(wants)
	drawAll(t, p, func(render.Request) render.Picture { return drawnAt(10, 10) })
	for i := range wants {
		wants[i].Max = image.Pt(20, 20)
	}
	p.Want(wants)
	for i, w := range wants {
		if s := p.Get(w.Request); !s.Old || s.Picture == nil {
			t.Errorf("%d has no old one: %+v", i, s)
		}
	}
	p.store(wants[0].Request, drawnAt(20, 10), nil)
	if s := p.Get(wants[1].Request); !s.Old {
		t.Errorf("the second has no old one: %+v", s)
	}
	if s := p.Get(wants[2].Request); s.Picture != nil {
		t.Errorf("there is no room for the third: %+v", s)
	}
	if want := 10 * 10 * 4 * 3; p.held != want {
		t.Errorf("counts %d bytes, want %d", p.held, want)
	}
}

// used is how much of the processors the program has taken so far. That is of all
// its tests, so one that looks at it may not run beside another.
func used(t *testing.T) time.Duration {
	t.Helper()
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		t.Fatal(err)
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

// TestMany is over in a moment, unless each picture has all the others looked
// at. That takes minutes.
//
// It is the time of the processors that it looks at, which does not depend on what
// else the computer does, but counts all tests. So it runs beside none.
func TestMany(t *testing.T) {
	for name, change := range map[string]func(p *Pictures, i int, w *Want){
		"files":   func(_ *Pictures, i int, w *Want) { w.Source = render.Source{File: fmt.Sprint(i)} },
		"no room": func(p *Pictures, _ int, _ *Want) { p.keep = 100 },
		"nearer and nearer": func(p *Pictures, i int, w *Want) {
			p.keep = 100
			w.Behind = i%2 == 0
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := pictures(t)
			wants := make([]Want, 50_000)
			for i := range wants {
				wants[i] = need(render.Source{Data: fmt.Sprint(i)})
				wants[i].Rows = i
				change(p, i, &wants[i])
			}
			p.Want(wants)
			pic := drawnAt(1, 1)
			began := used(t)
			if n := drawAll(t, p, func(render.Request) render.Picture { return pic }); n != len(wants) {
				t.Errorf("drew %d", n)
			}
			if took := used(t) - began; took > 10*time.Second {
				t.Errorf("it took %v", took)
			}
		})
	}
}

func TestWeb(t *testing.T) {
	t.Parallel()
	p := pictures(t)
	var mu sync.Mutex
	asked, now, most := map[string]int{}, 0, 0
	p.fetch = func(ctx context.Context, url string) ([]byte, error) {
		mu.Lock()
		asked[url]++
		now++
		most = max(most, now)
		mu.Unlock()
		defer func() { mu.Lock(); now--; mu.Unlock() }()
		if url == "slow" {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		time.Sleep(time.Millisecond)
		if url == "private" {
			return nil, fmt.Errorf("get: %w", fetch.ErrPrivate)
		}
		return []byte(box(10, 10, "").Data), nil
	}
	p.start()
	wants := []Want{need(render.Source{URL: "slow"}), need(render.Source{URL: "private"})}
	for i := range 10 {
		wants = append(wants, need(render.Source{URL: fmt.Sprint(i)}))
	}
	p.Want(wants)
	for _, w := range wants[1:] {
		waitFor(t, "drawn", func() bool { return ready(p, w) })
	}
	if s := p.Get(wants[1].Request); s.Reason.String() != "The address is not on the public internet" {
		t.Errorf("got %+v", s)
	}
	// Another size needs no other look at the web
	for i := range wants {
		wants[i].Max = image.Pt(5, 5)
	}
	p.Want(wants)
	for _, w := range wants[1:] {
		waitFor(t, "drawn again", func() bool { return ready(p, w) })
	}
	mu.Lock()
	for url, n := range asked {
		if n != 1 {
			t.Errorf("%s was asked for %d times", url, n)
		}
	}
	if most > maxFetches {
		t.Errorf("%d at the same time", most)
	}
	mu.Unlock()
	p.Want(nil)
	waitFor(t, "the slow one is given up", func() bool { mu.Lock(); defer mu.Unlock(); return now == 0 })
}

func TestEndsWhenIdle(t *testing.T) {
	t.Parallel()
	p := pictures(t)
	p.idle = 50 * time.Millisecond
	p.start()
	processes := func() int { p.drawer.mu.Lock(); defer p.drawer.mu.Unlock(); return p.drawer.running }
	for i := range 2 {
		w := need(box(1, 1, fmt.Sprint(i)))
		p.Want([]Want{w})
		waitFor(t, "drawn", func() bool { return ready(p, w) })
		// Being asked for what is there keeps no process
		waitFor(t, "the process ends", func() bool { p.Want([]Want{w}); return processes() == 0 })
	}
}

// Changed may wait for the very code that calls Close.
func TestCloseDuringChanged(t *testing.T) {
	t.Parallel()
	p := pictures(t)
	in, out := make(chan struct{}), make(chan struct{})
	p.changed = func(render.Request) { close(in); <-out }
	p.start()
	p.Want([]Want{need(box(1, 1, ""))})
	<-in
	p.Close()
	close(out)
	p.Want([]Want{need(box(2, 2, ""))}) // does nothing
}

// One formula can be in a sentence and by itself. While one is drawn again,
// the other must not be shown in its place.
func TestOldOfTheSameKind(t *testing.T) {
	t.Parallel()
	p := pictures(t)
	ask := func(kind string, height int) Want {
		w := need(render.Source{Data: "x"})
		w.Kind, w.Cell = kind, image.Pt(height/2, height)
		return w
	}
	alone, inline := ask(render.KindMath, 20), ask(render.KindInlineMath, 20)
	p.Want([]Want{alone, inline})
	p.store(alone.Request, drawnAt(30, 40), nil)
	p.store(inline.Request, drawnAt(10, 20), nil)
	alone, inline = ask(render.KindMath, 40), ask(render.KindInlineMath, 40)
	p.Want([]Want{alone, inline})
	for _, tt := range []struct {
		w    Want
		size image.Point
	}{{alone, image.Pt(30, 40)}, {inline, image.Pt(10, 20)}} {
		if s := p.Get(tt.w.Request); !s.Old || s.Size != tt.size {
			t.Errorf("%s: %+v is shown, want the old one of %v", tt.w.Kind, s, tt.size)
		}
	}
}

func TestReason(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		err  error
		want string
	}{
		{render.Failure("a\x1b[31m\nb"), "a[31m b"},
		{fetch.StatusError(404), "The server answered 404"},
		{fetch.ErrNotWeb, "Not a web address"},
		{fetch.ErrTooLarge, "Larger than 10 MB"},
		{fetch.ErrTimeout, "No answer in 10 seconds"},
		{fmt.Errorf("get: %w", fetch.ErrRedirects), "Too many redirects"},
		{errors.New("dial tcp: no such host"), "Could not reach the server"},
	} {
		if got := reason(tt.err).String(); got != tt.want {
			t.Errorf("%v: got %q, want %q", tt.err, got, tt.want)
		}
	}
}

// TestProgram draws with teletext itself, as it is built.
func TestProgram(t *testing.T) {
	t.Parallel()
	program := filepath.Join(t.TempDir(), "teletext")
	if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", program, "github.com/babarot/teletext").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	path := filepath.Join(t.TempDir(), "a.svg")
	if err := os.WriteFile(path, []byte(box(30, 20, "").Data), 0o600); err != nil {
		t.Fatal(err)
	}
	changed := make(chan struct{}, 9)
	p := New(Options{Program: program, Home: t.TempDir(), Changed: func(render.Request) { changed <- struct{}{} }, Log: slog.New(slog.DiscardHandler)})
	p.drawer.limit = patience
	defer p.Close()
	w := need(render.Source{File: path})
	p.Want([]Want{w})
	<-changed
	if s := p.Get(w.Request); s.Size != image.Pt(30, 20) || s.Failed {
		t.Errorf("got %+v", s)
	}
	w = need(render.Source{Data: "flowchart LR\n a[漢字] --> b\n"})
	w.Kind = render.KindMermaid
	p.Want([]Want{w})
	<-changed
	if s := p.Get(w.Request); s.Failed || s.Picture == nil || s.Size.X < 100 {
		t.Errorf("a diagram: got %+v", s)
	}
	w = need(render.Source{Data: `\frac{a}{b}`})
	w.Kind = render.KindMath
	p.Want([]Want{w})
	<-changed
	if s := p.Get(w.Request); s.Failed || s.Picture == nil || s.Size.Y < 30 {
		t.Errorf("a formula: got %+v", s)
	}
}

// TestSum has pictures be told apart by what they show, and not by what was asked
// for.
func TestSum(t *testing.T) {
	t.Parallel()
	p := pictures(t)
	p.keep = 20 * 10 * 4
	ask := func(name string, reading int) Want {
		return Want{Kind: render.KindImage, Source: render.Source{File: name, Reading: reading}}
	}
	draws := func(w, h int, c uint8) render.Picture {
		pic := drawnAt(w, h)
		pic.Image.Pix[0] = c
		return pic
	}
	first, same, changed, turned := ask("/a", 1), ask("/a", 2), ask("/a", 3), ask("/b", 1)
	p.Want([]Want{first, same, changed, turned})
	p.store(first.Request, draws(20, 10, 1), nil)
	p.store(same.Request, draws(20, 10, 1), nil)
	p.store(changed.Request, draws(20, 10, 2), nil)
	p.store(turned.Request, draws(10, 20, 1), nil)
	sum := func(w Want) uint64 { return p.Get(w.Request).Sum }
	if sum(first) == 0 || sum(first) != sum(same) || sum(first) == sum(changed) || sum(first) == sum(turned) {
		t.Errorf("the sums are %x, %x, %x and %x", sum(first), sum(same), sum(changed), sum(turned))
	}

	was := sum(turned)
	first.Rows, same.Rows, changed.Rows, turned.Rows = 0, 1, 2, 3
	p.Want([]Want{first, same, changed, turned})
	if is := p.items[turned.Request]; is.pic != nil {
		t.Fatal("the pixels were not let go")
	}
	if sum(turned) != was {
		t.Error("it is not known any more what was let go")
	}
}
