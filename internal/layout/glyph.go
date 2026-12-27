package layout

import (
	"unicode"
	"unicode/utf8"

	"github.com/babarot/teletext/internal/text"
)

// Pen measures text. It is the one the screen is drawn with: how wide some
// characters are is up to the terminal. It is called from the goroutine that
// calls New, and from the one that uses the Layout.
type Pen interface {
	// Next is the character of l that starts at byte from, as the reader
	// sees it: how many bytes and how many cells it has.
	Next(l text.Line, from int) (size, cells int)
}

const (
	// maxGlyph is how many bytes a character may have. One can be given any
	// number of accents, all of which would go to the terminal with each row.
	maxGlyph = 128
	// window is how much of a text is looked at in one piece.
	window = 1024
)

// more stands for what there is no room to draw.
var more = text.Const("…")

// glyph is one character as the reader sees it, or one that cannot be drawn
// and has a sign in its place.
type glyph struct {
	r     rune // the first of it
	n     int  // bytes
	cells int
	odd   bool // it is drawn as text.Code tells
	cut   bool // it is drawn as "…"
}

// reader reads the characters of a text that is not fit to draw.
type reader struct {
	pen Pen
	s   string
	// line is s[from:to], of which every character is fit to draw. It ends
	// where a character surely does when whole is set.
	from, to int
	whole    bool
	line     text.Line
}

// easy is how many cells a character takes that joins no other of its kind, and
// 0 for those that the Pen has to be asked about. They are most of what
// people write.
func easy(r rune) int {
	switch {
	case r < 0x20:
		return 0
	case r < 0x7f:
		return 1
	case r < 0xa1:
		return 0
	case r < 0x300:
		if r == 0xad {
			return 0
		}
		return 1
	case r >= 0x391 && r <= 0x3a1, r >= 0x3a3 && r <= 0x3ce, r >= 0x400 && r <= 0x482:
		return 1
	case r >= 0x3001 && r <= 0x3029, r >= 0x3041 && r <= 0x3096, r >= 0x30a0 && r <= 0x30ff,
		r >= 0x4e00 && r <= 0x9fff, r >= 0xac00 && r <= 0xd7a3, r >= 0xff01 && r <= 0xff60:
		return 2
	}
	return 0
}

// next is the character at byte i, which there must be.
func (r *reader) next(i int) glyph {
	s := r.s
	c := s[i]
	if c >= ' ' && c < 0x7f && (i+1 == len(s) || s[i+1] < utf8.RuneSelf) {
		return glyph{r: rune(c), n: 1, cells: 1}
	}
	first, n := utf8.DecodeRuneInString(s[i:])
	if cells := easy(first); cells > 0 {
		if i+n == len(s) || s[i+n] < utf8.RuneSelf {
			return glyph{r: first, n: n, cells: cells}
		}
		if after, _ := utf8.DecodeRuneInString(s[i+n:]); easy(after) > 0 {
			return glyph{r: first, n: n, cells: cells}
		}
	}
	if i < r.from || i >= r.to || !r.whole && r.to-i <= maxGlyph {
		r.look(i)
	}
	if i == r.to {
		sign := text.Code(s[i : i+n])
		return glyph{r: first, n: n, cells: widthOf(sign, r.pen), odd: true}
	}
	size, cells := r.pen.Next(r.line, i-r.from)
	if size > maxGlyph {
		return glyph{r: first, n: size, cells: 1, cut: true}
	}
	return glyph{r: first, n: size, cells: cells}
}

// look finds how far the text from byte i on is fit to draw.
func (r *reader) look(i int) {
	r.from, r.to, r.whole = i, i, true
	for r.to < len(r.s) {
		if r.to-i >= window {
			r.whole = false
			break
		}
		c, n := utf8.DecodeRuneInString(r.s[r.to:])
		if easy(c) == 0 {
			if part := r.s[r.to : r.to+n]; text.Code(part).String() != part {
				break
			}
		}
		r.to += n
	}
	r.line = text.Code(r.s[i:r.to])
}

func widthOf(l text.Line, pen Pen) int {
	w := 0
	for i := 0; i < len(l.String()); {
		n, cells := pen.Next(l, i)
		i, w = i+n, w+cells
	}
	return w
}

// fitted is g in a row of width cells: one that is wider gives way to "…".
func (g glyph) fitted(width int) glyph {
	if g.cells > width {
		g.cells, g.odd, g.cut = 1, false, true
	}
	return g
}

const (
	// notFirst do not start a row, and notLast do not end one.
	notFirst = "、。，．・：；？！ー々ゝゞヽヾ…‥）」』】〕〉》｝］〙〗ぁぃぅぇぉっゃゅょゎァィゥェォッャュョヮヵヶ゛゜｡､｣･ｰｧｨｩｪｫｬｭｮｯﾞﾟ"
	notLast  = "（「『【〔〈《｛［〘〖｢"
	// The same for those that are of other scripts too, only next to a
	// character of a script without spaces.
	notFirstBeside = ",.)!?:;]}”’"
	notLastBeside  = "([{“‘"
)

// unspaced reports whether r is of a script written without spaces, in which a
// row can end after any character.
func unspaced(r rune) bool {
	return r >= 0x2e80 && (unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) ||
		r >= 0x3000 && r <= 0x303f || r == 'ー' || r >= 0xff01 && r <= 0xff9f)
}
