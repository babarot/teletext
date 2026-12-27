// Package theme holds the built-in themes, and gives every color by where it
// is used: a heading, the chosen tab, a keyword. The drawing code asks for a
// use and never for a hue.
//
// A theme is a dozen colors, and the rest are mixed from them, such as the
// ground of a code block from the background and the text. A theme of the
// user's own is a built-in one with some of the colors changed. What it leaves
// out follows from what it has, and can be read on the ground it stands on.
package theme

import (
	"cmp"
	"fmt"
	"image/color"
	"slices"

	"github.com/charmbracelet/x/ansi"
)

// Theme is every color of the screen. A nil color is the terminal's own: as
// a text color its text, and as the ground of Page its background.
type Theme struct {
	Name string
	// Dark tells which kind of background it has, also where that is the
	// terminal's.
	Dark bool

	Page Fill // the whole screen, and the text on it

	Heading color.Color
	Accent  color.Color // what can be pressed, marks of a list, the chosen one
	Link    color.Color
	Muted   color.Color // what matters less

	Code      Fill // `code` in a sentence
	CodeBlock Fill
	Kbd, Mark Fill // the HTML tags of these names
	Syntax    Syntax
	Alert     Alert

	Added, Deleted color.Color // lines of a diff
	Error          color.Color
	Changed        color.Color // a setting not saved, a file that changed
	Alarm          Fill        // what is wrong, on a ground of the color of an error

	Match, MatchCurrent Fill        // what was searched for, and the one gone to
	Chosen              color.Color // the ground of text chosen with the mouse

	// Tab has no ground of its own, that is a nil one, unless a theme gives it
	// one.
	Tab, TabActive Fill
	Button         Fill
	Selected       Fill // the chosen row of a list
	Popup          Fill

	Frame        color.Color // of a popup and of code in a box
	Line         color.Color // rules and the lines of tables
	Faint        color.Color // lines that are to be seen less
	Thumb, Track color.Color // the scrollbar

	// HeadingRules has a thin rule below the headings of the first two levels,
	// and CodeFilled a ground for code blocks in the place of the bar at their
	// left.
	HeadingRules, CodeFilled bool

	Diagram Diagram

	// Back and Front are the background and the text as they are, also where
	// they are left to the terminal, to mix others with. BackKnown is unset
	// while Back is a guess.
	Back, Front color.RGBA
	BackKnown   bool

	numbered [16]color.RGBA // what the terminal's colors are, as far as known
}

// Fill is a ground with the color for the text on it.
type Fill struct{ Ground, Text color.Color }

// Syntax are the colors of code. What has none here is drawn as text.
type Syntax struct{ Keyword, String, Number, Function, Comment color.Color }

// Alert are the colors of the five kinds of alert.
type Alert struct{ Note, Tip, Important, Warning, Caution color.Color }

// Diagram are the colors that diagrams and math are drawn with. They are
// pixels, so none is left to the terminal.
type Diagram struct {
	Back, Text, Muted, Line, Frame, Surface, SurfaceAlt color.RGBA
}

// RGB is what c looks like: one that is left to the terminal is as the
// terminal told it, or a guess.
func (t *Theme) RGB(c color.Color) color.RGBA {
	switch c := c.(type) {
	case nil:
		return t.Front
	case ansi.BasicColor:
		return t.numbered[c]
	}
	return opaque(c)
}

// Terminal is what the terminal told of its colors. What it did not tell,
// or not yet, is nil or false.
type Terminal struct {
	// SchemeKnown tells that the terminal said whether it is dark, and
	// SchemeDark what it said.
	SchemeKnown, SchemeDark bool
	Background, Foreground  color.Color
	ANSI                    [16]color.Color
}

// Dark reports whether the terminal is dark: by what it said, else by its
// background. One that tells neither is taken as dark, as most are.
func (t Terminal) Dark() bool {
	switch {
	case t.SchemeKnown:
		return t.SchemeDark
	case t.Background != nil:
		return isDark(opaque(t.Background))
	}
	return true
}

// told reports whether Dark is more than a guess.
func (t Terminal) told() bool { return t.SchemeKnown || t.Background != nil }

// The modes of Choose.
const (
	Auto  = "auto"
	Dark  = "dark"
	Light = "light"
)

// Custom is a theme of the user's own: a built-in one with other colors, by
// their names in ColorKeys.
type Custom struct {
	Base   string // terminal when empty
	Colors map[string]color.RGBA
}

// ColorKeys are the names of the colors a Custom can have.
func ColorKeys() []string {
	return []string{
		"text", "background", "heading", "link", "muted", "code", "keyword", "string", "number", "function",
		"tab_active", "tab_active_bg", "tab", "tab_bg", "button", "button_bg", "selected", "selected_bg", "line",
	}
}

// Choose makes the theme to draw with: the one named dark or the one named
// light, by the mode, and in Auto by the terminal. A name is that of a built-in
// theme of that side, or one in custom. It asks the terminal nothing. Choose
// again when an answer comes or changes.
//
// The theme called terminal has the terminal's own colors. It follows what the
// terminal said it is even against the mode, since those colors can be read on
// its own background only.
func Choose(mode, dark, light string, custom map[string]Custom, t Terminal) (Theme, error) {
	onDark := t.Dark()
	switch mode {
	case Auto:
	case Dark:
		onDark = true
	case Light:
		onDark = false
	default:
		return Theme{}, fmt.Errorf("no theme mode is called %q", mode)
	}
	name, side, ps := light, Light, lightPalettes()
	if onDark {
		name, side, ps = dark, Dark, darkPalettes()
	}
	c, own := custom[name]
	base := name
	if own {
		if base = c.Base; base == "" {
			base = terminalName
		}
		if base != terminalName { // it can be made from one of the other side
			ps = slices.Concat(darkPalettes(), lightPalettes())
		}
	}
	if base == terminalName && t.told() {
		ps = lightPalettes()
		if t.Dark() {
			ps = darkPalettes()
		}
	}
	p, ok := find(ps, base)
	if !ok {
		return Theme{}, fmt.Errorf("no %s theme is called %q", side, name)
	}
	var i inks
	if base == terminalName {
		i = terminalInks(&p, t)
	} else {
		i = p.inks()
	}
	return build(name, p, i, c.Colors, base == terminalName, t), nil
}

// ink is a text color as it looks, and as it is given out: by its number, or as
// nil, where it is left to the terminal.
type ink struct {
	real  color.RGBA
	shown color.Color
}

func plain(c color.RGBA) ink { return ink{c, c} }

type inks struct {
	fg, dim, red, green, yellow, blue, magenta, cyan ink
}

func (p palette) inks() inks {
	return inks{plain(p.fg), plain(p.dim), plain(p.red), plain(p.green), plain(p.yellow), plain(p.blue), plain(p.magenta), plain(p.cyan)}
}

// faintest is the least contrast that muted text has on the page.
const faintest = 2.8

// terminalInks are the terminal's own colors, by number, so that the terminal
// draws them as everywhere else. What is mixed takes the real colors: those
// that the terminal told are put into p.
func terminalInks(p *palette, t Terminal) inks {
	for i, c := range map[int]*color.RGBA{
		1: &p.red, 2: &p.green, 3: &p.yellow, 4: &p.blue, 5: &p.magenta, 6: &p.cyan, 8: &p.dim,
	} {
		if t.ANSI[i] != nil {
			*c = opaque(t.ANSI[i])
		}
	}
	// Terminals that keep their background to themselves can tell the sixteen
	// colors, and the first and the last are most often near it.
	bg, fg := t.ANSI[0], t.ANSI[7]
	if !isDark(p.bg) {
		bg, fg = t.ANSI[15], t.ANSI[0]
	}
	for _, c := range []struct {
		to   *color.RGBA
		from []color.Color
	}{{&p.bg, []color.Color{t.Background, bg}}, {&p.fg, []color.Color{t.Foreground, fg}}} {
		if i := slices.IndexFunc(c.from, func(c color.Color) bool { return c != nil }); i >= 0 {
			*c.to = opaque(c.from[i])
		}
	}
	dim := ink{p.dim, ansi.BrightBlack}
	if contrast(p.dim, p.bg) < faintest {
		// Some terminals make it nearly their background.
		for share := 0.5; share >= 0; share -= 0.05 {
			if dim = plain(Mix(p.fg, p.bg, share)); contrast(dim.real, p.bg) >= faintest {
				break
			}
		}
	}
	return inks{
		fg: ink{p.fg, nil}, dim: dim, red: ink{p.red, ansi.Red}, green: ink{p.green, ansi.Green}, yellow: ink{p.yellow, ansi.Yellow},
		blue: ink{p.blue, ansi.Blue}, magenta: ink{p.magenta, ansi.Magenta}, cyan: ink{p.cyan, ansi.Cyan},
	}
}

// enough is the contrast that text needs on a ground of its own. The 4.5 asked
// of web pages would put black on the blue of most terminals, where the
// background of a light screen, at 3 to 4, is the easier one to read.
const enough = 3

// build makes the theme from its colors and from those that the user set.
func build(name string, p palette, i inks, set map[string]color.RGBA, terminal bool, t Terminal) Theme {
	numbered := [16]color.RGBA{1: p.red, 2: p.green, 3: p.yellow, 4: p.blue, 5: p.magenta, 6: p.cyan, 8: p.dim}
	bg, moved := p.bg, false
	if c, ok := set["background"]; ok {
		bg, moved = c, true
	}

	fg := i.fg
	if c, ok := set["text"]; ok {
		fg = plain(c)
	}
	// readable is want where it can be read on ground, else what differs from
	// the ground most.
	readable := func(ground color.RGBA, want ink) ink {
		if contrast(want.real, ground) >= enough {
			return want
		}
		return slices.MaxFunc([]ink{plain(bg), fg, plain(black), plain(white)}, func(a, b ink) int {
			return cmp.Compare(contrast(a.real, ground), contrast(b.real, ground))
		})
	}
	// on is the text color of that key on a ground: as the user set it, or want
	// if it can be read there.
	on := func(key string, ground color.RGBA, want ink) color.Color {
		if c, ok := set[key]; ok {
			return c
		}
		return readable(ground, want).shown
	}
	// pen is a color of text on the page. The built-in ones were chosen for
	// their own background.
	pen := func(key string, want ink) ink {
		if c, ok := set[key]; ok {
			return plain(c)
		}
		if moved {
			return readable(bg, want)
		}
		return want
	}
	fg = pen("text", fg)
	mixed := func(share float64) color.RGBA { return Mix(bg, fg.real, share) }
	ground := func(key string, or color.RGBA) color.RGBA {
		if c, ok := set[key]; ok {
			return c
		}
		return or
	}

	gh := p.github
	heading, accent, link, code := i.blue, i.blue, i.cyan, i.cyan
	keyword, str, number, function := i.magenta, i.green, i.yellow, i.blue
	codeGround, blockGround, kbdGround, markGround := mixed(0.10), mixed(0.055), mixed(0.20), Mix(bg, i.yellow.real, 0.35)
	diagramLine := i.blue
	if gh != nil {
		heading, link, code = fg, i.blue, fg
		keyword, str, number, function = plain(gh.keyword), plain(gh.str), plain(gh.number), plain(gh.function)
		diagramLine = i.dim
		if !moved { // they went with the old background
			codeGround, blockGround, kbdGround, markGround = gh.code, gh.block, gh.block, gh.mark
		}
	}
	heading, link, muted := pen("heading", heading), pen("link", link), pen("muted", i.dim)
	accent = pen("", accent)
	if _, ok := set["heading"]; ok {
		accent = heading
		if gh == nil {
			diagramLine = heading
		}
	}
	tab := pen("tab", muted)
	if _, ok := set["muted"]; ok && set["tab"] == (color.RGBA{}) {
		tab = readable(bg, muted) // it was not chosen for the tabs
	}
	yellow, red, green := pen("", i.yellow), pen("", i.red), pen("", i.green)

	th := Theme{
		Name: name, Dark: isDark(bg),
		Page:    Fill{bg, fg.shown},
		Heading: heading.shown, Accent: accent.shown, Link: link.shown, Muted: muted.shown,
		Code:      Fill{codeGround, on("code", codeGround, code)},
		CodeBlock: Fill{blockGround, readable(blockGround, fg).shown},
		Kbd:       Fill{kbdGround, readable(kbdGround, fg).shown},
		Mark:      Fill{markGround, readable(markGround, fg).shown},
		Syntax: Syntax{
			Keyword: pen("keyword", keyword).shown, String: pen("string", str).shown, Number: pen("number", number).shown,
			Function: pen("function", function).shown, Comment: muted.shown,
		},
		Alert: Alert{Note: pen("", i.blue).shown, Tip: green.shown, Important: pen("", i.magenta).shown, Warning: yellow.shown, Caution: red.shown},
		Added: green.shown, Deleted: red.shown, Error: red.shown, Changed: yellow.shown,

		Alarm:        Fill{red.shown, readable(red.real, plain(bg)).shown},
		MatchCurrent: Fill{yellow.shown, readable(yellow.real, plain(bg)).shown},
		Chosen:       Mix(bg, accent.real, 0.4),

		Tab:   Fill{nil, tab.shown},
		Frame: mixed(0.35), Line: mixed(0.35), Faint: mixed(0.25), Thumb: muted.shown, Track: mixed(0.25),
		HeadingRules: gh != nil, CodeFilled: gh != nil,
		Diagram: Diagram{
			Back: bg, Text: fg.real, Muted: muted.real, Line: pen("", diagramLine).real,
			Frame: mixed(0.5), Surface: mixed(0.08), SurfaceAlt: mixed(0.16),
		},
		Back: bg, Front: fg.real, BackKnown: !terminal || moved || t.Background != nil,
		numbered: numbered,
	}
	if terminal && !moved {
		th.Page.Ground = nil
	}
	if gh != nil {
		th.Line = p.line
	}
	match := Mix(bg, i.yellow.real, 0.35)
	th.Match = Fill{match, readable(match, fg).shown}
	th.TabActive = Fill{accent.shown, on("tab_active", accent.real, plain(bg))}
	if c, ok := set["tab_active_bg"]; ok {
		th.TabActive = Fill{c, on("tab_active", c, plain(bg))}
	}
	if c, ok := set["tab_bg"]; ok {
		th.Tab = Fill{c, on("tab", c, muted)}
	}
	button, selected, popup := ground("button_bg", mixed(0.16)), ground("selected_bg", mixed(0.18)), mixed(0.05)
	th.Button = Fill{button, on("button", button, fg)}
	th.Selected = Fill{selected, on("selected", selected, fg)}
	th.Popup = Fill{popup, readable(popup, fg).shown}
	if c, ok := set["line"]; ok {
		th.Frame, th.Line, th.Thumb = c, c, c
		th.Track, th.Faint = Mix(bg, c, 0.35), Mix(bg, c, 0.6)
	}
	return th
}
