package tui

import (
	"context"
	"hash/maphash"
	"image"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/tui/draw"
)

const (
	// mostHeld is how many bytes of pixels the terminal has at once. Some keep 128 MiB
	// for a screen and Kitty 320 MB. They drop the oldest beyond that, also those that
	// are seen, and tell nobody.
	mostHeld = 112 << 20
	// mostKept is how many images it has. There are 61,200 numbers for them, and more
	// images than that could have room. It is well above mostWanted.
	mostKept = 2 * mostWanted
	// largest is that of one image, and longest how many pixels a side of it has. Kitty
	// takes no more.
	largest = 64 << 20
	longest = 10_000
	// ahead is how many screens away images are sent before they are seen.
	ahead = 3
	// partSize is about how much is written at once. A screen waits for that long.
	partSize = 16 << 10
	// dropsAtOnce is how many images are deleted at once, which takes 80 bytes at most for
	// each.
	dropsAtOnce = partSize / 80
	// bundle is how many bytes of pixels are sent in one go. Formulas are small, and
	// there can be hundreds.
	bundle = 4 << 20
	// calmTime is how long the size of the screen has to stay before images are sent
	// for it.
	calmTime = 300 * time.Millisecond
)

// supply is what the terminal has of the pictures, when it can put images in the place
// of characters. Bubble Tea would make and send them while it draws the screen, which
// then waits for that, and would send them again whenever they come back to it. So they
// are sent beside it, and stay for as long as there is room.
type supply struct {
	wire *wire
	seed maphash.Seed

	all   []*sent          // that the terminal has, or gets now
	whole map[fitted]*sent // the last of each that is there
	of    map[uint64]*sent // the last that is there of the same source

	high, low int // the last number
	busy      bool
	calm      timer // waits while the size of the screen changes
	turn      int   // counts what could change what is to be sent
	last      supplied
	views     int // that were drawn
}

// fitted is a picture in a box.
type fitted struct {
	sum        uint64
	cols, rows int
	cell       image.Point
}

// sent is an image that the terminal has.
type sent struct {
	fitted
	id     int
	size   image.Point // in pixels, less than the box has if there was no room
	source uint64
	stage  stage // when it was sent
	ready  bool
	used   int // the last view that it was in, or that was drawn before it came
}

func bytesOf(size image.Point) int { return size.X * size.Y * 4 }

// supplied is what it was last looked with for what is to be sent. It must not point to a
// document, which would stay in memory by that.
type supplied struct {
	top, room int
	turn      int
	stage     stage
}

func newSupply(w *wire) *supply {
	return &supply{
		wire: w, seed: maphash.MakeSeed(), whole: map[fitted]*sent{}, of: map[uint64]*sent{},
		high: 1 + rand.IntN(0xff), low: 0xf, //nolint:gosec // not a secret
	}
}

// tiled reports whether the images are put in the place of characters. A terminal could
// do that and yet the characters be two cells wide, by what this computer is told of them.
func (m *model) tiled() bool {
	return m.pictures.shows.Protocol == tea.ImageProtocolKitty && m.pen.Tileable()
}

func (s *supply) source(r render.Request) uint64 {
	r.Source.Reading = 0
	return maphash.Comparable(s.seed, struct {
		kind   string
		source render.Source
	}{r.Kind, r.Source})
}

// due is an image that is to be there.
type due struct {
	fitted
	size    image.Point
	request render.Request
}

// supplyPictures sends the next of the images that the terminal is to have. It is called
// after every message, and does nothing when nothing changed or while some are on their way.
func (m *model) supplyPictures() tea.Cmd {
	p := m.pictures
	s := p.supply
	if s.busy || s.wire.broken.Load() || s.calm.runs() || p.away || m.rush.quick || m.terminal.waits || !m.tiled() || m.doc().rows == nil {
		return nil
	}
	now := supplied{m.doc().top, m.geometry().room, s.turn, s.wire.stage()}
	if now == s.last {
		return nil
	}
	s.last = now
	s.forget()
	take, drops := s.next(m, m.due())
	if len(take)+len(drops) == 0 {
		return nil
	}
	s.busy = true
	return m.background(func() tea.Msg { return suppliedMsg{take, s.wire.supplies(m.ctx, take, drops)} })
}

// due are the images that the terminal is to have where one is now, the nearest first, and
// how large each is. It depends on nothing else, and all have room at once, so that none is
// ever sent and deleted by turns.
func (m *model) due() []due {
	d, l, room := m.doc(), m.pictures.look.Load(), m.geometry().room
	type placed struct {
		due
		away int
	}
	var list []placed
	for _, at := range d.rows.Pictures(d.top, d.top+room, mostWanted) {
		r, ok := d.pics.requests[at.Ref]
		away := at.Away(d.top, d.top+room)
		if !ok || away > ahead*room || at.Drawn.Stage != layout.Ready {
			continue
		}
		is := m.pictures.draws.Get(r)
		if is.Sum == 0 {
			continue // it is still to be drawn
		}
		f := fitted{is.Sum, min(at.Drawn.Cols, at.Width), at.Drawn.Rows, l.cell}
		list = append(list, placed{due{f, limited(f.box(), largest), r}, away})
	}
	slices.SortStableFunc(list, func(a, b placed) int { return a.away - b.away })
	shown, need := 0, 0
	known := map[fitted]bool{}
	list = slices.DeleteFunc(list, func(x placed) bool {
		if known[x.fitted] {
			return true
		}
		known[x.fitted] = true
		if x.away == 0 {
			shown, need = shown+1, need+bytesOf(x.size)
		}
		return false
	})
	out := make([]due, 0, len(list))
	left := mostHeld
	for _, x := range list {
		if x.away == 0 && need > mostHeld {
			x.size = limited(x.size, mostHeld/shown)
		}
		if left -= bytesOf(x.size); left < 0 {
			break
		}
		out = append(out, x.due)
	}
	return out
}

func (f fitted) box() image.Point { return image.Pt(f.cols*f.cell.X, f.rows*f.cell.Y) }

// limited is a size of the same shape that takes at most so many bytes.
func limited(size image.Point, most int) image.Point {
	f := min(1, math.Sqrt(float64(most)/float64(max(bytesOf(size), 1))), longest/float64(max(size.X, size.Y, 1)))
	if f == 1 {
		return size
	}
	return image.Pt(max(int(float64(size.X)*f), 1), max(int(float64(size.Y)*f), 1))
}

// good reports whether the terminal has x as it is to be.
func (s *supply) good(x due) bool {
	is := s.whole[x.fitted]
	return is != nil && is.size == x.size && is.stage == s.wire.stage()
}

// next are those of what is due that are sent now, and the numbers of those that go for
// them: only such as are not due themselves.
func (s *supply) next(m *model, all []due) (take []parcel, drops []int) {
	stays := map[*sent]bool{}
	for _, x := range all {
		if s.good(x) {
			stays[s.whole[x.fitted]] = true
		}
	}
	held, n := 0, 0
	for _, is := range s.all {
		held += bytesOf(is.size)
	}
	for _, x := range all {
		if s.good(x) {
			continue
		}
		is := m.pictures.draws.Get(x.request)
		if is.Picture == nil || is.Old || is.Sum != x.sum { // it is drawn again when it is nearer
			continue
		}
		size := bytesOf(x.size)
		if len(take) > 0 && n+size > bundle {
			break
		}
		source := s.source(x.request)
		for held+size > mostHeld || len(s.all) >= mostKept {
			at := s.leastNeeded(stays, x.fitted, source)
			if at < 0 {
				return take, drops
			}
			held -= bytesOf(s.all[at].size)
			drops = append(drops, s.all[at].id)
			s.remove(at)
		}
		n, held = n+size, held+size
		to := &sent{fitted: x.fitted, id: s.number(), size: x.size, source: source, used: s.views}
		s.all, stays[to] = append(s.all, to), true
		take = append(take, parcel{to, canvas{is.Picture.Image, x.cols, x.rows, x.cell, x.size}})
	}
	return take, drops
}

// leastNeeded finds what may go for an image, or -1: what was not seen for the longest time,
// and of what is seen the one that it takes the place of.
func (s *supply) leastNeeded(stays map[*sent]bool, f fitted, source uint64) int {
	least := -1
	rank := func(is *sent) (seen bool, other bool, used int) {
		seen = is.used == s.views && is.ready
		return seen, seen && is.fitted != f && is.source != source, is.used
	}
	for i, is := range s.all {
		if stays[is] {
			continue
		}
		if least < 0 {
			least = i
			continue
		}
		seen, other, used := rank(is)
		leastSeen, leastOther, leastUsed := rank(s.all[least])
		switch {
		case seen != leastSeen:
			if !seen {
				least = i
			}
		case other != leastOther:
			if !other {
				least = i
			}
		case used < leastUsed:
			least = i
		}
	}
	return least
}

func (s *supply) remove(at int) {
	is := s.all[at]
	s.all = slices.Delete(s.all, at, at+1)
	if s.whole[is.fitted] == is {
		delete(s.whole, is.fitted)
	}
	if s.of[is.source] == is {
		delete(s.of, is.source)
	}
}

// forget drops what went with the alternate screen.
func (s *supply) forget() {
	left := s.wire.stage().left
	for i, is := range slices.Backward(s.all) {
		if is.ready && is.stage.left != left {
			s.remove(i)
		}
	}
}

// number is one that no image has: there are many more than mostKept. The color of a
// character tells its lowest byte, where the first 16 can look different in each terminal,
// and a mark its highest. It begins anywhere, so that another program is not likely to have
// the same.
func (s *supply) number() int {
	for {
		if s.low++; s.low > 0xff {
			s.low, s.high = 0x10, s.high%0xff+1
		}
		id := s.high<<24 | s.low
		if !slices.ContainsFunc(s.all, func(is *sent) bool { return is.id == id }) {
			return id
		}
	}
}

// parcel is an image on its way.
type parcel struct {
	to *sent
	canvas
}

// suppliedMsg tells that what was on its way is there, or how much of it.
type suppliedMsg struct {
	parcels []parcel
	arrival arrival
}

// arrival is how many of the images came, and in which stage.
type arrival struct {
	came  int
	stage stage
}

// supplies sends images, one after the other, in the background. After each part it rests for
// as long as that took: a terminal that is slow has half of its time for the screens.
func (w *wire) supplies(ctx context.Context, parcels []parcel, drops []int) (is arrival) {
	stage, ok := w.begin(ctx)
	if is.stage = stage; !ok {
		return is
	}
	for ids := range slices.Chunk(drops, dropsAtOnce) {
		began := time.Now()
		w.drop(ids)
		time.Sleep(rest(began))
	}
	var next part
	came := 0 // with next
	send := func() bool {
		began := time.Now()
		if !w.send(stage, next) {
			return false
		}
		is.came, next = came, part{half: next.half}
		time.Sleep(rest(began))
		return true
	}
	for _, x := range parcels {
		commands := x.upload(x.to.id, w.wrap)
		next.begins = append(next.begins, x.to.id)
		for i, c := range commands {
			next.data = append(next.data, c...)
			if next.half = x.to.id; i == len(commands)-1 {
				next.half = 0
				came++
			}
			if len(next.data) >= partSize-len(c) && !send() {
				return is
			}
		}
	}
	if len(next.data) > 0 {
		send()
	}
	return is
}

func rest(began time.Time) time.Duration { return max(time.Since(began), time.Millisecond) }

func (m *model) onSupplied(msg suppliedMsg) {
	s := m.pictures.supply
	s.busy = false
	s.turn++
	if s.wire.broken.Load() {
		m.log.Warn("no more images are sent, as the terminal cannot be written to")
	}
	for i, x := range msg.parcels {
		if i < msg.arrival.came {
			x.to.ready, x.to.stage, x.to.used = true, msg.arrival.stage, s.views
			s.whole[x.to.fitted], s.of[x.to.source] = x.to, x.to
			continue
		}
		s.remove(slices.Index(s.all, x.to))
	}
	s.forget()
}

// calms has the images wait for the size of the screen to stay.
func (s *supply) calms() tea.Cmd {
	return s.calm.after(calmTime, func() tea.Cmd { return nil })
}

// tile puts the images into the lines of the screen. In the place of one that is not there
// yet comes what there is of the same source, cut to its box: it was made for another
// width or other colors.
func (m *model) tile(v *draw.View) {
	p := m.pictures
	s := p.supply
	s.views++
	if p.away || m.terminal.waits {
		return
	}
	left, cell := s.wire.stage().left, p.look.Load().cell
	for _, i := range v.Images {
		of, ok := i.Of.(pictured)
		if !ok {
			continue
		}
		is := s.whole[fitted{of.sum, i.Box.Dx(), i.Box.Dy(), cell}]
		if is == nil {
			is = s.of[s.source(of.request)]
		}
		if is == nil || is.stage.left != left {
			continue
		}
		is.used = s.views
		box := image.Rectangle{Min: i.Box.Min, Max: i.Box.Min.Add(image.Pt(is.cols, is.rows))}
		for _, part := range i.Parts {
			part = part.Intersect(box)
			for y := part.Min.Y; y < part.Max.Y; y++ {
				v.Lines[y] = m.pen.Tiles(v.Lines[y], part.Min.X, part.Dx(), draw.Tile{ID: is.id, Row: y - box.Min.Y, Col: part.Min.X - box.Min.X})
			}
		}
	}
}

// pictured is what draw.Image.Of is for a picture of a document.
type pictured struct {
	request render.Request
	sum     uint64
}
