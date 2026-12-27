// Package layout lays a document out in rows of a width: what is on each row,
// and which part of the document that is. It knows no colors and no terminal.
// A row is made of parts that say what they are, and whoever draws them picks
// the colors, so another theme needs no new layout.
//
// The rows are not kept, only where each starts in the text of its block.
// Those on the screen are made when they are asked for, in a time that does
// not grow with the document. The blocks are a tree that knows how many rows
// each part has, and what is folded is laid out as well, so that folding only
// changes a few sums.
//
// Every part of a row leads back to its place in the text of the block, and
// every place to its row. That is what searching, choosing text and staying at
// the line one reads are made of.
package layout

import (
	"context"
	"maps"
	"slices"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/highlight"
	"github.com/babarot/teletext/internal/text"
)

// Options are how a document is to look, as far as that changes its rows. The
// functions are called by New and Refresh.
type Options struct {
	Width int // of a row, at least 1
	Pen   Pen

	Spacing  Spacing
	Headings Headings
	// HeadingRules has a thin rule as wide as the text below the headings of
	// the first two levels, in place of that of Underlined.
	HeadingRules bool
	URLs         bool // where a link goes is told after it

	Frame   Frame
	Numbers bool // the lines of code have numbers
	Cut     bool // a line of code has one row, which Shift moves

	Table   TableFrame
	Details Start
	Front   Front

	// Formula tells how to show math in a line of text. Without it, all is
	// shown as it is written.
	Formula func(src string) (string, Form)
	// Picture tells what there is of a picture. Without it, all are Waiting.
	Picture func(Ask) Drawn
}

// Spacing is how much room is between blocks.
type Spacing uint8

const (
	Normal  Spacing = iota // a row
	Compact                // none, but for one before a heading
	Relaxed                // two rows
)

// Headings is how headings look.
type Headings uint8

const (
	Underlined Headings = iota // the first two levels
	Banded                     // on a ground as wide as the text
	Hashed                     // with the "#" they are written with
	Bare
)

// Frame is what is around code.
type Frame uint8

const (
	Bar Frame = iota // a line at its left
	Box
	Fill // a ground
	NoFrame
)

// TableFrame is the lines of a table.
type TableFrame uint8

const (
	Grid  TableFrame = iota // around every cell
	Rules                   // above, below and after the header
	NoRules
)

// Start is which details are open before anyone folds them.
type Start uint8

const (
	AsWritten Start = iota
	AllOpen
	AllClosed
)

// Front is how the settings at the top of a file are shown.
type Front uint8

const (
	Folded Front = iota
	Shown
	Hidden
)

// Form is how math in a line of text is shown.
type Form uint8

const (
	AsSource Form = iota
	AsPicture
	AsText
)

// Role is what a part of a row is. Its Style and Link tell more: a word can be
// code in a link in a heading.
type Role uint8

const (
	Plain   Role = iota
	Title        // a heading of the first level, and the line below it
	Heading      // the others
	Muted        // what matters less
	Bullet       // the mark of an item, and what folds
	Line         // the lines of tables, frames and rules
	Faint        // a line that is to be seen less
	Trouble      // why something is not shown as it should be
	URL          // where a link goes, told after it
	CodeText

	// The syntax of code.
	Keyword
	Type
	Constant
	Function
	Comment
	String

	// The lines of a diff.
	Added
	Removed
	DiffHead

	// The kinds of alert.
	Note
	Tip
	Important
	Warning
	Caution
)

// Ground is what a part of a row stands on.
type Ground uint8

const (
	NoGround Ground = iota
	CodeGround
	TitleBand
	HeadingBand
)

// Row is a row of the document. One without parts is blank.
type Row struct {
	Segs []Seg
	// Block is what the row is of. Between two blocks it is the second.
	Block *doc.Block
	// Off is the byte of the text of Block that the row starts at, or -1 when
	// it has none of it.
	Off  int
	Fold Fold
	Mark highlight.Mark // of a line of a diff
	Gap  bool           // it is only there to keep blocks apart
}

// Fold tells of the rows that fold and unfold their block when pressed.
type Fold uint8

const (
	NoFold Fold = iota
	Closed
	Opened
)

// Seg is a part of a row that is all alike.
type Seg struct {
	Text text.Line
	// Off is the byte of the text of the block that Text starts at, and Len how
	// many bytes it stands for. Off is -1 for what is not of the text: frames,
	// bullets and so on.
	Off, Len int
	// Whole tells that Text is not the same as those bytes. A tab is drawn as
	// spaces, and x^2 as x².
	Whole  bool
	Role   Role
	Style  doc.Style
	Ground Ground
	Link   int  // an index in Doc.Links, or -1
	Pic    *Pic // of a picture that goes over it, and Text is blank
}

// Part is the part of s.Text, by bytes, that shows the bytes from up to to of
// the text of the block. It is empty when nothing of them is here.
func (s Seg) Part(from, to int) (int, int) {
	from, to = max(from, s.Off), min(to, s.Off+s.Len)
	switch {
	case s.Off < 0 || from >= to:
		return 0, 0
	case s.Whole:
		return 0, len(s.Text.String())
	}
	return from - s.Off, to - s.Off
}

// Layout is a document in rows. It is for one goroutine: the one that draws the
// screen. To lay out in the background, call New there, and Adopt and Refresh
// on what it made when it is back.
type Layout struct {
	doc    *doc.Doc
	o      Options
	root   *box
	boxes  map[*doc.Block]*box
	pics   []*box // those that show pictures
	notes  map[string]int
	folds  map[doc.Key]bool
	colors map[doc.Key]highlight.Code
	shift  int
	reach  int // how far shift can go
	turns  int // how often Refresh changed something

	scratch []piece
	rows    []row
}

// New lays a document out. The only error is that of ctx, when it ends first.
func New(ctx context.Context, d *doc.Doc, o Options) (*Layout, error) {
	o.Width = max(o.Width, 1)
	l := &Layout{
		doc:    d,
		o:      o,
		boxes:  map[*doc.Block]*box{},
		folds:  map[doc.Key]bool{},
		colors: map[doc.Key]highlight.Code{},
	}
	if err := l.build(ctx); err != nil {
		return nil, err
	}
	l.scratch, l.rows = nil, nil
	return l, nil
}

// State is what changed since the document was laid out, for the next layout.
// Nothing of it is shared with the one it is from.
type State struct {
	Folds  map[doc.Key]bool // whether it is open
	Colors map[doc.Key]highlight.Code
	Shift  int
}

// State is what Fold, Reveal, Color and Shift changed.
func (l *Layout) State() State {
	return State{maps.Clone(l.folds), maps.Clone(l.colors), l.shift}
}

// Adopt takes over the state of another layout.
func (l *Layout) Adopt(s State) {
	l.folds, l.colors = map[doc.Key]bool{}, map[doc.Key]highlight.Code{}
	maps.Copy(l.folds, s.Folds)
	maps.Copy(l.colors, s.Colors)
	l.reopen(l.root)
	l.Shift(s.Shift)
}

// Moved is the state for the next version of a document. The syntax of code
// that changed is left out.
func (s State) Moved(old *doc.Doc, m *doc.Moves) State {
	out := State{map[doc.Key]bool{}, map[doc.Key]highlight.Code{}, s.Shift}
	to := func(k doc.Key) (was, is *doc.Block) {
		if was = old.Block(k); was != nil {
			is = m.Block(was)
		}
		return was, is
	}
	for k, open := range s.Folds {
		if _, b := to(k); b != nil {
			out.Folds[b.Key] = open
		}
	}
	for k, c := range s.Colors {
		if was, b := to(k); b != nil && b.Text == was.Text && b.Info == was.Info {
			out.Colors[b.Key] = c
		}
	}
	return out
}

// Color says what the syntax of a piece of code is. No row moves by it.
func (l *Layout) Color(b *doc.Block, c highlight.Code) { l.colors[b.Key] = c }

// Shift moves the code that is cut at the edge by a number of cells to the
// left, as far as its longest line needs, and returns by how many.
func (l *Layout) Shift(cells int) int {
	l.shift = min(max(cells, 0), l.reach)
	return l.shift
}

// Len is how many rows there are.
func (l *Layout) Len() int { return l.root.total() }

// Range is a part of the text of a block.
type Range struct {
	Block    *doc.Block
	From, To int
}

// Between is the text between two places, in either order, by blocks and as
// they stand on the screen. What is folded is not in it.
func (l *Layout) Between(a, b doc.Place) []Range {
	x, from := l.seen(a)
	y, to := l.seen(b)
	if x == nil || y == nil {
		return nil
	}
	if x == y {
		if x.shut() {
			return nil
		}
		return []Range{{x.b, min(from, to), max(from, to)}}
	}
	if before(y, x) {
		x, y, from, to = y, x, to, from
	}
	var out []Range
	for z := range l.after(x) {
		if z.b == nil || z.part || z.shut() || !z.b.Holds() {
			if z == y {
				break
			}
			continue
		}
		r := Range{z.b, 0, len(z.b.Text)}
		if z == x {
			r.From = from
		}
		if z == y {
			r.To = to
		}
		out = append(out, r)
		if z == y {
			break
		}
	}
	return out
}

// seen is the box a place is in, or the closed one that hides it.
func (l *Layout) seen(p doc.Place) (*box, int) {
	x := l.boxes[l.doc.Block(p.Key)]
	if x == nil {
		return nil, 0
	}
	off := min(max(p.Off, 0), len(x.b.Text))
	if x.shut() {
		off = 0
	}
	for up := x.up; up != nil; up = up.up {
		if !up.open {
			x, off = up, 0
		}
	}
	return x, off
}

// numbered gives the footnotes numbers in the order the text refers to them,
// and tells them in that order. Those that only other footnotes refer to come
// after, and those that nothing does last.
func (l *Layout) numbered() []*doc.Block {
	var all []*doc.Block
	for b := range l.doc.All() {
		if b.Kind == doc.Footnote {
			all = append(all, b)
		}
	}
	if len(all) == 0 {
		return nil
	}
	l.notes = map[string]int{}
	var order []*doc.Block
	seen := map[*doc.Block]bool{}
	add := func(b *doc.Block) {
		if b != nil && !seen[b] {
			seen[b] = true
			order = append(order, b)
			if _, ok := l.notes[b.Label]; !ok {
				l.notes[b.Label] = len(order)
			}
		}
	}
	inside := map[*doc.Block][]string{}
	for i := range l.doc.Links {
		link := &l.doc.Links[i]
		if link.Note == "" {
			continue
		}
		in := link.Block
		for in != nil && in.Kind != doc.Footnote {
			in = in.Parent
		}
		if in == nil {
			add(l.doc.Note(link.Note))
		} else {
			inside[in] = append(inside[in], link.Note)
		}
	}
	follow := func(i int) {
		for ; i < len(order); i++ {
			for _, label := range inside[order[i]] {
				add(l.doc.Note(label))
			}
		}
	}
	follow(0)
	for _, b := range all {
		n := len(order)
		add(b)
		follow(n)
	}
	return slices.Clip(order)
}
