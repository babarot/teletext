package doc

import (
	"maps"
	"slices"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"

	"github.com/babarot/teletext/internal/text"
)

// builder makes a Doc of what the parser finds.
type builder struct {
	p    *parsers
	doc  *Doc
	defs map[string]parser.LinkDefinition // by label, as the parser compares it
	urls []string                         // what they lead to; a definition has its index

	scope  *scope
	names  []name   // what #name goes to
	coming []string // names of what is added next
	list   *Block   // the last list at the top level
	listOf *listInfo
	last   *Block // that was added
	skip   int    // up to here the source is in a block already

	undo []func() // what brings back the links and names changed since save

	openComment bool // no comment from here on is closed

	blocks, memory, linked int // counted for the limits
	words, cells           int // the bytes of their text, and what the tables have
}

// name is a tag with a name, by which a link can go to it.
type name struct {
	name  string
	block *Block
	off   int
}

// giveUp unwinds from a chunk that is not to be read, by a panic: it can be
// noticed deep in lists and tags.
type giveUp struct {
	why  text.Line
	rest bool // nor is anything after it
}

// scope is what is in one container, or at the top level. Tags are open up to
// the end of it at most.
type scope struct {
	outer *scope // of the container around it
	block *Block // nil at the top level
	open  []element
	// extra is how many <details> are open that started in the middle of a
	// line. They make no block, and only their ends are looked for.
	extra int
}

// element is a tag that is open around blocks.
type element struct {
	name  string
	block *Block // of <details>, and of a heading
	align Align
	// stop is where it is closed in the source, and -1 when it never is and
	// ends with its HTML block. That of <details> is not known.
	stop  int
	extra int // as in scope, of <details>

	// The text of a <summary> and of a heading is gathered from the blocks in
	// it, once they are all there.
	gathers          bool
	kids             []*Block
	size             int // of their texts
	links, firstName int // the first of those in it
}

// inner is where the next block goes to: the block that will hold it, and the
// list it is put in.
func (b *builder) inner() (parent *Block, kids *[]*Block) {
	return b.within(b.scope, len(b.scope.open))
}

// within is that for a scope with only the first of its tags open.
func (b *builder) within(s *scope, tags int) (parent *Block, kids *[]*Block) {
	for i := tags - 1; i >= 0; i-- {
		switch e := &s.open[i]; {
		case e.gathers:
			// What holds the tag counts for how deep they are. That is looked
			// at now, and not when the tag is closed.
			if kids == nil {
				kids = &e.kids
			}
		case e.name == "details":
			if kids == nil {
				kids = &e.block.Kids
			}
			return e.block, kids
		}
	}
	switch {
	case kids != nil:
	case s.block != nil:
		kids = &s.block.Kids
	default:
		kids = &b.doc.Blocks
	}
	return s.block, kids
}

// gathering reports whether what is read becomes a part of one text.
func (b *builder) gathering() bool {
	return slices.ContainsFunc(b.scope.open, func(e element) bool { return e.gathers })
}

func (b *builder) attach(k *Block) {
	b.release(len(k.Text))
	parent, kids := b.inner()
	b.attachTo(k, parent, kids)
}

// release lets go of what tags gathered when n more bytes make it too large
// for one text, in this container or in one around it. The blocks go where
// they would without the tag.
func (b *builder) release(n int) {
	for s := b.scope; s != nil; s = s.outer {
		i := slices.IndexFunc(s.open, func(e element) bool { return e.gathers })
		if i < 0 {
			continue
		}
		e := &s.open[i]
		if e.size += n; e.size <= maxBlock {
			continue
		}
		gathered := e.kids
		e.gathers, e.kids = false, nil
		// Not into a tag that is open in this one: it is of what was gathered.
		_, kids := b.within(s, i)
		*kids = append(*kids, gathered...)
	}
}

// attachTo adds a block, and gives up when that is one too many.
func (b *builder) attachTo(k, parent *Block, kids *[]*Block) {
	b.place(k, parent, kids)
	if k.Kind == Source {
		return // it is what remains
	}
	switch {
	case b.blocks > maxBlocks, b.size() > maxMemory, b.linked > maxURLs:
		panic(giveUp{whyMany, true})
	case nests(k.Kind) && depthIn(k) > maxDepth:
		panic(giveUp{whyDeep, false})
	}
}

// size is about how much memory was needed so far.
func (b *builder) size() int {
	return b.memory + len(b.doc.Links)*linkSize + len(b.doc.Images)*imageSize + len(b.names)*nameSize
}

// place adds a block that is there to stay. Tags are closed where nothing can
// be given up any more, and what was in them was looked at before.
func (b *builder) place(k, parent *Block, kids *[]*Block) {
	k.Parent = parent
	if parent != nil {
		k.Align = parent.Align
	}
	for _, e := range b.scope.open {
		if e.align != AlignNone {
			k.Align = e.align
		}
	}
	k.To = max(k.From, k.To)
	*kids = append(*kids, k)
	b.last = k
	if k.Holds() && !isContainer(k.Kind) {
		b.named(b.coming, k, 0)
		b.coming = nil
	}

	b.blocks++
	b.memory += blockSize + len(k.Spans)*spanSize + len(k.runs)*runSize + len(k.Text)
	b.words += len(k.Text)
	if k.Table != nil {
		n := len(k.Table.Rows) * len(k.Table.Align)
		b.cells += n
		b.memory += n * cellSize
	}
}

func (b *builder) named(names []string, k *Block, off int) {
	for _, n := range names {
		b.names = append(b.names, name{n, k, off})
	}
}

// isContainer reports whether a block has no text of its own.
func isContainer(k Kind) bool {
	switch k {
	case List, Item, Quote, Definitions, Description, Footnote:
		return true
	}
	return false
}

// nests reports whether a block counts for how deep those in it are.
func nests(k Kind) bool {
	switch k {
	case Item, Quote, Description, Footnote, Details:
		return true
	}
	return false
}

func depthIn(k *Block) int {
	n := 0
	for ; k != nil; k = k.Parent {
		if nests(k.Kind) {
			n++
		}
	}
	return n
}

// source adds a part of the source as it is written, but for what is in a
// block already.
func (b *builder) source(from, to int, why text.Line) {
	from = max(from, b.skip)
	if from >= to {
		return
	}
	src := strings.TrimRight(b.doc.src[from:to], " \t\r\n")
	if src != "" {
		b.attach(&Block{Kind: Source, From: from, To: from + len(src), Text: src, Why: why,
			runs: []run{{0, int32(from), int32(len(src))}}})
	}
}

// chunk adds the blocks of a part of the source. It tells why when that and
// what follows it are not to be read.
func (b *builder) chunk(c chunk) (rest text.Line) {
	from, to := b.bytes(c)
	if from >= to || to <= b.skip {
		return rest
	}
	b.expire(from)
	gave := giveUp{c.why, c.rest}
	if c.why.String() == "" {
		back := b.save()
		gave = b.read(c, from, to)
		if gave.why.String() == "" {
			return rest
		}
		back()
	}
	if gave.rest {
		return gave.why
	}
	if c.list == nil {
		b.source(from, to, gave.why)
		return rest
	}
	back := b.save()
	if !b.sourceItem(c, from, to, gave.why) {
		back()
		b.source(from, to, gave.why)
	}
	return rest
}

// sourceItem adds a part as it is written, as an item of its list. It is false
// when there is no room for another item there.
func (b *builder) sourceItem(c chunk, from, to int, why text.Line) (ok bool) {
	outer := b.scope
	defer func() {
		b.scope = outer
		if recover() != nil {
			ok = false
		}
	}()
	list := b.topList(c.list, from)
	item := &Block{Kind: Item, From: from, To: to, Number: c.number}
	b.attachTo(item, list, &list.Kids)
	b.scope = &scope{outer: outer, block: item}
	b.source(from, to, why)
	return true
}

func (b *builder) read(c chunk, from, to int) (gave giveUp) {
	outer := b.scope
	defer func() {
		if r := recover(); r != nil {
			var ok bool
			if gave, ok = r.(giveUp); !ok {
				gave = giveUp{why: whyFailed} // a fault, which is not to take the screen down
			}
			b.scope = outer
		}
	}()
	v := view{b.doc.src[from:to], places{{0, from, to - from}}}
	b.p.forget()
	root := b.markdown(b.p.whole, v)
	if list, ok := root.FirstChild().(*ast.List); ok && c.list != nil {
		in := b.topList(c.list, from)
		for n := list.FirstChild(); n != nil; n = n.NextSibling() {
			b.item(n, v, in, c.number, limits(n, v, len(v.s)))
		}
		b.nodesFrom(list.NextSibling(), v, len(v.s))
		return gave
	}
	b.nodesFrom(root.FirstChild(), v, len(v.s))
	return gave
}

// topList is the list that an item at the top level goes to. Its items are
// read one by one.
func (b *builder) topList(n *listInfo, from int) *Block {
	if b.listOf != n || b.list.Parent != b.top() {
		b.list = n.block()
		b.list.From, b.list.To = from, from
		b.listOf = n
		b.attach(b.list)
	}
	return b.list
}

func (b *builder) top() *Block {
	parent, _ := b.inner()
	return parent
}

// markdown parses a part of the source.
func (b *builder) markdown(with parser.Parser, v view) ast.Node {
	root, err := b.p.parse(with, b.context(v.s), v.s, v.of(0))
	switch {
	case err != nil:
		panic(giveUp{why: whyFailed})
	case len(b.p.large) > 0:
		panic(giveUp{why: whyLarge})
	case len(b.p.deep) > 0:
		panic(giveUp{why: whyDeep})
	case b.p.many >= 0:
		panic(giveUp{why: whyLarge})
	}
	inOrder(root)
	return root
}

// save notes how things are, and gives what brings them back.
func (b *builder) save() (back func()) {
	b.undo = nil
	was := *b
	open, extra := slices.Clone(b.scope.open), b.scope.extra
	d := b.doc
	blocks, links, images := len(d.Blocks), len(d.Links), len(d.Images)
	kept := map[*Block]Block{}
	for _, e := range open {
		if e.block != nil {
			kept[e.block] = *e.block
		}
	}
	if b.list != nil {
		kept[b.list] = *b.list
	}
	cells := b.p.cells
	return func() {
		for _, undo := range slices.Backward(b.undo) {
			undo()
		}
		*b = was
		b.scope.open, b.scope.extra = open, extra
		d.Blocks, d.Links, d.Images = d.Blocks[:blocks], d.Links[:links], d.Images[:images]
		for k, v := range maps.All(kept) {
			*k = v
		}
		b.p.cells = cells
	}
}

// hold adds a container, and then what is in it with do.
func (b *builder) hold(k *Block, do func()) {
	b.attach(k)
	b.into(k, do)
}

func (b *builder) into(k *Block, do func()) {
	outer := b.scope
	b.scope = &scope{outer: outer, block: k}
	do()
	b.closeAll(0, k.To)
	b.scope = outer
}

// limits is where a block of the parser ends: before the one after it, or at
// end, and without what is blank there or only the mark of a quote.
func limits(n ast.Node, v view, end int) int {
	from := startOf(n)
	if next := n.NextSibling(); next != nil {
		end = min(end, max(startOf(next), from))
	}
	for end > from {
		end = from + len(strings.TrimRight(v.s[from:end], " \t\r\n\v\f"))
		line := strings.LastIndexByte(v.s[from:end], '\n')
		if line < 0 || strings.Trim(v.s[from+line:end], " \t\r\n>") != "" {
			break
		}
		end = from + line
	}
	return max(end, from)
}

// nodesFrom adds n and those after it.
func (b *builder) nodesFrom(n ast.Node, v view, end int) {
	for ; n != nil; n = n.NextSibling() {
		b.node(n, v, limits(n, v, end))
	}
}

// node adds a block of the parser that ends at byte end of v.
func (b *builder) node(n ast.Node, v view, end int) {
	k := &Block{From: v.of(startOf(n)), To: v.at.end(end)}
	if k.From < b.skip {
		if k.To > b.skip {
			b.text(view{b.doc.src[b.skip:k.To], places{{0, b.skip, k.To - b.skip}}})
		}
		return
	}
	b.expire(k.From)
	switch n := n.(type) {
	case *ast.LinkReferenceDefinition:
	case *ast.Paragraph:
		b.paragraph(n, v, k)
	case *ast.Heading:
		f := b.inline(n, v)
		k.Kind, k.Level = Heading, n.Level
		f.into(k)
		b.attachText(f, k)
	case *ast.CodeBlock:
		b.code(n, v, k)
	case *ast.ThematicBreak:
		k.Kind = Rule
		b.attach(k)
	case *ast.HTMLBlock:
		b.html(v.lines(n.Value.Segments()))
	case *extast.Table:
		b.table(n, v, k)
	case *ast.List:
		list := infoOf(n).block()
		list.From, list.To = k.From, k.To
		b.attach(list)
		number := n.Start
		for item := n.FirstChild(); item != nil; item = item.NextSibling() {
			b.item(item, v, list, number, limits(item, v, end))
			number++
		}
	case *ast.Blockquote:
		k.Kind, k.Alert = Quote, b.p.alerts[n]
		b.contents(k, n, v, end)
	case *extast.FootnoteDefinition:
		k.Kind, k.Label = Footnote, n.Label.Str([]byte(v.s))
		b.contents(k, n, v, end)
	case *extast.DefinitionList:
		k.Kind = Definitions
		b.contents(k, n, v, end)
	case *extast.DefinitionDescription:
		k.Kind = Description
		b.contents(k, n, v, end)
	case *extast.DefinitionTerm:
		k.Kind = Term
		f := b.inline(n, v)
		f.into(k)
		b.attachText(f, k)
	default:
		b.nodesFrom(n.FirstChild(), v, end)
	}
}

// contents adds a container and the blocks in it.
func (b *builder) contents(k *Block, n ast.Node, v view, end int) {
	b.hold(k, func() { b.nodesFrom(n.FirstChild(), v, end) })
}

func (b *builder) item(n ast.Node, v view, list *Block, number, end int) {
	k := &Block{Kind: Item, From: v.of(startOf(n)), To: v.at.end(end), Number: number}
	if item, ok := n.(*ast.ListItem); ok {
		if status, ok := extension.TaskStatusOf(item); ok {
			k.Task = Todo
			if status == extension.TaskStatusCompleted {
				k.Task = Done
			}
		}
	}
	b.attachTo(k, list, &list.Kids)
	b.into(k, func() { b.nodesFrom(n.FirstChild(), v, end) })
}

func (b *builder) paragraph(n ast.Node, v view, k *Block) {
	f := b.inline(n, v)
	if f.images == 1 && !b.gathering() && len(f.spans) == 1 && f.spans[0].Style&Alt != 0 && int(f.spans[0].To) == len(f.t.b) && f.spans[0].From == 0 {
		s := f.spans[0]
		k.Kind = Picture
		k.Picture = &PictureOf{Kind: FromImage, Image: int(s.Image), Link: int(s.Link)}
		if s.Link >= 0 {
			b.doc.Links[s.Link].From, b.doc.Links[s.Link].To = 0, 0
		}
		for i := range f.names {
			f.names[i].off = 0
		}
		b.attachText(f, k)
		return
	}
	f.into(k)
	b.attachText(f, k)
}

// attachText adds a block that has what f read, and closes the tags that end
// in it. They end with all of it: what follows in the same paragraph cannot be
// taken apart from it.
func (b *builder) attachText(f *flow, k *Block) {
	if k.Text == "" && k.Kind == Paragraph {
		for _, n := range f.names {
			b.coming = append(b.coming, n.name)
		}
		b.doc.Links = b.doc.Links[:f.firstLink]
	} else {
		b.attach(k)
		for i := f.firstLink; i < len(b.doc.Links); i++ {
			b.doc.Links[i].Block = k
		}
		for _, n := range f.names {
			b.named([]string{n.name}, k, min(n.off, len(k.Text)))
		}
	}
	for _, t := range f.ends {
		if t.closes {
			b.closeTag(t.name, t.end)
		} else {
			b.extra(1)
		}
	}
}

func (b *builder) code(n *ast.CodeBlock, v view, k *Block) {
	k.Info = n.Info.Value([]byte(v.s))
	k.Lang, _, _ = strings.Cut(strings.TrimSpace(k.Info), " ")
	b.codeOf(v.lines(n.Value.Segments()), k)
}

// codeOf adds a block of code, or the picture that is made from it.
func (b *builder) codeOf(v view, k *Block) {
	f := b.newFlow(v)
	f.put(strings.TrimSuffix(v.s, "\n"), 0, 0)
	f.into(k)
	k.Kind = Code
	if strings.TrimSpace(k.Text) != "" {
		switch strings.ToLower(k.Lang) {
		case "mermaid":
			k.Kind, k.Picture = Picture, &PictureOf{Kind: FromMermaid, Image: -1, Link: -1}
		case "math", "latex", "tex", "katex":
			k.Kind, k.Picture = Picture, &PictureOf{Kind: FromMath, Image: -1, Link: -1}
		}
	}
	b.attach(k)
}

func (b *builder) table(n *extast.Table, v view, k *Block) {
	k.Kind, k.Table = Table, &TableOf{}
	f := b.newFlow(v)
	row := func(cells ast.Node) {
		if len(k.Table.Rows) > 0 {
			f.t.extra("\n")
		}
		f.t.mark(max(v.of(startOf(cells)), k.From))
		var out []Cell
		for c := cells.FirstChild(); c != nil; c = c.NextSibling() {
			if len(out) > 0 {
				f.t.extra("\t")
			}
			f.start()
			f.unseen = unseen{of: c}
			f.nodes(c)
			f.finish()
			out = append(out, Cell{int32(f.from), int32(len(f.t.b))})
			if cell, ok := c.(*extast.TableCell); ok && len(k.Table.Rows) == 0 {
				k.Table.Align = append(k.Table.Align, map[extast.Alignment]Align{
					extast.AlignLeft: AlignLeft, extast.AlignCenter: AlignCenter, extast.AlignRight: AlignRight,
				}[cell.Alignment])
			}
		}
		k.Table.Rows = append(k.Table.Rows, slices.Clip(out))
	}
	for part := n.FirstChild(); part != nil; part = part.NextSibling() {
		if part.Kind() == extast.KindTableHeader {
			row(part)
			continue
		}
		for r := part.FirstChild(); r != nil; r = r.NextSibling() {
			row(r)
		}
	}
	f.into(k)
	b.attachText(f, k)
}

// finish sets what is only known when all blocks are.
func (b *builder) finish() {
	if b.last != nil {
		b.named(b.coming, b.last, len(b.last.Text))
	}
	var fit func(blocks []*Block)
	fit = func(blocks []*Block) {
		for i, k := range blocks {
			fit(k.Kids)
			if n := len(k.Kids); n > 0 {
				k.From, k.To = min(k.From, k.Kids[0].From), max(k.To, k.Kids[n-1].To)
			}
			if i > 0 {
				before := blocks[i-1]
				k.From = max(k.From, before.To)
				k.To = max(k.To, k.From)
				k.Gap = hasBlank(b.doc.src[before.To:k.From])
			}
		}
	}
	fit(b.doc.Blocks)
	b.doc.index(b.names)
	// Most text is a part of the source, and a cell is more than the limit needs it to be
	b.doc.size = b.size() - b.words + b.cells*16 + len(b.doc.starts)*4
}

// hasBlank reports whether a blank line is in what is between two blocks, or
// one with nothing but the marks of quotes.
func hasBlank(s string) bool {
	i := strings.IndexByte(s, '\n')
	for i >= 0 {
		s = strings.TrimLeft(s[i+1:], " \t\r>")
		if strings.HasPrefix(s, "\n") {
			return true
		}
		i = strings.IndexByte(s, '\n')
	}
	return false
}
