package doc

import (
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	mdtext "github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

// flow gathers the text of a block, and what is known of its parts.
type flow struct {
	b     *builder
	v     view
	src   []byte // the text of v, for the parser
	t     buffer
	spans []Span
	from  int // where the text starts that is trimmed: 0, or that of a cell

	space bool // a space here would be one too many
	soft  bool // a line of the source ended here

	styles      [16]int // how many of each it is in
	link, image int     // -1 when it is in none
	tag         bool    // the link is an <a>
	linkFrom    int     // where the text of the link starts, or -1 before it has any
	alt         bool    // it is in the text of an image
	sources     *Image  // of the <picture> it is in
	unseen      unseen

	firstLink int
	images    int
	names     []name  // without a block
	ends      []token // the tags around blocks that start or end in it
}

// unseen is what is left out of a text with <script> and <style>. As in a
// browser the first end of one ends it, whatever is in between, and so nothing
// in between is looked at. One that has no end in the same text is taken for a
// tag that means nothing: to go on to the end would leave out what the reader may
// need, and tell nobody.
type unseen struct {
	of   ast.Node       // the text: a paragraph, a heading, a cell, or that of an image
	in   string         // the tag that it is in now, or empty
	ends map[string]int // where the last end of each is, once there was a start
}

// endOf is where the first end of a <script> or a <style> in s starts and ends,
// or -1. It can be in what is a comment or an attribute elsewhere.
func endOf(s, tag string) (start, end int) {
	for i := 0; ; i += 2 {
		n := strings.Index(s[i:], "</")
		if n < 0 {
			return -1, -1
		}
		i += n
		rest := s[i+2:]
		if len(rest) <= len(tag) || !strings.EqualFold(rest[:len(tag)], tag) || !strings.ContainsRune(" \t\n/>", rune(rest[len(tag)])) {
			continue
		}
		if n := strings.IndexByte(rest, '>'); n >= 0 {
			return i, i + 2 + n + 1
		}
		return i, len(s)
	}
}

// starts reports whether something is left out from the tag t on, whose last
// byte is at.
func (u *unseen) starts(f *flow, t token, at int) bool {
	if t.closes || t.name != "script" && t.name != "style" {
		return false
	}
	if u.ends == nil { // once for each text, which can have many starts
		u.ends = map[string]int{}
		_ = ast.Walk(u.of, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			if _, ok := n.(*ast.Image); ok && n != u.of {
				return ast.WalkSkipChildren, nil
			}
			if raw, ok := n.(*ast.RawHTML); ok && entering {
				v := f.tags(raw)
				for _, tag := range []string{"script", "style"} {
					for i := 0; ; {
						start, end := endOf(v.s[i:], tag)
						if end < 0 {
							break
						}
						u.ends[tag], i = v.of(i+start), i+end
					}
				}
			}
			return ast.WalkContinue, nil
		})
	}
	return u.ends[t.name] > at
}

func (b *builder) newFlow(v view) *flow {
	f := &flow{b: b, v: v, src: util.StringToReadOnlyBytes(v.s), firstLink: len(b.doc.Links)}
	f.start()
	return f
}

// inline reads what is in the lines of a block of the parser.
func (b *builder) inline(n ast.Node, v view) *flow {
	f := b.newFlow(v)
	f.unseen.of = n
	f.nodes(n)
	f.finish()
	return f
}

// start starts a text that ends by itself: that of a block, or of a cell.
func (f *flow) start() {
	f.from, f.space, f.soft, f.styles = len(f.t.b), true, false, [16]int{}
	f.link, f.image, f.linkFrom, f.tag, f.sources = -1, -1, -1, false, nil
}

// finish ends it, and takes away the space at its end.
func (f *flow) finish() {
	f.leave()
	f.soft = false
	end := len(f.t.b)
	for end > f.from && (f.t.b[end-1] == ' ' || f.t.b[end-1] == '\n') {
		end--
	}
	if end == len(f.t.b) {
		return
	}
	f.t.cut(end)
	for i := len(f.spans) - 1; i >= 0 && int(f.spans[i].To) > end; i-- {
		f.spans[i].To = int32(end)
		if f.spans[i].From >= f.spans[i].To {
			f.spans = f.spans[:i]
		}
	}
	for i := len(f.b.doc.Links) - 1; i >= f.firstLink && int(f.b.doc.Links[i].To) > end; i-- {
		l := &f.b.doc.Links[i]
		l.From, l.To = min(l.From, int32(end)), int32(end)
	}
}

// into puts what was read in a block.
func (f *flow) into(k *Block) {
	k.Spans = append([]Span(nil), f.spans...)
	if len(f.t.b) == 0 {
		return
	}
	if r := f.t.runs; len(r) == 1 && int(r[0].n) == len(f.t.b) {
		k.Text = f.b.doc.src[r[0].src : r[0].src+r[0].n] // no need of a copy
	} else {
		k.Text = string(f.t.b)
	}
	if len(f.t.runs) == 0 { // no part of it is written as it reads
		f.t.runs = []run{{0, int32(k.From), 0}}
	}
	k.runs = append([]run(nil), f.t.runs...)
	// The parser says of some blocks that they start after their first space.
	last := k.runs[len(k.runs)-1]
	k.From, k.To = min(k.From, int(k.runs[0].src)), max(k.To, int(last.src+last.n))
}

func (f *flow) nodes(parent ast.Node) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		f.node(n)
	}
}

func (f *flow) in(style Style, do func()) {
	i := bit(style)
	f.styles[i]++
	do()
	f.styles[i]--
}

func bit(s Style) int {
	i := 0
	for ; s > 1; s >>= 1 {
		i++
	}
	return i
}

func (f *flow) node(n ast.Node) {
	if f.unseen.in != "" {
		switch n := n.(type) {
		case *ast.RawHTML: // which can be the end
			f.raw(n)
		case *ast.Image:
		default:
			f.nodes(n)
		}
		return
	}
	switch n := n.(type) {
	case *ast.Text:
		if n.Value.IsOwned() {
			f.words(n.Value.Str(f.src), -1, true)
		} else {
			f.words(n.Value.Str(f.src), n.Value.Index().Start, true)
		}
		switch {
		case n.HardLineBreak():
			f.hard()
		case n.SoftLineBreak():
			f.soft = true
		}
	case *ast.CodeSpan:
		f.in(CodeSpan, func() { f.verbatim(n.Value, f.b.p.codes[n]) })
	case *ast.Emphasis:
		f.in(Italic, func() { f.nodes(n) })
	case *ast.Strong:
		f.in(Bold, func() { f.nodes(n) })
	case *extast.Strikethrough:
		f.in(Strike, func() { f.nodes(n) })
	case *mathNode:
		style := func(do func()) { do() }
		if n.display {
			style = func(do func()) { f.in(Display, do) }
		}
		style(func() { f.in(Math, func() { f.lines(trimmed(n.parts, f.v.s), true) }) })
	case *ast.Link:
		if f.alt {
			f.nodes(n)
			return
		}
		f.enter(Link{Dest: f.dest(n.Destination, n.Reference)})
		f.nodes(n)
		f.leave()
	case *ast.AutoLink:
		f.enter(Link{Dest: n.Destination.Value(f.src)})
		f.words(n.Label.Str(f.src), n.Label.Index().Start, false)
		f.leave()
	case *wikiNode:
		f.enter(Link{Dest: n.dest, Wiki: true})
		f.words(f.v.s[n.label.Start:n.label.Stop], n.label.Start, false)
		f.leave()
	case *extast.FootnoteReference:
		label := n.Label.Str(f.src)
		f.enter(Link{Note: label})
		f.in(NoteRef, func() { f.words(label, n.Label.Index().Start, false) })
		f.leave()
	case *ast.Image:
		around := f.unseen
		f.unseen = unseen{of: n}
		defer func() { f.unseen = around }()
		if f.alt {
			f.nodes(n)
			return
		}
		f.picture(Image{Src: f.dest(n.Destination, n.Reference)}, n.Pos(), func() { f.nodes(n) })
	case *ast.RawHTML:
		f.raw(n)
	default:
		f.nodes(n)
	}
}

// dest is where a link goes to. That of a definition is known by its number.
func (f *flow) dest(v mdtext.SingleLineValue, ref *ast.ReferenceLink) string {
	s := v.Value(f.src)
	if ref == nil {
		return s
	}
	i := 0
	for _, c := range []byte(s) {
		i = i*10 + int(c-'0')
	}
	s = f.b.urls[i]
	// The name of an image can be a part of the text, so this cannot wait for
	// the end of the block.
	if f.b.linked += len(s); f.b.linked > maxURLs {
		panic(giveUp{whyMany, true})
	}
	return s
}

// attrs is what is known of text at this place.
func (f *flow) attrs() Span {
	s := Span{Link: int32(f.link), Image: int32(f.image)}
	if f.alt {
		s.Style = Alt
		return s
	}
	for i, n := range f.styles {
		if n > 0 {
			s.Style |= 1 << i
		}
	}
	return s
}

// styled gives the text from byte at on what is known of it.
func (f *flow) styled(at int) {
	s := f.attrs()
	if s.Style == 0 && s.Link < 0 && s.Image < 0 {
		return
	}
	s.From, s.To = int32(at), int32(len(f.t.b))
	if n := len(f.spans); n > 0 {
		if l := &f.spans[n-1]; l.To == s.From && l.Style == s.Style && l.Link == s.Link && l.Image == s.Image {
			l.To = s.To
			return
		}
	}
	f.spans = append(f.spans, s)
}

// before readies the text for something that starts with r.
func (f *flow) before(r rune) {
	if f.soft && !f.space && !joins(lastRune(f.t.b), r) {
		at := len(f.t.b)
		f.t.extra(" ")
		// The space is of a part of the text when both sides of it are.
		if n := len(f.spans); n > 0 && int(f.spans[n-1].To) == at {
			now := f.attrs()
			if l := f.spans[n-1]; l.Style == now.Style && l.Link == now.Link && l.Image == now.Image {
				f.spans[n-1].To++
			}
		}
	}
	f.soft, f.space = false, false
	if f.link >= 0 && f.linkFrom < 0 {
		f.linkFrom = len(f.t.b)
	}
}

// put adds text as it is. written is how many bytes it takes in the source at
// byte at of the view, or 0 when it is written there as it reads. A place
// before the first byte stands for the one of the text before.
func (f *flow) put(s string, at, written int) {
	if s == "" {
		return
	}
	r, _ := utf8.DecodeRuneInString(s)
	f.before(r)
	from := len(f.t.b)
	switch {
	case at < 0:
		f.t.extra(s)
	case written > 0:
		f.t.other(s, f.v.of(at))
	default:
		for s != "" {
			src, n, more := f.v.at.run(at)
			if n > 0 {
				n = min(n, len(s))
				f.t.exact(s[:n], src)
			} else {
				n = min(max(more, 1), len(s))
				f.t.other(s[:n], src)
			}
			s, at = s[n:], at+n
		}
	}
	f.styled(from)
}

// gap adds a space, for white space of n bytes.
func (f *flow) gap(at int, c byte) {
	if f.space || f.soft {
		return
	}
	if c == ' ' {
		f.put(" ", at, 0)
	} else {
		f.put(" ", at, 1)
	}
	f.space = true
}

// hard ends a row.
func (f *flow) hard() {
	f.soft = false
	if len(f.t.b) == f.from {
		return
	}
	if f.t.b[len(f.t.b)-1] == ' ' && len(f.t.b)-1 >= f.from {
		f.t.b[len(f.t.b)-1] = '\n'
		// What was a space of the source is not one now.
		if r := &f.t.runs[len(f.t.runs)-1]; int(r.at+r.n) == len(f.t.b) {
			r.n--
		}
	} else {
		f.t.extra("\n")
	}
	f.space = true
}

// words adds text in which any white space is one space.
func (f *flow) words(raw string, at int, escapes bool) {
	place := func(i int) int {
		if at < 0 {
			return -1
		}
		return at + i
	}
	decoded(raw, escapes, func(is string, i int, same bool) {
		if !same {
			if len(is) == 1 && isSpace(is[0]) {
				f.gap(place(i), '\t')
			} else {
				f.put(is, place(i), 1)
			}
			return
		}
		for j := 0; j < len(is); {
			from := j
			if isSpace(is[j]) {
				for j < len(is) && isSpace(is[j]) {
					j++
				}
				f.gap(place(i+from), is[from])
				continue
			}
			for j < len(is) && !isSpace(is[j]) {
				j++
			}
			f.put(is[from:j], place(i+from), 0)
		}
	})
}

// verbatim adds code. The parser gives a text of its own for code in a table
// that has a "|"; where that is written is in the cell.
func (f *flow) verbatim(v mdtext.Value, cell []mdtext.Index) {
	switch {
	case cell != nil:
		f.lines(trimmed(cell, f.v.s), true)
	case v.IsOwned():
		f.put(strings.ReplaceAll(v.Value(f.src), "\n", " "), -1, 0)
	default:
		f.lines(unpadded(v.Indices(), f.v.s), false)
	}
}

// lines adds parts of lines as they are, with a space between two.
func (f *flow) lines(parts []mdtext.Index, pipes bool) {
	for i, p := range parts {
		s := strings.TrimRight(f.v.s[p.Start:max(p.Start, p.Stop)], "\n")
		at := p.Start
		for pipes {
			n := strings.Index(s, `\|`)
			if n < 0 {
				break
			}
			f.put(s[:n], at, 0)
			f.put("|", at+n, 2)
			s, at = s[n+2:], at+n+2
		}
		f.put(s, at, 0)
		if i+1 < len(parts) {
			f.put(" ", -1, 0)
		}
	}
	f.space = false
}

// unpadded leaves out the space on both sides of code that a backquote in it
// makes needed.
func unpadded(parts []mdtext.Index, s string) []mdtext.Index {
	if len(parts) == 0 {
		return parts
	}
	first, last := parts[0], parts[len(parts)-1]
	if first.Start >= first.Stop || last.Start >= last.Stop || !isSpace(s[first.Start]) || !isSpace(s[last.Stop-1]) || len(trimmed(parts, s)) == 0 {
		return parts
	}
	out := slices.Clone(parts)
	if s[first.Start] != '\n' {
		out[0].Start++
	}
	if s[last.Stop-1] != '\n' {
		out[len(out)-1].Stop--
	}
	return out
}

// trimmed leaves out the space around parts of a text.
func trimmed(parts []mdtext.Index, s string) []mdtext.Index {
	out := slices.Clone(parts)
	for len(out) > 0 {
		p := &out[0]
		in := s[p.Start:max(p.Start, p.Stop)]
		p.Start += len(in) - len(strings.TrimLeft(in, " \t\n"))
		if p.Start < p.Stop {
			break
		}
		out = out[1:]
	}
	for len(out) > 0 {
		p := &out[len(out)-1]
		p.Stop = p.Start + len(strings.TrimRight(s[p.Start:max(p.Start, p.Stop)], " \t\n"))
		if p.Start < p.Stop {
			break
		}
		out = out[:len(out)-1]
	}
	return out
}

func (f *flow) enter(l Link) {
	if f.alt {
		return
	}
	f.leave()
	f.link, f.linkFrom = len(f.b.doc.Links), -1
	f.b.doc.Links = append(f.b.doc.Links, l)
}

// leave ends the link. One without a text cannot be seen, and is dropped.
func (f *flow) leave() {
	if f.link < 0 || f.alt {
		return
	}
	links := f.b.doc.Links
	if f.linkFrom < 0 {
		f.b.doc.Links = links[:f.link]
	} else {
		links[f.link].From, links[f.link].To = int32(f.linkFrom), int32(len(f.t.b))
	}
	f.link, f.tag = -1, false
}

// picture adds the image at a byte of the view, with what alt adds as its
// text. One that has none has the name of its file.
func (f *flow) picture(img Image, at int, alt func()) {
	f.image = len(f.b.doc.Images)
	f.b.doc.Images = append(f.b.doc.Images, img)
	f.images++
	f.alt = true
	from := len(f.t.b)
	alt()
	added := &f.b.doc.Images[f.image]
	added.Alt = strings.TrimSpace(string(f.t.b[from:]))
	if added.Alt == "" {
		name := path.Base(strings.TrimSpace(strings.SplitN(img.Src, "?", 2)[0]))
		if name == "." || name == "/" || len(name) > maxName || strings.HasPrefix(img.Src, "data:") {
			name = "image"
		}
		if len(f.t.b) > from {
			at = -1 // where the white space is that it has instead
		}
		f.put(name, at, 1)
	}
	f.alt, f.image = false, -1
}

// tags is what is written of n, with its places in f.v.
func (f *flow) tags(n *ast.RawHTML) view {
	var v view
	var b strings.Builder
	for _, i := range n.Value.Indices() {
		v.at = append(v.at, place{b.Len(), i.Start, i.Stop - i.Start})
		b.WriteString(f.v.s[i.Start:i.Stop])
	}
	v.s = b.String()
	return v
}

// raw reads tags among text. Where something was left out up to an end in n, as
// in a comment, the rest of n is still that comment, and is not read.
func (f *flow) raw(n *ast.RawHTML) {
	v := f.tags(n)
	passes := func(from int) {
		if start, _ := endOf(v.s[from:], f.unseen.in); start >= 0 {
			f.unseen.in = ""
		}
	}
	if f.unseen.in != "" {
		passes(0)
		return
	}
	for t := range tokens(v.s) {
		at := v.of(t.start)
		if f.unseen.starts(f, t, v.of(t.end-1)) {
			f.unseen.in = t.name
			passes(t.end)
			return
		}
		if t.name == "" {
			// The parser ends a <?...?> later than a browser does.
			f.words(t.raw, at, false)
			continue
		}
		if t.name != commentName && !f.alt {
			t.end = f.v.at.end(v.at.end(t.end))
			f.inTag(t, at)
		}
	}
}

// tagStyles are the tags that only change how their text looks.
var tagStyles = map[string]Style{
	"b": Bold, "strong": Bold, "i": Italic, "em": Italic, "u": Underline, "ins": Underline,
	"s": Strike, "del": Strike, "strike": Strike, "code": CodeSpan, "samp": CodeSpan, "tt": CodeSpan,
	"kbd": Kbd, "mark": Mark, "sub": Sub, "sup": Sup,
}

func (f *flow) inTag(t token, at int) {
	if !t.closes {
		for _, attr := range []string{"id", "name"} {
			if s := t.attr(attr); s != "" && (attr == "id" || t.name == "a") {
				off := len(f.t.b)
				if f.soft && off > 0 {
					off++
				}
				f.names = append(f.names, name{name: s, off: off})
			}
		}
	}
	if style, ok := tagStyles[t.name]; ok {
		n := &f.styles[bit(style)]
		if t.closes {
			*n = max(*n-1, 0)
		} else {
			*n++
		}
		return
	}
	switch t.name {
	case "br":
		f.hard()
	case "a":
		if f.link >= 0 && !f.tag {
			return // they cannot be in each other
		}
		f.leave()
		if href := t.attr("href"); !t.closes && href != "" {
			f.enter(Link{Dest: href})
			f.tag = true
		}
	case "picture":
		f.sources = nil
		if !t.closes {
			f.sources = &Image{}
		}
	case "source":
		if f.sources == nil {
			return
		}
		src, _, _ := strings.Cut(strings.TrimSpace(t.attr("srcset")), " ")
		src = strings.TrimSuffix(src, ",")
		switch media := t.attr("media"); {
		case strings.Contains(media, "dark"):
			f.sources.Dark = src
		case strings.Contains(media, "light"):
			f.sources.Light = src
		}
	case "img":
		img := Image{Src: t.attr("src"), Width: t.attr("width")}
		if f.sources != nil {
			img.Dark, img.Light = f.sources.Dark, f.sources.Light
		}
		f.picture(img, at, func() {
			for i, word := range strings.Fields(t.attr("alt")) {
				if i > 0 {
					word = " " + word
				}
				f.put(word, at, 1)
			}
		})
	case "details", "summary", "h1", "h2", "h3", "h4", "h5", "h6", "p", "div":
		if t.closes || t.name == "details" {
			f.ends = append(f.ends, t)
		}
	}
}
