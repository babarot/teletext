package doc

import (
	"cmp"
	"iter"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// Moves tells which block of a document is which in the next version of it.
type Moves struct {
	old, now *Doc
	order    []*Block // those of old
	at       map[*Block]int
	to       map[*Block]*Block
	taken    map[*Block]bool
	sure     map[*Block]bool // it was found by its key
}

// same is what two blocks have in common that say the same. Which one it is of
// several says little: one more before them makes it wrong for all.
type same struct {
	trail uint64
	kind  Kind
	hash  uint64
}

func byKey(b *Block) same     { return same{b.Key.Trail, b.Key.Kind, b.Key.Hash} }
func byContent(b *Block) same { return same{0, b.Key.Kind, b.Key.Hash} }

// Match finds the blocks of a document in its next version. What is most
// certain comes first: a <details> whose summary there is only one of, blocks
// that say the same, those next to them, and then, between two that were
// found, blocks of the same kind. What is in such a <details> is looked for in
// the one it became, unless there is one of it in each version and it came in or
// went out. A container is the one that has most of what was in it.
func Match(old, now *Doc) *Moves {
	m := &Moves{old: old, now: now, order: slices.Collect(old.All()), at: map[*Block]int{},
		to: map[*Block]*Block{}, taken: map[*Block]bool{}, sure: map[*Block]bool{}}
	for i, b := range m.order {
		m.at[b] = i
	}
	news := slices.Collect(now.All())

	found := m.only(news, byKey)
	found = append(found, m.only(news, byContent)...)
	// The inner ones first: what is in them is not to be found elsewhere in
	// the one around them.
	slices.SortStableFunc(found, func(a, b *Block) int { return cmp.Compare(depthIn(b), depthIn(a)) })
	var other map[*Block]*Block
	if len(found) > 0 {
		other = m.onlyOnes(news)
	}
	// in are the blocks in a <details> but those that are not in what it became.
	in := func(d, became *Block) (out []*Block) {
		each(d.Kids, func(b *Block) bool {
			if o := other[b]; o == nil || o.isIn(became) {
				out = append(out, b)
			}
			return true
		})
		return out
	}
	for _, d := range found {
		m.leaves(in(d, m.to[d]), in(m.to[d], d))
	}
	m.leaves(m.order, news)
	m.containers(news)
	return m
}

// onlyOnes leads from each block without others in it that there is one of in
// both versions to the other one, both ways.
func (m *Moves) onlyOnes(news []*Block) map[*Block]*Block {
	type ones struct {
		old, now     *Block
		inOld, inNow int
	}
	all := map[same]*ones{}
	for _, b := range m.order {
		if !isLeaf(b) {
			continue
		}
		o := all[byContent(b)]
		if o == nil {
			o = &ones{old: b}
			all[byContent(b)] = o
		}
		o.inOld++
	}
	for _, b := range news {
		if !isLeaf(b) {
			continue
		}
		if o := all[byContent(b)]; o != nil {
			o.now = b
			o.inNow++
		}
	}
	other := map[*Block]*Block{}
	for _, o := range all {
		if o.inOld == 1 && o.inNow == 1 {
			other[o.old], other[o.now] = o.now, o.old
		}
	}
	return other
}

func isLeaf(b *Block) bool { return b.Kind != Details && !isContainer(b.Kind) }

func (b *Block) isIn(around *Block) bool {
	for p := b.Parent; p != nil; p = p.Parent {
		if p == around {
			return true
		}
	}
	return false
}

func (m *Moves) pair(a, b *Block) {
	m.to[a], m.taken[b] = b, true
}

// only pairs the <details> that there is one of in both versions.
func (m *Moves) only(news []*Block, by func(*Block) same) (found []*Block) {
	count := func(blocks []*Block) map[same][]*Block {
		out := map[same][]*Block{}
		for _, b := range blocks {
			if b.Kind == Details && m.to[b] == nil && !m.taken[b] {
				out[by(b)] = append(out[by(b)], b)
			}
		}
		return out
	}
	there := count(news)
	here := count(m.order)
	for _, b := range m.order {
		if b.Kind != Details || m.to[b] != nil {
			continue
		}
		if k := by(b); len(here[k]) == 1 && len(there[k]) == 1 {
			m.pair(b, there[k][0])
			found = append(found, b)
		}
	}
	return found
}

// leaves pairs the blocks that hold no others.
func (m *Moves) leaves(olds, news []*Block) {
	free := func(blocks []*Block) []*Block {
		var out []*Block
		for _, b := range blocks {
			if isLeaf(b) && m.to[b] == nil && !m.taken[b] {
				out = append(out, b)
			}
		}
		return out
	}
	olds, news = free(olds), free(news)
	if len(olds) == 0 || len(news) == 0 {
		return
	}

	// Those that there are as many of in both.
	here, there := groups(olds, byKey), groups(news, byKey)
	var pairs [][2]int
	for i, b := range olds {
		k := byKey(b)
		if h, t := here[k], there[k]; len(h) == len(t) {
			j := t[sort.SearchInts(h, i)]
			m.pair(b, news[j])
			m.sure[b] = true
			pairs = append(pairs, [2]int{i, j})
		}
	}
	// The most of them that are still in order part the documents, and so do
	// those next to them that say the same.
	bounds := append([][2]int{{-1, -1}}, inSequence(pairs)...)
	bounds = append(bounds, [2]int{len(olds), len(news)})
	open := func(i, j int) bool {
		return i >= 0 && j >= 0 && i < len(olds) && j < len(news) && m.to[olds[i]] == nil && !m.taken[news[j]]
	}
	alike := func(i, j int) bool { return open(i, j) && byContent(olds[i]) == byContent(news[j]) }
	for n := 0; n+1 < len(bounds); n++ {
		a, b := bounds[n], bounds[n+1]
		// From below first: what is added to a run of the same is most often
		// not told from the others, and what follows it is what one looks at.
		for b[0]-1 > a[0] && b[1]-1 > a[1] && alike(b[0]-1, b[1]-1) {
			b[0]--
			b[1]--
			m.pair(olds[b[0]], news[b[1]])
		}
		for a[0]+1 < b[0] && a[1]+1 < b[1] && alike(a[0]+1, a[1]+1) {
			a[0]++
			a[1]++
			m.pair(olds[a[0]], news[a[1]])
		}
		m.part(olds[a[0]+1:b[0]], news[a[1]+1:b[1]])
	}

	// What went elsewhere.
	for _, by := range []func(*Block) same{byKey, byContent} {
		left := map[same][]*Block{}
		for _, b := range free(news) {
			left[by(b)] = append(left[by(b)], b)
		}
		for _, b := range free(olds) {
			if k := by(b); len(left[k]) > 0 {
				m.pair(b, left[k][0])
				left[k] = left[k][1:]
			}
		}
	}
}

func groups(blocks []*Block, by func(*Block) same) map[same][]int {
	out := map[same][]int{}
	for i, b := range blocks {
		out[by(b)] = append(out[by(b)], i)
	}
	return out
}

// part pairs what is left between two places that were found: what says the
// same in order, and between those what is of one kind.
func (m *Moves) part(olds, news []*Block) {
	at := groups(news, byContent)
	next := 0 // in news
	from := 0 // in olds
	for i, b := range olds {
		if m.to[b] != nil {
			continue
		}
		there := at[byContent(b)]
		n := sort.SearchInts(there, next)
		for n < len(there) && m.taken[news[there[n]]] {
			n++
		}
		at[byContent(b)] = there[n:]
		if n == len(there) {
			continue
		}
		j := there[n]
		m.pair(b, news[j])
		m.kinds(olds[from:i], news[next:j])
		from, next = i+1, j+1
	}
	m.kinds(olds[from:], news[next:])
}

func (m *Moves) kinds(olds, news []*Block) {
	left := map[Kind][]*Block{}
	for _, b := range news {
		if !m.taken[b] {
			left[b.Kind] = append(left[b.Kind], b)
		}
	}
	for _, b := range olds {
		if l := left[b.Kind]; m.to[b] == nil && len(l) > 0 {
			m.pair(b, l[0])
			left[b.Kind] = l[1:]
		}
	}
}

// inSequence is the most pairs whose second numbers go up, as the first do.
func inSequence(pairs [][2]int) [][2]int {
	var ends []int // of the best sequence of each length, the last pair
	before := make([]int, len(pairs))
	for i, p := range pairs {
		n := sort.Search(len(ends), func(n int) bool { return pairs[ends[n]][1] >= p[1] })
		before[i] = -1
		if n > 0 {
			before[i] = ends[n-1]
		}
		if n == len(ends) {
			ends = append(ends, i)
		} else {
			ends[n] = i
		}
	}
	if len(ends) == 0 {
		return nil
	}
	out := make([][2]int, len(ends))
	for n, i := len(ends)-1, ends[len(ends)-1]; n >= 0; n, i = n-1, before[i] {
		out[n] = pairs[i]
	}
	return out
}

// containers pairs what holds other blocks, from the inside out: with the one
// that has most of what was in it.
func (m *Moves) containers(news []*Block) {
	var levels [][]*Block // by how much is in each other in them
	var height func(b *Block) int
	height = func(b *Block) int {
		h := 0
		for _, k := range b.Kids {
			h = max(h, height(k)+1)
		}
		if (b.Kind == Details || isContainer(b.Kind)) && m.to[b] == nil {
			for len(levels) <= h {
				levels = append(levels, nil)
			}
			levels[h] = append(levels[h], b)
		}
		return h
	}
	for _, b := range m.old.Blocks {
		height(b)
	}
	type vote struct {
		from, to *Block
		n        int
	}
	for _, level := range levels {
		var votes []vote
		for _, b := range level {
			at := map[*Block]int{} // in votes
			for _, k := range b.Kids {
				n := m.to[k]
				if n == nil || n.Parent == nil || n.Parent.Kind != b.Kind || m.taken[n.Parent] {
					continue
				}
				weight := 1
				if m.sure[k] {
					weight = 4
				}
				i, ok := at[n.Parent]
				if !ok {
					i = len(votes)
					at[n.Parent] = i
					votes = append(votes, vote{from: b, to: n.Parent})
				}
				votes[i].n += weight
			}
		}
		slices.SortStableFunc(votes, func(a, b vote) int { return cmp.Compare(b.n, a.n) })
		for _, v := range votes {
			if m.to[v.from] == nil && !m.taken[v.to] {
				m.pair(v.from, v.to)
			}
		}
		for _, by := range []func(*Block) same{byKey, byContent} {
			left := map[same][]*Block{}
			for _, b := range news {
				if (b.Kind == Details || isContainer(b.Kind)) && !m.taken[b] {
					left[by(b)] = append(left[by(b)], b)
				}
			}
			for _, b := range level {
				if k := by(b); m.to[b] == nil && len(left[k]) > 0 {
					m.pair(b, left[k][0])
					left[k] = left[k][1:]
				}
			}
		}
	}
	// What says something else and has nothing that was found, in what is
	// around it.
	kids := func(d *Doc, b *Block) []*Block {
		if b == nil {
			return d.Blocks
		}
		return b.Kids
	}
	m.kinds(kids(m.old, nil), kids(m.now, nil))
	for _, b := range m.order {
		if n := m.to[b]; n != nil {
			m.kinds(b.Kids, n.Kids)
		}
	}
}

// Block is what a block of the old document is in the new one, or nil when it
// is gone.
func (m *Moves) Block(old *Block) *Block { return m.to[old] }

// Place is where a place in the old document is in the new one. In a text that
// was changed, what is before and after the change stays where it is, and what
// is in it goes to its start. For a block that is gone it is the start of what
// followed it, or the end of what was before.
func (m *Moves) Place(p Place) Place { return m.Places([]Place{p})[0] }

// Places is Place for many of them, and takes hardly longer than for one: the
// texts of a block are looked at once for all that are in it.
func (m *Moves) Places(places []Place) []Place {
	out := make([]Place, len(places))
	in := map[*Block][]int{}
	for i, p := range places {
		b := m.old.Block(p.Key)
		if b != nil && m.to[b] != nil {
			in[b] = append(in[b], i)
		} else {
			out[i] = m.beside(b)
		}
	}
	for b, all := range in {
		offs := make([]int, len(all))
		for k, i := range all {
			offs[k] = places[i].Off
		}
		n := m.to[b]
		for k, off := range carryAll(b.Text, n.Text, offs) {
			out[all[k]] = Place{Key: n.Key, Off: off, Part: places[all[k]].Part}
		}
	}
	return out
}

// beside is the place next to a block that is gone.
func (m *Moves) beside(b *Block) Place {
	if b == nil {
		return m.first()
	}
	at := m.at[b]
	for _, k := range m.order[at+1:] {
		if n := m.to[k]; n != nil && n.Holds() {
			return Place{Key: n.Key}
		}
	}
	for _, k := range slices.Backward(m.order[:at]) {
		if n := m.to[k]; n != nil && n.Holds() {
			return Place{Key: n.Key, Off: len(n.Text), Part: 1}
		}
	}
	return m.first()
}

func (m *Moves) first() Place {
	for b := range m.now.All() {
		if b.Holds() {
			return Place{Key: b.Key}
		}
	}
	return Place{}
}

// carry is where byte off of a text is in what became of it.
func carry(old, now string, off int) int { return carryAll(old, now, []int{off})[0] }

// carryAll is carry for several bytes.
func carryAll(old, now string, offs []int) []int {
	out := make([]int, len(offs))
	for i, off := range offs {
		out[i] = min(max(off, 0), len(old))
	}
	if old == now {
		return out
	}
	c := compare(old, now)
	parts := map[int]*part{} // by where they begin
	in := make([]*part, len(out))
	for i, off := range out {
		from := c.from
		if c.once && off < from { // then a line can seem to be before the change and be after it
			from = 0
		}
		if parts[from] == nil {
			parts[from] = c.part(from)
		}
		in[i] = parts[from]
		in[i].wants(off)
	}
	for _, p := range parts {
		p.count()
	}
	for i, off := range out {
		out[i] = c.carry(in[i], off)
	}
	return out
}

// change is how two versions of a text differ.
type change struct {
	old, now string
	// before and after are how many bytes the two share at each end, in whole
	// characters. common is before with the start of one.
	before, after, common int
	once                  bool // the rest was only added, or taken away
	// from is where the first of the lines begins that the change is in, and
	// rest how much there is after the last.
	from, rest int
}

func compare(old, now string) *change {
	c := &change{old: old, now: now}
	n := min(len(old), len(now))
	for c.before < n && old[c.before] == now[c.before] {
		c.before++
	}
	for c.after < n-c.before && old[len(old)-1-c.after] == now[len(now)-1-c.after] {
		c.after++
	}
	c.common, c.once = c.before, c.before+c.after == n
	for c.before > 0 && c.before < len(now) && !utf8.RuneStart(now[c.before]) {
		c.before--
	}
	for c.after > 0 && !utf8.RuneStart(old[len(old)-c.after]) {
		c.after--
	}
	c.from = strings.LastIndexByte(old[:c.before], '\n') + 1
	end := strings.IndexByte(old[len(old)-c.after:], '\n')
	if end < 0 {
		end = c.after
	}
	c.rest = c.after - end
	return c
}

// part is the lines that a change is in, or all up to the last of them.
type part struct {
	from    int
	old     string
	now     string
	some    bool // there are any in the old text
	lines   map[string]*seen
	follows bool // it is not too large to look at the lines before one
}

// seen is how often a line is in the two, and where it was last.
type seen struct{ old, now, at int }

func (c *change) part(from int) *part {
	p := &part{from: from, old: c.old[from : len(c.old)-c.rest], now: c.now[from : len(c.now)-c.rest], lines: map[string]*seen{}}
	p.some = p.old != "" || c.rest > 0
	if c.rest == 0 { // what follows the last line is not one
		p.old, p.now = strings.TrimSuffix(p.old, "\n"), strings.TrimSuffix(p.now, "\n")
	}
	p.follows = !c.once && len(p.old)+len(p.now) <= tooLarge
	return p
}

// has reports whether a byte of the old text is in the lines.
func (p *part) has(off int) bool { return p.some && off >= p.from && off-p.from <= len(p.old) }

// start is where the line of a byte begins, and first where that does that is
// the first to be looked at for it.
func (p *part) start(off int) (start, first int) {
	start = strings.LastIndexByte(p.old[:off-p.from], '\n') + 1
	first = start
	for n := 0; p.follows && n < near && first > 0; n++ {
		first = strings.LastIndexByte(p.old[:first-1], '\n') + 1
	}
	return start, first
}

// wants has the lines be counted that are looked at for a byte.
func (p *part) wants(off int) {
	if !p.has(off) {
		return
	}
	start, first := p.start(off)
	for line, at := range linesOf(p.old[first:]) {
		if at += first; at > start {
			break
		}
		p.lines[line] = &seen{}
	}
}

func (p *part) count() {
	if len(p.lines) == 0 {
		return
	}
	for line := range linesOf(p.old) {
		if s := p.lines[line]; s != nil {
			s.old++
		}
	}
	for line, at := range linesOf(p.now) {
		if s := p.lines[line]; s != nil {
			s.now++
			s.at = at
		}
	}
}

func (c *change) carry(p *part, off int) int {
	within := p.has(off)
	if within {
		start, _ := p.start(off)
		if s := p.lines[lineAt(p.old, start)]; s.old == 1 && s.now == 1 {
			return p.from + s.at + off - p.from - start
		}
	}
	shifted := off + len(c.now) - len(c.old)
	switch {
	case c.once:
		return slide(c.old, c.now, off, c.common)
	case off < p.from:
		return off
	case !within, c.after > 0 && off >= len(c.old)-c.after:
		return shifted
	}
	if to, ok := p.follow(off); ok {
		return min(p.from+to, len(c.now))
	}
	return min(off, c.before)
}

const (
	near     = 1000    // lines
	tooLarge = 8 << 20 // bytes, of both texts
)

// follow finds what is now where a byte was, when the lines changed in several
// places and its own cannot be told. A line that is there once in each is the
// same line, and the nearest one before leads to it.
//
// The screen waits for this, so it looks at no more than so many lines before,
// and not at all at a text of many megabytes.
func (p *part) follow(off int) (int, bool) {
	if !p.follows {
		return 0, false
	}
	start, first := p.start(off)
	// was and is are where the two are the same, line by line, up to the place
	was, is, found := 0, 0, false
	for line, at := range linesOf(p.old[first:]) {
		at += first
		same := found && was == at && is <= len(p.now) && lineAt(p.now, is) == line
		if at == start {
			if same {
				return is + off - p.from - start, true
			}
			break
		}
		if s := p.lines[line]; s.old == 1 && s.now == 1 {
			was, is, found = at, s.at, true
		} else if !same {
			continue
		}
		was += len(line) + 1
		is += len(line) + 1
	}
	return is, found
}

func lineAt(s string, at int) string {
	line, _, _ := strings.Cut(s[at:], "\n")
	return line
}

// linesOf is each line of a text and where it begins.
func linesOf(s string) iter.Seq2[string, int] {
	return func(yield func(string, int) bool) {
		at := 0
		for line := range strings.SplitSeq(s, "\n") {
			if !yield(line, at) {
				return
			}
			at += len(line) + 1
		}
	}
}

// slide is carry where something was only added, or only taken away. The two are
// the same in their first before bytes, and in all that follows the change.
//
// Often it cannot be told where that was: a line that is added before one of the
// same indent is also one that is added within that indent. So the change is
// taken to be as early as it can, and what one reads after it stays.
func slide(old, now string, off, before int) int {
	long, by := old, len(now)-len(old)
	n := by
	if by > 0 {
		long = now
	} else {
		n = -by
	}
	if before+n == len(long) { // the end alone is another
		return min(off, before)
	}
	first := before
	for first > 0 && long[first-1] == long[first-1+n] {
		first--
	}
	for first < before && !utf8.RuneStart(long[first]) {
		first++
	}
	switch {
	case off < first:
		return off
	case by > 0 || off >= first+n:
		return off + by
	}
	// It is gone itself, and this is what stands there now
	to := min(off, before)
	for to > 0 && !utf8.RuneStart(long[to]) {
		to--
	}
	return to
}
