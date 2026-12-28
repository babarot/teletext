package tui

import (
	"sort"
	"strings"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
)

// lines are some next to each other in the source of a document.
type lines struct {
	first, last int // from 1
	from, to    int // the bytes of them
}

// change is what is not as it was in the version before of a document. Where lines
// were only taken away it is the one that stands there now.
type change struct {
	lines         // from the first that changed to the last
	parts []lines // those that changed, in order; what is between them did not
}

// changed finds what is new in now.
func changed(old, now string) change {
	old, now = strings.TrimSuffix(old, "\n"), strings.TrimSuffix(now, "\n")
	c := change{lines: around(old, now)}
	// The rest is the same in both, also when it is some of the same lines
	rest := max(len(old)-(len(now)-c.to), min(c.from, len(old)))
	parts, ok := doc.NewLines(old[min(c.from, len(old)):rest], now[c.from:c.to])
	if !ok || len(parts) < 2 {
		c.parts = []lines{c.lines}
		return c
	}
	line, at := 0, c.from
	next := func() { // goes to the next line
		line++
		if n := strings.IndexByte(now[at:c.to], '\n'); n >= 0 {
			at += n + 1
		}
	}
	for _, p := range parts {
		for line < p.From && line < c.last-c.first {
			next()
		}
		is := lines{first: c.first + line, from: at}
		for line < p.To-1 {
			next()
		}
		is.last, is.to = c.first+line, c.to
		if n := strings.IndexByte(now[at:c.to], '\n'); n >= 0 {
			is.to = at + n
		}
		if n := len(c.parts); n > 0 && c.parts[n-1].last >= is.first {
			continue // lines were taken away at two places, and one stands there now
		}
		c.parts = append(c.parts, is)
	}
	return c
}

// around is what is left without the lines at the start and at the end that are
// the same.
func around(old, now string) lines {
	c := lines{first: 1}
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

// says tells which they are.
func (c lines) says() text.Line {
	if c.first == c.last {
		return text.Concat(text.Const("line "), text.Int(c.first))
	}
	return text.Concat(text.Const("lines "), text.Int(c.first), text.Const("-"), text.Int(c.last))
}

// place is the first of it that can be read, if there is any.
func (c change) place(d *doc.Doc) (doc.Place, bool) {
	for b := range d.All() {
		if !b.Holds() {
			continue
		}
		for _, p := range c.parts[c.after(b.From):] {
			if p.from >= b.To {
				break
			}
			off := sort.Search(len(b.Text), func(i int) bool { return b.SourceOf(i) >= p.from })
			if off == len(b.Text) && b.SourceOf(off) < p.from || b.SourceOf(off) > p.to {
				continue
			}
			return doc.Place{Key: b.Key, Off: off}, true
		}
	}
	return doc.Place{}, false
}

// after is the number of the first part that does not end before a byte.
func (c change) after(from int) int {
	return sort.Search(len(c.parts), func(i int) bool { return c.parts[i].to >= from })
}

// in are the parts that some lines have any of.
func (c change) in(first, last int) []lines {
	from := sort.Search(len(c.parts), func(i int) bool { return c.parts[i].last >= first })
	to := sort.Search(len(c.parts), func(i int) bool { return c.parts[i].first > last })
	return c.parts[min(from, to):to]
}
