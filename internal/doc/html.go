package doc

import (
	"math"
	"slices"
	"sort"
	"strings"
)

// pairs finds the tags of a text that are closed. What is only text in the
// Markdown, such as a tag in code, is looked at too. It can take away the end
// of another, which is then read as one that is not closed.
//
// A quote can hide the start of the next tag, and each of them is then looked
// for up to the end of the text. When that comes to more than going through
// it a few times, the tags after that are taken for open ones.
func pairs(s string) []pair {
	var out []pair
	left := 4*len(s) + maxBlock
	open := map[string][]int{}
	comments := true
	for i := 0; i < len(s); {
		n := strings.IndexByte(s[i:], '<')
		if n < 0 {
			break
		}
		i += n
		if comments && strings.HasPrefix(s[i:], "<!--") {
			end := strings.Index(s[i+4:], "-->")
			if comments = end >= 0; comments {
				i += 4 + end + 3
				continue
			}
		}
		t, ok := scanTag(s, i)
		if !ok {
			if left -= t.end - i; left < 0 {
				break
			}
			i++
			continue
		}
		i = t.end
		switch t.name {
		case "table", "summary", "h1", "h2", "h3", "h4", "h5", "h6", "p", "div":
			at := open[t.name]
			if !t.closes {
				open[t.name] = append(at, t.start)
			} else if n := len(at); n > 0 {
				out = append(out, pair{at[n-1], t.start})
				open[t.name] = at[:n-1]
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].open < out[j].open })
	return out
}

// between is the text between two tags, with those in it that are of a line.
type between struct{ v view }

func (w *between) add(v view) {
	for _, p := range v.at {
		p.at += len(w.v.s)
		if n := len(w.v.at); n > 0 {
			if l := &w.v.at[n-1]; l.at+l.n == p.at && l.src+l.n == p.src {
				l.n += p.n
				continue
			}
		}
		w.v.at = append(w.v.at, p)
	}
	w.v.s += v.s
}

// html adds the blocks of an HTML block. It is taken apart by its tags: one
// block can start several <details>, and end others.
func (b *builder) html(v view) {
	outer := len(b.scope.open)
	var text between
	flush := func() {
		if strings.TrimSpace(text.v.s) != "" {
			b.text(text.v)
		}
		text = between{}
	}
	hidden := "" // the tag whose content is left out
	raw := token{start: -1}
	stop := 0 // where the table ends in the source that raw is
	for t := range tokens(v.s) {
		at := v.of(t.start)
		if at < b.skip {
			continue
		}
		switch {
		case hidden != "":
			if t.closes && t.name == hidden {
				hidden = ""
			}
			continue
		case raw.name == "pre":
			if t.closes && t.name == "pre" {
				b.pre(v.from(raw.start, t.end), raw)
				raw.name = ""
			}
			continue
		case raw.name == "table":
			if at == stop {
				b.htmlCode(v.from(raw.start, t.end))
				raw.name = ""
			}
			continue
		case t.name == "":
			text.add(v.from(t.start, t.end))
			continue
		case t.name == commentName:
			if t.end == len(v.s) && strings.HasPrefix(t.raw, "<!--") && !strings.HasSuffix(t.raw, "-->") {
				b.passComment(at)
			}
			continue
		case !splits(t.name):
			text.add(v.from(t.start, t.end))
			continue
		}
		flush()
		if id := t.attr("id"); !t.closes && id != "" {
			b.coming = append(b.coming, id)
		}
		switch t.name {
		case "script", "style":
			if !t.closes {
				hidden = t.name
			}
		case "pre":
			if !t.closes {
				raw = t
			}
		case "table":
			if t.closes {
				continue
			}
			if stop = b.p.closing(at); stop >= 0 {
				raw = t
			}
			if n := strings.IndexByte(b.doc.src[max(stop, 0):], '>'); stop > v.of(len(v.s)) && b.scope.block == nil && n >= 0 {
				// It goes on after a blank line, where the parser ends the
				// block. What is read of the rest is passed over.
				b.skip = stop + n + 1
				b.htmlCode(view{b.doc.src[at:b.skip], places{{0, at, b.skip - at}}})
				raw.name = ""
			}
		case "hr":
			if !t.closes {
				b.attach(&Block{Kind: Rule, From: at, To: v.at.end(t.end)})
			}
		default:
			if t.closes {
				b.closeTag(t.name, v.at.end(t.end))
			} else {
				b.openTag(t, at, v.at.end(t.end))
			}
		}
	}
	switch raw.name {
	case "pre":
		b.pre(v.from(raw.start, len(v.s)), raw)
	case "table":
		b.htmlCode(v.from(raw.start, len(v.s)))
	}
	flush()
	for i := outer; i < len(b.scope.open); i++ {
		if b.scope.open[i].stop < 0 {
			b.closeAll(i, v.at.end(len(v.s)))
			break
		}
	}
}

// passComment passes over a comment that goes on after the HTML block it
// starts in, which ends at a blank line.
func (b *builder) passComment(at int) {
	if b.scope.block != nil || b.openComment {
		return
	}
	if n := strings.Index(b.doc.src[at:], "-->"); n >= 0 {
		b.skip = at + n + 3
	} else {
		b.openComment = true // nor is a later one closed
	}
}

// splits reports whether a tag puts what is in it on lines of its own.
func splits(tag string) bool {
	switch tag {
	case "script", "style", "pre", "h1", "h2", "h3", "h4", "h5", "h6":
		return true
	}
	return strings.Contains(blockTags, " "+tag+" ")
}

// text adds what is between tags. It is read as Markdown when it starts on a
// line of its own. Right after a tag, or in a heading, a number at the start
// makes no list.
func (b *builder) text(v view) {
	with := b.p.inTag
	first, _, _ := strings.Cut(v.s, "\n")
	if strings.TrimSpace(first) == "" && !b.gathering() {
		with = b.p.inHTML
	}
	b.nodesFrom(b.markdown(with, v).FirstChild(), v, len(v.s))
}

func (b *builder) htmlCode(v view) {
	b.codeOf(v, &Block{From: v.of(0), To: v.at.end(len(v.s)), Lang: "html", Info: "html"})
}

// pre adds the text of a <pre>, which can have tags for its colors. v starts
// with its own tag, and may end with the one that closes it.
func (b *builder) pre(v view, tag token) {
	k := &Block{Kind: Code, From: v.of(0), To: v.at.end(len(v.s)), Lang: tag.attr("lang")}
	k.Info = k.Lang
	f := b.newFlow(v)
	f.space = false
	first := true
	for t := range tokens(v.s) {
		if t.name != "" {
			continue
		}
		at := t.start
		if first {
			cut := strings.TrimPrefix(t.raw, "\n")
			at, t.raw = at+len(t.raw)-len(cut), cut
			first = false
		}
		decoded(t.raw, false, func(is string, i int, same bool) {
			if same {
				f.put(is, at+i, 0)
			} else {
				f.put(is, at+i, 1)
			}
		})
	}
	for n := len(f.t.b); n > 0 && f.t.b[n-1] == '\n'; n-- {
		f.t.cut(n - 1)
	}
	f.into(k)
	if k.Text != "" {
		b.attach(k)
	}
}

func alignOf(t token) Align {
	switch strings.ToLower(t.attr("align")) {
	case "left":
		return AlignLeft
	case "center":
		return AlignCenter
	case "right":
		return AlignRight
	}
	return AlignNone
}

// openTag notes a tag that is around blocks. at and end are its bytes.
func (b *builder) openTag(t token, at, end int) {
	e := element{name: t.name, stop: math.MaxInt, align: alignOf(t), links: len(b.doc.Links), firstName: len(b.names)}
	switch t.name {
	case "details":
		e.block = &Block{Kind: Details, From: at, To: end}
		for a := range t.attrs() {
			e.block.Open = e.block.Open || strings.EqualFold(a.name, "open")
		}
		b.attach(e.block)
	case "summary", "h1", "h2", "h3", "h4", "h5", "h6":
		if b.gathering() {
			return // all of it is one text
		}
		e.gathers = true
		if t.name != "summary" {
			e.block = &Block{Kind: Heading, Level: int(t.name[1] - '0'), From: at, To: end}
		}
	case "p":
		b.closeTag("p", at) // they cannot be in each other
	case "div":
	default:
		return
	}
	if t.name != "details" {
		if len(b.scope.open) >= maxOpen {
			return
		}
		e.stop = b.p.closing(at)
	}
	b.scope.open = append(b.scope.open, e)
}

// closeTag closes the innermost tag so called, and those in it. Only
// </details> closes a <details>.
func (b *builder) closeTag(tag string, end int) {
	if tag == "details" && b.extra(-1) {
		return
	}
	for i, e := range slices.Backward(b.scope.open) {
		if e.name == tag {
			b.closeAll(i, end)
			return
		}
		if e.name == "details" {
			return
		}
	}
}

// extra counts the <details> that make no block. It is false when there is
// none to take away.
func (b *builder) extra(n int) bool {
	at := &b.scope.extra
	for i := len(b.scope.open) - 1; i >= 0; i-- {
		if b.scope.open[i].name == "details" {
			at = &b.scope.open[i].extra
			break
		}
	}
	if *at+n < 0 {
		return false
	}
	*at += n
	return true
}

// expire closes the tags whose end was passed without being seen, as one is
// that is in an item of a list, but not the rest of its tag.
func (b *builder) expire(at int) {
	for i, e := range b.scope.open {
		if e.stop >= 0 && e.stop < at {
			b.closeAll(i, e.stop)
			return
		}
	}
}

func (b *builder) endList() {
	if b.scope.block == nil {
		b.listOf = nil
	}
}

// closeAll closes the tags from the one at from on, at a byte of the source.
func (b *builder) closeAll(from, end int) {
	for len(b.scope.open) > from {
		e := b.scope.open[len(b.scope.open)-1]
		b.scope.open = b.scope.open[:len(b.scope.open)-1]
		switch {
		case e.name == "details":
			if e.block.Text == "" {
				e.block.Text, e.block.bare = "Details", true // as a browser calls it
				e.block.runs = []run{{0, int32(e.block.From), 0}}
			}
			if from == len(b.scope.open) && end > e.block.To {
				e.block.To = end
			}
		case e.name == "summary" && e.gathers:
			b.endList() // it can have been in it
			b.summary(e)
		case e.gathers:
			b.endList()
			b.gather(e, e.block)
			if e.block.Text != "" {
				e.block.To = max(e.block.To, end)
				b.keep(e.block)
			}
		}
	}
}

// keep places a block where the next one goes to.
func (b *builder) keep(k *Block) {
	parent, kids := b.inner()
	b.place(k, parent, kids)
}

func (b *builder) summary(e element) {
	if parent, _ := b.inner(); parent != nil && parent.Kind == Details && parent.Text == "" && len(parent.Kids) == 0 {
		b.gather(e, parent)
		return
	}
	for _, k := range e.kids {
		b.keep(k)
	}
}

// gather makes one text of the blocks in e, and gives it to k.
func (b *builder) gather(e element, k *Block) {
	moved := map[*Block]int{}
	var t strings.Builder
	each(e.kids, func(in *Block) bool {
		if in.Text == "" || in.bare {
			return true
		}
		if t.Len() > 0 {
			t.WriteByte('\n')
		}
		by := int32(t.Len())
		moved[in] = int(by)
		t.WriteString(in.Text)
		for _, s := range in.Spans {
			s.From, s.To = s.From+by, s.To+by
			k.Spans = append(k.Spans, s)
		}
		if in.runs == nil {
			k.runs = append(k.runs, run{by, int32(in.From), int32(len(in.Text))})
		}
		for _, r := range in.runs {
			r.at += by
			k.runs = append(k.runs, r)
		}
		k.To = max(k.To, in.To)
		return true
	})
	k.Text = t.String()
	links, names := b.doc.Links[min(e.links, len(b.doc.Links)):], b.names[min(e.firstName, len(b.names)):]
	wereLinks, wereNames := slices.Clone(links), slices.Clone(names)
	b.undo = append(b.undo, func() {
		// More links can have moved them all to another place.
		copy(b.doc.Links[min(e.links, len(b.doc.Links)):], wereLinks)
		copy(names, wereNames)
	})
	for i := e.links; i < len(b.doc.Links); i++ {
		l := &b.doc.Links[i]
		by := int32(moved[l.Block])
		l.Block, l.From, l.To = k, l.From+by, l.To+by
	}
	for i := min(e.firstName, len(b.names)); i < len(b.names); i++ {
		if n := &b.names[i]; n.block != k {
			n.off += moved[n.block]
			n.block = k
		}
	}
	if slices.Contains(e.kids, b.last) {
		b.last = k
	}
}
