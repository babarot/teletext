package draw

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/text"
)

// Style is how text looks. A nil color is the terminal's own.
type Style struct {
	Ink, Ground                     color.Color
	Bold, Italic, Underline, Strike bool
	// Link is where the terminal leads one who asks it to. The runs of a link
	// that goes on in the next row have the same Group, and are one there.
	Link  text.URL
	Group int32
}

// Run is text in one style.
type Run struct {
	Text text.Line
	Style
	Tile *Tile // what is there in place of the text, as wide as that: see Tiles
}

// slice is a part of r.
func (r Run) slice(p Part) Run {
	r.Text = r.Text.Slice(p.Start, p.End)
	if r.Tile != nil { // whose text is blank: each cell is a byte
		t := *r.Tile
		t.Col += p.Start
		r.Tile = &t
	}
	return r
}

// Line is one row of the screen, or a part of one, and its width in cells.
// The zero value is empty.
type Line struct {
	runs  []Run
	width int
}

// Line makes a line of runs.
func (p Pen) Line(runs ...Run) Line {
	l := Line{runs: make([]Run, 0, len(runs))}
	for _, r := range runs {
		l = l.with(r, p.Width(r.Text))
	}
	return l
}

func (l Line) with(r Run, width int) Line {
	if r.Text.String() == "" {
		return l
	}
	l.runs = append(l.runs, r)
	l.width += width
	return l
}

// Blank is w empty cells.
func Blank(w int, ground color.Color) Line { return Line{}.blank(w, ground) }

// blank is l with w empty cells after it.
func (l Line) blank(w int, ground color.Color) Line {
	if w <= 0 {
		return l
	}
	return l.with(Run{Text: text.Const(" ").Repeat(w), Ground: ground}, w)
}

// Join puts lines one after another in one row.
func Join(lines ...Line) Line {
	n := 0
	for _, l := range lines {
		n += len(l.runs)
	}
	out := Line{runs: make([]Run, 0, n)}
	for _, l := range lines {
		out.runs = append(out.runs, l.runs...)
		out.width += l.width
	}
	return out
}

// Fit makes l exactly w cells wide: with blank cells on ground after it, or
// cut, with "…" where it was.
func (p Pen) Fit(l Line, w int, ground color.Color) Line {
	switch {
	case w <= 0:
		return Line{}
	case l.width == w:
		return l
	case l.width < w:
		return Join(l, Blank(w-l.width, ground))
	}
	out := Line{runs: make([]Run, 0, len(l.runs)+1)}
	style := Style{Ground: ground}
	for _, r := range l.runs {
		style = r.Style
		part := p.Part(r.Text, 0, w-1-out.width)
		out = out.with(r.slice(part), part.Width)
		if part.End < len(r.Text.String()) {
			break
		}
	}
	more := text.Const("…")
	out = out.with(Run{Text: more, Ink: style.Ink, Ground: style.Ground}, p.Width(more))
	return Join(out, Blank(w-out.width, ground))
}

// Over is l with another line laid over it from cell x on, as wide as it was. A
// wide character that only half of is left is blank.
func (p Pen) Over(l Line, x int, over Line) Line {
	w := l.width
	x = min(max(x, 0), w)
	over = p.Cut(over, 0, min(over.width, w-x))
	return Join(p.Cut(l, 0, x), over, p.Cut(l, x+over.width, w))
}

// Cut is what is seen of l from one cell up to another, and exactly as wide. A
// wide character that only half of is there is blank, as is what is beyond the end.
func (p Pen) Cut(l Line, from, to int) Line {
	out := Line{runs: make([]Run, 0, len(l.runs)+1)}
	at := 0
	var ground color.Color
	for _, r := range l.runs {
		if at >= to {
			break
		}
		wide := p.Width(r.Text)
		if at+wide > from {
			ground = r.Ground
			part := p.Part(r.Text, max(from-at, 0), to-at)
			out = out.blank(part.Lead, ground)
			out = out.with(r.slice(part), part.Width)
			// What a character was cut in half of
			out = out.blank(min(at+wide, to)-from-out.width, ground)
		}
		at += wide
	}
	return out.blank(to-from-out.width, ground)
}

// Restyle is l with another style for each character from one cell up to another.
// change gets the cell that the character starts at.
func (p Pen) Restyle(l Line, from, to int, change func(at int, s Style) Style) Line {
	out := Line{runs: make([]Run, 0, len(l.runs)+max(to-from, 0)), width: l.width}
	at := 0
	for _, r := range l.runs {
		src := r.Text.String()
		same := 0 // the start of what is left as it is
		for i := 0; i < len(src); {
			n, cells := p.next(src[i:])
			if at >= from && at < to {
				if same < i {
					out.runs = append(out.runs, r.slice(Part{Start: same, End: i}))
				}
				one := r.slice(Part{Start: i, End: i + n})
				one.Style = change(at, one.Style)
				out.runs = append(out.runs, one)
				same = i + n
			}
			i, at = i+n, at+cells
		}
		if same < len(src) {
			out.runs = append(out.runs, r.slice(Part{Start: same, End: len(src)}))
		}
	}
	return out
}

// Width is how many cells l takes.
func (l Line) Width() int { return l.width }

// Runs are the parts of l, which are not to be changed.
func (l Line) Runs() []Run { return l.runs }

// Plain is the text without its style, for comparing screens.
func (l Line) Plain() string {
	var b strings.Builder
	for _, r := range l.runs {
		b.WriteString(r.Text.String())
	}
	return b.String()
}

// String is l as the terminal takes it. Each run ends its own style, so lines
// can be put side by side.
func (l Line) String() string {
	var b strings.Builder
	apart := true // whether an escape sequence stands before the next run
	for _, r := range l.runs {
		if r.Tile != nil {
			r.Tile.write(&b, len(r.Text.String()), r.Style)
			apart = true
			continue
		}
		if r.Style == (Style{}) {
			// Without anything between them the accent a run starts with
			// would join the run before, and the two be narrower together.
			if !apart {
				b.WriteString(ansi.ResetStyle)
			}
			b.WriteString(r.Text.String())
			apart = false
			continue
		}
		b.WriteString(r.sgr())
		if linked := r.Link != (text.URL{}); linked {
			b.WriteString(ansi.SetHyperlink(r.Link.String(), "id="+strconv.Itoa(int(r.Group))))
			b.WriteString(r.Text.String())
			b.WriteString(ansi.ResetHyperlink())
		} else {
			b.WriteString(r.Text.String())
		}
		b.WriteString(ansi.ResetStyle)
		apart = true
	}
	return b.String()
}

func (s Style) sgr() string {
	st := make(ansi.Style, 0, 6)
	if s.Bold {
		st = st.Bold()
	}
	if s.Italic {
		st = st.Italic(true)
	}
	if s.Underline {
		st = st.Underline(true)
	}
	if s.Strike {
		st = st.Strikethrough(true)
	}
	if s.Ink != nil {
		st = st.ForegroundColor(s.Ink)
	}
	if s.Ground != nil {
		st = st.BackgroundColor(s.Ground)
	}
	return st.String()
}
