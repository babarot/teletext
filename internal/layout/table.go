package layout

import (
	"slices"
	"sort"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
)

const (
	// minColumn is how narrow a column can get before the table is given up.
	minColumn = 4
	// leastColumn is how wide one is at least that has next to nothing in it.
	leastColumn = 3
)

// table is a table with its cells broken into rows.
type table struct {
	of     *doc.TableOf
	frame  TableFrame
	widths []int32
	// loose is set for a table that is too wide: its cells are one below the
	// other, each after the name of its column.
	loose bool
	top   int     // the first row of the table that is drawn: 1 when loose
	names []piece // what is before the cells of a loose table, by nameAt
	named []int32

	rows []row
	// first is the first of rows for each cell, and one more at the end.
	first []int32
	// starts is where the rows of the screen start for each row of the table, and
	// one more at the end. The line above it is before that.
	starts []int32
	pics   []shown
}

func (l *Layout) table(x *box, pics []shown) *table {
	of := x.b.Table
	t := &table{of: of, frame: l.o.Table, pics: pics}
	ask := pics == nil
	t.fit(l, x, ask)
	n := len(of.Align)
	if t.loose && len(of.Rows) > 1 {
		t.top = 1
		t.cutNames(l, x)
	}
	l.rows = l.rows[:0]
	t.first = make([]int32, 0, (len(of.Rows)-t.top)*n+1)
	t.starts = make([]int32, 0, len(of.Rows)-t.top+1)
	at := 0
	if t.frame != NoRules && !t.loose {
		at = 1
	}
	for y := t.top; y < len(of.Rows); y++ {
		t.starts = append(t.starts, int32(at))
		high := 0
		for i, cell := range of.Rows[y] {
			from := len(l.rows)
			t.first = append(t.first, int32(from))
			off := int(cell.From)
			if t.loose && y == 1 {
				off = int(of.Rows[0][i].From)
			}
			l.scratch = t.cell(l, l.scratch[:0], x, y, i)
			l.rows = wrap(l.rows, l.scratch, off, t.width(x, i), l.o.Pen)
			if t.loose {
				high += len(l.rows) - from
			} else {
				high = max(high, len(l.rows)-from)
			}
		}
		at += high + t.after(y)
	}
	t.first = append(t.first, int32(len(l.rows)))
	t.starts = append(t.starts, int32(at))
	t.rows = append([]row(nil), l.rows...)
	return t
}

// after is how many rows without text follow a row of the table.
func (t *table) after(y int) int {
	last := y == len(t.of.Rows)-1
	switch {
	case t.loose:
		return boolInt(!last)
	case t.frame == Grid:
		return 1
	case t.frame == Rules:
		return boolInt(y == 0 || last)
	}
	return 0
}

// width is that of a column.
func (t *table) width(x *box, i int) int {
	if t.loose {
		return int(x.width)
	}
	return int(t.widths[i])
}

// fit gives the columns their widths: as wide as they are when there is room,
// else the widest ones give way until all fit.
func (t *table) fit(l *Layout, x *box, ask bool) {
	n := len(t.of.Align)
	most := make([]int, n)
	for i := range most {
		most[i] = leastColumn
	}
	for _, cells := range t.of.Rows {
		for i, c := range cells {
			l.scratch = l.flow(l.scratch[:0], x, int(c.From), int(c.To), int(x.width), l.look(x), &t.pics, ask)
			most[i] = max(most[i], widest(l.scratch, l.o.Pen))
		}
	}
	free := int(x.width) - 2*(n-1)
	if t.frame == Grid {
		free = int(x.width) - 3*n - 1
	}
	sorted := slices.Sorted(slices.Values(most))
	for i, w := range sorted {
		share := free / (n - i)
		if w <= share {
			free -= w
			continue
		}
		// This one and all that are wider get the same share.
		if share < minColumn {
			t.loose = true
			return
		}
		over := free - share*(n-i)
		for j := range most {
			if most[j] > share {
				if over > 0 && most[j] > share+1 {
					most[j], over = share+1, over-1
				} else {
					most[j] = share
				}
			}
		}
		break
	}
	t.widths = make([]int32, n)
	for i, w := range most {
		t.widths[i] = int32(w)
	}
}

// cutNames makes the names of the columns for all rows but the first, where
// they are whole. A long one in a table of many rows would be far more than what
// is written.
func (t *table) cutNames(l *Layout, x *box) {
	for _, c := range t.of.Rows[0] {
		t.named = append(t.named, int32(len(t.names)))
		l.scratch = l.flow(l.scratch[:0], x, int(c.From), int(c.To), int(x.width), l.look(x), new([]shown), false)
		t.names = append(t.names, cut(l.scratch, max(int(x.width)/2, 1), l.o.Pen)...)
	}
	t.named = append(t.named, int32(len(t.names)))
}

// cell are the pieces of a cell.
func (t *table) cell(l *Layout, out []piece, x *box, y, i int) []piece {
	c := t.of.Rows[y][i]
	look := l.look(x)
	if y == 0 {
		look.style |= doc.Bold
	}
	room := t.width(x, i)
	if !t.loose || y == 0 {
		return l.flow(out, x, int(c.From), int(c.To), room, look, &t.pics, false)
	}
	bold := look
	bold.style |= doc.Bold
	if head := t.of.Rows[0][i]; y == 1 {
		out = l.flow(out, x, int(head.From), int(head.To), room, bold, &t.pics, false)
	} else {
		for _, p := range t.names[t.named[i]:t.named[i+1]] {
			p.style |= doc.Bold
			out = append(out, p)
		}
	}
	bold.s, bold.off, bold.glued = ":", -1, toLast
	out = append(out, bold)
	if c.From < c.To {
		look.s, look.off = " ", -1
		out = append(out, look)
		look.s, look.off = "", 0
		out = l.flow(out, x, int(c.From), int(c.To), room, look, &t.pics, false)
	}
	return out
}

func (t *table) height() int { return int(t.starts[len(t.starts)-1]) }

func (t *table) find(off int) int {
	y := max(sort.Search(len(t.of.Rows), func(y int) bool { return int(t.of.Rows[y][0].From) > off })-1, 0)
	cells := t.of.Rows[y]
	i := max(sort.Search(len(cells), func(i int) bool { return int(cells[i].From) > off })-1, 0)
	y = max(y, t.top) // the first row has the names
	at := (y-t.top)*len(cells) + i
	rows := t.rows[t.first[at]:t.first[at+1]]
	n := entryOf(rows, off)
	if t.loose {
		n += int(t.first[at] - t.first[at-i])
	}
	return int(t.starts[y-t.top]) + n
}

// lineOf is a line of the table: its two ends, and what is where columns meet.
func (t *table) lineOf(l *line, left, middle, right text.Line) {
	bar := text.Const("─")
	parts := make([]text.Line, 0, 2*len(t.widths)+1)
	cells := 0
	add := func(s text.Line, n int) { parts, cells = append(parts, s), cells+n }
	if t.frame == Grid {
		add(left, 1)
	}
	for i, w := range t.widths {
		if i > 0 && t.frame == Grid {
			add(middle, 1)
		} else if i > 0 {
			add(bar.Repeat(2), 2)
		}
		if t.frame == Grid {
			w += 2
		}
		add(bar.Repeat(int(w)), int(w))
	}
	if t.frame == Grid {
		add(right, 1)
	}
	l.mark(text.Concat(parts...), Line, cells)
}

func (t *table) row(p *pass, x *box, n int) Row {
	var l line
	i := sort.Search(len(t.starts), func(i int) bool { return int(t.starts[i]) > n }) - 1
	y := i + t.top
	switch {
	case i < 0:
		t.lineOf(&l, text.Const("┌"), text.Const("┬"), text.Const("┐"))
		return Row{Segs: l.segs, Off: -1}
	case n >= int(t.starts[i+1])-t.after(y):
		switch {
		case t.loose && t.frame == NoRules:
		case t.loose:
			l.mark(text.Const("─").Repeat(int(x.width)), Line, int(x.width))
		case y == len(t.of.Rows)-1:
			t.lineOf(&l, text.Const("└"), text.Const("┴"), text.Const("┘"))
		default:
			t.lineOf(&l, text.Const("├"), text.Const("┼"), text.Const("┤"))
		}
		return Row{Segs: l.segs, Off: -1}
	}
	n -= int(t.starts[i])
	cells := len(t.of.Align)
	at := i * cells
	if t.loose {
		all := t.first[at : at+cells+1]
		n += int(all[0])
		c := sort.Search(len(all), func(c int) bool { return int(all[c]) > n }) - 1
		r := t.rows[n]
		l.write(t.piecesOf(p, x, y, c), r, int(x.width), p.o.Pen)
		return Row{Segs: l.segs, Off: int(r.off)}
	}
	off := -1
	if t.frame == Grid {
		l.mark(text.Const("│ "), Line, 2)
	}
	for c := range cells {
		if c > 0 && t.frame == Grid {
			l.mark(text.Const(" │ "), Line, 3)
		} else if c > 0 {
			l.blank(2)
		}
		rows := t.rows[t.first[at+c]:t.first[at+c+1]]
		var in line
		if n < len(rows) {
			in.write(t.piecesOf(p, x, y, c), rows[n], int(t.widths[c]), p.o.Pen)
			if off < 0 {
				off = int(rows[n].off)
			}
		}
		left, right := 0, int(t.widths[c])-in.cells
		switch t.of.Align[c] {
		case doc.AlignRight:
			left, right = right, 0
		case doc.AlignCenter:
			left, right = right/2, right-right/2
		}
		l.blank(left)
		l.segs, l.cells = append(l.segs, in.segs...), l.cells+in.cells
		if c+1 < cells || t.frame == Grid {
			l.blank(right)
		}
	}
	if t.frame == Grid {
		l.mark(text.Const(" │"), Line, 2)
	}
	return Row{Segs: l.segs, Off: off}
}

// piecesOf are the pieces of a cell, made once for all rows of a pass.
func (t *table) piecesOf(p *pass, x *box, y, c int) []piece {
	key := flowKey{b: x.b, part: y*len(t.of.Align) + c}
	pieces, ok := p.flows[key]
	if !ok {
		pieces = t.cell(p.Layout, nil, x, y, c)
		p.flows[key] = pieces
	}
	return pieces
}
