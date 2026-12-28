// Package doc makes a tree of blocks from a Markdown text: headings,
// paragraphs, code, tables and so on, as they are read and not as they are
// drawn. It knows no width and no color.
//
// Each block has a text of its own, the one that is read, searched and copied:
// without the marks of Markdown, and with its lines joined. Every character
// of it leads back to its place in the source, so an editor can be opened at
// the line one is reading. A place in a document is a block and an offset in
// that text, which stays right when the width changes, and which Match
// carries over to the next version of the document.
//
// The text is as the author wrote it, control characters included, and not
// fit to draw. Show makes a part of it fit.
//
// A document is not to be trusted. A few kilobytes can take a parser minutes
// or gigabytes, so there are limits, looked at before the work they are there
// for. What is over one is shown as it is written, with the reason.
package doc

import (
	"iter"
	"net/url"
	"sort"
	"strings"

	"github.com/babarot/teletext/internal/text"
)

// Doc is a Markdown text as a tree. It is not changed once it is made, and
// can be used by several goroutines at once.
type Doc struct {
	Blocks   []*Block
	Headings []*Block // in the order of the text, those of HTML too
	Links    []Link   // in the order of the text
	Images   []Image
	// Why tells why the whole document is shown as it is written. It is empty
	// when it is not.
	Why text.Line

	src    string
	size   int     // about
	slow   int     // as in Seed
	starts []int32 // the offsets the lines start at
	blocks map[Key]*Block
	names  map[string]Place
	notes  map[string]*Block
}

// Kind is what a block is.
type Kind uint8

const (
	Paragraph   Kind = iota
	Heading          // Level, Slug
	Code             // Lang, Info
	List             // holds Items; Ordered, Tight, Marker
	Item             // holds blocks; Number, Task
	Quote            // holds blocks; Alert
	Table            // Table
	Rule             //
	Details          // holds blocks, and its text is the summary; Open
	Picture          // Picture; the text is the source of a diagram or formula
	Definitions      // holds Terms and Descriptions
	Term             //
	Description      // holds blocks
	Footnote         // holds blocks; Label
	Front            // the settings at the top of a file; Lang
	Source           // a part shown as it is written; Why
)

// Align is where text stands in the room it has.
type Align uint8

const (
	AlignNone Align = iota // as the rest
	AlignLeft
	AlignCenter
	AlignRight
)

// Alert is the kind of a quote that starts with a line like [!NOTE].
type Alert uint8

const (
	NoAlert Alert = iota
	Note
	Tip
	Important
	Warning
	Caution
)

// Task is the box of an item in a list of tasks.
type Task uint8

const (
	NoTask Task = iota
	Todo
	Done
)

// Block is a part of the document.
type Block struct {
	Kind    Kind
	Align   Align
	Alert   Alert // of a Quote
	Task    Task  // of an Item
	Marker  byte  // of a List: one of "-+*.)"
	Gap     bool  // a blank line is before it
	Ordered bool  // of a List
	Tight   bool  // of a List
	Open    bool  // of Details that start unfolded

	Key    Key
	Parent *Block // nil at the top level
	Kids   []*Block

	// From and To are the bytes of the source it takes.
	From, To int
	// Text is what is read of it. It is not fit to draw. A newline in it ends
	// a row. In a table a tab is between two cells, and a newline between two
	// rows.
	Text string
	// Spans are the parts of Text that differ from the rest, in order and
	// apart from each other.
	Spans []Span

	Level  int    // of a Heading, 1 to 6
	Slug   string // of a Heading, what #slug goes to
	Lang   string // of Code and Front, the first word of Info
	Info   string // of Code, all that follows the opening
	Number int    // of an Item of an ordered list
	Label  string // of a Footnote

	Table   *TableOf
	Picture *PictureOf
	Why     text.Line // of a Source

	runs []run
	bare bool // Details without a summary
}

// Style is how a part of a text differs from the rest. Several can be set.
type Style uint16

const (
	Bold Style = 1 << iota
	Italic
	Underline
	Strike
	CodeSpan
	Kbd
	Mark
	Sub
	Sup
	Math    // TeX, without the marks around it
	Display // Math that was written to stand by itself
	NoteRef // the label of a footnote
	Alt     // what stands for an image in a line of text
)

// Span is a part of the text of a block, by bytes.
type Span struct {
	From, To int32
	Link     int32 // an index in Doc.Links, or -1
	Image    int32 // an index in Doc.Images, or -1
	Style    Style
}

// TableOf is what is in a table. The first row is its header, and each row has
// as many cells as there are columns.
type TableOf struct {
	Align []Align
	Rows  [][]Cell
}

// Cell is the part of the text of its table that a cell is.
type Cell struct{ From, To int32 }

// PictureKind is what a picture is made from.
type PictureKind uint8

const (
	FromImage PictureKind = iota
	FromMermaid
	FromMath
)

// PictureOf is what a picture shows.
type PictureOf struct {
	Kind  PictureKind
	Image int // an index in Doc.Images, or -1
	Link  int // an index in Doc.Links, or -1
}

// Link is a part of a text that leads somewhere. What it leads to is as it was
// written, and neither fit to draw nor checked.
type Link struct {
	Dest string
	// Wiki tells that Dest is the name of a page, as in [[name#heading]].
	Wiki bool
	// Note is the label of the footnote it goes to, and empty for others.
	Note     string
	Block    *Block
	From, To int32 // in Block.Text; the same for a picture
}

// Image is an image the text shows. Nothing of it is checked.
type Image struct {
	Alt, Src string
	// Dark and Light are what to show instead on such a background.
	Dark, Light string
	Width       string // as written, "300" or "50%"
}

// Source is the text that the offsets of the document are in: the one it was
// made from, without a byte order mark and with every line ending in "\n".
// Its lines have the same numbers.
func (d *Doc) Source() string { return d.src }

// Size is about how many bytes of memory the document takes, without its source.
func (d *Doc) Size() int { return d.size }

// Line is the line of a byte of the source, from 1.
func (d *Doc) Line(at int) int {
	return max(sort.Search(len(d.starts), func(i int) bool { return int(d.starts[i]) > at }), 1)
}

// All goes through all blocks in the order of the text, a block before those
// in it.
func (d *Doc) All() iter.Seq[*Block] {
	return func(yield func(*Block) bool) { each(d.Blocks, yield) }
}

func each(blocks []*Block, yield func(*Block) bool) bool {
	for _, b := range blocks {
		if !yield(b) || !each(b.Kids, yield) {
			return false
		}
	}
	return true
}

// Block is the block with a key, or nil.
func (d *Doc) Block(k Key) *Block { return d.blocks[k] }

// LineOf is the line of the source that a place is on, from 1. That of a block
// that is not in the document is the first.
func (d *Doc) LineOf(p Place) int {
	b := d.blocks[p.Key]
	if b == nil {
		return 1
	}
	return d.Line(b.SourceOf(p.Off))
}

// Target is where a link to #name goes: a heading, or a tag with that name.
// name can be written as in an address, with "%E3" for a byte.
func (d *Doc) Target(name string) (Place, bool) {
	name = strings.TrimPrefix(name, "#")
	names := []string{name}
	if s, err := url.PathUnescape(name); err == nil {
		names = append(names, s)
	}
	for _, s := range names {
		if p, ok := d.names[s]; ok {
			return p, true
		}
	}
	for _, s := range names {
		if p, ok := d.names[strings.ToLower(s)]; ok {
			return p, true
		}
	}
	return Place{}, false
}

// Note is the footnote with a label, or nil.
func (d *Doc) Note(label string) *Block { return d.notes[label] }

// SourceOf is the byte of the source that a byte of the text comes from. For
// what is not written as it reads, such as &amp;, it is where that starts, and
// for a block without a text where the block does.
func (b *Block) SourceOf(off int) int {
	off = min(max(off, 0), len(b.Text))
	if b.runs == nil {
		return min(b.From+off, b.To)
	}
	i := sort.Search(len(b.runs), func(i int) bool { return int(b.runs[i].at) > off }) - 1
	if i < 0 {
		return b.From
	}
	r := b.runs[i]
	return int(r.src) + min(off-int(r.at), int(r.n))
}

// Holds reports whether a place can be in the block itself, and not only in
// the blocks it holds.
func (b *Block) Holds() bool {
	switch b.Kind {
	case List, Item, Quote, Definitions, Description, Footnote:
		return len(b.Kids) == 0
	}
	return true
}
