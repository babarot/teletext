package layout

import (
	"context"
	"iter"
	"strconv"
	"unicode/utf8"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
)

// minText is how many cells are kept for the text, at the cost of the marks
// before it, as long as there are as many.
const minText = 12

// body is the rows of a block itself, without those of the blocks in it.
type body interface {
	height() int
	// row is row n, without its Block.
	row(p *pass, x *box, n int) Row
	// find is the row that a byte of the text is on.
	find(off int) int
}

// pass is what making some rows one after the other needs only once.
type pass struct {
	*Layout
	flows map[flowKey][]piece
	code  codeSpot
}

type flowKey struct {
	b    *doc.Block
	part int // the cell of a table, or less than 0
}

// box is a block and where its rows are.
type box struct {
	b    *doc.Block // nil for the document, and for what is after it
	up   *box
	body body // nil when it has no rows of its own
	kids []*box
	// sums are the rows of the kids with the gaps before them, as a tree in
	// which a change and a search take a few steps.
	sums  []int
	at    int32 // which of the kids of up it is
	width int32 // for the body and the kids
	gap   uint8 // rows before it
	lead  uint8 // cells for the marks before its rows
	inner uint8 // rows between its own and its kids
	open  bool
	inset bool // it is in an item, which has its text at the left always
	part  bool // it is a part of the block, which has a box above
}

// shut reports whether the text of the block itself is folded away. That of
// details is the summary, which is always there.
func (x *box) shut() bool { return x.b != nil && x.b.Kind == doc.Front && !x.open }

func (x *box) own() int {
	if x.body == nil {
		return 0
	}
	return x.body.height()
}

// block is what the rows of x are said to be of. The line above the footnotes
// is of the first of them.
func (x *box) block() *doc.Block {
	for x.b == nil {
		x = x.kids[0]
	}
	return x.b
}

func (x *box) total() int {
	n := x.own()
	if x.open && len(x.kids) > 0 {
		if in := x.within(len(x.kids)); in > 0 {
			n += int(x.inner) + in
		}
	}
	return n
}

// within is how many rows the first n kids have, their gaps among them.
func (x *box) within(n int) int {
	sum := 0
	for ; n > 0; n &= n - 1 {
		sum += x.sums[n-1]
	}
	return sum
}

// kidAt is the kid that a row is of, counted from the first of all kids, and
// the row in it, which is negative in the gap before it.
func (x *box) kidAt(row int) (*box, int) {
	i, step := 0, 1
	for step*2 <= len(x.sums) {
		step *= 2
	}
	for ; step > 0; step /= 2 {
		if i+step <= len(x.sums) && x.sums[i+step-1] <= row {
			i += step
			row -= x.sums[i-1]
		}
	}
	kid := x.kids[i]
	return kid, row - int(kid.gap)
}

// grow adds rows to what a kid has.
func (x *box) grow(kid, by int) {
	for i := kid + 1; i <= len(x.sums); i += i & -i {
		x.sums[i-1] += by
	}
}

// size is what a box takes of the one it is in.
func (x *box) size() int {
	if n := x.total(); n > 0 {
		return n + int(x.gap)
	}
	return 0
}

// sum counts the rows of all kids again.
func (x *box) sum() {
	if len(x.kids) == 0 {
		return
	}
	if x.sums == nil {
		x.sums = make([]int, len(x.kids))
	}
	for i, k := range x.kids {
		x.sums[i] = k.size()
	}
	for i := 1; i <= len(x.sums); i++ {
		if up := i + i&-i; up <= len(x.sums) {
			x.sums[up-1] += x.sums[i-1]
		}
	}
}

// changed tells the boxes around x that it had a size before.
func (x *box) changed(was int) {
	for up := x.up; up != nil; x, up = up, up.up {
		by := x.size() - was
		if by == 0 {
			return
		}
		was = up.size()
		up.grow(int(x.at), by)
	}
}

// start is the first row of a box, or that of the closed one that hides it.
func (x *box) start() (row int, shown bool) {
	shown = true
	for up := x.up; up != nil; x, up = up, up.up {
		if !up.open {
			row, shown = 0, false
			continue
		}
		row += up.own() + int(up.inner) + up.within(int(x.at)) + int(x.gap)
	}
	return row, shown
}

// before reports whether x is before y in the document. Neither is in the
// other but for a block and the blocks in it.
func before(x, y *box) bool {
	depth := func(x *box) (n int) {
		for ; x.up != nil; x = x.up {
			n++
		}
		return n
	}
	dx, dy := depth(x), depth(y)
	outer := dx < dy
	for ; dx > dy; dx-- {
		x = x.up
	}
	for ; dy > dx; dy-- {
		y = y.up
	}
	if x == y {
		return outer
	}
	for x.up != y.up {
		x, y = x.up, y.up
	}
	return x.at < y.at
}

// after goes through x and all boxes after it that are not folded away.
func (l *Layout) after(x *box) iter.Seq[*box] {
	return func(yield func(*box) bool) {
		if !each(x, yield) {
			return
		}
		for ; x.up != nil; x = x.up {
			for _, next := range x.up.kids[x.at+1:] {
				if !each(next, yield) {
					return
				}
			}
		}
	}
}

func each(x *box, yield func(*box) bool) bool {
	if !yield(x) {
		return false
	}
	if x.open {
		for _, k := range x.kids {
			if !each(k, yield) {
				return false
			}
		}
	}
	return true
}

// build makes the boxes.
func (l *Layout) build(ctx context.Context) error {
	notes := l.numbered()
	l.root = &box{open: true, width: int32(l.o.Width), inner: uint8(l.o.Lead)}
	any := false
	for _, b := range l.doc.Blocks {
		if err := ctx.Err(); err != nil {
			return err
		}
		any = l.addKid(l.root, b, any) || any
	}
	if len(notes) > 0 {
		end := &box{open: true, width: int32(l.o.Width), up: l.root, at: int32(len(l.root.kids)), body: ruleBody{}, inner: l.gapOf()}
		if any {
			end.gap = max(l.gapOf(), 1)
		}
		l.root.kids = append(l.root.kids, end)
		some := false
		for _, b := range notes {
			if err := ctx.Err(); err != nil {
				return err
			}
			some = l.place(end, b, some) || some
		}
		end.sum()
	}
	l.root.sum()
	return ctx.Err()
}

func (l *Layout) gapOf() uint8 { return l.o.Spacing.rows() }

func (s Spacing) rows() uint8 { return [...]uint8{Normal: 1, Compact: 0, Relaxed: 2}[s] }

// gapBefore is how many rows are kept free before a block, which is
// kid at of up and has something before it.
func (l *Layout) gapBefore(b *doc.Block, up *box, at int, spacing Spacing) uint8 {
	gap := spacing.rows()
	if b.Kind == doc.Heading {
		return max(gap, 1)
	}
	if b.Kind == doc.Footnote {
		return 0
	}
	if up.b == nil {
		return gap
	}
	switch up.b.Kind {
	case doc.List:
		if up.b.Tight {
			return 0
		}
	case doc.Item, doc.Description:
		if !b.Gap {
			return 0
		}
	case doc.Definitions:
		if b.Kind == doc.Description || at > 0 && up.kids[at-1].b.Kind == doc.Term {
			return 0
		}
	}
	return gap
}

// addKid lays out a block in another, and reports whether it has any rows. any
// tells that one before it has.
func (l *Layout) addKid(up *box, b *doc.Block, any bool) bool {
	if b.Kind == doc.Footnote || b.Kind == doc.Front && l.o.Front == Hidden {
		return false // the footnotes are at the end
	}
	return l.place(up, b, any)
}

func (l *Layout) place(up *box, b *doc.Block, any bool) bool {
	x := &box{b: b, up: up, at: int32(len(up.kids)), open: true, inset: up.inset || b.Kind == doc.Item}
	if any {
		x.gap = l.gapBefore(b, up, len(up.kids), l.o.Spacing)
	}
	l.boxes[b] = x
	mark, _ := l.marks(x)
	x.lead = uint8(min(utf8.RuneCountInString(mark), max(int(up.width)-minText, 0)))
	x.width = up.width - int32(x.lead)
	x.body = l.bodyOf(x)
	some := false
	if len(b.Kids) > 0 {
		x.kids = make([]*box, 0, len(b.Kids))
		for _, k := range b.Kids {
			some = l.addKid(x, k, some) || some
		}
	}
	switch b.Kind {
	case doc.Details:
		x.open, x.inner = l.opens(b), 1
	case doc.Front:
		x.open = l.opens(b)
		code := &box{b: b, up: x, open: true, part: true, width: up.width}
		code.body = l.code(code, b.Text, 0, b.Lang)
		x.kids = append(x.kids, code)
	case doc.Item, doc.Quote, doc.Description, doc.Footnote:
		if x.body == nil && !some && b.Kind != doc.Quote {
			x.body = blankBody{}
		}
	}
	x.sum()
	up.kids = append(up.kids, x)
	return x.total() > 0
}

// opens reports whether a block that folds is open.
func (l *Layout) opens(b *doc.Block) bool {
	if open, ok := l.folds[b.Key]; ok {
		return open
	}
	if b.Kind == doc.Front {
		return l.o.Front == Shown
	}
	return l.o.Details == AllOpen || l.o.Details == AsWritten && b.Open
}

func folds(b *doc.Block) bool { return b != nil && (b.Kind == doc.Details || b.Kind == doc.Front) }

// reopen folds everything as it should be, and counts the rows again.
func (l *Layout) reopen(x *box) {
	if folds(x.b) && !x.part {
		x.open = l.opens(x.b)
	}
	for _, k := range x.kids {
		l.reopen(k)
	}
	x.sum()
}

// marks are what is before the first row of a block, and before the others.
func (l *Layout) marks(x *box) (first, rest string) {
	b := x.b
	if b == nil || x.part {
		return "", ""
	}
	switch b.Kind {
	case doc.Item:
		first = "• "
		list := b.Parent
		switch {
		case b.Task == doc.Done:
			first = "☑ "
		case b.Task == doc.Todo:
			first = "☐ "
		case list != nil && list.Ordered:
			end := ". "
			if list.Marker == ')' {
				end = ") "
			}
			first = strconv.Itoa(b.Number) + end
		}
	case doc.Footnote:
		first = noteMark(int(x.at)+1) + " "
	case doc.Quote:
		return "▎ ", "▎ "
	case doc.Details, doc.Front:
		if x.open {
			return "▾ ", "  "
		}
		return "▸ ", "  "
	case doc.Description:
		return "  ", "  "
	default:
		return "", ""
	}
	return first, blanks[:min(len(blanks), utf8.RuneCountInString(first))]
}

// noteMark is the mark of a footnote, in the text and before what it says. The
// brackets tell where it begins and ends when another follows it, and when it
// comes after a number or a power, as that of m².
func noteMark(n int) string { return inSmall("("+strconv.Itoa(n)+")", doc.Sup) }

const blanks = "                                "

// markAt adds what is before row n of a box to a row.
func (l *Layout) markAt(out *line, x *box, n int) {
	if x.lead == 0 {
		return
	}
	first, rest := l.marks(x)
	role := Bullet
	switch x.b.Kind {
	case doc.Quote:
		role = alertRole(x.b.Alert)
	case doc.Details:
		if n >= x.own() {
			rest, role = "│ ", Faint
		}
	case doc.Front:
		if n >= x.own() {
			return
		}
	}
	mark := rest
	if n == 0 {
		mark = first
	} else if rest[0] == ' ' {
		role = Plain
	}
	cells := 0
	for i := range mark {
		if cells == int(x.lead) {
			mark = mark[:i]
			break
		}
		cells++
	}
	out.mark(text.Code(mark), role, cells)
}

func alertRole(a doc.Alert) Role {
	return [...]Role{
		doc.NoAlert: Line, doc.Note: Note, doc.Tip: Tip, doc.Important: Important, doc.Warning: Warning, doc.Caution: Caution,
	}[a]
}

// Rows are the rows from one up to another, as many of them as there are.
func (l *Layout) Rows(from, to int) []Row {
	from, to = max(from, 0), min(to, l.Len())
	if from >= to {
		return nil
	}
	out := make([]Row, 0, to-from)
	p := &pass{Layout: l, flows: map[flowKey][]piece{}}
	p.draw(l.root, from, to, 0, nil, &out)
	return out
}

// level is a box around the rows that are made, and the row it starts at.
type level struct {
	x     *box
	start int
}

// draw makes the rows of a box that starts at row start of the document.
func (p *pass) draw(x *box, from, to, start int, around []level, out *[]Row) {
	around = append(around, level{x, start})
	add := func(at int, r Row) {
		var l line
		for _, a := range around {
			p.markAt(&l, a.x, at-a.start)
		}
		if len(l.segs) > 0 {
			r.Segs = append(l.segs, r.Segs...)
		}
		*out = append(*out, r)
	}
	own := x.own()
	at := max(from, start)
	for ; at < min(to, start+own); at++ {
		r := x.body.row(p, x, at-start)
		if r.Block = x.block(); folds(x.b) && !x.part {
			r.Fold = Closed
			if x.open {
				r.Fold = Opened
			}
		}
		add(at, r)
	}
	if !x.open || len(x.kids) == 0 {
		return
	}
	kids := start + own + int(x.inner)
	end := start + x.total()
	for ; at < min(to, end) && at < kids; at++ {
		add(at, Row{Block: x.kids[0].block(), Off: -1, Gap: true})
	}
	if at >= min(to, end) {
		return
	}
	kid, row := x.kidAt(at - kids)
	first := at - row // where the kid starts
	for i := int(kid.at); at < to && i < len(x.kids); i++ {
		kid = x.kids[i]
		n := kid.total()
		if n == 0 {
			continue
		}
		if first < 0 {
			first = at + int(kid.gap)
		}
		for ; at < min(to, first); at++ {
			add(at, Row{Block: kid.block(), Off: -1, Gap: true})
		}
		if at < to {
			p.draw(kid, at, to, first, around, out)
			at = min(first+n, to)
		}
		first = -1
	}
}

// RowOf is the row a place is on. When it is folded away that is the row of
// what hides it, and shown is not set.
func (l *Layout) RowOf(p doc.Place) (row int, shown bool) {
	x := l.boxes[l.doc.Block(p.Key)]
	if x == nil {
		return 0, false
	}
	shut := x.shut()
	if x.b.Kind == doc.Front && x.open {
		x = x.kids[0]
	}
	n := 0
	switch body := x.body.(type) {
	case nil:
	default:
		if rows := x.pictured(); rows > 0 {
			n = partOf(p.Part, rows)
		} else if x.b.Kind != doc.Front || x.part {
			n = body.find(p.Off)
			if t, ok := body.(*textBody); ok && p.Part > 0 {
				i, _ := t.at(n)
				n += partOf(p.Part, int(t.rows[i].tall))
			}
		}
	}
	row, shown = x.start()
	if shown {
		row += n
	}
	return row, shown && !shut
}

// partOf is the row of a picture that is some part of the way down.
func partOf(part float64, rows int) int {
	return max(min(int(part*float64(rows)+1e-6), rows-1), 0)
}

// PlaceAt is the place of what is read at a row. One without text has that of
// the next that has any. below is how far down the row is from that of the
// place, so to stay where one reads, go to RowOf(p)+below.
func (l *Layout) PlaceAt(row int) (p doc.Place, below int) {
	row = min(max(row, 0), l.Len()-1)
	for _, step := range []int{1, -1} {
		for at := row; at >= 0 && at < l.Len(); at += step {
			r := l.Rows(at, at+1)[0]
			if p, ok := l.placeOf(at, r); ok {
				is, _ := l.RowOf(p)
				return p, row - is
			}
		}
	}
	return doc.Place{}, 0
}

// placeOf is the place of a row, if there is anything to read on it.
func (l *Layout) placeOf(row int, r Row) (doc.Place, bool) {
	if r.Block == nil || r.Gap {
		return doc.Place{}, false
	}
	p := doc.Place{Key: r.Block.Key, Off: r.Off}
	x := l.boxes[r.Block]
	if rows := x.pictured(); rows > 0 {
		start, _ := x.start()
		p.Off, p.Part = 0, float64(row-start)/float64(rows)
		return p, true
	}
	for _, s := range r.Segs {
		if s.Pic != nil && s.Pic.Rows > 1 { // in the text
			p.Part = float64(s.Pic.Row) / float64(s.Pic.Rows)
		}
	}
	return p, r.Off >= 0
}

// pictured is how many rows there are of a picture, in which a place is a part
// of its height. One that could not be drawn is such a picture too when its
// block has no text.
func (x *box) pictured() int {
	switch x.body.(type) {
	case pictureBody:
		return x.own()
	case failed:
		if x.b.Text == "" {
			return x.own()
		}
	}
	return 0
}

// Hit is what is at a cell.
type Hit struct {
	// Place is that of the character there, or of the one closest to it.
	Place doc.Place
	On    bool // one is there
	Link  int  // an index in Doc.Links, or -1
	// Fold is what folds or unfolds when the cell is pressed.
	Fold *doc.Block
}

// At tells what is at a cell of a row.
func (l *Layout) At(row, col int) Hit {
	h := Hit{Link: -1}
	if row < 0 || row >= l.Len() {
		h.Place, _ = l.PlaceAt(row)
		return h
	}
	r := l.Rows(row, row+1)[0]
	if r.Fold != NoFold {
		h.Fold = r.Block
	}
	var ok bool
	if h.Place, ok = l.placeOf(row, r); !ok {
		h.Place, _ = l.PlaceAt(row)
		return h
	}
	at, closest := 0, -1
	for _, s := range r.Segs {
		width := widthOf(s.Text, l.o.Pen)
		on := col >= at && col < at+width
		if on {
			h.Link = s.Link
		}
		if s.Off < 0 {
			h.On = h.On || on && s.Pic != nil
			at += width
			continue
		}
		far := max(at-col, col-at-width+1, 0)
		if closest < 0 || far < closest {
			closest = far
			switch {
			case col < at || s.Whole && on:
				h.Place.Off = s.Off
			case !on:
				h.Place.Off = s.Off + s.Len
			default:
				h.Place.Off = s.Off + byteAt(s.Text, col-at, l.o.Pen)
			}
			h.On = on
		}
		at += width
	}
	return h
}

// byteAt is where the character starts that is at a cell of l.
func byteAt(l text.Line, cell int, pen Pen) int {
	for i := 0; i < len(l.String()); {
		n, cells := pen.Next(l, i)
		if cell < cells {
			return i
		}
		i, cell = i+n, cell-cells
	}
	return len(l.String())
}

// Open reports whether a block that folds is open.
func (l *Layout) Open(b *doc.Block) bool {
	x := l.boxes[b]
	return x != nil && x.open
}

// Fold opens or closes details, or the settings at the top of a file. It
// reports whether that changed anything.
func (l *Layout) Fold(b *doc.Block, open bool) bool {
	x := l.boxes[b]
	if x == nil || !folds(b) || x.open == open {
		return false
	}
	was := x.size()
	x.open = open
	l.folds[b.Key] = open
	x.changed(was)
	return true
}

// Reveal opens all that hides a place. It reports whether anything did.
func (l *Layout) Reveal(p doc.Place) bool {
	x := l.boxes[l.doc.Block(p.Key)]
	any := x != nil && x.shut() && l.Fold(x.b, true)
	for ; x != nil; x = x.up {
		if x.up != nil && !x.up.open {
			any = l.Fold(x.up.b, true) || any
		}
	}
	return any
}
