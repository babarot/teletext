package layout

import (
	"math"
	"strings"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
)

// piece is a part of a line of text that is drawn in one way.
type piece struct {
	// s is what is drawn, not fit for it yet. That of a block is a part of its
	// text, from byte off on.
	s string
	// off and n are the bytes of the text it is or stands for. off is -1 for
	// what the author did not write.
	off, n int32
	whole  bool // s is not s[off:off+n] of the text, but stands for all of it
	glued  glued
	role   Role
	style  doc.Style
	link   int32
	pic    *Pic // a picture instead of s
}

// glued tells of a space that belongs to what is beside it.
type glued uint8

const (
	loose glued = iota
	toNext
	toLast
)

// spot is a byte of a piece.
type spot struct{ piece, at int32 }

// row is where a row starts and ends in the pieces, or a picture that has rows
// of its own.
type row struct {
	from, to spot
	off      int32 // the byte of the text it starts at
	tall     int16 // the rows of the picture at from
	// inside is how many bytes the whole piece stands for that it starts in the
	// middle of.
	inside uint16
}

// side is what matters of a character for ending a row next to it.
type side struct {
	r     rune
	wide  bool // of a script without spaces, or a picture
	glued glued
}

// ends reports whether a row can end between two characters without a space
// between them, and endsAtSpace whether one can with a space there. A closing
// mark does not start a row, nor an opening one end it.
func ends(a, b side) bool {
	return (a.wide || b.wide) && endsAtSpace(a, b) &&
		!strings.ContainsRune(notFirstBeside, b.r) && !strings.ContainsRune(notLastBeside, a.r)
}

func endsAtSpace(a, b side) bool {
	return a.glued != toNext && b.glued != toLast &&
		!strings.ContainsRune(notFirst, b.r) && !strings.ContainsRune(notLast, a.r)
}

// wrap breaks pieces into rows of at most width cells: at a space, next to a
// character of a script without spaces, or where there is neither, in the
// middle of a word. A newline in the text of the block ends a row too. off is
// where a row is said to start that has nothing of the text before it. It goes
// through the text once.
func wrap(out []row, pieces []piece, off, width int, pen Pen) []row {
	w := wrapper{out: out, off: int32(off), row: row{off: int32(off)}}
	for i := range pieces {
		p := &pieces[i]
		if p.off >= 0 {
			w.off = p.off
		}
		if p.pic != nil {
			w.picture(int32(i), p, width)
			w.off = p.off + p.n
			continue
		}
		r := reader{pen: pen, s: p.s}
		for at := 0; at < len(p.s); {
			here := spot{int32(i), int32(at)}
			if p.off >= 0 && !p.whole {
				w.off = p.off + int32(at)
				if p.s[at] == '\n' {
					if w.some || !w.shown {
						w.end(here)
					}
					at++
					w.off++
					w.begin(spot{int32(i), int32(at)}, w.off)
					w.fresh = true
					continue
				}
			}
			g := r.next(at).fitted(width)
			w.inside = 0
			if p.whole && at > 0 {
				w.inside = uint16(min(p.n, math.MaxUint16))
			}
			if p.style&doc.NoteRef != 0 && at == 0 {
				w.mark(here)
			}
			if g.r == ' ' && g.n == 1 && p.glued == loose {
				w.space(here)
			} else {
				w.add(here, side{g.r, unspaced(g.r) || g.cells == 2, p.glued}, g.cells, width)
			}
			at += g.n
		}
		if p.off >= 0 {
			w.off = p.off + p.n
		}
	}
	last := spot{int32(len(pieces)), 0}
	if w.some || w.fresh || len(w.out) == len(out) {
		w.end(last)
	}
	return w.out
}

type wrapper struct {
	out    []row
	off    int32  // the byte of the text that is looked at
	inside uint16 // set in the middle of a whole piece, as in row

	row   row
	some  bool // the row has something in it
	fresh bool // a row is due even without anything in it
	went  bool // the row goes on from the one before
	shown bool // nothing but a picture was before
	used  int
	last  side

	spaces int  // before what is looked at
	before spot // where they start

	// The last place where the row can end.
	stop       bool
	to         spot
	next       row
	usedToNext int

	// The last mark of a footnote with nothing before it to end the row at. It is
	// better there than in the middle of that mark.
	marked     bool
	markAt     row
	usedToMark int
}

func (w *wrapper) begin(at spot, off int32) {
	w.row = row{from: at, off: off}
	w.some, w.fresh, w.went, w.shown, w.used, w.spaces, w.stop, w.marked = false, false, false, false, 0, 0, false, false
}

// end ends the row, without the spaces at its end.
func (w *wrapper) end(at spot) {
	if w.spaces > 0 {
		at = w.before
	}
	w.put(at)
}

func (w *wrapper) put(to spot) {
	w.row.to = to
	w.out = append(w.out, w.row)
}

func (w *wrapper) space(at spot) {
	if !w.some && w.went {
		return // the row before ended here
	}
	if !w.some && w.spaces == 0 {
		w.row = row{from: at, off: w.off, inside: w.inside}
	}
	if w.spaces == 0 {
		w.before = at
	}
	w.spaces++
	w.used++
}

// mark is called before a mark of a footnote.
func (w *wrapper) mark(at spot) {
	if w.some && w.spaces == 0 {
		w.marked, w.markAt, w.usedToMark = true, row{from: at, off: w.off}, w.used
	}
}

func (w *wrapper) add(at spot, s side, cells, width int) {
	here := row{from: at, off: w.off, inside: w.inside}
	switch {
	case !w.some:
		if w.spaces == 0 {
			w.row = here
		}
	case w.spaces > 0:
		if endsAtSpace(w.last, s) {
			w.stop, w.to, w.next, w.usedToNext = true, w.before, here, w.used
		}
	case ends(w.last, s):
		w.stop, w.to, w.next, w.usedToNext = true, at, here, w.used
	}
	for w.used+cells > width && (w.some || w.spaces > 0) {
		if !w.stop && w.marked {
			w.stop, w.to, w.next, w.usedToNext = true, w.markAt.from, w.markAt, w.usedToMark
		}
		if w.stop {
			w.usedToMark -= w.usedToNext
			w.marked = w.marked && w.usedToMark > 0
			w.put(w.to)
			w.row, w.used, w.stop = w.next, w.used-w.usedToNext, false
			if w.next.from == at {
				w.some, w.spaces = false, 0
			}
		} else {
			if w.spaces > 0 {
				w.put(w.before)
			} else {
				w.put(at)
			}
			w.row, w.used, w.some, w.spaces, w.marked = here, 0, false, 0, false
		}
		w.went = true
	}
	w.some, w.spaces, w.last = true, 0, s
	w.used += cells
}

// picture adds one that is a character of the line, or one with rows of its
// own.
func (w *wrapper) picture(i int32, p *piece, width int) {
	at := spot{i, 0}
	w.inside = 0
	if p.pic.Rows == 1 {
		w.add(at, side{wide: true}, p.pic.Cols, width)
		return
	}
	if w.some {
		w.end(at)
	}
	w.out = append(w.out, row{from: at, to: spot{i + 1, 0}, off: p.off, tall: int16(p.pic.Rows)})
	w.begin(spot{i + 1, 0}, p.off+p.n)
	w.went, w.shown = true, true
}

// widest is how many cells the longest line of pieces takes without a wrap.
func widest(pieces []piece, pen Pen) int {
	most, used := 0, 0
	for i := range pieces {
		p := &pieces[i]
		if p.pic != nil {
			used += p.pic.Cols
			continue
		}
		r := reader{pen: pen, s: p.s}
		for at := 0; at < len(p.s); {
			if p.off >= 0 && !p.whole && p.s[at] == '\n' {
				most, used = max(most, used), 0
				at++
				continue
			}
			g := r.next(at)
			at, used = at+g.n, used+g.cells
		}
	}
	return max(most, used)
}

// line is a row while it is made.
type line struct {
	segs  []Seg
	cells int
}

func (l *line) mark(s text.Line, role Role, cells int) {
	if cells > 0 {
		l.segs = append(l.segs, Seg{Text: s, Off: -1, Role: role, Link: -1})
		l.cells += cells
	}
}

func (l *line) blank(n int) { l.mark(text.Const(" ").Repeat(n), Plain, n) }

// write adds what a row has of the pieces.
func (l *line) write(pieces []piece, r row, width int, pen Pen) {
	for i := r.from.piece; i <= r.to.piece && int(i) < len(pieces); i++ {
		p := &pieces[i]
		from, to := 0, len(p.s)
		if i == r.from.piece {
			from = int(r.from.at)
		}
		if i == r.to.piece {
			to = int(r.to.at)
		}
		look := Seg{Off: int(p.off), Len: int(p.n), Whole: p.whole, Role: p.role, Style: p.style, Link: int(p.link)}
		if p.pic != nil {
			if i < r.to.piece {
				l.picture(look, *p.pic)
			}
			continue
		}
		rd := reader{pen: pen, s: p.s}
		l.text(&rd, from, to, look, width, nil)
	}
}

func (l *line) picture(look Seg, pic Pic) {
	look.Text, look.Pic, look.Whole = text.Const(" ").Repeat(pic.Cols), &pic, true
	l.segs = append(l.segs, look)
	l.cells += pic.Cols
}

// text adds the bytes from up to to of what r reads. look is how, with Off the
// place of the first byte of it all. roles, if there is one, tells the role at a
// byte and the byte it goes up to.
func (l *line) text(r *reader, from, to int, look Seg, width int, roles func(int) (Role, int)) {
	start, until := from, to
	flush := func(end int) {
		if end > start {
			l.add(text.Code(r.s[start:end]), start, end, look)
		}
		start = end
	}
	if roles != nil {
		look.Role, until = roles(from)
	}
	for at := from; at < to; {
		if at >= until {
			flush(at)
			look.Role, until = roles(at)
		}
		g := r.next(at).fitted(width)
		if g.odd || g.cut {
			flush(at)
			sign := more
			if g.odd {
				sign = text.Code(r.s[at : at+g.n])
			}
			odd := look
			odd.Whole = true
			l.add(sign, at, at+g.n, odd)
			if look.Off >= 0 && !look.Whole {
				last := &l.segs[len(l.segs)-1]
				last.Off, last.Len = look.Off+at, g.n
			}
			start = at + g.n
		}
		at, l.cells = at+g.n, l.cells+g.cells
	}
	flush(to)
}

func (l *line) add(t text.Line, from, to int, look Seg) {
	look.Text = t
	if !look.Whole && look.Off >= 0 {
		look.Off, look.Len = look.Off+from, to-from
	} else if look.Off < 0 {
		look.Len = 0
	}
	l.segs = append(l.segs, look)
}

// cut are the pieces up to a width, with "…" when there are more, and without
// the places they have in the text. Those that take no cells are counted too:
// there can be any number of them.
func cut(pieces []piece, width int, pen Pen) []piece {
	var out []piece
	used, count, all := 0, 0, widest(pieces, pen) <= width
	for _, p := range pieces {
		if p.pic != nil {
			continue
		}
		r := reader{pen: pen, s: p.s}
		written := p.off >= 0 && !p.whole
		p.off, p.whole = -1, false
		for at := 0; at < len(p.s); {
			g := r.next(at)
			if !all && used+g.cells > width-1 || count > 2*width || written && p.s[at] == '\n' {
				end := p
				p.s, end.s = p.s[:at], more.String()
				return append(out, p, end)
			}
			at, used, count = at+g.n, used+g.cells, count+1
		}
		out = append(out, p)
	}
	return out
}
