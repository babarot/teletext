package layout

import (
	"image"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
)

// Ref is a picture that the document shows.
type Ref struct {
	Block *doc.Block
	// Span is the one in Block.Spans that it stands for, or -1 when it is the
	// block.
	Span int
}

// Ask is a picture that there is a place for.
type Ask struct {
	Ref
	Width int // how many cells it can have
}

// Stage is how far a picture is.
type Stage uint8

const (
	Waiting Stage = iota
	Ready
	Failed
)

// Drawn is what there is of a picture.
type Drawn struct {
	Stage Stage
	// Cols and Rows are the cells it takes. While it is Waiting they are a
	// guess, and can be 0. A picture in a line of text that is one row high
	// stands in the line, and any other below it.
	Cols, Rows int
	// Old tells that it is Ready, but was drawn for another size or other
	// colors, and that a new one is on its way.
	Old bool
	Why text.Line // of one that Failed
}

// Pic is the part of a picture that is on a row.
type Pic struct {
	Ref
	Cols, Rows int
	Row        int // which of its rows it is, from 0
}

// Placed is a picture that is not folded away, and where it is.
type Placed struct {
	Ask
	Drawn  Drawn
	Row    int // the first one it is on
	Height int // how many rows are kept for it
}

const (
	// maxTall is the most rows a picture gets.
	maxTall = 1000
	// What is kept free for a picture that nothing is known of.
	waitingRows     = 8
	waitingMathRows = 3
)

// Cells is how many cells a picture takes, from its size and that of a cell in
// pixels. One in a line of text that is up to half again as high as a row is
// made as high as one.
func Cells(size, cell image.Point, inText bool) (cols, rows int) {
	if size.X <= 0 || size.Y <= 0 || cell.X <= 0 || cell.Y <= 0 {
		return 0, 0
	}
	if inText && 2*size.Y <= 3*cell.Y {
		high := max(size.Y, cell.Y)
		return max((size.X*cell.Y+high*cell.X-1)/(high*cell.X), 1), 1
	}
	return (size.X + cell.X - 1) / cell.X, (size.Y + cell.Y - 1) / cell.Y
}

func (l *Layout) ask(x *box, span int) Drawn {
	var d Drawn
	if l.o.Picture != nil {
		d = l.o.Picture(Ask{Ref{x.b, span}, int(x.width)})
	}
	if d.Stage == Ready && (d.Cols < 1 || d.Rows < 1) {
		d.Stage = Waiting
	}
	d.Cols, d.Rows = max(d.Cols, 0), min(max(d.Rows, 0), maxTall)
	return d
}

// pictureBody is a picture with rows of its own, or the room for it.
type pictureBody struct {
	drawn Drawn
	rows  int
}

func (l *Layout) pictureBody(x *box, d Drawn) body {
	kind := x.b.Picture.Kind
	if d.Stage != Failed {
		rows := d.Rows
		if rows == 0 {
			rows = waitingRows
			if kind == doc.FromMath {
				rows = waitingMathRows
			}
		}
		return pictureBody{d, rows}
	}
	why := d.Why.String()
	if why == "" {
		why = [...]string{
			doc.FromImage: "Could not draw this image", doc.FromMermaid: "Could not draw this diagram", doc.FromMath: "Could not draw this formula",
		}[kind]
	}
	note := l.text(x, []piece{{s: why + ". Showing its source", off: -1, role: Trouble, link: -1}}, nil)
	if x.b.Text == "" {
		return failed{stack{note, l.code(x, strings.Trim(l.doc.Source()[x.b.From:x.b.To], "\n"), -1, "")}, d}
	}
	return failed{stack{note, l.code(x, x.b.Text, 0, x.b.Lang)}, d}
}

// failed is the source of a picture that could not be drawn.
type failed struct {
	stack
	drawn Drawn
}

func (p pictureBody) height() int  { return p.rows }
func (p pictureBody) find(int) int { return 0 }

func (p pictureBody) row(_ *pass, x *box, n int) Row {
	var l line
	ref := Ref{x.b, -1}
	cols := min(p.drawn.Cols, int(x.width))
	if p.drawn.Stage == Ready {
		l.align(x, int(x.width)-cols)
		look := Seg{Off: -1, Link: x.b.Picture.Link}
		l.picture(look, Pic{ref, cols, p.rows, n})
		return Row{Segs: l.segs}
	}
	if n == p.rows/2 {
		s := text.Const("Drawing…")
		if w := int(x.width); w < 8 {
			s = more
		}
		w := min(len([]rune(s.String())), int(x.width))
		l.align(x, int(x.width)-w)
		l.mark(s, Muted, w)
	}
	return Row{Segs: l.segs}
}

// HasPictures tells whether there are any, folded away or not.
func (l *Layout) HasPictures() bool { return len(l.pics) > 0 }

// Away is how many rows a picture is from the rows from top to before bottom, or 0.
func (p Placed) Away(top, bottom int) int {
	return max(p.Row-bottom+1, top-(p.Row+p.Height)+1, 0)
}

// Pictures are those that are not folded away, in the order of the document, but
// at most as many as most: those on the rows from top to before bottom, and then the
// nearest, going by how near their blocks are. The rest is not looked at, as there
// can be hundreds of thousands. They can be on the rows as well: one that is not
// drawn yet and has no text takes no room.
func (l *Layout) Pictures(top, bottom, most int) []Placed {
	below := sort.Search(len(l.pics), func(i int) bool {
		row, _ := l.pics[i].start()
		return row >= top
	})
	above := below - 1
	var before, after [][]Placed // by block, the nearest first
	n, on := 0, 0
	of := func(x *box) []Placed {
		here := x.pictures()
		n += len(here)
		for _, p := range here {
			if p.Away(top, bottom) == 0 {
				on++
			}
		}
		return here
	}
	for above >= 0 || below < len(l.pics) {
		up, down := math.MaxInt, math.MaxInt
		if above >= 0 {
			row, _ := l.pics[above].start()
			up = max(top-(row+l.pics[above].size())+1, 0)
		}
		if below < len(l.pics) {
			row, _ := l.pics[below].start()
			down = max(row-bottom+1, 0)
		}
		if on >= most || n >= most && min(up, down) > 0 {
			break
		}
		if up <= down {
			before, above = append(before, of(l.pics[above])), above-1
		} else {
			after, below = append(after, of(l.pics[below])), below+1
		}
	}
	slices.Reverse(before)
	out := slices.Concat(append(before, after...)...)
	if n <= most {
		return out
	}
	if most <= 0 {
		return nil
	}
	// The last block can have far more than there is room for
	away := make([]int, n)
	for i, p := range out {
		away[i] = p.Away(top, bottom)
	}
	slices.Sort(away)
	last := away[most-1]
	same := most - sort.SearchInts(away, last) // of those that are just as far
	return slices.DeleteFunc(out, func(p Placed) bool {
		far := p.Away(top, bottom)
		if far == last {
			same--
			return same < 0
		}
		return far > last
	})
}

// pictures are those of a block, if it is not folded away.
func (x *box) pictures() []Placed {
	row, ok := x.start()
	if !ok {
		return nil
	}
	one := func(span, row, height int, d Drawn) Placed {
		return Placed{Ask{Ref{x.b, span}, int(x.width)}, d, row, height}
	}
	switch body := x.body.(type) {
	case pictureBody:
		return []Placed{one(-1, row, body.rows, body.drawn)}
	case failed:
		return []Placed{one(-1, row, body.height(), body.drawn)}
	}
	pics := *picsOf(x.body)
	out := make([]Placed, 0, len(pics))
	for _, s := range pics {
		at := x.body.find(int(x.b.Spans[s.span].From))
		height := 1
		if t, ok := x.body.(*textBody); ok {
			entry, _ := t.at(at)
			height = max(int(t.rows[entry].tall), 1)
		}
		out = append(out, one(int(s.span), row+at, height, s.drawn))
	}
	return out
}

func picsOf(b body) *[]shown {
	switch b := b.(type) {
	case *textBody:
		return &b.pics
	case *table:
		return &b.pics
	}
	return &[]shown{}
}

// Refresh asks again for some pictures, or for all when none is given, and lays
// those blocks out again for which there is something new. It reports whether
// there was any.
func (l *Layout) Refresh(refs ...Ref) bool {
	// Each block is laid out once, whatever changed in it.
	spans := map[*box][]int{}
	var boxes []*box
	if len(refs) == 0 {
		boxes = l.pics
	}
	for _, r := range refs {
		if x := l.boxes[r.Block]; x != nil {
			if spans[x] == nil {
				boxes = append(boxes, x)
			}
			spans[x] = append(spans[x], r.Span)
		}
	}
	any := false
	for _, x := range boxes {
		any = l.refresh(x, spans[x]) || any
	}
	l.scratch, l.rows = nil, nil
	if any {
		l.turns++
	}
	return any
}

// Changes counts how often Refresh changed something. As long as it is the same,
// so are the Texts.
func (l *Layout) Changes() int { return l.turns }

func (l *Layout) refresh(x *box, spans []int) bool {
	was := x.size()
	switch body := x.body.(type) {
	case pictureBody, failed:
		old, _ := body.(pictureBody)
		if f, ok := body.(failed); ok {
			old.drawn = f.drawn
		}
		d := l.ask(x, -1)
		if d == old.drawn {
			return false
		}
		x.body = l.pictureBody(x, d)
	case *textBody, *table:
		pics := *picsOf(body)
		if spans == nil {
			for _, s := range pics {
				spans = append(spans, int(s.span))
			}
		}
		any := false
		for _, span := range spans {
			i := sort.Search(len(pics), func(i int) bool { return int(pics[i].span) >= span })
			if i == len(pics) || int(pics[i].span) != span {
				continue
			}
			if d := l.ask(x, span); d != pics[i].drawn {
				pics[i].drawn, any = d, true
			}
		}
		if !any {
			return false
		}
		if t, ok := body.(*textBody); ok {
			x.body = l.text(x, t.says, t)
		} else {
			x.body = l.table(x, pics)
		}
	default:
		return false
	}
	x.changed(was)
	return true
}
