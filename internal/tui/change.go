package tui

import (
	"sort"
	"strings"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
)

// change is the part of a document that is not as it was in the version before:
// what is left without the lines at the start and at the end that are the same.
// Where lines were only taken away it is the one that stands there now.
type change struct {
	first, last int // lines of the source, from 1
	from, to    int // the bytes of them
}

// changed finds what is new in now.
func changed(old, now string) change {
	old, now = strings.TrimSuffix(old, "\n"), strings.TrimSuffix(now, "\n")
	c := change{first: 1}
	whole := now
	for {
		a, olds, more := strings.Cut(old, "\n")
		b, news, more2 := strings.Cut(now, "\n")
		if a != b || !more2 {
			break
		}
		c.first++
		c.from += len(b) + 1
		if now = news; !more { // the rest was added
			c.last, c.to = c.first+strings.Count(now, "\n"), len(whole)
			return c
		}
		old = olds
	}
	for {
		i, j := strings.LastIndexByte(old, '\n'), strings.LastIndexByte(now, '\n')
		if old[i+1:] != now[j+1:] {
			break
		}
		if i < 0 || j < 0 { // one of them has no more
			if j >= 0 {
				now = now[:j]
			} else {
				now, _, _ = strings.Cut(whole[c.from:], "\n")
			}
			break
		}
		old, now = old[:i], now[:j]
	}
	c.last, c.to = c.first+strings.Count(now, "\n"), c.from+len(now)
	return c
}

// lines says which they are.
func (c change) lines() text.Line {
	if c.first == c.last {
		return text.Concat(text.Const("line "), text.Int(c.first))
	}
	return text.Concat(text.Const("lines "), text.Int(c.first), text.Const("-"), text.Int(c.last))
}

// place is the first of it that can be read, if there is any.
func (c change) place(d *doc.Doc) (doc.Place, bool) {
	for b := range d.All() {
		if !b.Holds() || b.To <= c.from || b.From > c.to {
			continue
		}
		off := sort.Search(len(b.Text), func(i int) bool { return b.SourceOf(i) >= c.from })
		if off == len(b.Text) && b.SourceOf(off) < c.from || b.SourceOf(off) > c.to {
			continue
		}
		return doc.Place{Key: b.Key, Off: off}, true
	}
	return doc.Place{}, false
}
