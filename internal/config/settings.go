package config

import (
	"slices"
	"strconv"
	"strings"

	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/theme"
)

// Settings are what the config file sets, each at its default when the file
// leaves it out. The values of a choice are those that All lists.
type Settings struct {
	Theme       Theme
	Text        Text
	Code        Code
	Table       TableStyle
	Details     Details
	FrontMatter string
	Images      Images
	Files       Files
	Tabs        Tabs
	Scrollbar   string
	StartSpace  bool
	EndSpace    bool
	Release     Release
	Fonts       Fonts
	Open        Open
	Search      Search

	// Themes are the themes of the user's own, by their names. Theme.Dark and
	// Theme.Light can name them too.
	Themes map[string]theme.Custom
	Keys   keymap.Map
}

// Theme is which colors to draw with. The fields are for theme.Choose.
type Theme struct{ Mode, Dark, Light string }

// Text is how the text of a document is laid out.
type Text struct {
	Width    int // in columns, or FullWidth
	Align    string
	Spacing  string
	Headings string
	URLs     bool
}

// FullWidth is the Text.Width of text as wide as the screen.
const FullWidth = 0

// MinWidth is the narrowest that text can be set.
const MinWidth = 20

// Code is how code blocks are drawn.
type Code struct {
	Frame         string
	Numbers, Wrap bool
}

// TableStyle is how tables are drawn.
type TableStyle struct{ Frame string }

// Details is how <details> are at first.
type Details struct{ Start string }

// Images is about pictures, with diagrams and math among them.
type Images struct {
	Size   string
	Remote bool
}

// Files is how several files are shown.
type Files struct{ View, OpenIn string }

// Tabs is the line of tabs. Underline is the line below it, and Fill whether the
// chosen one has a ground of its own.
type Tabs struct {
	Show, Sort                string
	Underline, UnderlineStyle string
	Fill                      bool
}

// Release is what teletext does about its own releases.
type Release struct{ Check bool }

// Fonts are the fonts of diagrams and math. An empty one is chosen by teletext.
type Fonts struct{ Latin, Japanese string }

// Open is the commands that open things outside teletext. An empty one leaves
// the choice to teletext.
type Open struct{ Editor, URL string }

// Search is about the search in a document.
type Search struct{ MigemoDict string }

// Default is every setting at its default.
func Default() Settings {
	return Settings{
		Theme:       Theme{Mode: theme.Auto, Dark: "terminal", Light: "terminal"},
		Text:        Text{Width: 100, Align: "center", Spacing: "normal", Headings: "underline"},
		Code:        Code{Frame: "bar", Wrap: true},
		Table:       TableStyle{Frame: "grid"},
		Details:     Details{Start: "auto"},
		FrontMatter: "folded",
		Images:      Images{Size: "normal", Remote: true},
		Files:       Files{View: "tabs", OpenIn: "new_tab"},
		Tabs:        Tabs{Show: "always", Sort: "none", Underline: "row", UnderlineStyle: "detached", Fill: false},
		Scrollbar:   "auto",
		StartSpace:  true,
		EndSpace:    true,
		Release:     Release{Check: true},
		Keys:        keymap.Default(),
	}
}

// Kind is what values a setting takes.
type Kind uint8

const (
	Choice  Kind = iota // one of Setting.Values
	Bool                // true or false
	Columns             // a whole number from MinWidth, or "full"
	String              // any text that Setting's own check takes
)

// Setting is one setting of the file but the keys, which keymap.Defs lists,
// and the themes. The checks of the file are made from it, and so can be
// whatever else has to know every setting: a reference, a schema, a screen to
// change them in.
type Setting struct {
	// Name is the table and the key, as in code.wrap, or the key alone for one
	// that is in no table.
	Name string
	Kind Kind
	// Values are those of a Choice, in the order to offer them. For theme.dark
	// and theme.light they are the built-in ones; see Choices.
	Values []string
	// Does tells what it does, in one line.
	Does string

	field func(*Settings) any // a *string, *bool or *int
	// check tells what is wrong with a String, and what to write instead.
	check func(string) (reason, didYouMean string)
}

// Choices are the values to offer for the setting, as Get returns them, with
// the themes that s has. There are none for a String.
func (d Setting) Choices(s Settings) []any {
	switch d.Kind {
	case Choice:
		var out []any
		for _, v := range d.values(s) {
			out = append(out, v)
		}
		return out
	case Bool:
		return []any{true, false}
	case Columns:
		return []any{60, 80, 100, 120, FullWidth}
	case String:
	}
	return nil
}

// values are all that a Choice can be in s.
func (d Setting) values(s Settings) []string {
	if d.Name != "theme.dark" && d.Name != "theme.light" {
		return d.Values
	}
	return slices.Concat(d.Values, themeNames(s))
}

// Table is a table of the file. The first one has no name: it is what is in no
// table, which has to be above all of them.
type Table struct{ Name, Does string }

// Tables are the tables of the file, in the order they are written.
func Tables() []Table {
	return []Table{
		{"", ""},
		{"theme", "The colors."},
		{"text", "How the text is laid out."},
		{"code", "How code blocks are drawn."},
		{"table", "How tables are drawn."},
		{"details", "Parts of a document that fold, which are <details> in HTML."},
		{"images", "Pictures, diagrams and math."},
		{"files", "How several files are shown."},
		{"tabs", "The line of tabs."},
		{"release", "New versions of teletext."},
		{"fonts", "The fonts of diagrams and math, by the name of their family."},
		{"open", "The commands that open a file or a URL."},
		{"search", "The search in a document."},
		{keymap.Table, "The keys."},
	}
}

// All is every setting but the keys and the themes, in the order they are
// written.
func All() []Setting {
	return []Setting{
		{Name: "front_matter", Kind: Choice, Values: []string{"folded", "shown", "hidden"},
			Does:  "The YAML or TOML at the top of a document.",
			field: func(s *Settings) any { return &s.FrontMatter }},
		{Name: "scrollbar", Kind: Choice, Values: []string{"auto", "always", "never"},
			Does:  "When to show the scrollbar: auto shows it while the text moves.",
			field: func(s *Settings) any { return &s.Scrollbar }},
		{Name: "start_space", Kind: Bool,
			Does:  "Leave two blank lines above the start of a document, on a screen that is not narrow or low.",
			field: func(s *Settings) any { return &s.StartSpace }},
		{Name: "end_space", Kind: Bool,
			Does:  "Leave space below the end of a document, so that its last lines can be read higher up.",
			field: func(s *Settings) any { return &s.EndSpace }},

		{Name: "theme.mode", Kind: Choice, Values: []string{theme.Auto, theme.Dark, theme.Light},
			Does:  "Which theme to use: auto follows the background of the terminal, dark and light keep to one.",
			field: func(s *Settings) any { return &s.Theme.Mode }},
		{Name: "theme.dark", Kind: Choice, Values: theme.DarkNames(),
			Does:  "The theme on a dark background, or one of [themes]. terminal is the colors of the terminal itself.",
			field: func(s *Settings) any { return &s.Theme.Dark }},
		{Name: "theme.light", Kind: Choice, Values: theme.LightNames(),
			Does:  "The theme on a light background, or one of [themes].",
			field: func(s *Settings) any { return &s.Theme.Light }},

		{Name: "text.width", Kind: Columns,
			Does:  "The columns of the text at most.",
			field: func(s *Settings) any { return &s.Text.Width }},
		{Name: "text.align", Kind: Choice, Values: []string{"left", "center"},
			Does:  "Where the text is on a wider screen.",
			field: func(s *Settings) any { return &s.Text.Align }},
		{Name: "text.spacing", Kind: Choice, Values: []string{"compact", "normal", "relaxed"},
			Does:  "The blank lines between blocks: only above headings, one, or two.",
			field: func(s *Settings) any { return &s.Text.Spacing }},
		{Name: "text.headings", Kind: Choice, Values: []string{"underline", "band", "hashes", "plain"},
			Does:  "How headings look: with a line below, on a ground of their own, with # before them, or only bold.",
			field: func(s *Settings) any { return &s.Text.Headings }},
		{Name: "text.urls", Kind: Bool,
			Does:  "Show the URL after a link.",
			field: func(s *Settings) any { return &s.Text.URLs }},

		{Name: "code.frame", Kind: Choice, Values: []string{"bar", "box", "fill", "none"},
			Does:  "What is around code: a bar at its left, a frame, a ground of its own, or nothing.",
			field: func(s *Settings) any { return &s.Code.Frame }},
		{Name: "code.numbers", Kind: Bool,
			Does:  "Number the lines of code.",
			field: func(s *Settings) any { return &s.Code.Numbers }},
		{Name: "code.wrap", Kind: Bool,
			Does:  "Wrap long lines of code. Without it they are cut, and scroll sideways.",
			field: func(s *Settings) any { return &s.Code.Wrap }},

		{Name: "table.frame", Kind: Choice, Values: []string{"grid", "lines", "none"},
			Does:  "The lines of a table: all, only at its top, below its head and at its bottom, or none.",
			field: func(s *Settings) any { return &s.Table.Frame }},

		{Name: "details.start", Kind: Choice, Values: []string{"auto", "open", "closed"},
			Does:  "How they are at first: auto opens those that the document says are open.",
			field: func(s *Settings) any { return &s.Details.Start }},

		{Name: "images.size", Kind: Choice, Values: []string{"small", "normal", "large"},
			Does:  "The size of diagrams and math, which goes with that of the terminal's font.",
			field: func(s *Settings) any { return &s.Images.Size }},
		{Name: "images.remote", Kind: Bool,
			Does:  "Get pictures from the web.",
			field: func(s *Settings) any { return &s.Images.Remote }},

		{Name: "files.view", Kind: Choice, Values: []string{"tabs", "sidebar", "overlay"},
			Does:  "How to go from file to file: tabs at the top, a tree at the left, or a tree that opens over the text.",
			field: func(s *Settings) any { return &s.Files.View }},
		{Name: "files.open_in", Kind: Choice, Values: []string{"new_tab", "same_tab"},
			Does:  "Where a file opens that is chosen in the tree or a list.",
			field: func(s *Settings) any { return &s.Files.OpenIn }},

		{Name: "tabs.show", Kind: Choice, Values: []string{"always", "auto"},
			Does:  "When to show the tabs: auto shows them when there are two or more.",
			field: func(s *Settings) any { return &s.Tabs.Show }},
		{Name: "tabs.sort", Kind: Choice, Values: []string{"none", "name"},
			Does:  "The order of the tabs at first: as the files were given, or by name.",
			field: func(s *Settings) any { return &s.Tabs.Sort }},
		{Name: "tabs.underline", Kind: Choice, Values: []string{"none", "active", "row"},
			Does:  "The line below the tabs: none, only below the active one, or across the row.",
			field: func(s *Settings) any { return &s.Tabs.Underline }},
		{Name: "tabs.underline_style", Kind: Choice, Values: []string{"attached", "detached"},
			Does:  "Where that line is: attached to the tabs, or detached, with a gap.",
			field: func(s *Settings) any { return &s.Tabs.UnderlineStyle }},
		{Name: "tabs.fill", Kind: Bool,
			Does:  "Fill the active tab with a color. Without it, only its text is colored.",
			field: func(s *Settings) any { return &s.Tabs.Fill }},

		{Name: "release.check", Kind: Bool,
			Does:  "Ask GitHub once a day whether there is a new version.",
			field: func(s *Settings) any { return &s.Release.Check }},

		{Name: "fonts.latin", Kind: String, check: checkFont,
			Does:  "The font of Latin letters in diagrams, and of Japanese characters as well where it has them. Empty, it is Helvetica or Arial, the first that this computer has. Formulas have a font of their own, which comes with teletext.",
			field: func(s *Settings) any { return &s.Fonts.Latin }},
		{Name: "fonts.japanese", Kind: String, check: checkFont,
			Does:  "The font of the Japanese characters in diagrams and formulas that fonts.latin does not have. Empty, it is IBM Plex Sans JP or Hiragino Kaku Gothic, the first that this computer has.",
			field: func(s *Settings) any { return &s.Fonts.Japanese }},

		{Name: "open.editor", Kind: String, check: checkEditor,
			Does:  "The command that opens a file at a line, such as code -g {file}:{line}. In quotes with other words, as in sh -c '…', they are \"$TELETEXT_FILE\" and \"$TELETEXT_LINE\". Empty, it is $VISUAL or $EDITOR.",
			field: func(s *Settings) any { return &s.Open.Editor }},
		{Name: "open.url", Kind: String, check: checkURLOpener,
			Does:  "The command that opens a URL, in place of {url}. Empty, teletext chooses one.",
			field: func(s *Settings) any { return &s.Open.URL }},

		{Name: "search.migemo_dict", Kind: String, check: checkPath,
			Does:  "The dictionary for finding Japanese text by Latin letters, as a full path or one from ~/. Empty, there is no such search.",
			field: func(s *Settings) any { return &s.Search.MigemoDict }},
	}
}

// keysOf are the names in a table. In that without a name are the tables too.
func keysOf(table string) []string {
	var out []string
	for _, d := range All() {
		if t, k := d.split(); t == table {
			out = append(out, k)
		}
	}
	if table == "" {
		for _, t := range Tables() {
			if t.Name != "" {
				out = append(out, t.Name)
			}
		}
		out = append(out, themesTable)
	}
	return out
}

// widthText is a number of columns as the file has it.
func widthText(n int) string {
	if n == FullWidth {
		return `"full"`
	}
	return strconv.Itoa(n)
}

// split is the table of the setting, which is empty for one in none, and its
// key there.
func (d Setting) split() (table, key string) {
	if table, key, ok := strings.Cut(d.Name, "."); ok {
		return table, key
	}
	return "", d.Name
}

// path is the names that lead to the setting in the file.
func (d Setting) path() []string { return strings.Split(d.Name, ".") }
