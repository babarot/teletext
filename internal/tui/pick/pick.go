// Package pick is the text of a document that one chooses, and what of it is
// copied. A choice is held by the two characters at its ends, and not by where they
// are on the screen, so it is of the same text when the rows are others.
package pick

import (
	"strings"
	"unicode/utf8"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/text"
)

// Most is how many bytes are copied. A terminal gets them as base64, a third
// longer, and tmux drops what is over 1 MiB of that without a word.
const Most = 700_000

// Choice is the text from one character to another, with both. The zero value is
// none.
type Choice struct {
	from, to layout.Char
	back     bool // the text of to comes before that of from
	on       bool
}

// From is a choice that goes nowhere yet.
func From(c layout.Char) Choice { return Choice{from: c, to: c, on: true} }

// To is c with its other end at another character of a layout. The one it is from
// stays.
func (c Choice) To(l *layout.Layout, to layout.Char) Choice {
	return Choice{c.from, to, l.Before(to.Key, c.from.Key), c.on}
}

// On reports whether there is one.
func (c Choice) On() bool { return c.on }

// In is what is chosen of a document as it is laid out.
func (c Choice) In(l *layout.Layout) layout.Chosen {
	if !c.on || l == nil {
		return layout.Chosen{}
	}
	return l.Chosen(c.from, c.to)
}

// Taken is what is copied.
type Taken struct {
	Text   string
	Count  int  // characters of it
	Hidden int  // those that were left out
	Long   bool // there is more than Most, and nothing is copied
}

// Take is what is chosen, fit for a clipboard. Characters that do something, or
// that are not seen but read, are left out: pasted into a shell they could run
// what nobody has seen.
func (c Choice) Take(l *layout.Layout) Taken {
	s, ok := c.In(l).Copy(Most)
	if !ok {
		return Taken{Long: true}
	}
	is := text.CleanAll(s).String()
	n := utf8.RuneCountInString(is)
	return Taken{Text: is, Count: n, Hidden: utf8.RuneCountInString(s) - n}
}

// Moved is c in the next version of its document, and as that is laid out: the
// notes are told in another order than they are written in. It is dropped when one of the two
// characters is not there, or they are not in the same order: it would be of a text
// that nobody has chosen. What is between them may be another.
func (c Choice) Moved(old *doc.Doc, moves *doc.Moves, now *layout.Layout) (Choice, bool) {
	if !c.on {
		return c, false
	}
	from, ok := moved(old, moves, c.from)
	to, ok2 := moved(old, moves, c.to)
	if !ok || !ok2 || now.Before(to.Key, from.Key) != c.back || c.from.Key == c.to.Key && order(from, to) != order(c.from, c.to) {
		return Choice{}, false
	}
	return Choice{from, to, c.back, true}, true
}

// moved is a character in the next version, if all of the text before or after it
// is the same there.
func moved(old *doc.Doc, moves *doc.Moves, c layout.Char) (layout.Char, bool) {
	b := old.Block(c.Key)
	if b == nil {
		return c, false
	}
	n := moves.Block(b)
	if n == nil {
		return c, false
	}
	// Where there is no character, the one beside it tells
	from, to := c.Off, c.To
	if from == to && to < len(b.Text) {
		_, size := utf8.DecodeRuneInString(b.Text[to:])
		to += size
	} else if from == to {
		_, size := utf8.DecodeLastRuneInString(b.Text)
		from -= size
	}
	by := 0
	switch {
	case strings.HasPrefix(n.Text, b.Text[:to]):
	case strings.HasSuffix(n.Text, b.Text[from:]):
		by = len(n.Text) - len(b.Text)
	default:
		return c, false
	}
	c.Key, c.Off, c.To = n.Key, c.Off+by, c.To+by
	return c, true
}

// order tells which of two characters of one text is the first: -1, 1, or 0 for the same. It
// is 2 when they share a part, which two of the same version never do.
func order(x, y layout.Char) int {
	switch {
	case x.Off == y.Off && x.To == y.To:
		return 0
	case x.To <= y.Off:
		return -1
	case y.To <= x.Off:
		return 1
	}
	return 2
}
