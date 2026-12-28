package doc

import (
	"bytes"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	mdtext "github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

// maxInline is how far the end of what opens in a line is looked for. A text
// of nothing but openings would else be gone through once for each.
const maxInline = 1000

// mathParser reads a formula that stands by itself: from $$ or \[ at the start
// of a line to the end of the line that closes it. A blank line ends a
// paragraph, and there is no formula across one.
type mathParser struct{ p *parsers }

func (mathParser) Trigger() []byte { return []byte{'$', '\\'} }

// fences are what a formula by itself is written between.
func fences(line []byte) (open, end []byte) {
	switch {
	case bytes.HasPrefix(line, []byte("$$")):
		return []byte("$$"), []byte("$$")
	case bytes.HasPrefix(line, []byte(`\[`)):
		return []byte(`\[`), []byte(`\]`)
	}
	return nil, nil
}

func (m mathParser) Open(_ ast.Node, r mdtext.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, seg := r.PeekLine()
	pos := pc.BlockOffset()
	if pos < 0 || pos >= len(line) {
		return nil, parser.NoChildren
	}
	open, end := fences(line[pos:])
	if open == nil {
		return nil, parser.NoChildren
	}
	rest := bytes.TrimRight(line[pos+len(open):], " \t\r\n")
	at := seg.Start - seg.Padding + pos + len(open) // where rest starts
	n := ast.NewCodeBlock(ast.CodeBlockKindFenced, mdtext.Lines{},
		ast.WithCodeBlockInfo(mdtext.NewSingleLineValueFromString("math", mdtext.IdentityDecoder)))
	stop := 0 // where it is closed
	if i := bytes.Index(rest, end); i >= 0 {
		if i+len(end) != len(rest) || len(bytes.TrimSpace(rest[:i])) == 0 {
			return nil, parser.NoChildren
		}
		stop = at + i
	} else if stop = m.p.closes(r.Source(), seg.Stop, end); stop < 0 {
		return nil, parser.NoChildren
	}
	m.p.ends[n] = stop
	m.add(n, mdtext.NewSegment(at, seg.Stop), r.Source(), stop)
	r.AdvanceToEOL()
	return n, parser.NoChildren
}

// looked is what a search for the end of a formula found. One that starts
// further down, but not after what ended it, finds the same.
type looked struct{ from, to, stop int }

func (p *parsers) closes(src []byte, at int, end []byte) int {
	if l, ok := p.looked[string(end)]; ok && l.from <= at && at <= l.to {
		return l.stop
	}
	stop, to := closes(src, at, end)
	p.looked[string(end)] = looked{at, to, stop}
	return stop
}

// closes is where the first end after byte at is, when nothing follows it on
// its line and no blank line is before it, or -1. to is the start of the line
// that told.
func closes(src []byte, at int, end []byte) (stop, to int) {
	for at < len(src) {
		line := src[at:]
		if n := bytes.IndexByte(line, '\n'); n >= 0 {
			line = line[:n]
		}
		if len(bytes.Trim(line, " \t\r>")) == 0 {
			return -1, at
		}
		if i := bytes.Index(line, end); i >= 0 {
			if len(bytes.TrimSpace(line[i+len(end):])) > 0 {
				return -1, at
			}
			return at + i, at
		}
		at += len(line) + 1
	}
	return -1, at
}

// add adds a line to the formula, up to where it is closed.
func (mathParser) add(n *ast.CodeBlock, seg mdtext.Segment, src []byte, stop int) {
	if stop < seg.Stop {
		seg = seg.WithStop(max(stop, seg.Start))
	}
	if !seg.IsBlank(src) {
		seg.ForceNewline = true
		n.Value.AppendSegment(seg)
	}
}

func (m mathParser) Continue(n ast.Node, r mdtext.Reader, _ parser.Context) parser.State {
	code, ok := n.(*ast.CodeBlock)
	_, seg := r.PeekLine()
	// A line of the source can be before the end and be of no part of the
	// container the formula is in, but not one after it.
	if !ok || seg.Start > m.p.ends[n] || m.p.closed(n, seg.Start) {
		return parser.Close
	}
	m.add(code, seg, r.Source(), m.p.ends[n])
	r.AdvanceToEOL()
	return parser.Continue | parser.NoChildren
}

func (mathParser) Close(ast.Node, mdtext.Reader, parser.Context) {}
func (mathParser) CanInterruptParagraph() bool                   { return true }
func (mathParser) CanAcceptIndentedLine() bool                   { return false }

// closed reports whether the end of n is before byte at.
func (p *parsers) closed(n ast.Node, at int) bool { return p.ends[n] < at }

// mathNode is a formula in a line.
type mathNode struct {
	ast.BaseInline
	parts   []mdtext.Index // one for each line it is on
	display bool
}

var kindMath = ast.NewNodeKind("Math")

func (*mathNode) Kind() ast.NodeKind          { return kindMath }
func (n *mathNode) Dump([]byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

// inlineMathParser reads $x$, $`x`$, $$x$$, \(x\) and \[x\] in a line. For a
// single $ what is around it counts, since it is a sign for money too.
type inlineMathParser struct{ p *parsers }

func (inlineMathParser) Trigger() []byte { return []byte{'$', '\\'} }

func (m inlineMathParser) Parse(_ ast.Node, r mdtext.Reader, _ parser.Context) ast.Node {
	line, _ := r.PeekLine()
	var open, end string
	for _, f := range [][2]string{{"$$", "$$"}, {"$`", "`$"}, {"$", "$"}, {`\(`, `\)`}, {`\[`, `\]`}} {
		if bytes.HasPrefix(line, []byte(f[0])) {
			open, end = f[0], f[1]
			break
		}
	}
	if open == "" {
		return nil
	}
	if open == "$" && (len(line) < 2 || isSpace(line[1]) || isWord(r.PrecedingCharacter())) {
		return nil
	}
	r.Advance(len(open))
	n := &mathNode{display: open == "$$" || open == `\[`}
	n.Init(n)
	for looked := 0; looked < maxInline; {
		line, seg := r.PeekLine()
		if line == nil {
			return nil
		}
		if i := m.p.endsMath(line, seg, end); i >= 0 {
			n.parts = append(n.parts, mdtext.NewIndex(seg.Start, max(seg.Start, seg.Start-seg.Padding+i)))
			r.Advance(i + len(end))
			for _, p := range n.parts {
				if len(bytes.TrimSpace(r.Source()[p.Start:max(p.Start, p.Stop)])) > 0 {
					return n
				}
			}
			return nil
		}
		if end == "$" && hasDollar(line) {
			return nil // a sign for money, or the start of another
		}
		n.parts = append(n.parts, mdtext.NewIndex(seg.Start, seg.Stop))
		looked += len(line)
		r.AdvanceLine()
	}
	return nil
}

// endsMath looks through a line without an end only once, and not for each of the
// formulas that open in it.
func (p *parsers) endsMath(line []byte, seg mdtext.Segment, end string) int {
	if end == "$" { // the next dollar tells, whatever comes after it
		return endsMath(line, end)
	}
	if l, ok := p.endless[end]; ok && l.from <= seg.Start && seg.Stop == l.to {
		return -1
	}
	i := endsMath(line, end)
	if i < 0 {
		p.endless[end] = looked{from: seg.Start, to: seg.Stop}
	}
	return i
}

// endsMath is where a formula ends in line, or -1. The next dollar ends one or
// there is none: "$5 and $10" has no formula, whatever comes after it.
func endsMath(line []byte, end string) int {
	for i := 0; i+len(end) <= len(line); i++ {
		if string(line[i:i+len(end)]) == end {
			if end != "$" {
				return i
			}
			next, _ := utf8.DecodeRune(line[i+1:])
			if i > 0 && !isSpace(line[i-1]) && !isWord(next) && next != '$' {
				return i
			}
			return -1
		}
		if line[i] == '\\' {
			i++ // what follows is a part of the formula
		}
	}
	return -1
}

// hasDollar reports whether a line has a dollar that no backslash is before.
func hasDollar(line []byte) bool {
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '$':
			return true
		case '\\':
			i++
		}
	}
	return false
}

// isWord reports whether a dollar next to r is a part of a word or a sum.
// Scripts without spaces have formulas right next to their words.
func isWord(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r)) && !unspaced(r)
}

// wikiNode is a link to a page by its name.
type wikiNode struct {
	ast.BaseInline
	dest  string
	label mdtext.Index
}

var kindWiki = ast.NewNodeKind("WikiLink")

func (*wikiNode) Kind() ast.NodeKind          { return kindWiki }
func (n *wikiNode) Dump([]byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

// wikiParser reads [[name]] and [[name|label]]. In a table the "|" has a
// backslash before it.
type wikiParser struct{}

func (wikiParser) Trigger() []byte { return []byte{'['} }

func (wikiParser) Parse(_ ast.Node, r mdtext.Reader, _ parser.Context) ast.Node {
	line, seg := r.PeekLine()
	if !bytes.HasPrefix(line, []byte("[[")) {
		return nil
	}
	in := line[2:min(len(line), maxInline)]
	n := bytes.IndexAny(in, "[]\n")
	if n < 1 || !bytes.HasPrefix(in[n:], []byte("]]")) {
		return nil
	}
	in = in[:n]
	dest, from := in, 0
	if i := bytes.IndexByte(in, '|'); i >= 0 {
		dest, from = bytes.TrimSuffix(in[:i], []byte(`\`)), i+1
	}
	label := in[from:]
	from += util.TrimLeftSpaceLength(label)
	label = bytes.TrimSpace(label)
	dest = bytes.TrimSpace(dest)
	if len(dest) == 0 || len(label) == 0 {
		return nil
	}
	at := seg.Start - seg.Padding + 2 + from
	w := &wikiNode{dest: string(dest), label: mdtext.NewIndex(at, at+len(label))}
	w.Init(w)
	r.Advance(2 + n + 2)
	return w
}
