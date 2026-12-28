package whatsnew

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/release"
	"github.com/babarot/teletext/internal/text"
	"github.com/babarot/teletext/internal/tui/draw"
	"github.com/babarot/teletext/internal/tui/theme"
)

func version(t *testing.T, s string) release.Version {
	t.Helper()
	v, err := release.ParseVersion(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func item(title string, number, depth int) release.Part {
	return release.Part{Kind: release.Item, Text: text.Clean(title).Line(), Number: number, Depth: depth}
}

// sample has a newer version out, which is not known to be read yet.
func sample(t *testing.T) News {
	t.Helper()
	return News{
		Running: version(t, "v0.2.0"), Out: version(t, "v0.3.0"), How: text.Const("update with Nix"),
		Panel: func(s string) bool { return s == "scrollbar" }, Key: text.Const(","),
		Notes: []release.Release{
			{Version: version(t, "v0.2.0"), Date: text.Const("2027-01-28"), Parts: []release.Part{
				{Kind: release.Heading, Text: text.Const("New Features")},
				item("Search Japanese text by typing romaji, 日本語をローマ字で探す", 15, 0),
				item("Kept <b>as</b> [it](x) is", 0, 1),
			}},
			{Version: version(t, "v0.1.0"), Parts: []release.Part{{Text: text.Const("The first release of teletext")}}},
		},
	}
}

func look(t *testing.T, w int) Look {
	t.Helper()
	th := themed(t)
	return Look{W: w, Pen: draw.Pen{Widths: ansi.GraphemeWidth}, Theme: &th}
}

func plain(rows []Row) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(strings.TrimRight(r.Lines[0].Plain(), " ") + "\n")
	}
	return b.String()
}

func TestRows(t *testing.T) {
	const notes = ` v0.2.0  2027-01-28  installed
   New Features
   • Search Japanese text by typing romaji,
     日本語をローマ字で探す #15
     • Kept <b>as</b> [it](x) is

 v0.1.0
   The first release of teletext
`
	const newer = ` v0.3.0  2027-02-14  not installed · update with Nix
   • Follow links #31

`
	out := []release.Release{{Version: version(t, "v0.3.0"), Date: text.Const("2027-02-14"), Parts: []release.Part{item("Follow links", 31, 0)}}}
	for name, tt := range map[string]struct {
		change func(*News)
		want   string
	}{
		"nothing new": {func(n *News) { n.Out = release.Version{} }, notes},
		"one is out":  {func(n *News) { n.Newer = out }, newer + notes},
		"reading":     {func(n *News) { n.State = Reading }, " Reading the notes of v0.3.0…\n\n" + notes},
		"failed":      {func(n *News) { n.State = Failed }, " Could not read the notes of v0.3.0. They are at\n github.com/babarot/teletext/releases\n\n" + notes},
		"from source": {func(n *News) { n.Running, n.Out = release.Version{}, release.Version{} },
			" This teletext was built from source, so it may be newer than\n the last release.\n github.com/babarot/teletext/releases\n\n" + strings.Replace(notes, "  installed", "", 1)},
		"updated": {func(n *News) {
			n.Out, n.Updated = release.Version{}, release.Updated{To: n.Running, Settings: []string{"scrollbar", "open.editor"}}
		}, " New settings in v0.2.0\n   scrollbar   , shows it\n   open.editor   in config.toml\n\n" + notes},
		"updated, without a key for the settings": {func(n *News) {
			n.Key, n.Updated = text.Line{}, release.Updated{To: n.Running, Settings: []string{"scrollbar"}}
		}, " New settings in v0.2.0\n   scrollbar   in the settings\n\n" + notes},
		"none":             {func(n *News) { n.Notes = nil }, " No release notes yet\n"},
		"none and reading": {func(n *News) { n.Notes, n.State = nil, Reading }, " Reading the notes of v0.3.0…\n\n"},
	} {
		t.Run(name, func(t *testing.T) {
			n := sample(t)
			tt.change(&n)
			if got := plain(n.Rows(look(t, 62))); got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

// TestNarrowRows has nothing be lost, whatever the width: only the break of a row
// takes a space away.
func TestNarrowRows(t *testing.T) {
	n := sample(t)
	n.State, n.Updated = Failed, release.Updated{To: n.Running, Settings: []string{"scrollbar", "open.editor"}}
	n.Newer = []release.Release{{Version: n.Out, Date: text.Const("2027-02-14"), Parts: []release.Part{item("Follow links", 31, 2)}}}
	bare := func(rows []Row) string {
		return strings.NewReplacer(" ", "", "\n", "").Replace(plain(rows))
	}
	whole := bare(n.Rows(look(t, 200)))
	for w := 1; w <= 100; w++ {
		l := look(t, w)
		rows := n.Rows(l)
		seen, links := map[ID]bool{}, 0
		for _, r := range rows {
			if r.Lines[0].Width() > w {
				t.Fatalf("a row of %d cells on %d: %q", r.Lines[0].Width(), w, r.Lines[0].Plain())
			}
			if seen[r.ID] {
				t.Fatalf("on %d two rows are %v", w, r.ID)
			}
			seen[r.ID] = true
			for _, p := range r.Places {
				links++
				if p.X < 0 || p.W < 1 || p.X+p.W > w {
					t.Errorf("on %d a place is %+v", w, p)
				}
				says := cells(l.Pen, r.Lines[0], p.X, p.W)
				if u := p.Target.(Link).URL; w > 12 && u != release.Page && u != "https://github.com/babarot/teletext/pull/"+strings.TrimPrefix(says, "#") { //nolint:errcheck // there is no other target
					t.Errorf("on %d a press on %q opens %s", w, says, u)
				}
			}
			if at := rows[Near(rows, r.ID)]; at.ID != r.ID {
				t.Errorf("near %v is %v", r.ID, at.ID)
			}
		}
		if w >= 12 {
			if got := bare(rows); got != whole {
				t.Fatalf("on %d it says\n%s", w, plain(rows))
			}
			if links < 3 {
				t.Errorf("on %d there are %d links", w, links)
			}
		}
	}
}

// cells is what is written in some cells of a line.
func cells(p draw.Pen, l draw.Line, x, w int) string {
	s, at := "", 0
	for _, r := range l.Runs() {
		if at >= x && at < x+w {
			s += r.Text.String()
		}
		at += p.Width(r.Text)
	}
	return s
}

// TestNear has the same be read when the newer notes come in above it.
func TestNear(t *testing.T) {
	n := sample(t)
	n.State = Reading
	before := n.Rows(look(t, 40))
	n.State = Here
	n.Newer = []release.Release{{Version: n.Out, Parts: []release.Part{item("Follow links", 31, 0)}}}
	after := n.Rows(look(t, 70))
	if got := Near(after, before[0].ID); got != 0 {
		t.Errorf("from the first row to %d", got)
	}
	for _, r := range before {
		if strings.Contains(r.Lines[0].Plain(), "Search") {
			if at := after[Near(after, r.ID)].Lines[0].Plain(); !strings.Contains(at, "Search") {
				t.Errorf("from the change to %q", at)
			}
		}
	}
}

func themed(t *testing.T) theme.Theme {
	t.Helper()
	th, err := theme.Choose(theme.Dark, "github-dark", "github-light", nil, theme.Terminal{})
	if err != nil {
		t.Fatal(err)
	}
	return th
}
