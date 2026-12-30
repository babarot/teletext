// Package popup is what is laid over the document: a frame with rows to choose
// from, and often a line to filter them by.
//
// A screen that is shown in one tells what its rows are and what they do.
// Everything that is the same for all of them is here, once: where it goes and
// how large it is, the keys and the mouse, the sheet it is on a narrow screen,
// and how it is closed.
package popup

import (
	"image"
	"image/color"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/field"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// page is how far the keys for a page go in a list, and overlap how many rows
	// of what is only read are on the next page too.
	page, overlap = 10, 2
	// inputLimit is the most that can be written, in bytes.
	inputLimit = 1000
	// inputLead is the cells before what is written, and handleCells the width of
	// the part of the edge of a sheet that shows it can be pressed.
	inputLead, handleCells = 3, 5
	// leastField is what a line below the rows keeps of its row, however many hints
	// there are beside it.
	leastField = 16
)

// Popup is a screen that is shown in a popup.
type Popup interface {
	Rows
	Title() text.Line
	// Widest is how wide it is to be at most, with its frame.
	Widest() int
	// Need is how many rows it has while nothing is filtered, so that the
	// popup stays as it is while one types; or Every.
	Need() int
	// Row draws row i.
	Row(i int, l Look) draw.View
	// Hints are what the keys do, for the last row.
	Hints() []Hint
	// Enter does what row i is for.
	Enter(i int) tea.Cmd
}

// Look is how a row is to be drawn.
type Look struct {
	W int
	// On tells that the row is the chosen one, and Fill is the ground of it and
	// the color of its text.
	On   bool
	Fill theme.Fill
}

// Hint tells of a key, and pressed does the same.
type Hint struct {
	Key        string // as Bubble Tea names it
	Says, Does text.Line
	// As is what a press is for besides the key and the row that is chosen, if
	// anything. When one of them is another at the release, nothing is done. It
	// is comparable.
	As any
}

// The rest is for the screens that have it.
type (
	// Writer has a line to write in.
	Writer interface {
		// Input is what is to be read there while nothing is written, and at the
		// right of it. Without ok there is no line now.
		Input() (hint, count text.Line, ok bool)
		// Typed is called when what is written is another text.
		Typed(s string)
	}
	// Filterer is a Writer whose line is not there on a wide screen until it is
	// asked for, so that letters are keys to go through its rows. The line takes
	// the place of the hints then.
	Filterer interface {
		Writer
		// Taken are the keys that it has for something else, whatever they are
		// elsewhere.
		Taken() []string
	}
	// Keyed has keys of its own.
	Keyed interface {
		// Key does what a key does, with row i the chosen one or -1, and
		// reports whether it is one of its own.
		Key(name string, i int) (tea.Cmd, bool)
	}
	// Presser has something to press in a row other than the row.
	Presser interface{ Press(target any) tea.Cmd }
	// RowPresser does something else than Enter when row i is pressed. The row is
	// chosen either way.
	RowPresser interface{ PressRow(i int) tea.Cmd }
	// Noter has something to know, which may be nothing for now. It stands after
	// the title, and on a narrow screen, where a sheet has its handle there, in a
	// row above the hints.
	Noter interface{ Note() text.Line }
	// Explainer tells of the chosen row below the list, where the screen is wide
	// and not low.
	Explainer interface {
		// Explains reports whether there is anything to tell of now. It is not
		// for a row to say, or the list would be higher at some than at others.
		Explains() bool
		// Explain tells of row i in w cells, in aboutRows lines at most.
		Explain(i, w int) []draw.Line
	}
	// Backer goes a step back at esc, and reports whether there was one.
	Backer interface{ Back() bool }
	// Packed has so many rows that they stand close on a narrow screen too. The
	// others have space between them there, for a finger to find one.
	Packed interface{ Packed() }
	// Subtitled has something to read after its title, which may be nothing.
	Subtitled interface{ Sub() text.Line }
	// Placer is not in the middle of the screen.
	Placer interface{ Spot() Spot }
)

// At is the place of anything in a popup.
type At struct {
	part part
	of   any // the id of a row, the target in it or the key of a hint
	as   any // of a hint: its As
	row  any // of a hint: the id of the row that is chosen
}

type part uint8

const (
	all part = iota // where nothing else is
	row
	inRow
	hint
	input
	handle
	closer
)

// Box is a popup on the screen.
type Box struct {
	of     Popup
	field  *field.Field // nil when nothing can be written
	Choice Choice
	// full tells that a sheet is as high as it can be, and writing that its
	// line was pressed. Until then no keyboard is to come up over it. On a wide
	// screen writing tells that a Filterer was asked for its line.
	full, writing bool
}

// New opens a popup.
func New(p Popup) *Box {
	b := &Box{of: p}
	if _, ok := p.(Writer); ok {
		b.field = field.New(inputLimit)
	}
	return b
}

// Like has a sheet be as high as that of another popup, which it takes the place
// of.
func (b *Box) Like(o *Box) { b.full = o.full || o.writing }

// Popup is what is shown in it.
func (b *Box) Popup() Popup { return b.of }

// input is the line to write in, if there is one now.
func (b *Box) input() (hint, count text.Line, ok bool) {
	if w, is := b.of.(Writer); is {
		return w.Input()
	}
	return hint, count, false
}

// later reports whether the line comes only when it is asked for, and below the
// rows.
func (b *Box) later(s Screen) bool {
	_, ok := b.of.(Filterer)
	return ok && !s.narrow()
}

// Writes reports whether what is typed goes into the line. What was written on a
// narrow screen has it be there on a wide one.
func (b *Box) Writes(s Screen) bool {
	_, _, ok := b.input()
	return ok && (!b.later(s) || b.writing || b.field.Text() != "")
}

// seen reports whether the line is there with a cursor in it.
func (b *Box) seen(s Screen) bool { return b.Writes(s) && (b.writing || !s.narrow()) }

// above reports whether there is a line above the rows.
func (b *Box) above(s Screen) bool {
	_, _, ok := b.input()
	return ok && !b.later(s)
}

// Write has the line of a Filterer be there.
func (b *Box) Write() { b.writing = true }

// Rect is where it is on the screen.
func (b *Box) Rect(s Screen) Rect {
	spot := Middle
	if p, ok := b.of.(Placer); ok {
		spot = p.Spot()
	}
	return place(s, spot, b.of.Widest()+2*airOf(s).side, min(b.of.Need(), Every)+b.around(s), b.full || b.writing)
}

// RowWidth is how many cells a row has.
func (b *Box) RowWidth(s Screen) int { return b.rowWidth(s, b.Rect(s)) }

func (b *Box) rowWidth(s Screen, r Rect) int { return max(r.W-frameRows-2*airOf(s).side, 0) }

// around is how many rows it has besides those of the list.
func (b *Box) around(s Screen) int {
	a := airOf(s)
	return b.fixed(s) + 2*a.ends + a.hints + b.hintRows(s) + b.telling(s)
}

// telling is how many of them tell of the chosen row, with the rule above and a
// blank row above that where there are any at the ends.
func (b *Box) telling(s Screen) int {
	a := airOf(s)
	if e, ok := b.of.(Explainer); !ok || a.about == 0 || !e.Explains() {
		return 0
	}
	return a.ends + a.about
}

// fixed is how many of them are there without the hints and the blank ones.
func (b *Box) fixed(s Screen) int {
	n := frameRows
	if b.above(s) {
		n += inputRows
	}
	if _, ok := b.of.(Noter); ok && s.narrow() {
		n += noteRows
	}
	return n
}

// hintRows is how many rows the hints take. On a narrow screen that is as many as
// they need, but no more than half of what there is for the list and them.
func (b *Box) hintRows(s Screen) int {
	if !s.narrow() {
		return 1
	}
	r := place(s, Middle, 0, 0, b.full || b.writing)
	return min(max(len(b.flow(s, r.W-frameRows)), 1), max((r.H-b.fixed(s))/2, 1))
}

// high is how many rows of the screen a row of the list takes.
func (b *Box) high(s Screen) int {
	if _, ok := b.of.(Packed); ok || !s.narrow() {
		return 1
	}
	return 2
}

// room is how many rows of the list there is room for in it.
func (b *Box) room(s Screen, r Rect) int {
	n := max(r.H-b.around(s), 0)
	return max(n/b.high(s), min(n, 1))
}

// shows reports whether anything of a row is seen.
func (b *Box) shows(s Screen) bool {
	r := b.Rect(s)
	return r.W > frameRows && b.rowWidth(s, r) > 0 && b.room(s, r) > 0
}

// Keep has it follow what is shown in it and the screen, after any change of
// them.
func (b *Box) Keep(s Screen) {
	r := b.Rect(s)
	b.Choice.Keep(b.of, b.room(s, r))
	if b.field != nil {
		if b.later(s) {
			cells, _, _ := b.below(s, b.rowWidth(s, r))
			b.field.Set(s.Pen, cells)
			return
		}
		_, count, _ := b.input()
		b.field.Set(s.Pen, b.rowWidth(s, r)-inputLead-s.Pen.Width(count)-2)
	}
}

// Draw lays it over the screen.
func (b *Box) Draw(s Screen, v *draw.View) {
	r := b.Rect(s)
	if r.W <= frameRows || r.H <= 0 {
		return
	}
	t, a, in, wide := s.Theme, airOf(s), r.W-frameRows, b.rowWidth(s, r)
	ground := t.Popup.Ground
	pad := draw.Blank(min(a.side, in), ground)
	places := draw.Places{{W: r.W, H: r.H, Target: At{}}}
	var inside []draw.Line
	add := func(l draw.Line, ground color.Color) {
		inside = append(inside, s.Pen.Fit(draw.Join(pad, s.Pen.Fit(l, wide, ground)), in, t.Popup.Ground))
	}
	blank := func(n int) {
		for range n {
			add(draw.Line{}, ground)
		}
	}
	press := func(h int, a At) {
		places = append(places, draw.Place{X: 1, Y: 1 + len(inside), W: in, H: h, Target: a})
	}
	blank(a.ends)
	writes := b.above(s)
	if writes {
		press(1, At{part: input})
		add(b.drawInput(s, wide), ground)
		blank(1) // on a narrow screen a rule goes over it
	}
	first := 1 + len(inside) // the row of the frame that the list begins at
	room, high := b.room(s, r), b.high(s)
	listed := len(inside) + max(r.H-b.around(s), 0)
	top := b.Choice.Sight.Top
	for i := top; i < min(top+room, b.of.Len()); i++ {
		l := Look{W: wide, On: i == b.Choice.Row(), Fill: t.Popup}
		if l.On {
			l.Fill = t.Selected
		}
		cells := min(high, listed-len(inside))
		if !b.of.Head(i) {
			press(cells, At{part: row, of: b.of.ID(i)})
		}
		d := b.of.Row(i, l)
		for _, p := range d.Places.Move(1+a.side, 1+len(inside)) {
			if p.W = min(p.W, 1+a.side+wide-p.X); p.W > 0 {
				p.H, p.Target = cells, At{part: inRow, of: p.Target}
				places = append(places, p)
			}
		}
		add(d.Lines[0], l.Fill.Ground)
		for range cells - 1 {
			add(draw.Line{}, l.Fill.Ground)
		}
	}
	if _, _, ok := b.input(); ok && b.of.Len() == 0 && room > 0 {
		add(s.Pen.Line(draw.Run{Text: text.Const("  No matches"), Ink: t.Muted, Ground: ground}), ground)
	}
	telling := b.telling(s)
	rest := r.H - frameRows - b.hintRows(s) - a.ends - a.hints - telling
	noter, notes := b.of.(Noter)
	if notes = notes && s.narrow() && len(inside) < rest; notes {
		rest -= noteRows
	}
	blank(rest - len(inside))
	if notes {
		add(s.Pen.Line(draw.Run{Text: text.Concat(text.Const(" "), noter.Note()), Ink: t.Changed, Ground: ground}), ground)
	}
	if telling > 0 {
		blank(a.ends)
		for _, l := range b.explain(s, wide) {
			add(l, ground)
		}
	}
	blank(a.hints)
	hints, at := b.drawHints(s, wide)
	places = append(places, at.Move(1+a.side, 1+len(inside))...)
	for _, l := range hints {
		add(l, ground)
	}
	blank(a.ends)

	// What did not fit is not there to be pressed. The first is the popup itself.
	places = slices.DeleteFunc(places, func(p draw.Place) bool { return p.Target != any(At{}) && p.Y > r.H-frameRows })
	for i := range places[1:] {
		places[i+1].H = min(places[i+1].H, r.H-1-places[i+1].Y)
	}

	edge := draw.Style{Ink: t.Frame, Ground: ground}
	lines, _ := s.Pen.Frame(draw.Frame{Edge: edge}, r.W, r.H, inside)
	runs := []draw.Run{{Text: text.Const(" "), Style: edge}, {Text: b.of.Title(), Ink: t.Popup.Text, Ground: ground, Bold: true}}
	if p, ok := b.of.(Subtitled); ok && p.Sub().String() != "" {
		runs = append(runs, draw.Run{Text: text.Concat(text.Const("  "), p.Sub()), Ink: t.Muted, Ground: ground})
	}
	if p, ok := b.of.(Noter); ok && !s.narrow() && p.Note().String() != "" {
		runs = append(runs, draw.Run{Text: text.Concat(text.Const("  "), p.Note()), Ink: t.Changed, Ground: ground})
	}
	title := s.Pen.Line(append(runs, draw.Run{Text: text.Const(" "), Style: edge})...)
	lines[0] = s.Pen.Over(lines[0], 2, s.Pen.Fit(title, min(title.Width(), max(r.W-3, 0)), ground))
	if writes && s.narrow() && r.H > 3 {
		lines[2] = s.Pen.Line(draw.Run{Text: text.Concat(text.Const("├"), text.Const("─").Repeat(in), text.Const("┤")), Style: edge})
	}
	if s.narrow() {
		places = append(places, b.drawHandle(s, r, edge, &lines[0])...)
	}
	bar := b.Choice.Sight.Bar(b.of.Len(), room)
	if bar.Top, bar.Room, bar.Total = bar.Top*high, bar.Room*high, bar.Total*high; bar.Shown() {
		for y := range min(bar.Room, len(lines)-first) {
			if bar.Thumb(y) {
				mark := s.Pen.Line(draw.Run{Text: text.Const("┃"), Ink: t.Muted, Ground: ground})
				lines[first+y] = s.Pen.Over(lines[first+y], r.W-1, mark)
			}
		}
	}
	b.lay(s, r, lines, v)
	for _, p := range places.Move(r.X, r.Y) {
		if p.H = min(p.H, r.Y+r.H-p.Y); p.H > 0 {
			v.Places = append(v.Places, p)
		}
	}
}

// lay puts the lines of the frame over the text, which it keeps away from them, as
// it does the images. A column at the left is left as it is. Each line is laid over
// once, with what is beside it, since that takes most of the time.
func (b *Box) lay(s Screen, r Rect, lines []draw.Line, v *draw.View) {
	from, to, below := r.X, r.X+r.W, r.Y+r.H
	if beside := airOf(s).beside; beside > 0 {
		from, to, below = max(r.X-beside, min(s.Side, r.X)), min(to+beside, s.W), min(below+1, s.H)
	}
	page := s.Theme.Page.Ground
	left, right := draw.Blank(r.X-from, page), draw.Blank(to-r.X-r.W, page)
	for y := r.Y; y < min(below, len(v.Lines)); y++ {
		over := draw.Blank(to-from, page)
		if i := y - r.Y; i < len(lines) {
			over = draw.Join(left, lines[i], right)
		}
		v.Lines[y] = s.Pen.Over(v.Lines[y], from, over)
	}
	v.Cover(image.Rect(from, r.Y, to, below))
}

// explain is a rule and below it what tells of the chosen row, always in as many
// lines, so that nothing moves when another one is chosen.
func (b *Box) explain(s Screen, w int) []draw.Line {
	t := s.Theme
	lines := make([]draw.Line, ruleRows+aboutRows)
	rule := text.Concat(text.Const(" "), text.Const("─").Repeat(max(w-2, 0)))
	lines[0] = s.Pen.Line(draw.Run{Text: rule, Ink: t.Line, Ground: t.Popup.Ground})
	if e, ok := b.of.(Explainer); ok && b.Choice.Row() >= 0 && b.Choice.Row() < b.of.Len() {
		copy(lines[ruleRows:], e.Explain(b.Choice.Row(), w))
	}
	return lines
}

func (b *Box) drawInput(s Screen, w int) draw.Line {
	t := s.Theme
	style := func(ink color.Color) draw.Style { return draw.Style{Ink: ink, Ground: t.Popup.Ground} }
	hint, count, _ := b.input()
	l := s.Pen.Line(draw.Run{Text: text.Const(" › "), Style: style(t.Accent)})
	if b.field.Text() == "" {
		// The cursor stands before the hint, and not on it
		l = draw.Join(l, s.Pen.Line(draw.Run{Text: text.Concat(text.Const(" "), hint), Style: style(t.Muted)}))
	} else {
		l = draw.Join(l, b.field.View(style(t.Popup.Text)))
	}
	n := s.Pen.Line(draw.Run{Text: text.Concat(text.Const(" "), count, text.Const(" ")), Style: style(t.Muted)})
	return draw.Join(s.Pen.Fit(l, w-n.Width(), t.Popup.Ground), n)
}

// before is what stands before the first hint of a row, and between two.
func before(first bool) text.Line {
	if first {
		return text.Const(" ")
	}
	return text.Const("   ")
}

// does is what stands after the key.
func (h Hint) does() text.Line {
	if h.Does.String() == "" {
		return h.Does
	}
	return text.Concat(text.Const(" "), h.Does)
}

func (h Hint) cells(pen draw.Pen) int { return pen.Width(h.Says) + pen.Width(h.does()) }

// filters is the hint for the line of a Filterer. It has no key to press, since
// there may be none.
type filters struct{}

// hints are those of the screen, and after the first the one for the line.
func (b *Box) hints(s Screen) []Hint {
	hints := b.of.Hints()
	if _, _, ok := b.input(); !ok || !b.later(s) || b.Writes(s) {
		return hints
	}
	h := Hint{Says: text.Const("filter"), As: filters{}}
	if key := b.filterKey(s); key != "" {
		h.Says, h.Does = text.Name(keymap.Show(key)), text.Const("filter")
	}
	return slices.Insert(slices.Clone(hints), min(1, len(hints)), h)
}

// filterKey is a key that asks for the line, or nothing: one of a search that is
// nothing else here.
func (b *Box) filterKey(s Screen) string {
	f, ok := b.of.(Filterer)
	if !ok {
		return ""
	}
	taken := f.Taken()
	for _, key := range s.Keys.Bound(keymap.Search) {
		if !Moves(key) && !slices.Contains(taken, key) {
			return key
		}
	}
	return ""
}

// below is how a row of w cells below the list is shared by the line and what is
// beside it: how wide the line is, how much was found, and the hints. Those at the
// right go first where there is no room, and then the count.
func (b *Box) below(s Screen, w int) (cells int, count text.Line, hints []Hint) {
	_, count, _ = b.input()
	hints = b.of.Hints()
	room := func() int {
		n := w - inputLead - 1
		if is := s.Pen.Width(count); is > 0 {
			n -= is + 1
		}
		for _, h := range hints {
			n -= s.Pen.Width(before(false)) + h.cells(s.Pen)
		}
		return n
	}
	for room() < leastField && len(hints) > 0 {
		hints = hints[:len(hints)-1]
	}
	if room() < leastField {
		count = text.Line{}
	}
	return max(room(), 0), count, hints
}

// drawBelow draws the line in the place of the hints, with those that there is
// room for.
func (b *Box) drawBelow(s Screen, w int) (draw.Line, draw.Places) {
	t := s.Theme
	style := func(ink color.Color) draw.Style { return draw.Style{Ink: ink, Ground: t.Popup.Ground} }
	cells, count, hints := b.below(s, w)
	hint, _, _ := b.input()
	l := s.Pen.Line(draw.Run{Text: text.Const(" / "), Style: style(t.Accent)}, draw.Run{Text: text.Concat(text.Const(" "), hint), Style: style(t.Muted)})
	if b.field.Text() != "" {
		l = draw.Join(s.Pen.Line(l.Runs()[0]), b.field.View(style(t.Popup.Text)))
	}
	l = s.Pen.Fit(l, inputLead+cells, t.Popup.Ground)
	places := draw.Places{{W: l.Width(), H: 1, Target: At{part: input}}}
	if s.Pen.Width(count) > 0 {
		l = draw.Join(l, s.Pen.Line(draw.Run{Text: text.Concat(text.Const(" "), count), Style: style(t.Muted)}))
	}
	right, at := s.Pen.Labels(b.labels(s, hints, false)...)
	return draw.Join(l, right), append(places, at.Move(l.Width(), 0)...)
}

// flow has as many of the hints on each row as there is room for.
func (b *Box) flow(s Screen, w int) [][]Hint {
	var rows [][]Hint
	used := w
	for _, h := range b.hints(s) {
		is := h.cells(s.Pen)
		if used += s.Pen.Width(before(false)) + is; used >= w {
			rows, used = append(rows, nil), s.Pen.Width(before(true))+is
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], h)
	}
	return rows
}

// drawHints draws the hints, in the rows that there are for them.
func (b *Box) drawHints(s Screen, w int) ([]draw.Line, draw.Places) {
	if b.later(s) && b.Writes(s) {
		l, at := b.drawBelow(s, w)
		return []draw.Line{l}, at
	}
	lines := make([]draw.Line, b.hintRows(s))
	var places draw.Places
	for y, hints := range b.flow(s, w) {
		if y == len(lines) {
			break
		}
		l, at := s.Pen.Labels(b.labels(s, hints, true)...)
		lines[y] = l
		for _, p := range at.Move(0, y) {
			if p.W = min(p.W, w-p.X); p.W > 0 {
				places = append(places, p)
			}
		}
	}
	return lines, places
}

// labels are some hints in a row, of which the first may be at the start of it.
func (b *Box) labels(s Screen, hints []Hint, start bool) []draw.Label {
	t := s.Theme
	style := draw.Style{Ink: t.Popup.Text, Ground: t.Popup.Ground, Bold: true}
	muted := draw.Style{Ink: t.Muted, Ground: t.Popup.Ground}
	var chosen any
	if i := b.Choice.Row(); i >= 0 && i < b.of.Len() {
		chosen = b.of.ID(i)
	}
	var labels []draw.Label
	for i, h := range hints {
		at := At{part: hint, of: h.Key, as: h.As, row: chosen}
		if h.As == any(filters{}) {
			at = At{part: input}
		}
		labels = append(labels,
			draw.Label{Text: before(start && i == 0), Style: muted},
			draw.Label{Text: h.Says, Style: style, Target: at})
		if does := h.does(); does.String() != "" {
			labels = append(labels, draw.Label{Text: does, Style: muted, Target: at})
		}
	}
	return labels
}

// drawHandle draws what the upper edge of a sheet has to be pressed, and gives
// its places in the sheet.
func (b *Box) drawHandle(s Screen, r Rect, edge draw.Style, l *draw.Line) draw.Places {
	t := s.Theme
	places := draw.Places{{W: r.W, H: 1, Target: At{part: handle}}}
	bright := draw.Style{Ink: t.Popup.Text, Ground: t.Popup.Ground}
	if x := (r.W - handleCells) / 2; x > s.Pen.Width(b.of.Title())+4 {
		*l = s.Pen.Over(*l, x, s.Pen.Line(draw.Run{Text: text.Const("━").Repeat(handleCells), Style: bright}))
	}
	if x := r.W - 5; x > 0 {
		*l = s.Pen.Over(*l, x, s.Pen.Line(draw.Run{Text: text.Const(" × "), Style: bright}, draw.Run{Text: text.Const("─"), Style: edge}))
		places = append(places, draw.Place{X: x, W: 3, H: 1, Target: At{part: closer}})
	}
	return places
}

// Cursor is where the terminal's cursor is to be, when something can be written.
func (b *Box) Cursor(s Screen) (x, y int, ok bool) {
	r := b.Rect(s)
	if !b.seen(s) || r.H < 3 || r.W < inputLead+3 {
		return 0, 0, false
	}
	a := airOf(s)
	x, y = min(r.X+1+a.side+inputLead+b.field.Cursor(), r.X+r.W-2), min(r.Y+1+a.ends, r.Y+r.H-1)
	if b.later(s) {
		y = r.Y + r.H - 2 - a.ends
	}
	return x, y, true
}

// Insert writes what was typed or pasted.
func (b *Box) Insert(what string) {
	if _, _, ok := b.input(); ok {
		b.writing = true
		b.edit(func() { b.field.Insert(what) })
	}
}

// edit changes what is written, and goes to the first row for another text.
func (b *Box) edit(change func()) {
	was := b.field.Text()
	change()
	if is := b.field.Text(); is != was {
		b.of.(Writer).Typed(is) //nolint:errcheck // it has a field because it is one
		b.Choice.First()
	}
}

// Moves reports whether a key goes through the rows of every popup, whatever the
// config file has it do elsewhere.
func Moves(name string) bool {
	switch name {
	case "up", "down", "tab", "shift+tab", "ctrl+n", "ctrl+p", "pgup", "pgdown":
		return true
	}
	return false
}

// Key does what a key does, by its name and by what it writes. It reports whether
// the popup is to be closed.
func (b *Box) Key(s Screen, name, writes string) (cmd tea.Cmd, closes bool) {
	canWrite := b.Writes(s)
	at := b.Choice.Row()
	switch {
	case canWrite && writes != "": // what an input method writes can be the name of a key
		b.Insert(writes)
		return nil, false
	case name == "esc":
		return nil, !b.back(s)
	case name == "":
		return nil, false // letters, and nowhere to write them
	case name == "enter":
		seen := b.shows(s) // before the sheet gets lower, as nobody writes in it any more
		if s.narrow() {
			b.writing = false
		}
		if at >= 0 && seen { // nobody means a row that is not seen
			cmd = b.of.Enter(at)
		}
		return cmd, false
	}
	if k, ok := b.of.(Keyed); ok {
		if cmd, done := k.Key(name, at); done {
			return cmd, false
		}
	}
	const far = 1 << 30
	page := page
	if at < 0 {
		page = max(b.room(s, b.Rect(s))-overlap, 1)
	}
	switch name {
	case "up", "ctrl+p", "shift+tab":
		b.Choice.Move(b.of, -1)
		return nil, false
	case "down", "ctrl+n", "tab":
		b.Choice.Move(b.of, 1)
		return nil, false
	case "pgup":
		b.Choice.Move(b.of, -page)
		return nil, false
	case "pgdown":
		b.Choice.Move(b.of, page)
		return nil, false
	}
	if canWrite {
		if b.later(s) {
			b.writing = true // the line stays when the last letter goes
		}
		b.edit(func() { b.field.Key(name) })
		return nil, false
	}
	action, _ := s.Keys.Lookup(name)
	switch action {
	case keymap.Search:
		if _, _, ok := b.input(); ok && b.later(s) {
			b.writing = true
		}
	case keymap.Down:
		b.Choice.Move(b.of, 1)
	case keymap.Up:
		b.Choice.Move(b.of, -1)
	case keymap.PageDown:
		b.Choice.Move(b.of, page)
	case keymap.PageUp:
		b.Choice.Move(b.of, -page)
	case keymap.Top:
		b.Choice.Move(b.of, -far)
	case keymap.End:
		b.Choice.Move(b.of, far)
	case keymap.Quit:
		return nil, true
	}
	return nil, false
}

// back goes a step back, and reports whether there was one.
func (b *Box) back(s Screen) bool {
	if p, ok := b.of.(Backer); ok && p.Back() {
		b.Choice.First()
		return true
	}
	if s.narrow() && b.writing {
		b.writing = false
		return true
	}
	if b.later(s) && b.Writes(s) {
		b.unwrite()
		return true
	}
	return false
}

// unwrite puts the line away with all that is written, and leaves the choice at
// what it is.
func (b *Box) unwrite() {
	b.writing = false
	if b.field.Text() == "" {
		return
	}
	b.field = field.New(inputLimit)
	b.of.(Writer).Typed("") //nolint:errcheck // it has a field because it is one
	if b.Choice.Row() < 0 {
		b.Choice.First()
		return
	}
	b.Choice.Sight.Choose()
}

// Press does what is pressed at column x of the screen.
func (b *Box) Press(s Screen, a At, x int) (cmd tea.Cmd, closes bool) {
	switch a.part {
	case all:
	case row:
		b.Choice.Choose(a.of)
		b.Choice.Keep(b.of, b.room(s, b.Rect(s)))
		if p, ok := b.of.(RowPresser); ok {
			if i := b.Choice.Row(); i >= 0 {
				cmd = p.PressRow(i)
			}
			return cmd, false
		}
		return b.Key(s, "enter", "")
	case inRow:
		if p, ok := b.of.(Presser); ok {
			return p.Press(a.of), false
		}
	case hint:
		name, _ := a.of.(string) //nolint:errcheck // a hint has the name of its key
		return b.Key(s, name, "")
	case input:
		b.writing = true
		b.field.Press(x - b.Rect(s).X - 1 - airOf(s).side - inputLead)
	case handle:
		b.full, b.writing = !b.full && !b.writing, false
	case closer:
		return nil, true
	}
	return nil, false
}

// Wheel goes through the rows.
func (b *Box) Wheel(by int) { b.Choice.Move(b.of, by) }
