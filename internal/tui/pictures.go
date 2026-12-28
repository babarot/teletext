package tui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/picture"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
)

// Pictures is a *picture.Pictures.
type Pictures interface {
	Want(pictures []picture.Want)
	Get(r render.Request) picture.State
	Close()
}

const (
	// lineOfText is how many pixels of an image or a diagram are as high as a
	// line, so that their letters are about as large as those around them.
	lineOfText = 22
	// mostCells is how many rows and columns a picture gets. The terminal can
	// tell 297 of them apart.
	mostCells = 256
	// mostWanted is how many pictures are asked for at once, those nearest to the
	// screen. A document can have hundreds of thousands, and all that are asked for
	// are gone through whenever another part of it is looked at.
	mostWanted = 2000
	// drawnEvery is how often at most the screen takes in what was drawn, and
	// drawnShare how much more time than that work took goes by in between.
	// One after the other, many pictures in one paragraph would have it made
	// anew for each.
	drawnEvery = 50 * time.Millisecond
	drawnShare = 20
)

// pictures is what the screen knows of the pictures of all documents.
type pictures struct {
	draws Pictures
	// look is read in the background as well, where rows are made.
	look  atomic.Pointer[look]
	shows tea.ImageSupportMsg // what the terminal answered, if it did
	told  bool                // nothing more is to come of that

	arrived  arrivals
	pace     pace
	readings int64 // the number of the last one
	last     asked
	looked   int // how many had arrived when it was looked for them last
	passed   *passed
	near     []nearby
	missing  render.Missing // the fonts that were told of
	away     bool
	supply   *supply
}

// look is all that pictures depend on, other than what they show. One that is
// in use does not change.
type look struct {
	known    bool // the terminal told what it can do
	protocol tea.ImageProtocol
	cell     image.Point // in pixels
	size     string
	remote   bool
	dark     bool
	fonts    render.Fonts
	colors   render.Colors
	// over is what pictures are mixed into, if the terminal cannot do it and the
	// text below them has no ground, and bands that headings have one.
	over  color.RGBA
	bands bool
}

// can tells whether the terminal can show images. It could draw them with half
// blocks, but nothing can be read then.
func (l *look) can() bool {
	return l.known && l.protocol != tea.ImageProtocolHalfBlocks
}

func newPictures(w *wire, start func(changed func(render.Request)) Pictures) *pictures {
	p := &pictures{supply: newSupply(w), arrived: arrivals{signal: make(chan struct{}, 1)}, pace: pace{seen: make(chan struct{}, 1)}}
	p.draws = start(p.arrived.add)
	p.look.Store(&look{})
	return p
}

// arrivals are the pictures that were drawn, until the screen takes them in.
type arrivals struct {
	mu     sync.Mutex
	list   []render.Request
	count  int // of all that ever arrived
	signal chan struct{}
}

func (a *arrivals) add(r render.Request) {
	a.mu.Lock()
	a.list = append(a.list, r)
	a.count++
	a.mu.Unlock()
	select {
	case a.signal <- struct{}{}:
	default:
	}
}

func (a *arrivals) number() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.count
}

func (a *arrivals) take() []render.Request {
	a.mu.Lock()
	defer a.mu.Unlock()
	list := a.list
	a.list = nil
	return list
}

// pace is how long the screen worked on the last pictures that arrived.
type pace struct {
	took   time.Duration // written before seen is sent to
	unseen bool
	seen   chan struct{}
}

// update is called where an update with pictures began.
func (p *pace) update(began time.Time) { p.took, p.unseen = time.Since(began), true }

// view is called where the screen was drawn, and counts that as well.
func (p *pace) view(began time.Time) {
	if p.unseen {
		p.took, p.unseen = p.took+time.Since(began), false
		p.seen <- struct{}{} // there is one wait for each
	}
}

// wait returns when the next pictures may come, or false at the end.
func (p *pace) wait(ctx context.Context) bool {
	began := time.Now()
	select {
	case <-p.seen:
	case <-ctx.Done():
		return false
	}
	select {
	case <-time.After(max(drawnEvery, drawnShare*p.took) - time.Since(began)):
		return true
	case <-ctx.Done():
		return false
	}
}

// drawnMsg tells of pictures that were drawn or that failed.
type drawnMsg struct{ pictures []render.Request }

// awaitDrawn waits for the next pictures. It is always on its way once.
func (m *model) awaitDrawn(first bool) tea.Cmd {
	p := m.pictures
	return m.background(func() tea.Msg {
		if !first && !p.pace.wait(m.ctx) {
			return nil
		}
		select {
		case <-p.arrived.signal:
			return drawnMsg{p.arrived.take()}
		case <-m.ctx.Done():
			return nil
		}
	})
}

func (m *model) onDrawn(msg drawnMsg) tea.Cmd {
	p := m.pictures
	for _, d := range m.all() {
		var refs []layout.Ref
		for _, r := range msg.pictures {
			refs = append(refs, d.pics.refs[r]...)
		}
		if len(refs) > 0 && d.rows != nil {
			d.keepPlace(m, func() { d.rows.Refresh(refs...) })
		}
	}
	p.supply.turn++
	missing := p.missing
	for _, r := range msg.pictures {
		if s := p.draws.Get(r); s.Picture != nil && !s.Old && r.Fonts == p.look.Load().fonts {
			missing.Latin = missing.Latin || s.Picture.Missing.Latin
			missing.Japanese = missing.Japanese || s.Picture.Missing.Japanese
		}
	}
	if missing != p.missing {
		p.missing = missing
		m.warn(aboutFonts, notFound(missing, p.look.Load().fonts))
	}
	return m.awaitDrawn(false)
}

// notFound tells of fonts that are not on this computer.
func notFound(is render.Missing, of render.Fonts) text.Line {
	latin, japanese := text.Name(of.Latin), text.Name(of.Japanese)
	switch {
	case is.Latin && is.Japanese && of.Latin != of.Japanese:
		return text.Concat(text.Const("Fonts not found: "), latin, text.Const(", "), japanese)
	case is.Latin:
		return text.Concat(text.Const("Font not found: "), latin)
	case is.Japanese:
		return text.Concat(text.Const("Font not found: "), japanese)
	}
	return text.Line{}
}

// onImages takes in what the terminal can do, and how large its cells are.
func (m *model) onImages(msg tea.ImageSupportMsg) {
	m.pictures.shows, m.pictures.told = msg, true
	m.doc().keepPlace(m, m.relook) // there can be a row less for the text
}

// relook has the pictures follow the settings, the theme and the terminal. Those
// there are stay until they are drawn again.
func (m *model) relook() {
	p, s := m.pictures, m.settings
	is := look{
		known: p.shows.Protocol != tea.ImageProtocolAuto, protocol: p.shows.Protocol,
		cell: image.Pt(max(p.shows.CellWidth, 1), max(p.shows.CellHeight, 1)),
		size: s.Images.Size, remote: s.Images.Remote, dark: m.theme.Dark,
		fonts: render.Fonts(s.Fonts), colors: render.Colors(m.theme.Diagram),
	}
	// Bubble Tea mixes them into the ground of the text, or else into black. A
	// ground that the terminal did not tell is the guess that the colors of
	// diagrams are made for as well
	if is.protocol == tea.ImageProtocolSixel && m.theme.Page.Ground == nil {
		is.over, is.bands = m.theme.Back, s.Text.Headings == "band"
	}
	was := p.look.Load()
	if is == *was {
		return
	}
	p.look.Store(&is)
	if is.fonts != was.fonts {
		p.missing = render.Missing{}
		m.warn(aboutFonts, text.Line{})
	}
}

// inView is what a document knows of its pictures.
type inView struct {
	refs     map[render.Request][]layout.Ref // the places that each is for
	requests map[layout.Ref]render.Request   // and the other way around
	look     *look                           // that the rows were asked with last
	// files tells apart the readings of the files that a version of the
	// document names. There are two versions while one takes the place of the
	// other.
	files [2]struct {
		of     *doc.Doc
		number *atomic.Int64 // it is used in the background as well
	}
}

// reading is the number for a version of the document. No other version has the
// same, nor has another document: what was drawn is there for all of them, and
// one that is read later may find another file.
func (d *document) reading(p *pictures, of *doc.Doc) *atomic.Int64 {
	files := &d.pics.files
	for _, f := range files {
		if f.of == of {
			return f.number
		}
	}
	at := 0
	if files[at].of == d.doc { // it stays, however many new ones are given up
		at = 1
	}
	files[at].of, files[at].number = of, new(atomic.Int64)
	files[at].number.Store(p.nextReading())
	return files[at].number
}

func (p *pictures) nextReading() int64 {
	p.readings++
	return p.readings
}

// readAgain has the images be read again, for a document that was, and that says
// the same as before.
func (d *document) readAgain(m *model) {
	d.reading(m.pictures, d.doc).Store(m.pictures.nextReading())
	m.pictures.last = asked{}
	d.keepPlace(m, func() { d.rows.Refresh() }) // those in a fold too, which nobody would tell later
}

// source makes requests of the pictures of one version of a document. Nothing in
// it changes, so it can be used in the background.
type source struct {
	pictures *pictures
	of       *doc.Doc
	dir      string
	images   map[string]string
	reading  *atomic.Int64
}

func (d *document) source(m *model, of *doc.Doc) source {
	return source{m.pictures, of, d.src.Dir, d.src.Images, d.reading(m.pictures, of)}
}

// request is what to ask for a picture, or without ok how it is shown when there
// is nothing to ask for.
func (s source) request(l *look, a layout.Ask) (r render.Request, instead layout.Drawn, ok bool) {
	fails := func(why text.Line) (render.Request, layout.Drawn, bool) {
		return render.Request{}, layout.Drawn{Stage: layout.Failed, Why: why}, false
	}
	switch {
	case !l.known:
		return r, layout.Drawn{}, false
	case !l.can():
		return fails(text.Const("This terminal cannot show images"))
	}
	r = render.Request{
		Scale: float64(l.cell.Y) / lineOfText, Fonts: l.fonts,
		Max: image.Pt(min(a.Width, mostCells)*l.cell.X, mostCells*l.cell.Y),
	}
	img := -1
	b := a.Block
	if !l.grounded(a) {
		r.Over = l.over
	}
	switch {
	case a.Span >= 0 && b.Spans[a.Span].Image >= 0:
		img = int(b.Spans[a.Span].Image)
	case a.Span >= 0:
		sp := b.Spans[a.Span]
		r.Kind, r.Source.Data, r.Cell, r.Scale = render.KindInlineMath, b.Text[sp.From:sp.To], l.cell, 0
	case b.Picture.Kind == doc.FromImage:
		img = b.Picture.Image
	case b.Picture.Kind == doc.FromMermaid:
		r.Kind, r.Source.Data = render.KindMermaid, b.Text
	default:
		r.Kind, r.Source.Data = render.KindMath, b.Text
	}
	if img < 0 {
		r.Colors = l.colors
		switch l.size {
		case "small":
			r.Scale *= 0.8
		case "large":
			r.Scale *= 1.3
		}
		return r, layout.Drawn{}, true
	}
	if a.Span >= 0 && r.Over.A != 0 {
		// Made smaller by Bubble Tea, it would have edges that are half clear
		r.Cell = l.cell
	}
	i := s.of.Images[img]
	r.Kind, r.Width = render.KindImage, widthOf(i.Width, float64(r.Max.X)/r.Scale)
	src := i.Src
	if l.dark && i.Dark != "" {
		src = i.Dark
	} else if !l.dark && i.Light != "" {
		src = i.Light
	}
	var found bool
	if r.Source, found = s.find(src); !found {
		return fails(text.Line{})
	}
	if r.Source.URL != "" && !l.remote {
		return fails(text.Const("Images from the web are turned off (images.remote)"))
	}
	return r, layout.Drawn{}, true
}

// grounded tells whether the text below a picture has a ground of its own, where
// Bubble Tea mixes the picture into that. What is chosen has one only for a
// while, and a picture is not drawn again for that.
func (l *look) grounded(a layout.Ask) bool {
	if a.Span >= 0 && a.Block.Spans[a.Span].Style&(doc.Mark|doc.CodeSpan|doc.Kbd) != 0 {
		return true
	}
	return l.bands && a.Block.Kind == doc.Heading
}

// widthOf reads the width that a tag asks for, in pixels, where all is as wide
// as the text.
func widthOf(s string, all float64) int {
	s = strings.TrimSpace(s)
	number, percent := strings.CutSuffix(s, "%")
	n, err := strconv.ParseFloat(strings.TrimSuffix(number, "px"), 64)
	if err != nil || !(n > 0) {
		return 0
	}
	if percent {
		n *= all / 100
	}
	return max(int(min(n, 1e5)), 1)
}

// find tells where an image is. It does not look whether it is there.
func (s source) find(src string) (render.Source, bool) {
	src = strings.TrimSpace(src)
	if data, ok := s.images[src]; ok {
		return render.Source{Data: data}, true
	}
	if strings.HasPrefix(src, "//") {
		src = "https:" + src
	}
	path := src
	if u, err := url.Parse(src); err == nil {
		switch strings.ToLower(u.Scheme) {
		case "http", "https":
			return render.Source{URL: src}, true
		case "":
			path = u.Path
		default:
			return render.Source{}, false
		}
	}
	if path == "" || strings.ContainsRune(path, 0) {
		return render.Source{}, false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.dir, path)
	}
	return render.Source{File: filepath.Clean(path), Reading: int(s.reading.Load())}, true
}

// drawn is what there is of a picture, for the layout.
func (s source) drawn(a layout.Ask) layout.Drawn {
	l := s.pictures.look.Load()
	r, instead, ok := s.request(l, a)
	if !ok {
		return instead
	}
	return s.pictures.drawn(l, r, a.Span >= 0)
}

func (p *pictures) drawn(l *look, r render.Request, inText bool) layout.Drawn {
	is := p.draws.Get(r)
	if is.Failed {
		return layout.Drawn{Stage: layout.Failed, Why: is.Reason}
	}
	if is.Size.X <= 0 || is.Size.Y <= 0 {
		return layout.Drawn{}
	}
	size := is.Size
	if is.Old { // it was drawn for another room
		f := min(1, float64(r.Max.X)/float64(size.X), float64(r.Max.Y)/float64(size.Y))
		size = image.Pt(max(int(float64(size.X)*f), 1), max(int(float64(size.Y)*f), 1))
	}
	cols, rows := layout.Cells(size, l.cell, inText)
	return layout.Drawn{Stage: layout.Ready, Cols: cols, Rows: rows, Old: is.Old}
}

// asked is what the pictures were asked for with. While it stays the same, the
// nearest to the screen are the same.
type asked struct {
	of    *document
	docs  int
	rows  *layout.Layout
	n     int // of rows
	look  *look
	part  int          // of the document, by half screens
	shown []layout.Ref // the pictures on the screen, and as -1 all its blocks
}

func (a asked) is(b asked) bool {
	return a.moved(b) && a.part == b.part && slices.Equal(a.shown, b.shown)
}

// passed is where one was last, when nobody asked for the pictures there.
type passed struct{ top, room int }

// moved reports whether it is at most another part of the same document that is
// looked at.
func (a asked) moved(b asked) bool {
	return a.of == b.of && a.docs == b.docs && a.rows == b.rows && a.n == b.n && a.look == b.look
}

// nearby is a picture that is less than a screen away.
type nearby struct {
	request    render.Request
	cols, rows int
}

// askPictures has the pictures be drawn that are needed now. It is called after
// every message, and does nothing when nothing changed. Where one only passes by
// before there is a screen, it is left to that. It is not when a picture has arrived:
// that can change the rows, and so how far the next step goes. Where one was is kept
// for that, so that the picture is found at the same step as if there were a screen
// for each.
func (m *model) askPictures() {
	d := m.doc()
	if m.terminal.waits { // they would be drawn for a guess of its colors
		return
	}
	if m.rush.quick && !m.pictures.arrivedSince() && d.pics.look == m.pictures.look.Load() && m.pictures.last.moved(m.asking(d)) {
		m.pictures.passed = &passed{d.top, m.geometry().room}
		return
	}
	// What is there already changes the rows, and so what is near
	for range 3 {
		if !m.askOnce(d) {
			return
		}
	}
}

// asking is what the pictures are asked for with, but for the part of the document.
func (m *model) asking(d *document) asked {
	is := asked{of: d, docs: len(m.all()), rows: d.rows, look: m.pictures.look.Load()}
	if d.rows != nil {
		is.n = d.rows.Len()
	}
	return is
}

// arrivedSince reports whether pictures arrived since it was looked for them.
func (p *pictures) arrivedSince() bool { return p.arrived.number() != p.looked }

// seen tells what is on the screen from a row on: the part of the document, by half
// screens, and the places of the pictures.
func (d *document) seen(top, room int) (part int, shown []layout.Ref) {
	part = top / max(room/2, 1)
	if d.rows == nil || !d.rows.HasPictures() {
		return part, nil
	}
	on := map[layout.Ref]bool{}
	add := func(is layout.Ref) {
		if !on[is] {
			on[is] = true
			shown = append(shown, is)
		}
	}
	for _, r := range d.rows.Rows(top, top+room) {
		if r.Block != nil {
			add(layout.Ref{Block: r.Block, Span: -1})
		}
		for _, s := range r.Segs {
			if s.Pic != nil {
				add(s.Pic.Ref)
			}
		}
	}
	return part, shown
}

// shownFirst are all documents, with the one that is shown before the others.
func (m *model) shownFirst() []*document {
	d := m.doc()
	docs := []*document{d}
	for _, other := range m.all() {
		if other != d {
			docs = append(docs, other)
		}
	}
	return docs
}

// askOnce reports whether the rows changed.
func (m *model) askOnce(d *document) bool {
	p := m.pictures
	l := p.look.Load()
	if d.pics.look != l && d.rows != nil { // rows that were just made can be of the look before
		d.keepPlace(m, func() { d.rows.Refresh() })
		d.pics.look = l
	}

	room := m.geometry().room
	now := m.asking(d)
	now.part, now.shown = d.seen(d.top, room)
	before := p.last
	if p.passed != nil && before.moved(now) {
		before.part, before.shown = d.seen(p.passed.top, p.passed.room)
	}
	stays := now.is(before) // nobody would look for what has arrived
	if stays && (m.rush.quick || now.is(p.last)) {
		return false
	}
	if !stays {
		p.looked = p.arrived.number()
	}
	p.last, p.near, p.passed = now, nil, nil
	p.supply.turn++

	var wants []picture.Want
	var stale []layout.Ref
	shown := map[layout.Ref]bool{}
	for _, is := range now.shown {
		shown[is] = true
	}
	left := mostWanted
	for _, of := range m.shownFirst() {
		of.pics.refs, of.pics.requests = map[render.Request][]layout.Ref{}, map[layout.Ref]render.Request{}
		if of.rows == nil || left <= 0 {
			continue
		}
		src := of.source(m, of.doc)
		near := of.rows.Pictures(of.top, of.top+room, left)
		left -= len(near)
		for _, at := range near {
			r, _, ok := src.request(l, at.Ask)
			if !ok {
				continue
			}
			of.pics.refs[r] = append(of.pics.refs[r], at.Ref)
			of.pics.requests[at.Ref] = r
			away := at.Away(of.top, of.top+room)
			if of == d && away == 0 && !shown[at.Ref] {
				away = 1 // only words are there, for now or as it is too large for a cell
			}
			wants = append(wants, picture.Want{Request: r, Rows: away, Behind: of != d})
			if of != d {
				continue
			}
			if away > 0 && away <= room && at.Drawn.Stage == layout.Ready {
				p.near = append(p.near, nearby{r, min(at.Drawn.Cols, at.Width), at.Drawn.Rows})
			}
			// It may have been drawn, or have failed, for another place, which
			// tells nobody here. While nothing is known, the room for it stays.
			// One that has an end is looked at when it is near: there can be
			// many of them.
			if away > room && at.Drawn.Stage != layout.Waiting && !at.Drawn.Old {
				continue
			}
			if is := p.drawn(l, r, at.Span >= 0); is.Stage != layout.Waiting && is != at.Drawn {
				stale = append(stale, at.Ref)
			}
		}
	}
	p.draws.Want(wants)
	if len(stale) == 0 || stays {
		return false
	}
	d.keepPlace(m, func() { d.rows.Refresh(stale...) })
	p.supply.turn++
	return true
}

// leave has no image be on the screen any more, for a program that takes the terminal
// over for a while, and back has them be there again. The terminal is rid of them once
// it is given away.
func (p *pictures) leave() { p.away = true }
func (p *pictures) back()  { p.away = false }

// place finds the pictures on a row of the screen, which starts at column x.
// Each is there once, however many of its rows are seen.
func (m *model) place(v *draw.View, d *document, r layout.Row, x, y int, on map[layout.Ref]bool) {
	for _, s := range r.Segs {
		if s.Pic != nil && !on[s.Pic.Ref] {
			on[s.Pic.Ref] = true
			is := picture.State{}
			req, ok := d.pics.requests[s.Pic.Ref]
			if ok {
				is = m.pictures.draws.Get(req)
			}
			if is.Picture != nil || ok && m.tiled() { // the terminal can have it still
				g := m.geometry()
				box := image.Rect(x, y-s.Pic.Row, x+s.Pic.Cols, y-s.Pic.Row+s.Pic.Rows)
				part := box.Intersect(image.Rect(g.x, g.above, g.x+g.w-barCells, g.above+g.room))
				img := draw.Image{Box: box, Parts: []image.Rectangle{part}, Of: pictured{req, is.Sum}}
				if is.Picture != nil {
					img.Image = is.Picture.Image
				}
				v.Images = append(v.Images, img)
			}
		}
		x += m.pen.Width(s.Text)
	}
}

// images are those of a screen, as Bubble Tea gets them.
func (m *model) images(v draw.View) []tea.Image {
	p := m.pictures
	if p.away || m.terminal.waits || m.tiled() {
		return nil
	}
	overlaid := p.shows.Protocol == tea.ImageProtocolSixel || p.shows.Protocol == tea.ImageProtocolITerm2
	var out []tea.Image
	for _, i := range v.Images {
		for _, part := range i.Parts {
			if part.Empty() {
				continue
			}
			img := tea.Image{Image: i.Image, X: i.Box.Min.X, Y: i.Box.Min.Y, Width: i.Box.Dx(), Height: i.Box.Dy(), Clip: &part}
			if overlaid {
				// Bubble Tea does not see that another part of it is at the
				// same place, unless it is another image
				img.Key = fmt.Sprintf("%p %v", i.Image, part.Min.Sub(i.Box.Min))
			}
			out = append(out, img)
		}
	}
	if overlaid {
		return out
	}
	// A Kitty that cannot be given tiles. Those near the screen stay with the terminal, so
	// that they need not be sent again when one comes back to them
	for _, n := range p.near {
		if is := p.draws.Get(n.request); is.Picture != nil {
			out = append(out, tea.Image{Image: is.Picture.Image, Width: n.cols, Height: n.rows, Clip: &image.Rectangle{}})
		}
	}
	return out
}
