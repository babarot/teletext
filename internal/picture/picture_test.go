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
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/picture/fetch"
	"github.com/babarot/teletext/internal/picture/render"
)

// pictures draws for real. Nothing runs before the test starts it.
func pictures(t *testing.T) *Pictures {
	t.Helper()
	p := newPictures(Options{Changed: func() {}}, newDrawer(t))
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

// names are what missing gives, by the text in each source.
func names(p *Pictures) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, w := range p.missing() {
		_, name, _ := strings.Cut(w.Source.Data, "<!--")
		name, _, _ = strings.Cut(name, "-->")
		out = append(out, name)
	}
	return strings.Join(out, " ")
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
	var changes atomic.Int32
	p := pictures(t)
	p.changed = func() { changes.Add(1) }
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
	waitFor(t, "told of each", func() bool { return changes.Load() == 3 })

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
	p.store(p.wants[0], drawnAt(100, 100), nil)
	first := p.Get(w.Request)

	smaller := w
	smaller.Max = image.Pt(50, 50)
	p.Want([]Want{smaller})
	if s := p.Get(smaller.Request); !s.Old || s.Picture != first.Picture || s.Size != image.Pt(100, 100) {
		t.Errorf("before it is drawn: %+v", s)
	}
	p.store(p.wants[0], drawnAt(50, 50), nil)
	if s := p.Get(smaller.Request); s.Old || s.Size != image.Pt(50, 50) {
		t.Errorf("when it is drawn: %+v", s)
	}
	if len(p.old) != 0 || len(p.drawn) != 1 {
		t.Errorf("kept %d old and %d new", len(p.old), len(p.drawn))
	}

	// One that comes too late for its size still does until the next
	late := p.wants[0]
	p.Want(nil)
	p.Want([]Want{w})
	p.store(late, drawnAt(50, 50), nil)
	if s := p.Get(w.Request); !s.Old || s.Size != image.Pt(50, 50) {
		t.Errorf("one that came late: %+v", s)
	}
	p.Want(nil)
	p.store(late, drawnAt(50, 50), nil)
	if len(p.old) != 0 || len(p.drawn) != 0 {
		t.Errorf("with nothing wanted, kept %d old and %d new", len(p.old), len(p.drawn))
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
	held := func() (out []int) {
		for i, w := range wants {
			if s := p.Get(w.Request); s.Picture != nil {
				out = append(out, i)
			} else if s.Size != image.Pt(10, 10) && len(p.drawn) == len(wants) {
				t.Errorf("the size of %d is lost", i)
			}
		}
		return out
	}
	drawAll := func() (n int) {
		for {
			w, _, _, ok := p.next()
			if !ok {
				return n
			}
			if n++; n > 100 {
				t.Fatal("it draws without end")
			}
			p.store(w, drawnAt(10, 10), nil)
		}
	}
	p.Want(wants)
	if n := drawAll(); n != 6 {
		t.Errorf("drew %d, want each once", n)
	}
	if got := held(); !slices.Equal(got, []int{0, 1}) {
		t.Errorf("held %v", got)
	}
	for i := range wants {
		wants[i].Rows = 5 - i
	}
	p.Want(wants)
	if n := drawAll(); n != 2 {
		t.Errorf("drew %d after the scroll, want the two that are near now", n)
	}
	if got := held(); !slices.Equal(got, []int{4, 5}) {
		t.Errorf("held %v after the scroll", got)
	}

	// The nearest is kept however large it is
	p.keep = 1
	p.Want(wants)
	drawAll()
	if got := held(); !slices.Equal(got, []int{5}) {
		t.Errorf("held %v with no room", got)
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
	p.changed = func() { close(in); <-out }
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
	p.store(p.wants[0], drawnAt(30, 40), nil)
	p.store(p.wants[1], drawnAt(10, 20), nil)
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

// Every field of a request is in its key, those added later too.
func TestKey(t *testing.T) {
	t.Parallel()
	base := render.Request{}
	seen := map[key]string{keyOf(base): "the empty one"}
	var change func(v reflect.Value, name string)
	r := base
	change = func(v reflect.Value, name string) {
		switch v.Kind() {
		case reflect.Struct:
			for i := range v.NumField() {
				change(v.Field(i), name+"."+v.Type().Field(i).Name)
			}
			return
		case reflect.String:
			v.SetString("1")
		case reflect.Int:
			v.SetInt(1)
		case reflect.Uint8:
			v.SetUint(1)
		case reflect.Float64:
			v.SetFloat(1)
		default:
			t.Fatalf("%s: this test does not know how to change a %s", name, v.Kind())
		}
		if other := seen[keyOf(r)]; other != "" {
			t.Errorf("a change of %s gives the key of %s", name, other)
		}
		seen[keyOf(r)] = name
		r = base
	}
	change(reflect.ValueOf(&r).Elem(), "Request")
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
	p := New(Options{Program: program, Home: t.TempDir(), Changed: func() { changed <- struct{}{} }, Log: slog.New(slog.DiscardHandler)})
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
