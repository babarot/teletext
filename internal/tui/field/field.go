// Package field is a place to write one line of text in, such as the words to
// find a file by.
//
// It draws no cursor of its own. An input method shows what is being composed
// where the terminal's cursor is, so whoever shows a field puts that cursor
// where Cursor tells.
//
// The cursor goes by characters as the reader sees them: an emoji made of
// several, or a letter with its accents, is one. What one cannot see is drawn
// as its number, so that a text pasted from elsewhere hides nothing.
package field

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
)

// Field is a text that is being written. Make one with New. It is not for
// several goroutines at once.
type Field struct {
	pen   draw.Pen
	limit int // of the text, in bytes
	width int

	text   string // clean
	shown  text.Line
	stops  []stop
	cursor int // the stop it is at
	left   int // the cells scrolled past at the left

	// taken is what the keys that cut took out last. Several of them in a
	// row take one text.
	taken   string
	cutting bool
}

// stop is a place the cursor can be at: before a character as the reader sees
// it, or at the end. What is between two stops is drawn, deleted and gone over
// as one.
type stop struct {
	at    int // the byte of the text
	shown int // the byte of the text as it is shown
	cell  int // the cells before it
}

// New makes a field of up to limit bytes.
func New(limit int) *Field {
	f := &Field{limit: limit}
	f.lay()
	return f
}

// Set changes how text is measured, and how wide the field is. The last cell of
// the width is left to the cursor, which can stand after the text.
func (f *Field) Set(pen draw.Pen, width int) {
	width = max(width, 0)
	if pen != f.pen {
		at := f.stops[f.cursor].at
		f.pen = pen
		f.lay()
		f.cursor = f.stopAt(at)
	}
	f.width = width
	f.follow()
}

// follow scrolls just enough to have the cursor in sight.
func (f *Field) follow() {
	x := f.stops[f.cursor].cell
	// A text that got shorter is not left scrolled past its end
	f.left = min(f.left, max(f.stops[len(f.stops)-1].cell-f.width+1, 0))
	f.left = max(min(f.left, x), x-max(f.width-1, 0))
}

// Text is what was written.
func (f *Field) Text() string { return f.text }

// clean is s with nothing in it but what one can write in a line: no control
// characters, and nothing that turns the order of the text around. It is what a
// terminal or a web page put on the clipboard, or half of a character.
func clean(s string) string {
	s = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ", "\u2028", " ", "\u2029", " ", "\u0085", " ").Replace(s)
	return strings.NewReplacer("\n", " ", "\t", " ").Replace(text.Clean(s).String())
}

// Insert puts a text in at the cursor: what was typed or pasted, whatever is in
// it. Of more than there is room for, only the start goes in.
func (f *Field) Insert(s string) {
	s = clean(s)
	if room := max(f.limit-len(f.text), 0); len(s) > room {
		stops, _ := lay(f.pen, s)
		s = s[:stops[last(stops, room)].at]
	}
	f.cutting = false
	at := f.stops[f.cursor].at
	f.replace(at, at, s)
}

// replace puts s in place of the bytes from from up to to, with the cursor
// after it.
func (f *Field) replace(from, to int, s string) {
	f.text = f.text[:from] + s + f.text[to:]
	f.lay()
	// An accent can have joined the letter before it, or what was apart can
	// be one character now. The cursor is after that.
	at := from + len(s)
	n := f.stopAt(at)
	if f.stops[n].at < at && n < len(f.stops)-1 {
		n++
	}
	f.goTo(n)
}

func (f *Field) goTo(stop int) {
	f.cursor = stop
	f.follow()
}

// View draws the field in one style, as wide as it is.
func (f *Field) View(s draw.Style) draw.Line {
	p := f.pen.Part(f.shown, f.left, f.left+f.width)
	row := draw.Join(draw.Blank(p.Lead, s.Ground), f.pen.Line(draw.Run{Text: f.shown.Slice(p.Start, p.End), Style: s}))
	return f.pen.Fit(row, f.width, s.Ground)
}

// Cursor is the cell the terminal's cursor is to be at, from the left of the
// field. It is always in the field.
func (f *Field) Cursor() int { return f.stops[f.cursor].cell - f.left }

// Press puts the cursor on the character at cell x, or at the end when it is
// after that.
func (f *Field) Press(x int) {
	f.cutting = false
	x = f.left + max(x, 0)
	f.goTo(max(sort.Search(len(f.stops), func(i int) bool { return f.stops[i].cell > x })-1, 0))
}

func (f *Field) lay() { f.stops, f.shown = lay(f.pen, f.text) }

// lay finds the places in a clean text.
func lay(pen draw.Pen, src string) ([]stop, text.Line) {
	stops, shown := []stop{{}}, text.Code(src)
	// A character of the text can be several on the screen, as one that cannot
	// be seen is, and several can be one, as a letter and its accent are. A stop
	// is where both end.
	var end, char stop // of the characters of the text, and of those shown
	for end.at < len(src) {
		r, n := utf8.DecodeRuneInString(src[end.at:])
		if r >= ' ' && r <= '~' {
			end.shown++
		} else {
			end.shown += len(text.Code(src[end.at : end.at+n]).String())
		}
		end.at += n
		for char.shown < end.shown {
			size, cells := pen.Next(shown, char.shown)
			char.shown, char.cell = char.shown+size, char.cell+cells
		}
		if char.shown > end.shown {
			continue
		}
		s := stop{end.at, end.shown, char.cell}
		switch last := len(stops) - 1; {
		case s.cell > stops[last].cell || last == 0 && end.at == len(src):
			stops = append(stops, s)
		case last > 0: // it takes no room of its own, so it goes with what is before it
			stops[last] = s
		}
	}
	return stops, shown
}

// last is the last stop that is not after byte at.
func last(stops []stop, at int) int {
	return max(sort.Search(len(stops), func(i int) bool { return stops[i].at > at })-1, 0)
}

func (f *Field) stopAt(at int) int { return last(f.stops, at) }

// first is the first rune of the character after a stop.
func (f *Field) first(stop int) rune {
	r, _ := utf8.DecodeRuneInString(f.text[f.stops[stop].at:])
	return r
}

// wordLeft is the start of the word before the cursor, and wordRight the end
// of the one after it.
func (f *Field) wordLeft() int {
	i := f.cursor
	for i > 0 && kindOf(f.first(i-1)) == apart {
		i--
	}
	if i > 0 {
		for k := kindOf(f.first(i - 1)); i > 0 && kindOf(f.first(i-1)) == k; {
			i--
		}
	}
	return i
}

func (f *Field) wordRight() int {
	i, end := f.cursor, len(f.stops)-1
	for i < end && kindOf(f.first(i)) == apart {
		i++
	}
	if i < end {
		for k := kindOf(f.first(i)); i < end && kindOf(f.first(i)) == k; {
			i++
		}
	}
	return i
}

// remove deletes what is between the cursor and another stop. What is cut can
// be put back.
func (f *Field) remove(to int, cut bool) {
	from, to := f.stops[min(f.cursor, to)].at, f.stops[max(f.cursor, to)].at
	if from == to {
		return
	}
	if cut {
		s := f.text[from:to]
		switch {
		case !f.cutting:
			f.taken = s
		case from == f.stops[f.cursor].at:
			f.taken += s
		default:
			f.taken = s + f.taken
		}
	}
	f.cutting = cut
	f.replace(from, to, "")
}

// kind is what a character is, to find the ends of words. Where a script puts
// no spaces between words, a word is a run of one script.
type kind uint8

const (
	apart kind = iota // spaces, and signs such as commas, between words
	letters
	hiragana
	katakana
	han
	symbols // emoji and the like
)

func kindOf(r rune) kind {
	switch {
	case unicode.Is(unicode.Hiragana, r):
		return hiragana
	case unicode.Is(unicode.Katakana, r), r == 'ー':
		return katakana
	case unicode.Is(unicode.Han, r):
		return han
	case unicode.IsLetter(r), unicode.IsDigit(r), unicode.IsMark(r), r == '_':
		return letters
	case unicode.Is(unicode.So, r):
		return symbols
	}
	return apart
}
