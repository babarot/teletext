// Package whatsnew has the rows of the release notes: what changed in each
// version, the newest first, and which of them runs here.
//
// The notes are text that a stranger may have written. They are drawn as they
// are written, and an address comes from what they were read as, never from
// their words.
package whatsnew

import (
	"image/color"
	"slices"

	"github.com/babarot/teletext/internal/release"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// indent is how far what belongs to a version stands to the right, and bullet
	// the cells of what stands before an item.
	indent, bullet = 3, 2
	// least is how many cells the text has on the narrowest screen.
	least = 8
)

// News is what there is to tell.
type News struct {
	// Running is the version that runs, zero for a teletext built from source.
	Running release.Version
	// Notes are those this teletext was built with, and Newer those of the
	// versions that are out since.
	Notes, Newer []release.Release
	// Out is the newest version, zero when it is this one. State tells how it is
	// with its notes.
	Out   release.Version
	State State
	// How is the way to get it.
	How text.Line
	// Updated has the settings that came with the version that runs, Panel tells
	// which of them are on the screen of the settings, and Key opens that.
	Updated release.Updated
	Panel   func(setting string) bool
	Key     text.Line
}

// State is how it is with the notes of the versions that are out.
type State uint8

const (
	// Here is that they are there, or that there are none.
	Here State = iota
	Reading
	Failed
)

// Look is what the rows are drawn with, in W cells.
type Look struct {
	W     int
	Pen   draw.Pen
	Theme *theme.Theme
}

// Link is what is pressed to open an address in the browser.
type Link struct{ URL string }

// Row is a row of the notes.
type Row struct {
	draw.View
	ID ID
}

// ID is what a row is of, however wide the screen is.
type ID struct {
	Version    release.Version // zero above the first one
	Part, Line int
}

// Near is the row of an id. When there is none it is the last one before it of the
// same version, or else the first of all.
func Near(rows []Row, id ID) int {
	at := 0
	for i, r := range rows {
		if r.ID.Version == id.Version && (r.ID.Part < id.Part || r.ID.Part == id.Part && r.ID.Line <= id.Line) {
			at = i
		}
	}
	return at
}

// writer collects the rows.
type writer struct {
	Look
	rows []Row
	next ID
}

func (w *writer) run(t text.Line, ink color.Color) draw.Run {
	return draw.Run{Text: t, Ink: ink, Ground: w.Theme.Popup.Ground}
}

func bold(r draw.Run) draw.Run {
	r.Bold = true
	return r
}

func (w *writer) blank(n int) draw.Run { return w.run(text.Const(" ").Repeat(n), w.Theme.Popup.Text) }

// part begins what the next rows are of.
func (w *writer) part() { w.next.Part, w.next.Line = w.next.Part+1, 0 }

// add adds a row, which is cut where there is no room for it.
func (w *writer) add(labels ...draw.Label) {
	l, places := w.Pen.Labels(labels...)
	places = slices.DeleteFunc(places, func(p draw.Place) bool { return p.X >= w.W })
	for i := range places {
		places[i].W = min(places[i].W, w.W-places[i].X)
	}
	w.rows = append(w.rows, Row{draw.View{Lines: []draw.Line{w.Pen.Fit(l, min(l.Width(), w.W), w.Theme.Popup.Ground)}, Places: places}, w.next})
	w.next.Line++
}

func (w *writer) space() {
	w.part()
	w.add()
}

// wrap breaks a text into rows that begin by cells to the right.
func (w *writer) wrap(t text.Line, by int) []text.Line {
	return w.Pen.WrapWords(t, max(w.W-by, 1))
}

// say adds a text by cells to the right, all of which can be pressed when there
// is a target.
func (w *writer) say(by int, r draw.Run, target any) {
	w.part()
	for _, t := range w.wrap(r.Text, by) {
		r.Text = t
		w.add(draw.Label{Run: w.blank(by)}, draw.Label{Run: r, Target: target})
	}
}

// Rows are the rows of the notes.
func (n News) Rows(look Look) []Row {
	w := &writer{Look: look}
	t := look.Theme
	n.settings(w)
	site := func() {
		w.say(1, w.run(text.Const("github.com/babarot/teletext/releases"), t.Link), Link{release.Page})
		w.space()
	}
	switch {
	case n.Running.IsZero():
		w.say(1, w.run(text.Const("This teletext was built from source, so it may be newer than the last release."), t.Popup.Text), nil)
		site()
	case n.State == Failed:
		w.say(1, w.run(text.Concat(text.Const("Could not read the notes of "), n.Out.Line(), text.Const(". They are at")), t.Changed), nil)
		site()
	case n.State == Reading:
		w.say(1, w.run(text.Concat(text.Const("Reading the notes of "), n.Out.Line(), text.Const("…")), t.Muted), nil)
		w.space()
	}
	all := slices.Concat(n.Newer, n.Notes)
	if len(all) == 0 && n.State == Here {
		w.say(1, w.run(text.Const("No release notes yet"), t.Muted), nil)
	}
	for i, r := range all {
		if i > 0 {
			w.space()
		}
		w.next = ID{Version: r.Version}
		n.release(w, r)
	}
	return w.rows
}

// settings tells of those that are new.
func (n News) settings(w *writer) {
	names, t := n.Updated.Settings, w.Theme
	if len(names) == 0 {
		return
	}
	w.say(1, bold(w.run(text.Concat(text.Const("New settings in "), n.Updated.To.Line()), t.Changed)), nil)
	for _, name := range names {
		how := text.Const("in config.toml")
		if n.Panel(name) {
			if how = text.Const("in the settings"); n.Key.String() != "" {
				how = text.Concat(n.Key, text.Const(" shows it"))
			}
		}
		w.beside(indent, w.run(text.Clean(name).Line(), t.Accent), w.run(how, t.Muted), indent)
	}
	w.space()
}

// beside adds two texts with some cells between them, or one below the other
// where there is no room for that.
func (w *writer) beside(by int, a, b draw.Run, apart int) {
	if by+w.Pen.Width(a.Text)+apart+w.Pen.Width(b.Text) <= w.W {
		w.part()
		w.add(draw.Label{Run: w.blank(by)}, draw.Label{Run: a}, draw.Label{Run: w.blank(apart)}, draw.Label{Run: b})
		return
	}
	w.say(by, a, nil)
	w.say(by+bullet, b, nil)
}

// release tells of one version.
func (n News) release(w *writer, r release.Release) {
	t := w.Theme
	title := []draw.Label{{Run: w.blank(1)}, {Run: bold(w.run(r.Version.Line(), t.Heading))}}
	cells := 1 + w.Pen.Width(r.Version.Line())
	date := w.Pen.Width(r.Date)
	below := cells+2+date > w.W
	if date > 0 && !below {
		title = append(title, draw.Label{Run: w.blank(2)}, draw.Label{Run: w.run(r.Date, t.Muted)})
		cells += 2 + date
	}
	mark := w.run(text.Line{}, t.Muted)
	switch at := r.Version.Compare(n.Running); {
	case n.Running.IsZero() || at < 0:
	case at == 0:
		mark.Text = text.Const("installed")
	default:
		mark = w.run(text.Concat(text.Const("not installed · "), n.How), t.Added)
	}
	switch {
	case mark.Text.String() == "":
		w.add(title...)
		if below && date > 0 {
			w.say(indent, w.run(r.Date, t.Muted), nil)
		}
	case !below && cells+2+w.Pen.Width(mark.Text) <= w.W:
		w.add(append(title, draw.Label{Run: w.blank(2)}, draw.Label{Run: mark})...)
	default:
		w.add(title...)
		if below && date > 0 {
			w.say(indent, w.run(r.Date, t.Muted), nil)
		}
		w.say(indent, mark, nil)
	}
	for _, p := range r.Parts {
		switch p.Kind {
		case release.Heading:
			w.say(indent, bold(w.run(p.Text, t.Popup.Text)), nil)
		case release.Paragraph:
			w.say(indent, w.run(p.Text, t.Popup.Text), nil)
		case release.Item:
			w.item(p)
		}
	}
}

// item adds a change, with the number of its pull request at the end of it.
func (w *writer) item(p release.Part) {
	t := w.Theme
	by := indent + bullet
	if in := by + bullet*p.Depth; w.W-in >= least {
		by = in
	}
	w.part()
	var number text.Line
	if p.Number != 0 {
		number = text.Concat(text.Const("#"), text.Int(p.Number))
	}
	before := draw.Label{Run: w.run(text.Concat(text.Const(" ").Repeat(by-bullet), text.Const("• ")), t.Muted)}
	rows := w.wrap(p.Text, by)
	for i, l := range rows {
		labels := []draw.Label{before, {Run: w.run(l, t.Popup.Text)}}
		if i == len(rows)-1 && number.String() != "" {
			link := draw.Label{Run: w.run(number, t.Muted), Target: Link{p.URL()}}
			if by+w.Pen.Width(l)+1+w.Pen.Width(number) > w.W {
				w.add(labels...)
				labels = []draw.Label{{Run: w.blank(by)}, link}
			} else {
				labels = append(labels, draw.Label{Run: w.blank(1)}, link)
			}
		}
		w.add(labels...)
		before.Run = w.blank(by)
	}
}
