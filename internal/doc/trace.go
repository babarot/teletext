package doc

import (
	"cmp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	// nearby is how many blocks on each side a trace has.
	nearby = 4
	// ahead is how much of the text around a place a trace has, in bytes, and
	// soon the part of it to go by when the rest was changed.
	ahead, soon = 48, 16
	// leastPrint is the shortest text that is looked for by its print. A shorter
	// one is there by chance.
	leastPrint = 12
	// telling is how long the text of a block has to be to be known by itself,
	// wherever it is.
	telling = 24
	// mostAlike is how many blocks, lines or pieces of text that say the same
	// are looked at, to tell which one is meant.
	mostAlike = 500
)

// Trace is what one keeps of a place to find it in a later version of the
// document, without the text of this one: only hashes of it. It is written to a
// file. When a hash is made in another way, those that are there find nothing.
type Trace struct {
	Place
	// Line is that of the source. Head is what the heading above says, 0 without
	// one, and Below how many lines further down the place is.
	Line  int    `json:"line"`
	Below int    `json:"below,omitempty"`
	Head  uint64 `json:"head,omitempty"`
	// Before and After are what the blocks on each side say, the nearest first.
	Before [nearby]uint64 `json:"before,omitzero"`
	After  [nearby]uint64 `json:"after,omitzero"`
	// Ahead and Soon are prints of the text from the place on, and Behind of
	// that up to it.
	Ahead  Print `json:"ahead,omitzero"`
	Soon   Print `json:"soon,omitzero"`
	Behind Print `json:"behind,omitzero"`
	// Row is what the line of the text says that the place is in, and In how far
	// into it. Above and Under are the lines on each side, the nearest first.
	Row   uint64         `json:"row,omitempty"`
	In    int            `json:"in,omitempty"`
	Above [nearby]uint64 `json:"above,omitzero"`
	Under [nearby]uint64 `json:"under,omitzero"`
}

// Print stands for a piece of text.
type Print struct {
	Len  int    `json:"len"`
	Weak uint32 `json:"weak"` // quick to tell of the next piece from the one before
	Sum  uint64 `json:"sum"`
}

func printOf(s string) Print {
	if len(s) < leastPrint {
		return Print{}
	}
	return Print{len(s), newRoll(s).sum(), hash(s)}
}

// says is what a block says, whatever is around it.
func (b *Block) says() uint64 {
	return trailOf([7]uint64{uint64(b.Kind), b.Key.Hash})
}

// lined are the blocks that a place can be in, in the order of the text, with
// the last heading before each.
type lined struct {
	in     *Doc
	said   []uint64
	blocks []*Block
	heads  []*Block
	at     map[*Block]int
}

func (d *Doc) lined() lined {
	l := lined{in: d, at: map[*Block]int{}}
	var head *Block
	for b := range d.All() {
		if b.Holds() {
			l.at[b] = len(l.blocks)
			l.said = append(l.said, b.says())
			l.blocks, l.heads = append(l.blocks, b), append(l.heads, head)
		}
		if b.Kind == Heading {
			head = b
		}
	}
	return l
}

func (l *lined) says(i int) uint64 {
	if i < 0 || i >= len(l.blocks) {
		return 0
	}
	return l.said[i]
}

func (l *lined) head(i int) uint64 {
	if h := l.heads[i]; h != nil {
		return h.says()
	}
	return 0
}

// Traces are those of places in the document. Of one that is not there, it is
// that of the first line.
func (d *Doc) Traces(places []Place) []Trace {
	if len(places) == 0 {
		return nil
	}
	l := d.lined()
	out := make([]Trace, len(places))
	for n, p := range places {
		out[n] = Trace{Place: p, Line: d.LineOf(p)}
		b := d.Block(p.Key)
		i, ok := l.at[b]
		if !ok {
			continue
		}
		t := out[n]
		t.Head = l.head(i)
		t.Below = t.Line
		if h := l.heads[i]; h != nil {
			t.Below -= d.Line(h.From)
		}
		for k := range nearby {
			t.Before[k], t.After[k] = l.says(i-1-k), l.says(i+1+k)
		}
		off := min(max(p.Off, 0), len(b.Text))
		t.Ahead = printOf(b.Text[off:cut(b.Text, off+ahead)])
		t.Soon = printOf(b.Text[off:cut(b.Text, off+soon)])
		t.Behind = printOf(b.Text[cut(b.Text, off-ahead):off])
		t.rows(b.Text, off)
		out[n] = t
	}
	return out
}

// rows has the trace know the lines around a byte of a text of several.
func (t *Trace) rows(text string, off int) {
	if !strings.Contains(text, "\n") {
		return
	}
	from := strings.LastIndexByte(text[:off], '\n') + 1
	row, rest, more := strings.Cut(text[from:], "\n")
	t.Row, t.In = hash(row), off-from
	for k := 0; k < nearby && more; k++ {
		row, rest, more = strings.Cut(rest, "\n")
		t.Under[k] = hash(row)
	}
	for k := 0; k < nearby && from > 0; k++ {
		end := from - 1
		from = strings.LastIndexByte(text[:end], '\n') + 1
		t.Above[k] = hash(text[from:end])
	}
}

// cut is the last byte up to at that a letter begins at.
func cut(s string, at int) int {
	if at >= len(s) {
		return len(s)
	}
	at = max(at, 0)
	for at > 0 && !utf8.RuneStart(s[at]) {
		at--
	}
	return at
}

// Find is where places of another version are in this one. What says the same is
// the same block; then the text around a place is looked for, and after that
// what was beside it, below the same heading, or on the same line. Any trace
// leads to a place that is there, whatever it says.
//
// unchanged tells that the traces are of this very source. Each place is where
// it was then. But a source that takes too long is not parsed to its end, so
// that even then a block may not be there.
func (d *Doc) Find(traces []Trace, unchanged bool) []Place {
	out := make([]Place, len(traces))
	var left []int
	for n, t := range traces {
		b := d.Block(t.Key)
		if unchanged && b != nil && t.Off >= 0 && t.Off <= len(b.Text) {
			out[n] = t.Place
		} else {
			left = append(left, n)
		}
	}
	if len(left) == 0 {
		return out
	}
	f := newFinder(d)
	left = slices.DeleteFunc(left, func(n int) (ok bool) {
		out[n], ok = f.same(&traces[n])
		return ok
	})
	spots := f.prints(traces, left)
	for n, i := range left {
		t := &traces[i]
		p, ok := f.near(t, spots[n])
		if !ok {
			p, ok = f.row(t)
		}
		if !ok {
			p, ok = f.beside(t)
		}
		if !ok {
			p = f.below(t)
		}
		out[i] = p
	}
	for n, p := range out {
		b := d.Block(p.Key)
		if b == nil { // there is nothing in the document
			out[n] = Place{}
			continue
		}
		if out[n].Off = p.Off; p.Off < 0 || p.Off > len(b.Text) {
			out[n].Off = cut(b.Text, p.Off)
		}
		out[n].Part = min(max(p.Part, 0), 1)
	}
	return out
}

// Alike are the blocks that keys of another version stand for: those with the
// same key, or that alone say the same. The settings at the top are the same
// ones whatever they say. For one that is not there it is nil.
func (d *Doc) Alike(keys []Key) []*Block {
	var by map[[2]uint64][]*Block
	out := make([]*Block, len(keys))
	for i, k := range keys {
		if out[i] = d.Block(k); out[i] != nil {
			continue
		}
		if k.Kind == Front {
			if len(d.Blocks) > 0 && d.Blocks[0].Kind == Front {
				out[i] = d.Blocks[0]
			}
			continue
		}
		if by == nil {
			by = map[[2]uint64][]*Block{}
			for b := range d.All() {
				says := [2]uint64{uint64(b.Kind), b.Key.Hash}
				by[says] = append(by[says], b)
			}
		}
		if is := by[[2]uint64{uint64(k.Kind), k.Hash}]; len(is) == 1 {
			out[i] = is[0]
		}
	}
	return out
}

type finder struct {
	lined
	rows  map[uint64][]row // of the texts of several lines, once they are asked for
	texts [][]uint64
	by    map[uint64][]int // the blocks that say the same
}

func newFinder(d *Doc) *finder {
	f := &finder{lined: d.lined(), by: map[uint64][]int{}}
	for i, says := range f.said {
		f.by[says] = append(f.by[says], i)
	}
	return f
}

// alike are the blocks that say something, or those of them around the line of a
// trace when they are very many.
func (f *finder) alike(t *Trace, says uint64) []int {
	all := f.by[says]
	return around(all, func(i int) bool { return f.in.Line(f.blocks[i].From) >= t.Line })
}

// around is no more than so many of a list, on both sides of the first of them
// that is far enough.
func around[T any](all []T, far func(T) bool) []T {
	if len(all) <= mostAlike {
		return all
	}
	at := sort.Search(len(all), func(i int) bool { return far(all[i]) })
	from := min(max(at-mostAlike/2, 0), len(all)-mostAlike)
	return all[from : from+mostAlike]
}

// fit is how well a place goes with what a trace was among.
type fit struct {
	near int
	head bool
	away int // lines
}

func (f fit) any() bool { return f.near > 0 || f.head }

func (f fit) compare(g fit) int {
	head := func(f fit) int {
		if f.head {
			return 1
		}
		return 0
	}
	return cmp.Or(cmp.Compare(f.near, g.near), cmp.Compare(head(f), head(g)), cmp.Compare(g.away, f.away))
}

// fits is how well block i goes with a trace. from and to are the blocks before
// and after it.
func (f *finder) fits(t *Trace, i, from, to int) fit {
	var out fit
	for k := range nearby {
		// One more or less between them makes no other of the rest
		for j := range nearby + 1 {
			if t.Before[k] != 0 && t.Before[k] == f.says(from-j) {
				out.near++
				break
			}
		}
		for j := range nearby + 1 {
			if t.After[k] != 0 && t.After[k] == f.says(to+j) {
				out.near++
				break
			}
		}
	}
	out.head = t.Head != 0 && t.Head == f.head(i)
	out.away = f.in.Line(f.blocks[i].From) - t.Line
	out.away = max(out.away, -out.away)
	return out
}

func (f *finder) fit(t *Trace, i int) fit { return f.fits(t, i, i-1, i+1) }

func (f *finder) same(t *Trace) (Place, bool) {
	said := trailOf([7]uint64{uint64(t.Key.Kind), t.Key.Hash})
	at, best := -1, fit{}
	for _, i := range f.alike(t, said) {
		if is := f.fit(t, i); at < 0 || is.compare(best) > 0 {
			at, best = i, is
		}
	}
	if at < 0 || len(f.blocks[at].Text) < telling && !best.any() {
		return Place{}, false
	}
	return Place{Key: f.blocks[at].Key, Off: t.Off, Part: t.Part}, true
}

// spot is a byte of the text of a block.
type spot struct{ block, off int }

// spots are where the prints of a trace are, each as the place it is of.
type spots struct{ ahead, soon, behind []spot }

// near is where the text is that a trace has prints of.
func (f *finder) near(t *Trace, s spots) (Place, bool) {
	pick := func(from []spot, sure bool) (Place, bool) {
		at, best := -1, fit{}
		for n, p := range from {
			if is := f.fit(t, p.block); at < 0 || is.compare(best) > 0 {
				at, best = n, is
			}
		}
		if at < 0 || !sure && !best.any() {
			return Place{}, false
		}
		return Place{Key: f.blocks[from[at].block].Key, Off: from[at].off}, true
	}
	var both []spot
	behind := map[spot]bool{}
	for _, p := range s.behind {
		behind[p] = true
	}
	for _, p := range s.ahead {
		if behind[p] {
			both = append(both, p)
		}
	}
	if p, ok := pick(both, true); ok {
		return p, true
	}
	// A line that is there once is itself, whatever else is like what was around it
	if p, ok := f.only(t); ok {
		return p, true
	}
	if p, ok := pick(s.ahead, t.Ahead.Len >= telling); ok {
		return p, true
	}
	if p, ok := pick(s.behind, t.Behind.Len >= telling); ok {
		return p, true
	}
	return pick(s.soon, false)
}

// row is a line of the text of a block.
type row struct{ block, line int }

func (f *finder) index() {
	f.rows, f.texts = map[uint64][]row{}, make([][]uint64, len(f.blocks))
	for i, b := range f.blocks {
		if !strings.Contains(b.Text, "\n") {
			continue
		}
		for l := range strings.SplitSeq(b.Text, "\n") {
			h := hash(l)
			f.rows[h] = append(f.rows[h], row{i, len(f.texts[i])})
			f.texts[i] = append(f.texts[i], h)
		}
	}
}

// only is where the line of a trace is, if there is one such line.
func (f *finder) only(t *Trace) (Place, bool) {
	if t.Row == 0 || t.Row == hash("") {
		return Place{}, false
	}
	if f.rows == nil {
		f.index()
	}
	if at := f.rows[t.Row]; len(at) == 1 {
		return f.place(at[0], t.In), true
	}
	return Place{}, false
}

// place is a byte of a line.
func (f *finder) place(r row, in int) Place {
	b, off := f.blocks[r.block], 0
	for range r.line {
		off += strings.IndexByte(b.Text[off:], '\n') + 1
	}
	return Place{Key: b.Key, Off: off + in}
}

// row is where the line is that a trace is in, or else the next one that is
// there still, or the one before.
func (f *finder) row(t *Trace) (Place, bool) {
	if t.Row == 0 {
		return Place{}, false
	}
	if f.rows == nil {
		f.index()
	}
	// The lines from the one on that is looked for, k lines further down
	all := make([]uint64, 0, 2*nearby+1)
	for k := range nearby {
		all = append(all, t.Above[nearby-1-k])
	}
	all = append(append(all, t.Row), t.Under[:]...)
	find := func(at int) (row, bool) {
		best, by, twice := row{}, -1, false
		for _, r := range around(f.rows[all[at]], func(r row) bool { return f.in.Line(f.blocks[r.block].From)+r.line >= t.Line }) {
			var n int
			for k, h := range all {
				if k == at || h == 0 {
					continue
				}
				for more := -2; more <= 2; more++ {
					if l := r.line + k - at + more; l >= 0 && l < len(f.texts[r.block]) && f.texts[r.block][l] == h {
						n += 2
						break
					}
				}
			}
			if f.fit(t, r.block).any() {
				n++
			}
			if n > by {
				best, by, twice = r, n, false
			} else if n == by {
				twice = true
			}
		}
		return best, by > 0 && !twice
	}
	if r, ok := find(nearby); ok {
		return f.place(r, t.In), true
	}
	for k := range nearby {
		if h := t.Under[k]; h != 0 {
			if r, ok := find(nearby + 1 + k); ok {
				return f.place(r, 0), true
			}
		}
	}
	for k := range nearby {
		if h := t.Above[k]; h != 0 {
			if r, ok := find(nearby - 1 - k); ok {
				if r.line++; r.line == len(f.texts[r.block]) {
					b := f.blocks[r.block]
					return Place{Key: b.Key, Off: len(b.Text)}, true
				}
				return f.place(r, 0), true
			}
		}
	}
	return Place{}, false
}

// beside goes by the blocks that were next to the one of a trace: to what is
// between them now, or else to the start of what followed or the end of what was
// right before. The heading tells more than what was further up.
func (f *finder) beside(t *Trace) (Place, bool) {
	find := func(says uint64, from, to int) int {
		at, best := -1, fit{}
		for _, i := range f.alike(t, says) {
			if is := f.fits(t, i, i-from, i+to); at < 0 || is.compare(best) > 0 {
				at, best = i, is
			}
		}
		return at
	}
	before, after, far := -1, -1, false
	for k := range nearby {
		if before < 0 && t.Before[k] != 0 {
			before = find(t.Before[k], 0, 1)
			far = k > 0
			if i := before + 1; k == 0 && before >= 0 && i < len(f.blocks) && f.changed(t, i) {
				return f.kept(t, i), true
			}
		}
		if after < 0 && t.After[k] != 0 {
			after = find(t.After[k], 1, 0)
			if i := after - 1; k == 0 && i >= 0 && f.changed(t, i) {
				return f.kept(t, i), true
			}
		}
	}
	switch {
	case after >= 0:
		return Place{Key: f.blocks[after].Key}, true
	case before >= 0 && (!far || !f.under(t)):
		b := f.blocks[before]
		return Place{Key: b.Key, Off: len(b.Text), Part: 1}, true
	}
	return Place{}, false
}

// under reports whether the heading of a trace is there.
func (f *finder) under(t *Trace) bool {
	return slices.ContainsFunc(f.in.Headings, func(h *Block) bool { return h.says() == t.Head })
}

// changed reports whether block i can be what became of that of a trace: it is of
// the same kind, and was not beside it before.
func (f *finder) changed(t *Trace, i int) bool {
	says := f.says(i)
	return f.blocks[i].Kind == t.Key.Kind && !slices.Contains(t.Before[:], says) && !slices.Contains(t.After[:], says)
}

func (f *finder) kept(t *Trace, i int) Place {
	b := f.blocks[i]
	return Place{Key: b.Key, Off: cut(b.Text, t.Off), Part: t.Part}
}

// below goes by the lines from the heading on, or from the start of the file.
func (f *finder) below(t *Trace) Place {
	line, away := t.Line, -1
	for _, h := range f.in.Headings {
		if h.says() != t.Head {
			continue
		}
		is := f.in.Line(h.From) + t.Below
		if by := max(is-t.Line, t.Line-is); away < 0 || by < away {
			line, away = is, by
		}
	}
	if len(f.blocks) == 0 {
		return Place{}
	}
	i := sort.Search(len(f.blocks), func(i int) bool { return f.in.Line(f.blocks[i].From) > line })
	return Place{Key: f.blocks[max(i-1, 0)].Key}
}

// prints looks for the prints of the traces that are left, in all of the text
// and once for each length.
func (f *finder) prints(traces []Trace, left []int) []spots {
	type want struct {
		print Print
		to    *[]spot
		after bool // the place is at the end of it
	}
	out := make([]spots, len(left))
	by := map[int]map[uint32][]want{}
	add := func(p Print, to *[]spot, after bool) {
		if p.Len < leastPrint || p.Len > ahead { // the file may say anything
			return
		}
		if by[p.Len] == nil {
			by[p.Len] = map[uint32][]want{}
		}
		by[p.Len][p.Weak] = append(by[p.Len][p.Weak], want{p, to, after})
	}
	for n, i := range left {
		t := &traces[i]
		add(t.Ahead, &out[n].ahead, false)
		add(t.Soon, &out[n].soon, false)
		add(t.Behind, &out[n].behind, true)
	}
	for size, wants := range by {
		// Most pieces are told apart without a look at the map
		var some [1 << 10]uint64
		for w := range wants {
			some[w>>6&0x3ff] |= 1 << (w & 63)
		}
		for i, b := range f.blocks {
			if len(b.Text) < size {
				continue
			}
			r := newRoll(b.Text[:size])
			for at := 0; ; at++ {
				if w := r.sum(); some[w>>6&0x3ff]>>(w&63)&1 == 0 {
				} else if ws := wants[w]; ws != nil && utf8.RuneStart(b.Text[at]) {
					sum := hash(b.Text[at : at+size])
					for _, w := range ws {
						if w.print.Sum != sum || len(*w.to) >= mostAlike {
							continue
						}
						p := spot{i, at}
						if w.after {
							p.off += size
						}
						*w.to = append(*w.to, p)
					}
				}
				if at+size == len(b.Text) {
					break
				}
				r.next(b.Text[at], b.Text[at+size])
			}
		}
	}
	return out
}

// roll is a sum of a piece of text that the one of the next piece, a byte further
// on, is made from in one step.
type roll struct{ n, a, b uint32 }

func newRoll(s string) roll {
	r := roll{n: uint32(len(s))} //nolint:gosec // it is short
	for i := range len(s) {
		r.a += uint32(s[i])
		r.b += r.a
	}
	return r
}

func (r *roll) next(out, in byte) {
	r.a += uint32(in) - uint32(out)
	r.b += r.a - r.n*uint32(out)
}

func (r roll) sum() uint32 { return r.a&0xffff | r.b<<16 }
