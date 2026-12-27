package doc

import (
	"sort"
	"unicode/utf8"

	"github.com/babarot/teletext/internal/text"
)

// Shown is a part of a text as it is drawn, and which byte of the one is which
// of the other.
type Shown struct {
	line text.Line
	raw  int
	odd  []odd
}

// odd is a character that is drawn as something else.
type odd struct{ raw, rawLen, screen, screenLen int32 }

// Show makes text fit to draw. A tab becomes spaces, and what a terminal would
// obey or not show becomes a sign for it.
func Show(raw string) Shown {
	s := Shown{line: text.Code(raw), raw: len(raw)}
	if s.line.String() == raw {
		return s
	}
	screen := 0
	for i := 0; i < len(raw); {
		if raw[i] >= ' ' && raw[i] < 0x7f {
			i++
			screen++
			continue
		}
		_, n := utf8.DecodeRuneInString(raw[i:])
		if is := text.Code(raw[i : i+n]).String(); is != raw[i:i+n] {
			s.odd = append(s.odd, odd{int32(i), int32(n), int32(screen), int32(len(is))})
			screen += len(is)
		} else {
			screen += n
		}
		i += n
	}
	return s
}

// Line is what to draw.
func (s Shown) Line() text.Line { return s.line }

// Raw is the byte of the text that a byte of the line stands for. All of what
// is drawn for one character is where that starts.
func (s Shown) Raw(at int) int {
	at = min(max(at, 0), len(s.line.String()))
	i := sort.Search(len(s.odd), func(i int) bool { return int(s.odd[i].screen) > at }) - 1
	if i < 0 {
		return at
	}
	o := s.odd[i]
	if at < int(o.screen+o.screenLen) {
		return int(o.raw)
	}
	return int(o.raw+o.rawLen) + at - int(o.screen+o.screenLen)
}

// Screen is the byte of the line that a byte of the text is drawn at.
func (s Shown) Screen(at int) int {
	at = min(max(at, 0), s.raw)
	i := sort.Search(len(s.odd), func(i int) bool { return int(s.odd[i].raw) > at }) - 1
	if i < 0 {
		return at
	}
	o := s.odd[i]
	if at < int(o.raw+o.rawLen) {
		return int(o.screen)
	}
	return int(o.screen+o.screenLen) + at - int(o.raw+o.rawLen)
}
