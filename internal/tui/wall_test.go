package tui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// wall is what a terminal does with the images that are sent to it, as strictly as
// the strictest one: it takes what comes while one is half sent for the rest of that,
// drops that when the screen is erased, and keeps no more than 128 MiB, of which it
// drops the oldest without a word.
type wall struct {
	t  testing.TB
	mu sync.Mutex

	alternate bool
	has       map[int]*hung
	order     []int
	held      int
	most      int // that were held at once
	loading   *hung
	broken    bool // the rest of what is loading comes, though it was dropped

	sent, dropped, lost int
	log                 []*hung // all that ever came
	writes              []int   // how long each was that had images
}

// hung is an image that it has.
type hung struct {
	id, cols, rows int
	data           strings.Builder
	raw            []byte
	size           image.Point
}

const wallLimit = 128 << 20

var graphics = regexp.MustCompile(`\x1b_G([^;\x1b]*);?([^\x1b]*)\x1b\\|\x1b\[\?1049([hl])|\x1b\[(2J)`)

func newWall(t testing.TB) *wall { return &wall{t: t, has: map[int]*hung{}} }

func (w *wall) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if bytes.Contains(b, []byte("\x1b_G")) {
		w.writes = append(w.writes, len(b))
	}
	for _, m := range graphics.FindAllSubmatch(b, -1) {
		switch {
		case len(m[3]) > 0:
			w.alternate = m[3][0] == 'h'
			if !w.alternate && (len(w.has) > 0 || w.loading != nil) {
				w.t.Errorf("%d images are left when the screen is", len(w.has))
			}
		case len(m[4]) > 0:
			if w.loading != nil {
				w.loading, w.broken = nil, true
			}
		default:
			w.takes(string(m[1]), string(m[2]))
		}
	}
	return len(b), nil
}

func (w *wall) takes(options, data string) {
	o := map[string]string{}
	for s := range strings.SplitSeq(options, ",") {
		k, v, _ := strings.Cut(s, "=")
		o[k] = v
	}
	n := func(k string) int { i, _ := strconv.Atoi(o[k]); return i }
	if !w.alternate {
		w.t.Errorf("%q comes to the screen of the shell", options)
		return
	}
	switch o["a"] {
	case "q":
	case "d":
		if w.loading != nil {
			w.t.Error("one is deleted while another is half sent")
		}
		if o["d"] != "I" {
			w.t.Errorf("%q does not free what it deletes", options)
		}
		if w.has[n("i")] != nil {
			w.dropped++
			w.drop(n("i"))
		}
	case "T":
		if w.loading != nil {
			w.t.Error("one begins while another is half sent")
		}
		if o["U"] != "1" || o["q"] != "2" || o["f"] != "100" {
			w.t.Errorf("%q does not do", options)
		}
		w.broken = false
		w.loading = &hung{id: n("i"), cols: n("c"), rows: n("r")}
		w.goes(data, n("m"))
	case "":
		if w.loading == nil {
			if !w.broken {
				w.t.Error("there is a rest of nothing")
			}
			return
		}
		w.goes(data, n("m"))
	default:
		w.t.Errorf("%q is not known", options)
	}
}

func (w *wall) goes(data string, more int) {
	is := w.loading
	is.data.WriteString(data)
	if more == 1 {
		return
	}
	w.loading = nil
	raw, err := base64.StdEncoding.DecodeString(is.data.String())
	if err != nil {
		w.t.Error(err)
	}
	if !bytes.HasSuffix(raw, []byte("IEND\xaeB`\x82")) { // it was given up
		return
	}
	c, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		w.t.Error(err)
	}
	is.raw, is.size = raw, image.Pt(c.Width, c.Height)
	is.data.Reset()
	if w.has[is.id] != nil {
		w.t.Errorf("the image %x is there already", is.id)
	}
	w.has[is.id] = is
	w.order = append(w.order, is.id)
	w.held += is.bytes()
	w.sent++
	w.log = append(w.log, is)
	w.most = max(w.most, w.held)
	for w.held > wallLimit {
		w.lost++
		w.drop(w.order[0])
	}
}

func (h *hung) bytes() int { return bytesOf(h.size) }

// pixels are those of the image, row by row.
func (h *hung) pixels(t testing.TB) []byte {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(h.raw))
	if err != nil {
		t.Fatal(err)
	}
	var out []byte
	for y := range h.size.Y {
		for x := range h.size.X {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) //nolint:errcheck,forcetypeassert // it is of that model
			out = append(out, c.R, c.G, c.B, c.A)
		}
	}
	return out
}

func (w *wall) drop(id int) {
	w.held -= w.has[id].bytes()
	delete(w.has, id)
	for i, is := range w.order {
		if is == id {
			w.order = append(w.order[:i:i], w.order[i+1:]...)
			return
		}
	}
}

// counts are how many it was sent, how many of those were deleted, and how many it has.
func (w *wall) counts() (sent, dropped, has int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.sent, w.dropped, len(w.has)
}

func (w *wall) image(id int) *hung {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.has[id]
}

const (
	enter = ansi.SetModeAltScreenSaveCursor
	leave = ansi.ResetModeAltScreenSaveCursor
)

func (w *wall) String() string {
	s, d, h := w.counts()
	return fmt.Sprintf("%d sent, %d deleted, %d there", s, d, h)
}
