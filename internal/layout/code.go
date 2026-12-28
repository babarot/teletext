package layout

import (
	"sort"
	"strings"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/highlight"
	"github.com/babarot/teletext/internal/text"
)

// every is how many rows there are from one whose start is kept to the next.
const every = 64

// lines are lines shown as they are written: code, or a part that could not be
// formatted. Only the start of a few rows is kept, so a document of any
// size can be shown.
type lines struct {
	pen  Pen
	s    string
	off  int // that of s in the text of the block, or -1
	from []codeSpot
	n    int // rows of it
	code bool

	frame  Frame
	lang   string
	number int // cells of the numbers, with the space after them
	left   int // cells of the frame and the space at each side
	right  int
	room   int // cells for the text
	cut    bool
}

// codeSpot is where a row starts.
type codeSpot struct {
	of   *lines
	row  int
	at   int
	line int // from 0
	from int // where the line starts
	// first is set for the first row of a line.
	first bool
}

// written lays out lines without anything around them.
func (l *Layout) written(x *box, s string) *lines {
	c := &lines{pen: l.o.Pen, s: s, frame: NoFrame, room: max(int(x.width), 1)}
	l.measure(c)
	return c
}

// code lays out a piece of code. off is where it is in the text of the block.
func (l *Layout) code(x *box, s string, off int, lang string) *lines {
	width := int(x.width)
	c := &lines{pen: l.o.Pen, s: s, off: off, code: true, frame: l.o.Frame, lang: lang, cut: l.o.Cut}
	c.left = 2
	if c.frame == Box || c.frame == Fill {
		c.right = 2
	}
	if l.o.Numbers {
		c.number = len(text.Int(strings.Count(s, "\n")+1).String()) + 2
	}
	// The text comes first where it is narrow.
	if width-c.left-c.right-c.number < minText {
		c.number = 0
	}
	least := minText / 2
	if c.cut {
		least = 11 // for steps of 8 cells and the two signs, so that nothing is never seen
	}
	if width-c.left-c.right < least {
		c.left, c.right, c.frame = 0, 0, NoFrame
	}
	c.room = max(width-c.left-c.right-c.number, 1)
	l.measure(c)
	return c
}

// measure counts the rows.
func (l *Layout) measure(c *lines) {
	r := reader{pen: l.o.Pen, s: c.s}
	spot := codeSpot{of: c, first: true}
	for {
		if spot.row%every == 0 {
			c.from = append(c.from, spot)
		}
		if c.cut {
			end, cells := spot.at, 0
			for end < len(c.s) && c.s[end] != '\n' {
				g := r.next(end)
				end, cells = end+g.n, cells+g.cells
			}
			if over := cells - c.room; over > 0 {
				l.reach = max(l.reach, (over+7)/8*8)
			}
		}
		_, next, ok := c.step(&r, spot)
		if !ok {
			break
		}
		spot = next
	}
	c.n = spot.row + 1
	if len(c.from)*2 < cap(c.from) {
		c.from = append([]codeSpot(nil), c.from...)
	}
}

// step is where a row ends, and where the next one starts, if there is one.
func (c *lines) step(r *reader, at codeSpot) (end int, next codeSpot, ok bool) {
	i, cells := at.at, 0
	next = codeSpot{of: c, row: at.row + 1, line: at.line, from: at.from}
	if c.cut {
		n := strings.IndexByte(c.s[i:], '\n')
		if n < 0 {
			return len(c.s), next, false
		}
		next.at, next.from, next.line, next.first = i+n+1, i+n+1, at.line+1, true
		return i + n, next, true
	}
	for i < len(c.s) {
		if c.s[i] == '\n' {
			next.at, next.from, next.line, next.first = i+1, i+1, at.line+1, true
			return i, next, true
		}
		g := r.next(i).fitted(c.room)
		if cells+g.cells > c.room {
			next.at = i
			return i, next, true
		}
		i, cells = i+g.n, cells+g.cells
	}
	return i, next, false
}

func (c *lines) above() int { return boolInt(c.frame == Box || c.frame == Fill) }

func (c *lines) height() int { return c.n + 2*c.above() }

func (c *lines) find(off int) int {
	if c.off < 0 {
		return c.above()
	}
	off -= c.off
	i := max(sort.Search(len(c.from), func(i int) bool { return c.from[i].at > off })-1, 0)
	return c.above() + c.from[i].row + c.rowsTo(c.from[i], off)
}

// rowsTo is how many rows after one the row with a byte is.
func (c *lines) rowsTo(from codeSpot, off int) int {
	r := reader{pen: c.pen, s: c.s}
	n := 0
	for {
		_, next, ok := c.step(&r, from)
		if !ok || next.at > off {
			return n
		}
		from = next
		n++
	}
}

func (c *lines) row(p *pass, x *box, n int) Row {
	width := int(x.width)
	var l line
	n -= c.above()
	if n < 0 || n >= c.n { // above or below the code
		if c.frame == Fill {
			l.blank(width)
			l.segs[0].Role, l.segs[0].Ground = CodeText, CodeGround
			return Row{Segs: l.segs, Off: -1}
		}
		if n >= 0 {
			l.mark(text.Concat(text.Const("╰"), text.Const("─").Repeat(width-2), text.Const("╯")), Line, width)
			return Row{Segs: l.segs, Off: -1}
		}
		l.mark(text.Const("╭─"), Line, 2)
		if c.lang != "" && width > 8 {
			for _, name := range cut([]piece{{s: c.lang, off: -1}}, width-6, p.o.Pen) {
				r := reader{pen: p.o.Pen, s: " " + name.s}
				l.text(&r, 0, len(r.s), Seg{Off: -1, Role: Line, Link: -1}, width, nil)
			}
			l.mark(text.Const(" "), Line, 1)
		}
		l.mark(text.Const("─").Repeat(width-1-l.cells), Line, width-1-l.cells)
		l.mark(text.Const("╮"), Line, 1)
		return Row{Segs: l.segs, Off: -1}
	}

	spot := p.code
	if spot.of != c || spot.row > n || spot.row+every < n {
		spot = c.from[n/every]
	}
	r := reader{pen: p.o.Pen, s: c.s}
	for spot.row < n {
		_, spot, _ = c.step(&r, spot)
	}
	end, next, more := c.step(&r, spot)
	if more {
		p.code = next
	}

	out := Row{Off: -1}
	look := Seg{Off: c.off, Role: Plain, Link: -1}
	var roles func(int) (Role, int)
	if c.off >= 0 {
		out.Off = c.off + spot.at
	}
	if c.code {
		look.Role = CodeText
		switch c.frame {
		case Bar:
			l.mark(text.Const("│ "), Line, c.left)
		case Box:
			l.mark(text.Const("│ "), Line, c.left)
		default:
			l.blank(c.left)
		}
		if c.number > 0 {
			var s text.Line
			if spot.first {
				s = text.Int(spot.line + 1)
			}
			blank := c.number - 2 - len(s.String())
			l.mark(text.Concat(text.Const(" ").Repeat(blank), s, text.Const("  ")), Muted, c.number)
		}
		if known, ok := p.colors[x.b.Key]; ok && c.off >= 0 {
			out.Mark, roles = c.roles(known, spot)
		}
	}
	before := l.cells
	if c.cut {
		p.sideways(&l, &r, spot.at, end, look, c.room, roles)
	} else {
		l.text(&r, spot.at, end, look, c.room, roles)
	}
	if c.right > 0 {
		l.blank(c.room - (l.cells - before))
		if c.frame == Box {
			l.mark(text.Const(" │"), Line, c.right)
		} else {
			l.blank(c.right)
		}
	}
	if c.frame == Fill {
		for i := range l.segs {
			l.segs[i].Ground = CodeGround
		}
	}
	out.Segs = l.segs
	return out
}

// roles tell what each part of the line at a row is.
func (c *lines) roles(known highlight.Code, at codeSpot) (highlight.Mark, func(int) (Role, int)) {
	start := at.from
	var mark highlight.Mark
	if at.line < len(known.Marks) {
		mark = known.Marks[at.line]
	}
	rest := [...]Role{highlight.Same: CodeText, highlight.Added: Added, highlight.Removed: Removed, highlight.Head: DiffHead}[mark]
	spans := known.Lines.At(at.line + 1)
	return mark, func(i int) (Role, int) {
		i -= start
		n := sort.Search(len(spans), func(n int) bool { return spans[n].End > i })
		switch {
		case n == len(spans):
			return rest, start + len(c.s)
		case i < spans[n].Start:
			return rest, start + spans[n].Start
		}
		return kinds[spans[n].Kind], start + spans[n].End
	}
}

var kinds = [...]Role{
	0: CodeText, highlight.Keyword: Keyword, highlight.Type: Type, highlight.Constant: Constant,
	highlight.Function: Function, highlight.Comment: Comment, highlight.String: String,
}

// sideways adds a line that is cut at the edge, from the cell on that it is
// moved to.
func (p *pass) sideways(l *line, r *reader, from, to int, look Seg, room int, roles func(int) (Role, int)) {
	if from == to {
		return
	}
	left := 0
	signs := room >= 3
	first := len(l.segs)
	if p.shift > 0 && signs {
		l.mark(text.Const("‹"), Bullet, 1)
		left = 1
	}
	// skip is what is still to go of the line to the left, one more for the sign.
	skip := p.shift + left
	at := from
	for at < to && skip > 0 {
		g := r.next(at)
		if g.cells > skip {
			break
		}
		at, skip = at+g.n, skip-g.cells
	}
	// Up to where the sign on the left stands for what is not there
	begin := at
	used, limit := left, room
	// Whether all of the rest fits.
	rest := left - skip
	for i := at; i < to && rest <= room; {
		g := r.next(i)
		i, rest = i+g.n, rest+g.cells
	}
	if signs = signs && rest > room; signs {
		limit = room - 1
	}
	// part adds some cells of a character that is not all in the row. A sign for
	// what cannot be drawn is read cell by cell, anything else is left out.
	part := func(at, skip, most int) {
		g := r.next(at)
		n := min(g.cells-skip, most)
		if !g.odd {
			l.blank(n)
			return
		}
		odd := look
		odd.Whole = true
		if odd.Off >= 0 {
			odd.Off, odd.Len = odd.Off+at, g.n
		}
		if roles != nil {
			odd.Role, _ = roles(at)
		}
		odd.Text = text.Code(string([]rune(text.Code(r.s[at : at+g.n]).String())[skip : skip+n]))
		l.segs = append(l.segs, odd)
		l.cells += n
	}
	if at < to && skip > 0 {
		g := r.next(at)
		n := min(g.cells-skip, limit-used)
		part(at, skip, limit-used)
		at, used = at+g.n, used+n
		if !g.odd {
			begin = at
		}
	}
	end := at
	for end < to {
		g := r.next(end)
		if used+g.cells > limit {
			break
		}
		end, used = end+g.n, used+g.cells
	}
	if end > at {
		l.text(r, at, end, look, room, roles)
	}
	rest = end
	if end < to && used < limit {
		part(end, 0, limit-used)
		if g := r.next(end); g.odd {
			rest = end + g.n
		}
	}
	if signs {
		l.mark(text.Const("›"), Bullet, 1)
	}
	if look.Off >= 0 {
		if left > 0 {
			l.segs[first].Cut = [2]int{look.Off + from, look.Off + begin}
		}
		if signs {
			l.segs[len(l.segs)-1].Cut = [2]int{look.Off + rest, look.Off + to}
		}
	}
}

// Code tells which blocks are code whose syntax Color can tell: the code, and
// the settings at the top of a file.
func Code(b *doc.Block) (info, src string, ok bool) {
	switch b.Kind {
	case doc.Code:
		return b.Info, b.Text, true
	case doc.Front:
		return b.Lang, b.Text, true
	}
	return "", "", false
}
