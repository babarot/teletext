package layout

import (
	"sort"
	"strings"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/text"
)

// shown is a picture in the text of a block, and what was told of it.
type shown struct {
	span  int32 // -1 for the block itself
	drawn Drawn
}

// flow adds the pieces of a part of the text of a block, for rows of at most
// room cells. pics are the pictures in the block, in order; one that is not there
// is asked for and added when ask is set, and else shown by its text. In a
// table, large pictures are.
func (l *Layout) flow(out []piece, x *box, from, to, room int, look piece, pics *[]shown, ask bool) []piece {
	b := x.b
	spans := b.Spans
	i := sort.Search(len(spans), func(i int) bool { return int(spans[i].To) > from })
	add := func(from, to int, p piece) {
		if from < to {
			p.s, p.off, p.n = b.Text[from:to], int32(from), int32(to-from)
			out = append(out, p)
		}
	}
	extra := func(s string, p piece, g glued) {
		p.s, p.off, p.n, p.glued = s, -1, 0, g
		out = append(out, p)
	}
	raised, converted := -1, false // where the <sub> or <sup> ends that it is in
	at := from
	for ; i < len(spans) && int(spans[i].From) < to; i++ {
		sp := &spans[i]
		add(at, int(sp.From), look)
		start, end := max(int(sp.From), at), min(int(sp.To), to)
		at = end
		p := look
		p.style |= sp.Style
		p.link = sp.Link
		switch {
		case sp.Image >= 0 && sp.Style&doc.Alt != 0:
			d := l.pictureIn(pics, x, i, ask)
			if !l.inText(&out, p, d, start, end, room, x, i) {
				add(start, end, p)
			}
		case sp.Style&doc.Math != 0:
			l.math(&out, p, x, i, start, end, room, pics, ask, add)
		case sp.Style&doc.NoteRef != 0:
			p.s, p.off, p.n, p.whole = b.Text[start:end], int32(start), int32(end-start), true
			if n, ok := l.notes[l.doc.Links[sp.Link].Note]; ok {
				p.s = noteMark(n)
			}
			out = append(out, p)
		case sp.Style&(doc.Sub|doc.Sup) != 0:
			which := sp.Style & (doc.Sub | doc.Sup)
			if start >= raised {
				raised = end
				for j := i + 1; j < len(spans) && int(spans[j].From) == raised && spans[j].Style&(doc.Sub|doc.Sup) == which && raised < to; j++ {
					raised = min(int(spans[j].To), to)
				}
				if converted = small(b.Text[start:raised], which) != nil; !converted {
					extra(sign(which), p, toNext)
				}
			}
			if converted {
				at := start
				for _, s := range small(b.Text[start:end], which) {
					n := len(s.of)
					q := p
					q.s, q.off, q.n, q.whole = s.is, int32(at), int32(n), true
					out = append(out, q)
					at += n
				}
			} else {
				add(start, end, p)
				if end == raised {
					extra(")", p, toLast)
				}
			}
		case sp.Style&doc.Kbd != 0:
			key := func(j int) bool { return j >= 0 && j < len(spans) && spans[j].Style&doc.Kbd != 0 }
			if !key(i-1) || spans[i-1].To != sp.From || start == from {
				extra(" ", p, toNext)
			}
			add(start, end, p)
			if !key(i+1) || spans[i+1].From != sp.To || end == to {
				extra(" ", p, toLast)
			}
		default:
			add(start, end, p)
		}
		if sp.Link >= 0 && l.o.URLs {
			if link := &l.doc.Links[sp.Link]; int(link.To) == end && !tells(b.Text[link.From:link.To], link) {
				p = look
				p.role, p.link = URL, sp.Link
				extra(" ("+link.Dest+")", p, loose)
			}
		}
	}
	add(at, to, look)
	return out
}

// tells reports whether the text of a link says where it goes.
func tells(s string, l *doc.Link) bool {
	return l.Note != "" || l.Dest == "" || l.Dest == s || l.Dest == "mailto:"+s || l.Dest == "http://"+s
}

// pictureIn is what there is of the picture that a span of the text stands for.
func (l *Layout) pictureIn(pics *[]shown, x *box, span int, ask bool) Drawn {
	i := sort.Search(len(*pics), func(i int) bool { return int((*pics)[i].span) >= span })
	if i < len(*pics) && int((*pics)[i].span) == span {
		return (*pics)[i].drawn
	}
	if !ask {
		return Drawn{}
	}
	d := l.ask(x, span)
	*pics = append(*pics, shown{int32(span), d})
	return d
}

// inText reports whether a picture can be in a line of the text of x.
func (d Drawn) inText(x *box, room int) bool {
	return d.Stage == Ready && (d.Rows <= 1 && d.Cols <= room || d.Rows > 1 && x.b.Kind != doc.Table)
}

// inText adds a picture to a line of text, if it can be there.
func (l *Layout) inText(out *[]piece, p piece, d Drawn, from, to, room int, x *box, span int) bool {
	if !d.inText(x, room) {
		return false
	}
	p.off, p.n, p.whole = int32(from), int32(to-from), true
	p.pic = &Pic{Ref: Ref{x.b, span}, Cols: min(d.Cols, room), Rows: d.Rows}
	*out = append(*out, p)
	return true
}

// math adds a formula to a line of text.
func (l *Layout) math(out *[]piece, p piece, x *box, span, from, to, room int, pics *[]shown, ask bool, add func(int, int, piece)) {
	form, s := AsSource, ""
	if l.o.Formula != nil {
		s, form = l.o.Formula(x.b.Text[from:to])
	}
	switch {
	case form == AsText && s != "":
		p.s, p.off, p.n, p.whole = s, int32(from), int32(to-from), true
		*out = append(*out, p)
		return
	case form == AsPicture && l.inText(out, p, l.pictureIn(pics, x, span, ask), from, to, room, x, span):
		return
	}
	p.style |= doc.CodeSpan
	add(from, to, p)
}

type smallRune struct{ of, is string }

const (
	normal = "0123456789+-=()abcdefghijklmnoprstuvwxyz"
	above  = "⁰¹²³⁴⁵⁶⁷⁸⁹⁺⁻⁼⁽⁾ᵃᵇᶜᵈᵉᶠᵍʰⁱʲᵏˡᵐⁿᵒᵖʳˢᵗᵘᵛʷˣʸᶻ"
	// The letters that have one below the line are these.
	normalBelow = "0123456789+-=()aehijklmnoprstuvx"
	below       = "₀₁₂₃₄₅₆₇₈₉₊₋₌₍₎ₐₑₕᵢⱼₖₗₘₙₒₚᵣₛₜᵤᵥₓ"
)

// small is s in the small characters above or below the line, or nil when one
// of it has none.
func small(s string, which doc.Style) []smallRune {
	from, to := normalBelow, []rune(below)
	if which&doc.Sup != 0 {
		from, to = normal, []rune(above)
	}
	var out []smallRune
	for i := range len(s) {
		at := strings.IndexByte(from, s[i])
		if at < 0 {
			return nil
		}
		out = append(out, smallRune{s[i : i+1], string(to[at])})
	}
	return out
}

// inSmall is s in small characters, all of which there have to be.
func inSmall(s string, which doc.Style) string {
	var b strings.Builder
	for _, r := range small(s, which) {
		b.WriteString(r.is)
	}
	return b.String()
}

// textBody is text that is broken into rows.
type textBody struct {
	rows []row
	// tall has the rows before each picture that has rows of its own, where
	// there are any.
	tall []tall
	n    int
	pics []shown
	// says is drawn in place of the text of the block.
	says []piece
	// under is how long the rule below a heading is.
	under int32
}

type tall struct{ at, before int32 }

func (t *textBody) height() int {
	if t.under > 0 {
		return t.n + 1
	}
	return t.n
}

// at is the entry that row n is of, and which of its rows it is.
func (t *textBody) at(n int) (int, int) {
	i := sort.Search(len(t.tall), func(i int) bool { return int(t.tall[i].before) > n }) - 1
	if i < 0 {
		return n, 0
	}
	h := t.tall[i]
	if in := n - int(h.before); in < int(t.rows[h.at].tall) {
		return int(h.at), in
	} else {
		return int(h.at) + 1 + in - int(t.rows[h.at].tall), 0
	}
}

func (t *textBody) find(off int) int {
	i := entryOf(t.rows, off)
	j := sort.Search(len(t.tall), func(j int) bool { return int(t.tall[j].at) >= i }) - 1
	if j < 0 {
		return i
	}
	h := t.tall[j]
	return int(h.before) + int(t.rows[h.at].tall) + i - int(h.at) - 1
}

// entryOf is the row that a byte of the text is on.
func entryOf(rows []row, off int) int {
	i := max(sort.Search(len(rows), func(i int) bool { return int(rows[i].off) > off })-1, 0)
	for i > 0 && off < int(rows[i].off)+int(rows[i].inside) {
		i--
	}
	return i
}

// look is how the text of a block looks.
func (l *Layout) look(x *box) piece {
	p := piece{link: -1}
	switch x.b.Kind {
	case doc.Heading:
		p.role, p.style = Heading, doc.Bold
		if x.b.Level == 1 {
			p.role = Title
		}
	case doc.Term, doc.Details:
		p.style = doc.Bold
	default:
		for up := x.b.Parent; up != nil; up = up.Parent {
			if up.Kind == doc.Quote {
				if up.Alert == doc.NoAlert {
					p.role = Muted
				}
				break
			}
		}
	}
	return p
}

// band is how many cells are kept free on each side of the text of a block.
func (l *Layout) band(x *box) int {
	if x.b.Kind == doc.Heading && l.o.Headings == Banded && x.width >= 3 {
		return 1
	}
	return 0
}

// pieces are those of the text of a block.
func (l *Layout) pieces(out []piece, x *box, t *textBody, ask bool) []piece {
	if t.says != nil {
		return append(out, t.says...)
	}
	look := l.look(x)
	if x.b.Kind == doc.Heading && l.o.Headings == Hashed {
		out = append(out, piece{s: strings.Repeat("#", x.b.Level) + " ", off: -1, role: Muted, link: -1})
	}
	return l.flow(out, x, 0, len(x.b.Text), int(x.width)-2*l.band(x), look, &t.pics, ask)
}

// text breaks the text of a block into rows. says is what to draw instead.
// was is the body it had before.
func (l *Layout) text(x *box, says []piece, was *textBody) *textBody {
	t := &textBody{says: says}
	if was != nil {
		t.pics = was.pics
	}
	width := int(x.width) - 2*l.band(x)
	l.scratch = l.pieces(l.scratch[:0], x, t, was == nil)
	l.rows = wrap(l.rows[:0], l.scratch, 0, width, l.o.Pen)
	t.rows = append([]row(nil), l.rows...)
	for i, r := range t.rows {
		if r.tall > 0 {
			t.tall = append(t.tall, tall{int32(i), int32(t.n)})
			t.n += int(r.tall)
		} else {
			t.n++
		}
	}
	if x.b.Kind == doc.Heading && says == nil && x.b.Level <= 2 {
		switch {
		case l.o.HeadingRules && l.o.Headings == Underlined:
			t.under = x.width
		case l.o.Headings == Underlined:
			for _, r := range t.rows {
				var ln line
				ln.write(l.scratch, r, width, l.o.Pen)
				t.under = max(t.under, int32(ln.cells))
			}
		}
	}
	return t
}

func (t *textBody) row(p *pass, x *box, n int) Row {
	width, side := int(x.width), p.band(x)
	var l line
	if n == t.n { // the rule below a heading
		sign, role := text.Const("─"), Line
		if x.b.Level == 1 && !p.o.HeadingRules {
			sign, role = text.Const("━"), Title
		}
		l.align(x, width-int(t.under))
		l.mark(sign.Repeat(int(t.under)), role, int(t.under))
		return Row{Segs: l.segs, Off: -1}
	}
	key := flowKey{b: x.b, part: -1 - boolInt(t.says != nil)}
	pieces, ok := p.flows[key]
	if !ok {
		pieces = p.pieces(nil, x, t, false)
		p.flows[key] = pieces
	}
	i, in := t.at(n)
	r := t.rows[i]
	l.write(pieces, r, width-2*side, p.o.Pen)
	for j := range l.segs {
		if pic := l.segs[j].Pic; pic != nil {
			pic.Row = in
		}
	}
	free := width - 2*side - l.cells
	if side > 0 {
		in := l
		l = line{}
		l.blank(side)
		l.align(x, free)
		l.segs, l.cells = append(l.segs, in.segs...), l.cells+in.cells
		l.blank(width - l.cells)
		for j := range l.segs {
			l.segs[j].Ground = HeadingBand
			if x.b.Level == 1 {
				l.segs[j].Ground = TitleBand
			}
		}
	} else if t.says == nil {
		in := l
		l = line{}
		if l.align(x, free); len(l.segs) > 0 {
			l.segs = append(l.segs, in.segs...)
		} else {
			l = in
		}
	}
	off := int(r.off)
	if t.says != nil {
		off = -1
		if folds(x.b) {
			off = 0
		}
	}
	return Row{Segs: l.segs, Off: off}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// align adds the cells on the left that make a block stand where it should,
// with free cells left in the row.
func (l *line) align(x *box, free int) {
	if x.inset {
		return
	}
	switch x.b.Align {
	case doc.AlignCenter:
		l.blank(free / 2)
	case doc.AlignRight:
		l.blank(free)
	}
}

// bodyOf lays out what a block has itself.
func (l *Layout) bodyOf(x *box) body {
	b := x.b
	switch b.Kind {
	case doc.Paragraph, doc.Heading, doc.Term, doc.Details:
		t := l.text(x, nil, nil)
		if len(t.pics) > 0 {
			l.pics = append(l.pics, x)
		}
		return t
	case doc.Front:
		return l.text(x, frontPieces(b), nil)
	case doc.Quote:
		if b.Alert != doc.NoAlert {
			name := [...]string{doc.Note: "Note", doc.Tip: "Tip", doc.Important: "Important", doc.Warning: "Warning", doc.Caution: "Caution"}[b.Alert]
			return l.text(x, []piece{{s: name, off: -1, role: alertRole(b.Alert), style: doc.Bold, link: -1}}, nil)
		}
	case doc.Rule:
		return ruleBody{}
	case doc.Code:
		return l.code(x, b.Text, 0, b.Lang)
	case doc.Source:
		lines := l.written(x, strings.TrimSuffix(b.Text, "\n"))
		if b.Why.String() == "" {
			return lines
		}
		return stack{l.text(x, []piece{{s: b.Why.String(), off: -1, role: Trouble, link: -1}}, nil), lines}
	case doc.Table:
		t := l.table(x, nil)
		if len(t.pics) > 0 {
			l.pics = append(l.pics, x)
		}
		return t
	case doc.Picture:
		l.pics = append(l.pics, x)
		return l.pictureBody(x, l.ask(x, -1))
	}
	return nil
}

// frontPieces tell which settings are at the top of a file.
func frontPieces(b *doc.Block) []piece {
	var names []string
	end := ":"
	if b.Lang == "toml" {
		end = "="
	}
	for s := range strings.SplitSeq(b.Text, "\n") {
		if b.Lang == "toml" && strings.HasPrefix(s, "[") {
			names = append(names, strings.Trim(strings.TrimSpace(s), "[]"))
			continue
		}
		name, _, ok := strings.Cut(s, end)
		if name = strings.TrimRight(name, " \t"); ok && name != "" && !strings.ContainsAny(name[:1], " \t#-") {
			names = append(names, name)
		}
	}
	s := "front matter"
	if len(names) > 0 {
		s += " " + strings.Join(names, ", ")
	}
	return []piece{{s: s, off: -1, role: Muted, link: -1}}
}

type ruleBody struct{}

func (ruleBody) height() int  { return 1 }
func (ruleBody) find(int) int { return 0 }
func (ruleBody) row(_ *pass, x *box, _ int) Row {
	var l line
	l.mark(text.Const("─").Repeat(int(x.width)), Line, int(x.width))
	if x.b == nil {
		return Row{Segs: l.segs, Off: -1}
	}
	return Row{Segs: l.segs}
}

// blankBody is a row for a block that has nothing in it.
type blankBody struct{}

func (blankBody) height() int              { return 1 }
func (blankBody) find(int) int             { return 0 }
func (blankBody) row(*pass, *box, int) Row { return Row{} }

// stack is a body below another. Places are in the second.
type stack [2]body

func (s stack) height() int { return s[0].height() + s[1].height() }

func (s stack) row(p *pass, x *box, n int) Row {
	if above := s[0].height(); n >= above {
		return s[1].row(p, x, n-above)
	}
	return s[0].row(p, x, n)
}

func (s stack) find(off int) int { return s[0].height() + s[1].find(off) }
