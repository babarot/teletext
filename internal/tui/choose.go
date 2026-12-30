package tui

import (
	"image"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/files"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// checkTime is how long one waits to be told what a file is now, and
	// readTime until a document that was chosen is there. After that the version
	// that was read before is better than none: the disk may not answer at all.
	checkTime = time.Second
	readTime  = 5 * time.Second
)

// choosing is what a document has for coming to the screen and going from it.
type choosing struct {
	// coming tells that it was chosen, and is not known to be as its file is
	// now, or has no rows for the screen of now. None of it is shown until then.
	coming bool
	slow   bool // that takes long
	late   bool // and so long that the version from before is to do
	// unsure tells that the version on the screen may not be that of the file.
	unsure   bool
	tried    bool        // the file as it was found last could not be read
	failed   files.Stamp // the version that could not be, or the one that was there then
	checking *job
	unfound  text.Line // that the heading to begin at is not there, until told

	patient, asks, comes timer
}

// kept is the text of the document before, as it was drawn. It is there while the
// next one comes: an empty screen between the two would flicker.
type kept struct {
	lines []draw.Line
	// images are where they were when the first of lines was at row 0.
	images []draw.Image
	h      int
	x, w   int // of the geometry then
	theme  theme.Theme
	pen    draw.Pen
}

// nowMsg tells what a file is at the moment that its document was chosen.
type nowMsg struct {
	of    *document
	job   *job
	found files.Found
	ok    bool // it is not being written
}

// choose has the tab of d be the chosen one. Nothing else changes which one is.
func (m *model) choose(d *document) tea.Cmd {
	m.tabs.free, m.tabs.asked, m.tabs.slides = false, false, true
	if d == m.shown {
		return nil
	}
	return m.bring(d, func() { m.shown, m.aside = d, nil })
}

// bring has d take the place of the document on the screen, which goes to the
// back. That it is d that is shown is what change does.
func (m *model) bring(d *document, change func()) tea.Cmd {
	was := m.doc()
	m.leaves++
	was.left = m.leaves
	m.endSearch()
	m.unpick()
	m.stopFollowing()
	m.keep()
	kept := m.keepDoc(was, nil, false)
	var left tea.Cmd
	if was == m.sample || slices.Contains(m.docs, was) {
		left = was.leave(m)
	} else {
		was.drop()
		m.bulk = slices.DeleteFunc(m.bulk, func(d *document) bool { return d == was })
	}
	change()
	m.reveal()
	// None of this is about the next one
	m.press, m.tabs.grip = press{}, tabGrip{}
	m.bar.grip, m.bar.left, m.bar.moved = draw.Grip{}, 0, false
	m.bar.next.stop()
	m.message.result = text.Line{}
	m.lost.of = nil
	m.warn(aboutHeading, text.Line{})
	m.warn(aboutEditor, text.Line{})
	m.warn(aboutLink, text.Line{})
	return tea.Batch(kept, left, d.enter(m))
}

// keep takes the text off the screen that is to stay until that of the next
// document is there.
func (m *model) keep() {
	if m.doc().coming || m.terminal.waits {
		return // what is on the screen is no text of it
	}
	v, g := m.blank(m.theme.Page.Ground), m.geometry()
	m.drawText(&v)
	k := &kept{lines: v.Lines[min(g.above, m.h):], h: m.h, x: g.x, w: g.w, theme: m.theme, pen: m.pen}
	for _, i := range v.Images {
		k.images = append(k.images, i.Move(-g.above))
	}
	m.kept = k
}

// drawComing draws what is there until the text of the document is. Nothing of it
// can be pressed.
func (m *model) drawComing(v *draw.View) {
	g, k := m.geometry(), m.kept
	switch {
	case g.room == 0:
	case m.doc().slow:
		m.put(v, g.above+m.lead(), m.left(m.textWidth()), m.pen.Line(draw.Run{
			Text: text.Const("Loading…"), Ink: m.theme.Muted, Ground: m.theme.Page.Ground,
		}))
	case k != nil && k.h == m.h && k.x == g.x && k.w == g.w && k.theme == m.theme && k.pen == m.pen:
		copy(v.Lines[g.above:], k.lines)
		for _, i := range k.images {
			v.Images = append(v.Images, i.Move(g.above).In(image.Rect(g.x, g.above, g.x+g.w, g.above+g.room)))
		}
	}
}

// enter begins to bring the document to the screen: it looks whether the file is
// still the version that was read, and has the rows be those for the screen of
// now. Once that is done, arrive shows it.
func (d *document) enter(m *model) tea.Cmd {
	d.coming = true
	d.warn(m)
	cmds := []tea.Cmd{
		d.patient.after(patience, func() tea.Cmd {
			d.slow = true
			m.kept = nil
			return nil
		}),
		d.comes.after(readTime, func() tea.Cmd {
			d.late = true // arrive does the rest
			return nil
		}),
	}
	if d.basis != nil && d.doc == nil {
		return tea.Batch(append(cmds, d.resume(m))...)
	}
	if d.doc == nil && d.err == nil {
		if d.loading == nil { // else it can be read only once, and is
			cmds = append(cmds, d.open(m))
		}
		return tea.Batch(cmds...)
	}
	if d.rows != nil && d.held != nil {
		d.settle(m) // there may be room for more rows now, or for less
	}
	if d.reviving != nil && d.rows != nil {
		cmds = append(cmds, d.resume(m))
	}
	return tea.Batch(append(cmds, d.layOut(m), d.check(m))...)
}

// check looks what the file is now. To wait for the next look that is on its way
// would show for a moment what is there no more.
func (d *document) check(m *model) tea.Cmd {
	if d.src.Look == nil {
		return nil
	}
	if d.looking != nil {
		d.looking.end()
		d.looking = nil
	}
	giveUp(&d.checking)
	j, known := m.newJob(), d.there
	d.checking = j
	return tea.Batch(
		m.background(func() tea.Msg {
			found, ok := files.Now(j.ctx, d.lookAt(j.ctx), known)
			return nowMsg{d, j, found, ok}
		}),
		d.asks.after(checkTime, func() tea.Cmd {
			j.end()
			d.checking = nil
			return d.cannotTell(m)
		}),
	)
}

func (d *document) onNow(m *model, msg nowMsg) tea.Cmd {
	if msg.job != d.checking {
		return nil
	}
	giveUp(&d.checking)
	d.asks.stop()
	// That a file is gone is not taken from this: one that is replaced can be
	// gone for as long. Whoever follows it finds out.
	if !msg.ok || msg.found.Err != nil && !msg.found.Same(d.there) {
		return d.cannotTell(m)
	}
	d.there, d.tried = msg.found, false
	if !d.due() {
		d.unsure = false
	}
	return d.catchUp(m)
}

// cannotTell is for a file that is being written, may be gone, or does not
// answer. It is followed until it is known what it is, and not read before.
func (d *document) cannotTell(m *model) tea.Cmd {
	d.tried = true
	if d.doc != nil && (d.coming || d.aim != nil && d.aim.sure) {
		d.unsure = true
	}
	return d.follow(m, files.Found{})
}

// arrive shows the document that was chosen, if all that it needs is there.
func (m *model) arrive() {
	d := m.doc()
	if !d.coming {
		return
	}
	waits := d.checking != nil || d.loading != nil || d.next != nil
	switch {
	case d.recalling != nil && !d.late: // and then it goes to its place later
	case waits && d.late && d.rows != nil && d.plan == m.plan():
		d.unsure = true
		m.show()
	case waits || d.laying != nil:
	case d.rows != nil && d.plan == m.plan(), !d.had() && d.err != nil:
		m.show()
	}
}

func (m *model) show() {
	m.doc().hasCome()
	m.kept = nil
}

func (d *document) hasCome() {
	d.coming, d.slow, d.late = false, false, false
	d.patient.stop()
	d.asks.stop()
	d.comes.stop()
}

// warn tells what is wrong with the document since it was in the back.
func (d *document) warn(m *model) {
	if d.unfound.String() != "" {
		m.warn(aboutHeading, d.unfound)
		d.unfound = text.Line{}
	}
}

// leave has the document go to the back as it was seen last.
func (d *document) leave(m *model) tea.Cmd {
	if d.rows != nil {
		at := d.reads(m)
		d.held = &at
	}
	d.hasCome()
	d.unsure, d.edited = false, nil
	if d.aim != nil && (!d.aim.sure || d.aim.in != nil) { // else it was asked for, and is gone to later
		d.aim = nil
	}
	if d.src.Look == nil {
		return nil // it cannot be read again
	}
	d.halt()
	if d.rows == nil && d.away != nil { // it was not there again yet
		d.empty()
	} else if d.rows == nil && (d.doc != nil || d.err == nil) { // as if it had not been chosen
		giveUp(&d.looking)
		d.doc, d.err, d.found = nil, nil, map[doc.Key]bool{}
		d.came = nil
		d.stamp, d.there, d.tried, d.recalled = files.Stamp{}, files.Found{}, false, false
		return nil
	}
	if d.looking == nil {
		return d.follow(m, d.there)
	}
	return nil
}

// halt ends what goes on for the document, but not that it is followed. A version
// that is on its way is given up: it would take the place of the one that was
// read, and what is not in it could not be found again in the one after.
func (d *document) halt() {
	giveUp(&d.checking)
	giveUp(&d.recalling)
	giveUp(&d.loading)
	if d.laying != nil {
		d.laying.end()
		d.laying = nil
	}
	if v := d.next; v != nil {
		d.stamp, d.next = v.stamp, nil
		if d.err == nil { // else there is news since it was read
			d.err = v.err
		}
	}
}

// drop ends all that goes on for a document that is closed.
func (d *document) drop() {
	d.hasCome()
	if d.closed != nil {
		d.closed()
		d.closed = nil
	}
	giveUp(&d.checking)
	giveUp(&d.recalling)
	giveUp(&d.loading)
	giveUp(&d.looking)
	if d.laying != nil {
		d.laying.end()
		d.laying = nil
	}
	if d.finding != nil {
		d.finding.end()
		d.finding = nil
	}
}

// giveUp ends a job, and what it still sends is not taken in.
func giveUp(j **job) {
	if *j != nil {
		(*j).end()
		*j = nil
	}
}
