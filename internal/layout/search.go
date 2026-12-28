package layout

import (
	"sort"
	"strings"

	"github.com/babarot/teletext/internal/doc"
)

// Text is what can be read of a block, folded away or not.
type Text struct {
	Block *doc.Block
	// Hidden are the parts of its text, from one byte up to another, in the
	// place of which something else is drawn: a picture, or the number of a
	// footnote.
	Hidden [][2]int
}

// Texts are all that there is to read, in the order of the screen. The source of
// a picture is among them only while it is shown. The slice is a new one, and
// can be read elsewhere while the layout changes.
func (l *Layout) Texts() []Text {
	out := make([]Text, 0, len(l.boxes))
	var add func(x *box)
	add = func(x *box) {
		if _, drawn := x.body.(pictureBody); x.b != nil && x.b.Text != "" && !x.part && !drawn {
			out = append(out, Text{x.b, l.hidden(x, 0, len(x.b.Text))})
		}
		for _, k := range x.kids {
			add(k)
		}
	}
	add(l.root)
	return out
}

// hidden are the parts that Text tells of, as far as they are between two bytes.
func (l *Layout) hidden(x *box, from, to int) [][2]int {
	var out [][2]int
	pics, spans := *picsOf(x.body), x.b.Spans
	for i := sort.Search(len(spans), func(i int) bool { return int(spans[i].To) > from }); i < len(spans) && int(spans[i].From) < to; i++ {
		sp := &spans[i]
		at := sort.Search(len(pics), func(n int) bool { return int(pics[n].span) >= i })
		drawn := at < len(pics) && int(pics[at].span) == i && pics[at].drawn.inText(x, l.roomAt(x, int(sp.From)))
		if drawn || sp.Style&doc.NoteRef != 0 {
			out = append(out, [2]int{int(sp.From), int(sp.To)})
		}
	}
	return out
}

// roomAt is how many cells a row has for the text at a byte of a block.
func (l *Layout) roomAt(x *box, off int) int {
	t, ok := x.body.(*table)
	if !ok {
		return int(x.width) - 2*l.band(x)
	}
	rows := t.of.Rows
	y := max(sort.Search(len(rows), func(y int) bool { return int(rows[y][0].From) > off })-1, 0)
	return t.width(x, max(sort.Search(len(rows[y]), func(i int) bool { return int(rows[y][i].From) > off })-1, 0))
}

// ShiftTo is by how much code is to be moved to the left so that n bytes at a
// place are seen, or as much of them as there is room for. It is what it is now
// when they are, and for what is not cut at the edge.
func (l *Layout) ShiftTo(p doc.Place, n int) int {
	c := l.boxes[l.doc.Block(p.Key)].lines()
	if c == nil || !c.cut || c.off < 0 {
		return l.shift
	}
	off := min(max(p.Off-c.off, 0), len(c.s))
	end := min(off+n, len(c.s))
	r := reader{pen: c.pen, s: c.s}
	from, to, cells := 0, 0, 0
	for i := strings.LastIndexByte(c.s[:off], '\n') + 1; i < len(c.s) && c.s[i] != '\n'; {
		g := r.next(i)
		if i <= off {
			from = cells
		}
		i, cells = i+g.n, cells+g.cells
		if i <= end || to == 0 {
			to = cells
		}
	}
	to = max(to, from+1)
	seen := func(shift int) bool {
		first, last := shift, shift+c.room
		if shift > 0 {
			first++ // the signs that there is more
		}
		if cells > last {
			last--
		}
		return from >= first && to <= last
	}
	if seen(l.shift) {
		return l.shift
	}
	// The nearest step to a third of the room before it, as one goes to a row
	by := max(from-c.room/3, 0) / 8 * 8
	for !seen(by) && by+8 < from {
		by += 8
	}
	return min(by, l.reach)
}

// lines is the code that a block shows, or nil.
func (x *box) lines() *lines {
	if x == nil {
		return nil
	}
	if x.b.Kind == doc.Front {
		x = x.kids[0]
	}
	switch body := x.body.(type) {
	case *lines:
		return body
	case failed:
		c, _ := body.stack[1].(*lines)
		return c
	}
	return nil
}
