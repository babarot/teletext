package layout

import (
	"strings"

	"github.com/babarot/teletext/internal/doc"
)

// Stop is something that one can choose to open: a link, or a block that folds.
type Stop struct {
	Block *doc.Block
	Link  int // an index in Doc.Links, or -1 for the block itself
}

// Stops are all there are, in the order of the screen, folded away or not. A
// picture that is a link is none, since it covers what would tell it apart.
func (l *Layout) Stops() []Stop {
	links := map[*doc.Block][]int{}
	for i := range l.doc.Links {
		if k := &l.doc.Links[i]; k.From < k.To {
			links[k.Block] = append(links[k.Block], i)
		}
	}
	var out []Stop
	var add func(x *box)
	add = func(x *box) {
		if x.b != nil && !x.part {
			if folds(x.b) {
				out = append(out, Stop{x.b, -1})
			}
			for _, i := range links[x.b] {
				out = append(out, Stop{x.b, i})
			}
		}
		for _, k := range x.kids {
			add(k)
		}
	}
	add(l.root)
	return out
}

// StopAt is the first row that a stop is on. It is not seen when it is folded
// away, or when there are only pictures in its place.
func (l *Layout) StopAt(s Stop) (row int, seen bool) {
	x := l.boxes[s.Block]
	if x == nil {
		return 0, false
	}
	if s.Link < 0 {
		return x.start()
	}
	k := &l.doc.Links[s.Link]
	if row, seen = l.RowOf(doc.Place{Key: s.Block.Key, Off: int(k.From)}); !seen || k.Note != "" {
		return row, seen
	}
	at := int(k.From)
	for _, h := range l.hidden(x, at, int(k.To)) {
		if strings.TrimSpace(s.Block.Text[at:max(h[0], at)]) != "" {
			break
		}
		at = h[1]
	}
	return row, at < int(k.To) && strings.TrimSpace(s.Block.Text[at:k.To]) != ""
}
