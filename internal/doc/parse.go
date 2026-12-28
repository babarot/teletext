package doc

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/util"

	"github.com/babarot/teletext/internal/text"
)

// Parse makes a tree of a Markdown text. It fails only when ctx ends, which it
// looks at between two parts of the text. A text made to be hard can take it
// seconds, so call it where nothing waits for it.
func Parse(ctx context.Context, src string) (*Doc, error) { return parse(ctx, src, time.Now) }

func parse(ctx context.Context, src string, now func() time.Time) (*Doc, error) {
	deadline := now().Add(maxTime)
	src = strings.ReplaceAll(strings.TrimPrefix(src, "\ufeff"), "\r\n", "\n")
	return build(ctx, src, func(int) bool { return now().After(deadline) })
}

// Seed is all that a document is made of, and takes no more memory than its
// source.
type Seed struct {
	Source string
	// Slow is the first part that there was no time for, from 1, or 0.
	Slow int
}

// Seed is what the same document can be made of once more.
func (d *Doc) Seed() Seed { return Seed{d.src, d.slow} }

// Parse makes the document that the seed is of, with the same blocks and keys. To
// parse its source could find less time, or end lines in another way. It fails only
// when ctx ends.
func (s Seed) Parse(ctx context.Context) (*Doc, error) {
	return build(ctx, s.Source, func(part int) bool { return part == s.Slow })
}

// build makes a document of a source. late tells before each part of it, from 1,
// whether there is no time for that.
func build(ctx context.Context, src string, late func(part int) bool) (*Doc, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d := &Doc{src: src, starts: lineStarts(src)}
	b := &builder{p: newParsers(), doc: d, scope: &scope{}, defs: map[string]parser.LinkDefinition{}}
	if len(src) > maxBytes || len(d.starts) > maxLines {
		d.Why = whyLargeFile
		b.source(0, len(src), d.Why)
		b.finish()
		return d, nil
	}

	at := b.front()
	b.p.pairs = pairs(src)
	pc := parser.NewContext()
	root, err := b.p.parse(b.p.blocks, pc, src[at:], at)
	if err != nil {
		d.Why = whyFailed
		b.source(at, len(src), d.Why)
		b.finish()
		return d, nil
	}
	chunks := b.chunks(root, at)
	for _, def := range pc.LinkDefinitions() {
		// The parser copies the address into every link that uses it. It gets
		// a number to copy instead.
		b.defs[util.ToLinkReference(def.Label())] = parser.NewLinkDefinition(def.Label(), []byte(strconv.Itoa(len(b.urls))), nil)
		b.urls = append(b.urls, string(def.Destination()))
	}
	for i, c := range chunks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		why := whySlow
		if late(i + 1) {
			d.slow = i + 1
		} else {
			why = b.chunk(c)
		}
		if why.String() != "" {
			b.closeAll(0, b.start(c.first))
			b.source(b.start(chunks[i].first), len(src), why)
			break
		}
	}
	b.closeAll(0, len(src))
	b.finish()
	return d, nil
}

// lineStarts are the offsets the lines of src start at.
func lineStarts(src string) []int32 {
	if src == "" {
		return nil
	}
	out := make([]int32, 1, strings.Count(src, "\n")+1)
	for i := range len(src) - 1 {
		if src[i] == '\n' {
			out = append(out, int32(i+1))
		}
	}
	return out
}

// start is the offset that a line starts at.
func (b *builder) start(line int) int {
	if line > len(b.doc.starts) {
		return len(b.doc.src)
	}
	return int(b.doc.starts[line-1])
}

// front adds the settings at the top, and is where what follows them starts.
func (b *builder) front() int {
	lang, end := frontMatter(b.doc.src)
	if end == 0 {
		return 0
	}
	from, to := b.start(2), max(b.start(end)-1, b.start(2))
	b.attach(&Block{Kind: Front, Lang: lang, From: 0, To: len(strings.TrimRight(b.doc.src[:b.start(end+1)], " \t\n")),
		Text: b.doc.src[from:to], runs: []run{{0, int32(from), int32(to - from)}}})
	return b.start(end + 1)
}

// frontMatter is the language and the last line of the settings that some
// tools keep at the top of a file, and 0 when there are none. What starts with
// a rule and has another one further down has none, so the first line in it
// has to look like a setting.
func frontMatter(src string) (lang string, end int) {
	first, rest, _ := strings.Cut(src, "\n")
	first = strings.TrimRight(first, " \t")
	var assign string
	switch first {
	case "---":
		lang, assign = "yaml", ":"
	case "+++":
		lang, assign = "toml", "="
	default:
		return "", 0
	}
	n, setting := 1, false
	for line := range strings.Lines(rest) {
		n++
		line = strings.TrimRight(line, " \t\n")
		if line == first || lang == "yaml" && line == "..." {
			if setting {
				return lang, n
			}
			return "", 0
		}
		if !setting && line != "" && !strings.HasPrefix(line, "#") {
			name, _, ok := strings.Cut(line, assign)
			table := lang == "toml" && strings.HasPrefix(line, "[")
			if name = strings.TrimSpace(name); !table && (!ok || name == "" || strings.ContainsAny(name, " \t")) {
				return "", 0
			}
			setting = true
		}
	}
	return "", 0
}

// chunk is a part of the source that is parsed by itself: a block at the top
// level, or an item of a list there.
type chunk struct {
	first, last int       // lines
	list        *listInfo // it is an item of
	number      int       // of the item
	why         text.Line // it is not to be read
	rest        bool      // nor anything after it
}

// listInfo is what there is to know of a list. The tree of the parser it is
// from is as large as the text, and is not kept.
type listInfo struct {
	ordered, tight bool
	marker         byte
}

func infoOf(n *ast.List) *listInfo { return &listInfo{n.IsOrdered(), n.IsTight, n.Marker} }

func (l *listInfo) block() *Block {
	return &Block{Kind: List, Ordered: l.ordered, Tight: l.tight, Marker: l.marker}
}

// chunks are the parts of the source that was parsed as root and starts at
// offset base.
func (b *builder) chunks(root ast.Node, base int) []chunk {
	var out []chunk
	add := func(n ast.Node, list *listInfo, number int) {
		// What starts on the line the part before it does belongs to it.
		if line := b.doc.Line(base + startOf(n)); len(out) == 0 || line > out[len(out)-1].first {
			out = append(out, chunk{first: line, list: list, number: number})
		}
	}
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		if list, ok := n.(*ast.List); ok {
			number, info := list.Start, infoOf(list)
			for item := list.FirstChild(); item != nil; item = item.NextSibling() {
				add(item, info, number)
				number++
			}
			continue
		}
		if !b.goesOn(n, base) {
			add(n, nil, 0)
		}
	}
	for i := range out {
		out[i].last = len(b.doc.starts)
		if i+1 < len(out) {
			out[i].last = out[i+1].first - 1
		}
		if from, to := b.bytes(out[i]); to-from > maxBlock {
			out[i].why = whyLarge
		}
	}
	mark := func(at int, why text.Line, rest bool) {
		line := b.doc.Line(base + at)
		if i := sort.Search(len(out), func(i int) bool { return out[i].first > line }) - 1; i >= 0 && (rest || out[i].why.String() == "") {
			out[i].why, out[i].rest = why, rest
		}
	}
	for _, at := range b.p.large {
		mark(at, whyLarge, false)
	}
	for _, at := range b.p.deep {
		mark(at, whyDeep, false)
	}
	if b.p.many >= 0 {
		mark(b.p.many, whyMany, true)
	}
	return out
}

// bytes is where the text of a chunk starts and ends, without the blank lines
// after it.
func (b *builder) bytes(c chunk) (from, to int) {
	from = b.start(c.first)
	return from, from + len(strings.TrimRight(b.doc.src[from:b.start(c.last+1)], " \t\r\n"))
}

// goesOn reports whether a block of the parser is of one paragraph with the
// link definitions before it. base is where the text starts that was parsed.
func (b *builder) goesOn(n ast.Node, base int) bool {
	if _, ok := n.PreviousSibling().(*ast.LinkReferenceDefinition); !ok {
		return false
	}
	switch n := n.(type) {
	case *ast.LinkReferenceDefinition, *ast.Paragraph, *extast.Table, *extast.DefinitionList:
	case *ast.Heading:
		if n.HeadingKind != ast.HeadingKindSetext {
			return false
		}
	default:
		return false
	}
	line := b.doc.Line(base + startOf(n))
	return line > 1 && strings.Trim(b.doc.src[b.start(line-1):b.start(line)], " \t\r\n\v\f") != ""
}

// startOf is where a block of the parser starts.
func startOf(n ast.Node) int {
	switch n := n.(type) {
	case *extast.DefinitionList:
		if first := n.FirstChild(); first != nil {
			return startOf(first)
		}
	case *ast.Paragraph:
		// That of a paragraph is still where the link definitions above it
		// were.
		if lines := n.Source(); len(lines) > 0 {
			return lines[0].Start
		}
	case *extast.DefinitionTerm:
		if lines := n.Source(); len(lines) > 0 {
			return lines[0].Start
		}
	}
	return max(n.Pos(), 0)
}

// inOrder puts a heading before the table that follows its text. The parser
// has it after the table when the line under the table underlines it.
func inOrder(parent ast.Node) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		if t := n.PreviousSibling(); t != nil && t.Kind() == extast.KindTable && n.Kind() == ast.KindHeading && n.Pos() < t.Pos() {
			parent.InsertBefore(t, n)
			n = t
		}
		if _, ok := n.(ast.BlockNode); ok {
			inOrder(n)
		}
	}
}

// context is what the parser keeps while it reads src. Some of it is places in
// the text, so every chunk has its own. It knows only the definitions that a
// link in src can use, since each chunk would take the time for all of them.
func (b *builder) context(src string) parser.Context {
	pc := parser.NewContext()
	if len(b.defs) == 0 {
		return pc
	}
	open := -1
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '\\':
			if i+1 < len(src) && util.IsPunct(src[i+1]) {
				i++
			}
		case '[':
			open = i + 1
		case ']':
			if open >= 0 {
				if def, ok := b.defs[util.ToLinkReference([]byte(unquoted(src[open:i])))]; ok {
					pc.AddLinkDefinition(def)
				}
			}
			open = -1
		}
	}
	return pc
}

// unquoted is a label without the marks of a quote before its lines.
func unquoted(label string) string {
	if !strings.Contains(label, "\n") {
		return label
	}
	lines := strings.Split(label, "\n")
	for i := range lines[1:] {
		lines[i+1] = strings.TrimLeft(lines[i+1], " \t>")
	}
	return strings.Join(lines, "\n")
}
