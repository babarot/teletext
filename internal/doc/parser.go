package doc

import (
	"bytes"
	"errors"
	"fmt"
	"sort"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	mdtext "github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

// errParser is a fault in the parser.
var errParser = errors.New("the Markdown parser failed")

// parsers read Markdown for one Doc. The text is gone through twice: first
// for the blocks alone, which takes time in line with the size, and then each
// part by itself with what is in its lines, once it is known to be small
// enough.
type parsers struct {
	blocks, whole parser.Parser
	// inHTML reads what stands between the tags of an HTML block. Tags are
	// left in the lines, and no line is code for being indented.
	inHTML parser.Parser
	// inTag reads only what is in lines, and knows no other block.
	inTag parser.Parser

	// notes are the labels of the footnotes that are defined.
	notes map[string]bool
	pairs []pair // of tags in the source
	cells int    // of all tables so far

	// What follows is of the text being parsed. The places are by bytes of it.
	base int // where it starts in the source
	// deep and large are where something was left as it is written, for being
	// nested too deeply or for taking too long.
	deep, large []int
	many        int // where there were too many containers, or -1
	containers  int
	alerts      map[ast.Node]Alert
	looked      map[string]looked
	endless     map[string]looked           // lines without the end of a formula
	ends        map[ast.Node]int            // of the blocks the library has not
	codes       map[ast.Node][]mdtext.Index // the code in cells
}

func newParsers() *parsers {
	p := &parsers{notes: map[string]bool{}}
	p.forget()
	links := p.small(parser.LinkReferenceParagraphTransformer, linkDefsTakeLong)
	common := []util.PrioritizedValue[parser.BlockParser]{
		util.Prioritized(parser.NewSetextHeadingParser(), 80),
		util.Prioritized[parser.BlockParser](tooDeep{parser.NewParagraphParser(), p}, 90),
		util.Prioritized[parser.BlockParser](afterTable{parser.NewParagraphParser()}, 95),
		// The definitions of an extension come at 101 and 102.
		util.Prioritized(parser.NewThematicBreakParser(), 200),
		util.Prioritized(p.shallow(parser.NewListParser()), 300),
		util.Prioritized(p.shallow(parser.NewListItemParser()), 400),
		util.Prioritized(parser.NewATXHeadingParser(), 600),
		util.Prioritized(parser.NewFencedCodeBlockParser(), 700),
		util.Prioritized[parser.BlockParser](mathParser{p}, 750),
		util.Prioritized(p.shallow(parser.NewBlockquoteParser()), 800),
		util.Prioritized(p.shallow(footnoteParser{p}), 950),
	}
	ofFile := append([]util.PrioritizedValue[parser.BlockParser]{
		util.Prioritized(parser.NewCodeBlockParser(), 500),
		util.Prioritized[parser.BlockParser](htmlTableParser{p}, 850),
		util.Prioritized(parser.NewHTMLBlockParser(), 900),
		util.Prioritized(parser.NewParagraphParser(), 1000),
	}, common...)
	ofHTML := append([]util.PrioritizedValue[parser.BlockParser]{
		util.Prioritized[parser.BlockParser](indentedParagraph{parser.NewParagraphParser()}, 1000),
	}, common...)

	p.blocks = parser.New(parser.WithDefaultParsers(false), parser.WithBlockParsers(ofFile...),
		parser.WithParagraphTransformers(util.Prioritized(links, 100)),
		parser.WithExtensions(extension.NewDefinitionListParser()))
	withLines := func(blocks []util.PrioritizedValue[parser.BlockParser], defs parser.ParagraphTransformer) parser.Parser {
		return parser.New(parser.WithDefaultParsers(false), parser.WithBlockParsers(blocks...),
			// The table parser is one of the paragraph transformers of an
			// extension, which has no other way to them than its options.
			parser.WithParagraphTransformers(
				util.Prioritized[parser.ParagraphTransformer](alertTransformer{p}, 50),
				util.Prioritized[parser.ParagraphTransformer](defs, 100),
				util.Prioritized(p.small(noTransform{}, p.tableTakesLong), 150)),
			parser.WithInlineParsers(
				util.Prioritized[parser.InlineParser](codeSpanParser{parser.NewCodeSpanParser(), p}, 100),
				util.Prioritized[parser.InlineParser](inlineMathParser{p}, 120),
				util.Prioritized[parser.InlineParser](wikiParser{}, 140),
				util.Prioritized[parser.InlineParser](noteRefParser{p}, 150),
				util.Prioritized(parser.NewLinkParser(), 200),
				util.Prioritized(parser.NewAutoLinkParser(), 300),
				util.Prioritized(parser.NewRawHTMLParser(), 400),
				util.Prioritized(parser.NewEmphasisParser(), 500),
			),
			parser.WithExtensions(extension.NewTableParser(), extension.NewStrikethroughParser(),
				extension.NewTaskListItemParser(), extension.NewLinkifyParser(), extension.NewDefinitionListParser()),
		)
	}
	p.whole = withLines(ofFile, knownLinks{links})
	p.inHTML = withLines(ofHTML, knownLinks{links})
	p.inTag = withLines(ofHTML[:1], noTransform{})
	return p
}

// forget drops what is known of the blocks parsed so far. Those of a part of
// the text can have others parsed in between, for what is in their tags.
func (p *parsers) forget() {
	p.alerts, p.ends, p.codes = map[ast.Node]Alert{}, map[ast.Node]int{}, map[ast.Node][]mdtext.Index{}
}

// parse reads src, which starts at base in the source, with one of the
// parsers. A fault in the library must not take the screen down with it.
func (p *parsers) parse(with parser.Parser, pc parser.Context, src string, base int) (root ast.Node, err error) {
	p.looked, p.endless = map[string]looked{}, map[string]looked{}
	p.base, p.deep, p.large, p.many, p.containers = base, nil, nil, -1, 0
	defer func() {
		if r := recover(); r != nil {
			root, err = nil, fmt.Errorf("%w: %v", errParser, r)
		}
	}()
	return with.Parse(util.StringToReadOnlyBytes(src), parser.WithContext(pc)), nil
}

// depthOf is how many containers n and those around it are.
func depthOf(n ast.Node) int {
	depth := 0
	for ; n != nil; n = n.Parent() {
		switch n.(type) {
		case *ast.ListItem, *ast.Blockquote, *extast.FootnoteDefinition, *extast.DefinitionDescription:
			depth++
		}
	}
	return depth
}

// shallow is a parser of a container that opens none deeper than maxDepth, nor
// more than maxContainers. What is over stays text, so the time and the memory
// a line takes have a bound. The place is noted, for the block to be shown as
// it is written.
func (p *parsers) shallow(b parser.BlockParser) parser.BlockParser {
	return shallowParser{b, p}
}

type shallowParser struct {
	parser.BlockParser
	p *parsers
}

func (s shallowParser) Open(parent ast.Node, r mdtext.Reader, pc parser.Context) (ast.Node, parser.State) {
	if s.p.many >= 0 {
		return nil, parser.NoChildren
	}
	line, at := r.Position()
	node, state := s.BlockParser.Open(parent, r, pc)
	if node == nil {
		return nil, state
	}
	_, isItem := node.(*ast.ListItem) // its list was looked at
	switch s.p.containers++; {
	case !isItem && depthOf(parent) >= maxDepth:
		s.p.deep = append(s.p.deep, at.Start)
	case !isItem && s.p.containers > maxContainers:
		s.p.many = at.Start
	default:
		return node, state
	}
	r.SetPosition(line, at)
	return nil, parser.NoChildren
}

// tooDeep takes the definitions that would be nested too deeply before their
// own parser, which has no limit, and makes paragraphs of them.
type tooDeep struct {
	parser.BlockParser
	p *parsers
}

func (tooDeep) Trigger() []byte { return []byte{':'} }

func (d tooDeep) Open(parent ast.Node, r mdtext.Reader, pc parser.Context) (ast.Node, parser.State) {
	if d.p.many < 0 && depthOf(parent) < maxDepth && d.p.containers < maxContainers {
		if _, ok := parent.(*extast.DefinitionList); !ok {
			d.p.containers++
		}
		return nil, parser.NoChildren
	}
	if d.p.many < 0 {
		_, at := r.Position()
		if d.p.containers >= maxContainers {
			d.p.many = at.Start
		} else {
			d.p.deep = append(d.p.deep, at.Start)
		}
	}
	return d.BlockParser.Open(parent, r, pc)
}

// afterTable has a line that would describe a term be a paragraph where the lines
// before it end in a table, as the library has it where all of them are one. It
// would else have the first of them be the term, and come after the table.
type afterTable struct{ parser.BlockParser }

func (afterTable) Trigger() []byte             { return []byte{':'} }
func (afterTable) CanInterruptParagraph() bool { return true }

func (a afterTable) Open(parent ast.Node, r mdtext.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, _ := r.PeekLine()
	at := pc.BlockOffset()
	n, ok := parent.LastChild().(*ast.Paragraph)
	// One that is indented, or has nothing after the colon, describes nothing and
	// goes on with the paragraph. To go through all of that for each of them would
	// take forever.
	if !ok || pc.BlockIndent() != 0 || at < 0 || at+1 >= len(line) || line[at+1] != ' ' && line[at+1] != '\t' || !endsInTable(n.Source(), r.Source()) {
		return nil, parser.NoChildren
	}
	return a.BlockParser.Open(parent, r, pc)
}

// endsInTable tells whether the last lines of a paragraph are a table, and the
// first ones are not. As the library has it, a table begins at the first line of
// dashes, below a line that has no more cells.
func endsInTable(lines []mdtext.Segment, src []byte) bool {
	for i := 1; i < len(lines); i++ {
		if n := dashes(lines[i].Bytes(src)); n > 0 {
			return i > 1 && cellsOf(lines[i-1].Bytes(src)) <= n
		}
	}
	return false
}

// dashes is how many columns a line has the table below it have, or 0.
func dashes(line []byte) int {
	n := 0
	line = bytes.TrimSuffix(bytes.TrimPrefix(bytes.TrimSpace(line), []byte("|")), []byte("|"))
	for col := range bytes.SplitSeq(line, []byte("|")) {
		col = bytes.TrimSuffix(bytes.TrimPrefix(bytes.TrimSpace(col), []byte(":")), []byte(":"))
		if len(col) == 0 || len(bytes.Trim(col, "-")) > 0 {
			return 0
		}
		n++
	}
	return n
}

// cellsOf is how many cells a line has. An empty one at its end is none.
func cellsOf(line []byte) int {
	line = bytes.TrimPrefix(bytes.TrimSpace(line), []byte("|"))
	line = bytes.TrimSuffix(line, []byte("|"))
	n, from := 0, 0
	for i, c := range line {
		if c == '|' && (i == 0 || line[i-1] != '\\') {
			n, from = n+1, i+1
		}
	}
	if from < len(line) {
		n++
	}
	return n
}

// indentedParagraph is a paragraph that can start with any indentation, where
// that makes no code. A line that no parser takes would end the whole text.
type indentedParagraph struct{ parser.BlockParser }

func (indentedParagraph) CanAcceptIndentedLine() bool { return true }

// small is a paragraph transformer that leaves out the paragraphs that would
// take it long. They stay text, and their place is noted.
func (p *parsers) small(t parser.ParagraphTransformer, takesLong func(lines []mdtext.Segment, src []byte) bool) parser.ParagraphTransformer {
	return &smallTransformer{t, takesLong, p}
}

type smallTransformer struct {
	parser.ParagraphTransformer
	takesLong func([]mdtext.Segment, []byte) bool
	p         *parsers
}

func (s *smallTransformer) Transform(n *ast.Paragraph, r mdtext.Reader, pc parser.Context) {
	lines := n.Source()
	if len(lines) == 0 {
		return
	}
	if s.takesLong(lines, r.Source()) {
		s.p.large = append(s.p.large, lines[0].Start)
		// Taken out of the reach of the transformers after this one.
		n.SetSource(lines[:1])
		return
	}
	s.ParagraphTransformer.Transform(n, r, pc)
}

// knownLinks reads link definitions, and keeps none: all are known from the
// first time through. One that is kept points into the text of its block, and
// would show something else in the blocks after it.
type knownLinks struct{ parser.ParagraphTransformer }

func (k knownLinks) Transform(n *ast.Paragraph, r mdtext.Reader, pc parser.Context) {
	k.ParagraphTransformer.Transform(n, r, keepsNone{pc})
}

type keepsNone struct{ parser.Context }

func (keepsNone) AddLinkDefinition(parser.LinkDefinition) {}

type noTransform struct{}

func (noTransform) Transform(*ast.Paragraph, mdtext.Reader, parser.Context) {}

// linkDefsTakeLong tells whether a paragraph can hold too many link
// definitions. For each one, all lines after it are copied.
func linkDefsTakeLong(lines []mdtext.Segment, src []byte) bool {
	return len(lines) > maxDefLines && bytes.HasPrefix(bytes.TrimLeft(lines[0].Bytes(src), " "), []byte("["))
}

// tableTakesLong tells whether a paragraph can be a table of too many cells.
// Every row is filled up to the number of columns, so a few bytes a row can
// make thousands of cells.
func (p *parsers) tableTakesLong(lines []mdtext.Segment, src []byte) bool {
	columns := 0
	for _, l := range lines[1:] {
		b := l.Bytes(src)
		if len(bytes.Trim(b, "|:- \t\r\n")) == 0 {
			columns = max(columns, bytes.Count(b, []byte("|"))+1)
		}
	}
	n := columns * len(lines)
	if n > maxCells || p.cells+n > maxAllCells {
		return true
	}
	p.cells += n
	return false
}

// alertTransformer takes the line like [!NOTE] from the start of a quote.
type alertTransformer struct{ p *parsers }

func (a alertTransformer) Transform(n *ast.Paragraph, r mdtext.Reader, _ parser.Context) {
	lines := n.Source()
	quote, ok := n.Parent().(*ast.Blockquote)
	if !ok || quote.FirstChild() != ast.Node(n) || len(lines) == 0 {
		return
	}
	word, ok := bytes.CutPrefix(bytes.TrimSpace(lines[0].Bytes(r.Source())), []byte("[!"))
	if !ok {
		return
	}
	alert, ok := map[string]Alert{"NOTE]": Note, "TIP]": Tip, "IMPORTANT]": Important, "WARNING]": Warning, "CAUTION]": Caution}[string(bytes.ToUpper(word))]
	if !ok {
		return
	}
	a.p.alerts[quote] = alert
	if len(lines) == 1 {
		quote.RemoveChild(n)
		return
	}
	n.SetSource(lines[1:])
}

// codeSpanParser notes where the code in the cells of tables is: the library
// puts another text in its place when it has a "|".
type codeSpanParser struct {
	parser.InlineParser
	p *parsers
}

func (c codeSpanParser) Parse(parent ast.Node, r mdtext.Reader, pc parser.Context) ast.Node {
	n := c.InlineParser.Parse(parent, r, pc)
	if code, ok := n.(*ast.CodeSpan); ok && parent.Kind() == extast.KindTableCell {
		c.p.codes[code] = code.Value.Indices()
	}
	return n
}

// pair is a tag and the one that closes it, by their first bytes.
type pair struct{ open, close int }

// closing is where the tag at a byte of the source is closed, or -1.
func (p *parsers) closing(at int) int {
	i := sort.Search(len(p.pairs), func(i int) bool { return p.pairs[i].open >= at })
	if i < len(p.pairs) && p.pairs[i].open == at {
		return p.pairs[i].close
	}
	return -1
}

// htmlTableParser reads a <table> as code, up to the line it ends on. The
// library would end it at the first blank line.
type htmlTableParser struct{ p *parsers }

func (htmlTableParser) Trigger() []byte { return []byte{'<'} }

func (h htmlTableParser) Open(_ ast.Node, r mdtext.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, seg := r.PeekLine()
	pos := pc.BlockOffset()
	if pos < 0 || len(line) < pos+6 || !bytes.EqualFold(line[pos:pos+6], []byte("<table")) {
		return nil, parser.NoChildren
	}
	end := h.p.closing(h.p.base + seg.Start - seg.Padding + pos)
	if end < 0 {
		return nil, parser.NoChildren
	}
	n := ast.NewCodeBlock(ast.CodeBlockKindFenced, mdtext.Lines{},
		ast.WithCodeBlockInfo(mdtext.NewSingleLineValueFromString("html", mdtext.IdentityDecoder)))
	h.p.ends[n] = end - h.p.base
	n.Value.AppendSegment(seg)
	r.AdvanceToEOL()
	return n, parser.NoChildren
}

func (h htmlTableParser) Continue(n ast.Node, r mdtext.Reader, _ parser.Context) parser.State {
	code, ok := n.(*ast.CodeBlock)
	if segs := code.Value.Segments(); !ok || segs[len(segs)-1].Stop > h.p.ends[n] {
		return parser.Close
	}
	_, seg := r.PeekLine()
	code.Value.AppendSegment(seg)
	r.AdvanceToEOL()
	return parser.Continue | parser.NoChildren
}

func (htmlTableParser) Close(ast.Node, mdtext.Reader, parser.Context) {}
func (htmlTableParser) CanInterruptParagraph() bool                   { return true }
func (htmlTableParser) CanAcceptIndentedLine() bool                   { return false }

// footnoteParser reads the definition of a footnote: its label, and blocks
// indented by four. The library has one that lets footnotes be in each other
// without end, and that cannot be had alone to be held to a depth.
type footnoteParser struct{ p *parsers }

func (footnoteParser) Trigger() []byte { return []byte{'['} }

func (f footnoteParser) Open(_ ast.Node, r mdtext.Reader, _ parser.Context) (ast.Node, parser.State) {
	line, at := r.PeekLine()
	start := len(line) - len(bytes.TrimLeft(line, " "))
	label, end := noteLabel(line[start:])
	end += start
	if label == "" || end >= len(line) || line[end] != ':' {
		return nil, parser.NoChildren
	}
	open := at.Start - at.Padding + start + 2
	n := extast.NewFootnoteDefinition(mdtext.NewSingleLineValueFromIndex(
		mdtext.NewIndex(open, open+len(label)), r.Decoder()))
	f.p.notes[label] = true
	if util.IsBlank(line[end+1:]) {
		r.AdvanceToEOL()
		return n, parser.NoChildren
	}
	r.Advance(end + 1)
	return n, parser.HasChildren
}

func (footnoteParser) Continue(_ ast.Node, r mdtext.Reader, _ parser.Context) parser.State {
	line, _ := r.PeekLine()
	if util.IsBlank(line) {
		return parser.Continue | parser.HasChildren
	}
	at, padding := util.IndentPosition(line, r.LineOffset(), 4)
	if at < 0 {
		return parser.Close
	}
	r.AdvanceAndSetPadding(at, padding)
	return parser.Continue | parser.HasChildren
}

func (footnoteParser) Close(ast.Node, mdtext.Reader, parser.Context) {}
func (footnoteParser) CanInterruptParagraph() bool                   { return true }
func (footnoteParser) CanAcceptIndentedLine() bool                   { return false }

// noteRefParser reads [^label] in a line, when there is a footnote so
// called. Else it is text.
type noteRefParser struct{ p *parsers }

func (noteRefParser) Trigger() []byte { return []byte{'['} }

func (f noteRefParser) Parse(_ ast.Node, r mdtext.Reader, _ parser.Context) ast.Node {
	line, at := r.PeekLine()
	label, end := noteLabel(line)
	if !f.p.notes[label] {
		return nil
	}
	r.Advance(end)
	return extast.NewFootnoteReference(mdtext.NewSingleLineValueFromIndex(
		mdtext.NewIndex(at.Start+2, at.Start+2+len(label)), r.Decoder()))
}

// noteLabel is the label of the [^label] that line starts with, and where
// what follows it starts. It is empty when there is none.
func noteLabel(line []byte) (label string, end int) {
	if !bytes.HasPrefix(line, []byte("[^")) {
		return "", 0
	}
	// Looking no further keeps a line of nothing but openings quick.
	const maxLabel = 200
	n := bytes.IndexAny(line[2:min(len(line), maxLabel)], "[] \t\n")
	if n < 1 || line[2+n] != ']' {
		return "", 0
	}
	return string(line[2 : 2+n]), 3 + n
}
