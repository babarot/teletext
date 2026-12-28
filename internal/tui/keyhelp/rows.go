package keyhelp

import (
	"strings"

	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// markCells are for the mark of a changed key, and keyCells and slimCells for
	// it and the keys, on a wide screen and on a narrow one.
	markCells           = 3
	keyCells, slimCells = 23, 21
	// doesCells is what the rest has at least, before the keys get less.
	doesCells = 14
)

// Look is what the rows are drawn with, in W cells.
type Look struct {
	W     int
	Pen   draw.Pen
	Theme *theme.Theme
}

// Row is a row of the list.
type Row struct {
	Line draw.Line
	ID   ID
	// Folds is the title of the section that a press folds, or empty.
	Folds string
	// News tells that a press leads to the release notes.
	News bool
}

// ID is what a row is of, however wide the screen is. The heading of a section is
// that without an item.
type ID struct {
	Section, Item string
	Line          int // of the item, which can take several
}

// Near is the row of an id. When there is none it is the one before in the same
// item, or else the heading of the section, or the first of all.
func Near(rows []Row, id ID) int {
	heading, at := 0, -1
	for i, r := range rows {
		if r.ID.Section != id.Section {
			continue
		}
		if r.ID.Item == id.Item && r.ID.Line <= id.Line {
			at = i
		}
		if r.Folds != "" {
			heading = i
		}
	}
	if at >= 0 {
		return at
	}
	return heading
}

// Rows are the rows of the list.
func (k Keys) Rows(f Folds, look Look) []Row {
	t := look.Theme
	style := func(s draw.Style) draw.Style {
		s.Ground = t.Popup.Ground
		return s
	}
	plain, muted := style(draw.Style{Ink: t.Popup.Text}), style(draw.Style{Ink: t.Muted})
	changed := style(draw.Style{Ink: t.Changed})
	var rows []Row
	add := func(id ID, folds string, runs ...draw.Run) {
		l := look.Pen.Line(runs...)
		rows = append(rows, Row{look.Pen.Fit(l, min(l.Width(), look.W), t.Popup.Ground), id, folds, false})
	}
	wrap := func(l text.Line, w int) []text.Line { return look.Pen.WrapWords(l, max(w, 1)) }
	blank := func(n int) draw.Run { return draw.Run{Text: text.Const(" ").Repeat(max(n, 0)), Style: plain} }

	all, rest := k.sections()
	top := 0
	head := func(runs ...draw.Run) {
		add(ID{Line: top}, "", append([]draw.Run{blank(1)}, runs...)...)
		top++
	}
	about := k.about(look, blank(3), plain, muted, style(draw.Style{Ink: t.Added, Bold: true}))
	for _, r := range about {
		head(r...)
		rows[len(rows)-1].News = k.FromSource || k.Out.String() != ""
	}
	for _, m := range rest {
		for _, l := range wrap(fromConfig(m), look.W-1) {
			head(draw.Run{Text: l, Style: changed})
		}
	}

	at := keyCells
	if k.Narrow {
		at = slimCells
	}
	at = min(at, max(look.W-doesCells, markCells+2))
	open := true // whether the rows above are of a section that is
	for _, s := range all {
		shut := f.shut(s.title, k.Narrow)
		if open || !shut {
			add(ID{s.title, "", -1}, "")
		}
		open = !shut
		sign, count := text.Const(" ▾ "), text.Line{}
		if shut {
			sign, count = text.Const(" ▸ "), text.Concat(text.Const(" "), text.Int(len(s.items)))
		}
		add(ID{s.title, "", 0}, s.title, draw.Run{Text: sign, Style: muted},
			draw.Run{Text: text.Code(s.title), Style: style(draw.Style{Ink: t.Heading, Bold: true})}, draw.Run{Text: count, Style: muted})
		if shut {
			continue
		}
		for _, it := range s.items {
			mark, name := blank(markCells), style(draw.Style{Ink: t.Accent, Bold: true})
			if it.changed {
				mark = draw.Run{Text: text.Const(" ● "), Style: changed}
			}
			if it.keys[0] == "none" {
				name = muted
			}
			left, right := wrap(text.Code(strings.Join(it.keys, " ")), at-markCells-1), wrap(text.Code(it.does), look.W-at)
			line := 0
			for line < max(len(left), len(right)) {
				runs := []draw.Run{mark}
				cells := markCells
				if line < len(left) {
					runs = append(runs, draw.Run{Text: left[line], Style: name})
					cells += look.Pen.Width(left[line])
				}
				if line < len(right) {
					runs = append(runs, blank(at-cells), draw.Run{Text: right[line], Style: plain})
				}
				add(ID{s.title, it.does, line}, "", runs...)
				mark = blank(markCells)
				line++
			}
			for _, m := range it.mistakes {
				for _, l := range wrap(fromConfig(m), look.W-at) {
					add(ID{s.title, it.does, line}, "", blank(at), draw.Run{Text: l, Style: changed})
					line++
				}
			}
		}
	}
	return rows
}

// about are the rows at the top, which tell what runs and whether a newer version
// is out: all in one, or in as many as it needs.
func (k Keys) about(look Look, space draw.Run, plain, muted, news draw.Style) [][]draw.Run {
	is := draw.Run{Text: text.Concat(text.Const("teletext "), k.Version), Style: plain}
	var more []draw.Run
	switch {
	case k.FromSource:
		more = []draw.Run{{Text: text.Const("built from source"), Style: muted}}
	case k.Out.String() != "":
		more = []draw.Run{{Text: k.Out, Style: news}, {Text: text.Concat(text.Const(" · "), k.How), Style: muted}}
	default:
		return [][]draw.Run{{is}}
	}
	one := append([]draw.Run{is, space}, more...)
	switch room := look.W - 1; {
	case look.Pen.Line(one...).Width() <= room:
		return [][]draw.Run{one}
	case look.Pen.Line(more...).Width() <= room || k.FromSource:
		return [][]draw.Run{{is}, more}
	}
	rows := [][]draw.Run{{is}, more[:1]}
	for _, l := range look.Pen.WrapWords(k.How, max(look.W-1, 1)) {
		rows = append(rows, []draw.Run{{Text: l, Style: muted}})
	}
	return rows
}

func fromConfig(m text.Line) text.Line { return text.Concat(text.Const("config.toml: "), m) }
