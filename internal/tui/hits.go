package tui

import (
	"context"
	"slices"
	"sort"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/layout"
	"github.com/babarot/teletext/internal/match"
	"github.com/babarot/teletext/internal/migemo"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// mostHits is how many matches are counted. One letter in a document of the
	// largest size would have millions.
	mostHits = 100_000
	// seekPart is how many bytes are looked through before it is asked whether
	// anybody still wants to know.
	seekPart = 64 << 10
	// readWords is how many words are told that were found by their reading.
	readWords = 8
)

// hit is a match: the bytes from one up to another of a text.
type hit struct{ text, from, to int32 }

// finds are the matches in a version of a document. Nothing in it changes.
type finds struct {
	of    wanted
	texts []layout.Text
	hits  []hit // in the order of the screen
	more  bool  // there are others than these
	in    map[*doc.Block]int32
	words []text.Line // that were found by how they are read
}

// find looks for words in all of the texts, on a goroutine of its own. When
// there are too many matches it has those from byte off of text from on.
func (of wanted) find(ctx context.Context, texts []layout.Text, read *migemo.Matcher, from, off int) (*finds, error) {
	f := &finds{of: of, texts: texts, in: map[*doc.Block]int32{}}
	var err error
	if f.hits, f.more, err = seek(ctx, texts, of.query, read, from, off, mostHits); err != nil {
		return nil, err
	}
	last := int32(-1)
	seen := map[string]bool{}
	for _, h := range f.hits {
		b := texts[h.text].Block
		if h.text != last {
			f.in[b], last = h.text, h.text
		}
		if read == nil || len(f.words) == readWords {
			continue
		}
		word := b.Text[h.from:h.to]
		if at, _ := read.Next(word, 0, 1); at == 0 && !seen[word] {
			seen[word] = true
			f.words = append(f.words, text.Code(word))
		}
	}
	return f, nil
}

// seek finds the words as they are written and as they are read. From most
// matches on, it gives those from byte off of text from on, and then those from
// the start.
func seek(ctx context.Context, texts []layout.Text, words string, read *migemo.Matcher, from, off, most int) (hits []hit, more bool, err error) {
	s := seeker{ctx: ctx, words: words, read: read, most: most + 1}
	for i, t := range texts {
		if err := s.look(i, t, 0); err != nil {
			return nil, false, err
		}
	}
	if len(s.hits) <= most {
		return s.hits, false, nil
	}
	top := s.hits
	s.hits, s.most = nil, most
	for i := from; i < len(texts); i++ {
		if err := s.look(i, texts[i], off); err != nil {
			return nil, false, err
		}
		off = 0
	}
	if n := most - len(s.hits); n > 0 {
		if len(s.hits) > 0 {
			first := s.hits[0]
			n = min(n, sort.Search(len(top), func(i int) bool {
				return top[i].text > first.text || top[i].text == first.text && top[i].to > first.from
			}))
		}
		s.hits = append(slices.Clone(top[:n]), s.hits...)
	}
	return s.hits, true, nil
}

type seeker struct {
	ctx   context.Context
	words string
	read  *migemo.Matcher
	most  int
	hits  []hit
}

// look goes through a text from byte at on.
func (s *seeker) look(i int, t layout.Text, at int) error {
	in, hidden := t.Block.Text, t.Hidden
	for at < len(in) || at == 0 {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		if len(s.hits) >= s.most {
			return nil
		}
		end := min(at+seekPart, len(in))
		// What begins in the part may end after it
		written := match.All(in[at:min(end+len(s.words)-1, len(in))], s.words, s.most)
		next := end
		readFrom, readTo := s.read.Next(in, at, end)
		for pos := at; len(written) > 0 || readFrom >= 0; {
			from, to := readFrom, readTo
			if len(written) > 0 {
				if w := at + written[0]; from < 0 || w <= from {
					from, to = w, w+len(s.words)
				}
			}
			if from >= pos {
				for len(hidden) > 0 && hidden[0][1] <= from {
					hidden = hidden[1:]
				}
				if len(hidden) == 0 || hidden[0][0] >= to {
					if s.hits = append(s.hits, hit{int32(i), int32(from), int32(to)}); len(s.hits) >= s.most {
						return nil
					}
				}
				pos = to
			}
			for len(written) > 0 && at+written[0] < pos {
				written = written[1:]
			}
			if readFrom >= 0 && readFrom < pos {
				readFrom, readTo = s.read.Next(in, pos, end)
			}
			next = max(next, pos)
		}
		if next == at { // the text is empty
			return nil
		}
		at = next
	}
	return nil
}

// on are the matches in a block, by their place in hits.
func (f *finds) on(b *doc.Block) (from, to int) {
	i, ok := f.in[b]
	if !ok {
		return 0, 0
	}
	from = sort.Search(len(f.hits), func(n int) bool { return f.hits[n].text >= i })
	return from, from + sort.Search(len(f.hits)-from, func(n int) bool { return f.hits[from+n].text > i })
}

func (f *finds) place(i int) doc.Place {
	h := f.hits[i]
	return doc.Place{Key: f.texts[h.text].Block.Key, Off: int(h.from)}
}

// textAt is the first text that is seen on a row of the layout, or on none before
// it. All that is folded away is on the row of what it is folded in.
func textAt(texts []layout.Text, rows *layout.Layout, row int) int {
	start := func(i int) int {
		at, _ := rows.RowOf(doc.Place{Key: texts[i].Block.Key})
		return at
	}
	i := sort.Search(len(texts), func(i int) bool { return start(i) >= row })
	if i > 0 && (i == len(texts) || start(i) > row) {
		i-- // it began above
	}
	return i
}

// from is the first match from a row on, or without any that of the document.
func (f *finds) from(rows *layout.Layout, row int) int {
	if len(f.hits) == 0 {
		return -1
	}
	below := func(i int) bool {
		at, _ := rows.RowOf(f.place(i))
		return at >= row
	}
	i := int32(textAt(f.texts, rows, row))
	n := sort.Search(len(f.hits), func(n int) bool { return f.hits[n].text >= i })
	if n < len(f.hits) && f.texts[f.hits[n].text].Block.Kind == doc.Table {
		// Its cells beside each other are after each other in the text
		for n < len(f.hits) && !below(n) {
			n++
		}
	} else {
		n += sort.Search(len(f.hits)-n, func(k int) bool { return below(n + k) })
	}
	if n == len(f.hits) {
		return 0
	}
	return n
}

// at is the match at a place, or the next one after it.
func (f *finds) at(rows *layout.Layout, p doc.Place) int {
	if len(f.hits) == 0 {
		return -1
	}
	i := slices.IndexFunc(f.texts, func(t layout.Text) bool { return t.Block.Key == p.Key })
	if i < 0 { // something is drawn in its place
		row, _ := rows.RowOf(p)
		return f.from(rows, row)
	}
	n := sort.Search(len(f.hits), func(n int) bool {
		h := f.hits[n]
		return int(h.text) > i || int(h.text) == i && int(h.from) >= p.Off
	})
	if n == len(f.hits) {
		return 0
	}
	return n
}

// painted are the matches that are drawn. The zero value has none.
type painted struct {
	*finds
	at            int // the one gone to
	match, chosen theme.Fill
}

// add adds a part of a row with what was found in it told apart.
func (m painted) add(out []draw.Run, pen draw.Pen, b *doc.Block, s layout.Seg, plain draw.Style) []draw.Run {
	put := func(from, to int, st draw.Style) {
		if from < to {
			out = append(out, draw.Run{Text: s.Text.Slice(from, to), Style: st})
		}
	}
	end, done := len(s.Text.String()), 0
	if m.finds != nil && s.Off >= 0 && s.Pic == nil {
		from, to := m.on(b)
		from += sort.Search(to-from, func(n int) bool { return int(m.hits[from+n].to) > s.Off })
		for i := from; i < to && int(m.hits[i].from) < s.Off+s.Len; i++ {
			a, z := s.Part(int(m.hits[i].from), int(m.hits[i].to))
			a = max(pen.Boundary(s.Text, done, a), done)
			z = max(pen.Boundary(s.Text, a, z), a)
			st, fill := plain, m.match
			if i == m.at {
				fill = m.chosen
			}
			st.Ink, st.Ground = fill.Text, fill.Ground
			put(done, a, plain)
			put(a, z, st)
			done = z
		}
	}
	put(done, end, plain)
	return out
}
