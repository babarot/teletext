package layout

import (
	"strings"

	"github.com/babarot/teletext/internal/doc"
)

// Char is a character as one chooses it. It starts at the place, and To is the
// byte after it. Where there is none the two are the same.
type Char struct {
	doc.Place
	To int
}

// CharAt is the character at a cell of a row. In the space beside a text it is
// none, at the end of the text that is closest. Between two texts it is none at
// the start of the second, so that a choice goes up to the end of the first.
func (l *Layout) CharAt(row, col int) Char {
	n := l.Len()
	if n == 0 {
		return Char{}
	}
	if row < 0 {
		row, col = 0, -1
	}
	if row >= n {
		p, _ := l.PlaceAt(n - 1)
		return l.endOf(p)
	}
	r := l.Rows(row, row+1)[0]
	p, ok := l.placeOf(row, r)
	if !ok {
		p, below := l.PlaceAt(row)
		if below > 0 { // there is no text after it
			return l.endOf(p)
		}
		return Char{p, p.Off}
	}
	c := Char{p, p.Off}
	if x := l.boxes[r.Block]; x.pictured() > 0 {
		c.To = len(x.b.Text)
		return c
	}
	at, closest := 0, -1
	for _, s := range r.Segs {
		width := widthOf(s.Text, l.o.Pen)
		from, size, whole := s.Off, s.Len, s.Whole
		if s.Cut[0] < s.Cut[1] {
			from, size, whole = s.Cut[0], s.Cut[1]-s.Cut[0], true
		}
		if far := max(at-col, col-at-width+1, 0); from >= 0 && (closest < 0 || far < closest) {
			closest = far
			switch {
			case col < at:
				c.Off, c.To = from, from
			case col >= at+width:
				c.Off, c.To = from+size, from+size
			case whole:
				c.Off, c.To = from, from+size
			default:
				i := byteAt(s.Text, col-at, l.o.Pen)
				n, _ := l.o.Pen.Next(s.Text, i)
				c.Off, c.To = from+i, from+i+n
			}
		}
		at += width
	}
	return c
}

func (l *Layout) endOf(p doc.Place) Char {
	if b := l.doc.Block(p.Key); b != nil {
		p.Off = readable(b)
	}
	return Char{p, p.Off}
}

// readable is how much of the text of a block is on its rows.
func readable(b *doc.Block) int {
	if b.Kind == doc.Source {
		return len(strings.TrimSuffix(b.Text, "\n"))
	}
	return len(b.Text)
}

// Chosen is the text from one character to another, in the order of the document
// and not of the cells: in a table it goes from cell to cell. What is folded away
// is not in it. The zero value is empty.
type Chosen struct {
	l        *Layout
	x, y     *box // the first and the last it has something of
	from, to int  // the bytes it starts at in x, and ends at in y
}

// Before reports whether a block is told before another, which it is not. One that
// is in the other comes after it.
func (l *Layout) Before(a, b doc.Key) bool {
	x, y := l.boxes[l.doc.Block(a)], l.boxes[l.doc.Block(b)]
	return x != nil && y != nil && x != y && before(x, y)
}

// Chosen is the text from one character to another, with both, in either order.
// Where an end is inside of what is drawn as one, all of that is chosen: it could
// not be told on the screen that a part is not. That takes the rows of the two ends
// to be made, however much there is between.
func (l *Layout) Chosen(a, b Char) Chosen {
	resolve := func(c Char) (x *box, from, to int) {
		x, from = l.seen(c.Place)
		c.Off = c.To
		_, to = l.seen(c.Place)
		return x, from, to
	}
	x, from, to := resolve(a)
	y, from2, to2 := resolve(b)
	if x == nil || y == nil {
		return Chosen{}
	}
	switch {
	case x == y:
		from, to = min(from, from2), max(to, to2)
	case before(y, x):
		x, y, from = y, x, from2
	default:
		to = to2
	}
	if x == y && from >= to {
		return Chosen{}
	}
	start, _ := l.oneAt(x, from)
	_, end := l.oneAt(y, to)
	return Chosen{l, x, y, start, min(end, readable(y.b))}
}

// oneAt is what is drawn as one around a byte of a text, or just the byte when
// that is where something starts.
func (l *Layout) oneAt(x *box, off int) (from, to int) {
	if off <= 0 || off >= len(x.b.Text) || x.shut() {
		return off, off
	}
	if x.pictured() > 0 {
		return 0, len(x.b.Text)
	}
	row, shown := l.RowOf(doc.Place{Key: x.b.Key, Off: off - 1})
	if !shown {
		return off, off
	}
	// An accent that is wider than a row is there by itself, and what it is on is
	// in the row before
	for _, r := range l.Rows(row, row+1) {
		for _, s := range r.Segs {
			if s.Off < 0 || off <= s.Off || off >= s.Off+s.Len {
				continue
			}
			if s.Whole {
				return s.Off, s.Off + s.Len
			}
			for i := 0; i < off-s.Off; {
				n, _ := l.o.Pen.Next(s.Text, i)
				if i+n > off-s.Off {
					return s.Off + i, s.Off + i + n
				}
				i += n
			}
			return off, off
		}
	}
	return off, off
}

// Of is the part of the text of a block that is chosen. It takes a few steps,
// however much there is.
func (c Chosen) Of(b *doc.Block) (from, to int) {
	if c.l == nil {
		return 0, 0
	}
	return c.in(c.l.boxes[b])
}

func (c Chosen) in(z *box) (from, to int) {
	if z == nil || z.b == nil || z.part || z.shut() || z != c.x && !before(c.x, z) || z != c.y && !before(z, c.y) {
		return 0, 0
	}
	to = readable(z.b)
	if z == c.x {
		from = c.from
	}
	if z == c.y {
		to = c.to
	}
	return from, max(from, to)
}

// Copy is the text without all that is there for the screen only. Two blocks are
// a blank row apart where they are with the normal spacing, whatever that is
// set to. ok is not set when it has more than most bytes. It is not fit for a
// clipboard yet.
func (c Chosen) Copy(most int) (s string, ok bool) {
	if c.l == nil {
		return "", true
	}
	var out strings.Builder
	var last *box
	for z := range c.l.after(c.x) {
		if from, to := c.in(z); from < to {
			gap := ""
			if last != nil {
				gap = "\n"
				if apart(c.l, last, z) {
					gap = "\n\n"
				}
			}
			says, fits := c.l.says(z.b, from, to, most-out.Len()-len(gap))
			if !fits {
				return "", false
			}
			out.WriteString(gap)
			out.WriteString(says)
			last = z
		}
		if z == c.y {
			break
		}
	}
	return out.String(), true
}

// apart reports whether a blank row is between the texts of two blocks.
func apart(l *Layout, a, z *box) bool {
	for x := z; x.up != nil; x = x.up {
		if x.up == a { // the summary of what it is in
			return true
		}
		if x.at > 0 && (x.b == nil || l.gapBefore(x.b, x.up, int(x.at), Normal) > 0) {
			return true
		}
		for up := a.up; up != nil; up = up.up {
			if up == x.up {
				return false
			}
		}
	}
	return false
}

// says is a part of the text of a block as it is copied: as it is written, but
// for what would mean something else that way. The mark of a footnote has its
// number, and what is above or below the line is as it is drawn, since 10² is
// not 102. fits is not set when that has more than most bytes.
func (l *Layout) says(b *doc.Block, from, to, most int) (s string, fits bool) {
	var out strings.Builder
	at, spans := from, b.Spans
	plain := func(end int) {
		if end = min(end, to); at < end && out.Len() <= most {
			out.WriteString(b.Text[at:end])
		}
		at = max(at, end)
	}
	if len(spans) == 0 && to-from > most {
		return "", false
	}
	for i := 0; i < len(spans) && int(spans[i].From) < to; i++ {
		sp := &spans[i]
		which := raises(sp)
		start, end := int(sp.From), int(sp.To)
		for which != 0 && i+1 < len(spans) && int(spans[i+1].From) == end && raises(&spans[i+1]) == which {
			i++
			end = int(spans[i].To)
		}
		if end <= from {
			continue
		}
		in := b.Text[max(start, from):min(end, to)]
		switch {
		case sp.Style&doc.NoteRef != 0:
			plain(start)
			if n, ok := l.notes[l.doc.Links[sp.Link].Note]; ok {
				in = noteMark(n)
			}
		case which == 0:
			continue
		case small(b.Text[start:end], which) != nil:
			plain(start)
			var is strings.Builder
			for _, r := range small(in, which) {
				is.WriteString(r.is)
			}
			in = is.String()
		default:
			plain(start)
			in = sign(which) + in + ")"
		}
		out.WriteString(in)
		at = min(end, to)
	}
	plain(to)
	return out.String(), out.Len() <= most
}

// raises tells whether a part of a text is above or below the line.
func raises(sp *doc.Span) doc.Style {
	if sp.Style&(doc.NoteRef|doc.Math|doc.Alt) != 0 {
		return 0
	}
	return sp.Style & (doc.Sub | doc.Sup)
}

// sign is what is before a part above or below the line for which there are no
// small characters.
func sign(which doc.Style) string {
	if which&doc.Sup != 0 {
		return "^("
	}
	return "_("
}
