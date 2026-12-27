package tui

import (
	"unicode/utf8"

	"github.com/babarot/teletext/internal/match"
	"github.com/babarot/teletext/internal/migemo"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
)

// span is a part of a text, in bytes.
type span struct{ from, to int }

// find tells where the words that a list is filtered by are in a text, and
// whether they are. Every list goes by it.
func (m *model) find(words string, in text.Line) ([]span, bool) {
	return find(words, m.romaji.matcher(words), in)
}

// find looks for the words as they are written, and then for what is read so.
// Without either they may have others between their letters, but not many: nearly
// every text has the letters of a short word somewhere.
func find(words string, read *migemo.Matcher, in text.Line) ([]span, bool) {
	if words == "" {
		return nil, true
	}
	s := in.String()
	if at := match.Index(s, words); at >= 0 {
		return []span{{at, at + len(words)}}, true
	}
	if from, to := read.Next(s, 0, len(s)); from >= 0 {
		return []span{{from, to}}, true
	}
	at, ok := match.Letters(s, words, 3*utf8.RuneCountInString(words))
	if !ok {
		return nil, false
	}
	out := make([]span, len(at))
	for i, a := range at {
		_, n := utf8.DecodeRuneInString(s[a:])
		out[i] = span{a, a + n}
	}
	return out, true
}

// marked is a text with what was found in it told apart.
func marked(pen draw.Pen, l text.Line, found []span, plain, mark draw.Style) []draw.Run {
	var out []draw.Run
	add := func(from, to int, s draw.Style) {
		if from < to {
			out = append(out, draw.Run{Text: l.Slice(from, to), Style: s})
		}
	}
	at := 0
	for _, f := range found {
		// An accent goes with its letter
		from := max(pen.Boundary(l, 0, f.from), at)
		to := max(pen.Boundary(l, 0, f.to), from)
		add(at, from, plain)
		add(from, to, mark)
		at = to
	}
	add(at, len(l.String()), plain)
	return out
}
