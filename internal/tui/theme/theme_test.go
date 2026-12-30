package theme

import (
	"fmt"
	"image/color"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func choose(t *testing.T, mode, dark, light string, custom map[string]Custom, term Terminal) Theme {
	t.Helper()
	th, err := Choose(mode, dark, light, custom, term)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

// on is the theme of that name, on a terminal of its own side.
func on(t *testing.T, name string) Theme {
	t.Helper()
	if slices.Contains(DarkNames(), name) {
		return choose(t, Dark, name, terminalName, nil, Terminal{SchemeKnown: true, SchemeDark: true})
	}
	return choose(t, Light, terminalName, name, nil, Terminal{SchemeKnown: true})
}

func hex(c color.Color) string {
	switch c := c.(type) {
	case nil:
		return "none"
	case ansi.BasicColor:
		return fmt.Sprint(int(c))
	}
	v := opaque(c)
	return fmt.Sprintf("#%02x%02x%02x", v.R, v.G, v.B)
}

func hexes(cs ...color.Color) string {
	var out []string
	for _, c := range cs {
		out = append(out, hex(c))
	}
	return strings.Join(out, " ")
}

// terminals are colors that terminals are really set to, dark and light.
func terminals() map[string][2]Terminal {
	of := func(dark bool, bg, fg, dim, red, green, yellow, blue, magenta, cyan string) Terminal {
		t := Terminal{SchemeKnown: true, SchemeDark: dark, Background: rgb(bg), Foreground: rgb(fg)}
		for i, c := range map[int]string{1: red, 2: green, 3: yellow, 4: blue, 5: magenta, 6: cyan, 8: dim} {
			t.ANSI[i] = rgb(c)
		}
		return t
	}
	return map[string][2]Terminal{
		"Tomorrow": {
			of(true, "#1d1f21", "#c5c8c6", "#7c7f7c", "#cc6666", "#b5bd68", "#f0c674", "#81a2be", "#b294bb", "#8abeb7"),
			of(false, "#ffffff", "#4d4d4c", "#8e908c", "#c82829", "#718c00", "#a87900", "#4271ae", "#8959a8", "#3e999f")},
		"Tokyo Night": {
			of(true, "#1a1b26", "#c0caf5", "#6b7394", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#73daca"),
			of(false, "#e1e2e7", "#3760bf", "#7a83ad", "#f52a65", "#587539", "#8c6c3e", "#2e7de9", "#9854f1", "#118c74")},
		"GitHub": {
			of(true, "#0d1117", "#f0f6fc", "#9198a1", "#f85149", "#3fb950", "#d29922", "#4493f8", "#ab7df8", "#79c0ff"),
			of(false, "#ffffff", "#1f2328", "#59636e", "#d1242f", "#1a7f37", "#9a6700", "#0969da", "#8250df", "#0550ae")},
		"Black and white": {
			of(true, "#000000", "#e6e6e6", "#8a8a8a", "#ff6b68", "#5fd75f", "#ffd75f", "#6cb0ff", "#d787ff", "#5fd7d7"),
			of(false, "#ffffff", "#000000", "#767676", "#c00000", "#007a00", "#8a6d00", "#0050d0", "#8a2ba0", "#007a87")},
		// Its bright black is all but its dark background
		"Solarized": {
			of(true, "#002b36", "#93a1a1", "#073642", "#dc322f", "#859900", "#b58900", "#268bd2", "#d33682", "#2aa198"),
			of(false, "#fdf6e3", "#586e75", "#93a1a1", "#dc322f", "#859900", "#b58900", "#268bd2", "#d33682", "#2aa198")},
		"One": {
			of(true, "#282c34", "#abb2bf", "#7f848e", "#e06c75", "#98c379", "#e5c07b", "#61afef", "#c678dd", "#56b6c2"),
			of(false, "#fafafa", "#383a42", "#8a8b91", "#e45649", "#50a14f", "#c18401", "#4078f2", "#a626a4", "#0184bc")},
		"Rosé Pine": {
			of(true, "#191724", "#e0def4", "#7b7795", "#eb6f92", "#3e8fb0", "#f6c177", "#9ccfd8", "#c4a7e7", "#ebbcba"),
			of(false, "#faf4ed", "#575279", "#8a8599", "#b4637a", "#286983", "#ea9d34", "#56949f", "#907aa9", "#d7827e")},
		"Everforest": {
			of(true, "#2d353b", "#d3c6aa", "#859289", "#e67e80", "#a7c080", "#dbbc7f", "#7fbbb3", "#d699b6", "#83c092"),
			of(false, "#fdf6e3", "#5c6a72", "#8a9689", "#f85552", "#8da101", "#dfa000", "#3a94c5", "#df69ba", "#35a77c")},
	}
}

// checkReadable checks that the text and the muted text can be read on the
// page, and the text of everything that has a ground of its own on that.
func checkReadable(t *testing.T, name string, th Theme) {
	t.Helper()
	page := th.Back
	for what, least := range map[string]float64{"text": 4, "muted": faintest} {
		c := map[string]color.Color{"text": th.Page.Text, "muted": th.Muted}[what]
		if got := contrast(th.RGB(c), page); got < least {
			t.Errorf("%s: %s has a contrast of %.2f on the page, want %.1f", name, what, got, least)
		}
	}
	for what, f := range map[string]Fill{
		"code": th.Code, "a code block": th.CodeBlock, "kbd": th.Kbd, "mark": th.Mark, "a match": th.Match, "the match gone to": th.MatchCurrent,
		"the chosen tab": th.TabActive, "a button": th.Button, "the chosen row": th.Selected, "a popup": th.Popup, "an alarm": th.Alarm,
	} {
		if f.Ground == nil {
			t.Errorf("%s: %s has no ground", name, what)
			continue
		}
		if got := contrast(th.RGB(f.Text), th.RGB(f.Ground)); got < enough {
			t.Errorf("%s: %s has a contrast of %.2f", name, what, got)
		}
	}
}

// TestMutedInAPopup has what stands back there be read as well.
func TestMutedInAPopup(t *testing.T) {
	check := func(name string, th Theme) {
		if got := contrast(th.RGB(th.Muted), th.RGB(th.Popup.Ground)); got < 2.5 {
			t.Errorf("%s: muted has a contrast of %.2f in a popup", name, got)
		}
	}
	for _, name := range slices.Concat(DarkNames(), LightNames()) {
		check(name, on(t, name))
	}
	for name, sides := range terminals() {
		for _, term := range sides {
			check(fmt.Sprintf("%s, dark %t", name, term.SchemeDark), choose(t, Auto, terminalName, terminalName, nil, term))
		}
	}
}

func TestEveryPaletteIsReadable(t *testing.T) {
	for _, name := range slices.Concat(DarkNames(), LightNames()) {
		th := on(t, name)
		if th.Name != name {
			t.Errorf("%s is called %s", name, th.Name)
		}
		checkReadable(t, name, th)
	}
	for name, sides := range terminals() {
		for _, term := range sides {
			checkReadable(t, fmt.Sprintf("%s, dark %t", name, term.SchemeDark), choose(t, Auto, terminalName, terminalName, nil, term))
		}
	}
}

func TestChooseSide(t *testing.T) {
	saysDark, saysLight := Terminal{SchemeKnown: true, SchemeDark: true}, Terminal{SchemeKnown: true}
	for _, tt := range []struct {
		name, mode string
		term       Terminal
		want       string
	}{
		{"no answer", Auto, Terminal{}, "nord"},
		{"says dark", Auto, saysDark, "nord"},
		{"says light", Auto, saysLight, "github-light"},
		{"a dark background", Auto, Terminal{Background: rgb("#002b36")}, "nord"},
		{"a light background", Auto, Terminal{Background: rgb("#fdf6e3")}, "github-light"},
		{"what it says goes before its background", Auto, Terminal{SchemeKnown: true, SchemeDark: true, Background: white}, "nord"},
		{"light on dark", Light, saysDark, "github-light"},
		{"dark on light", Dark, saysLight, "nord"},
	} {
		th := choose(t, tt.mode, "nord", "github-light", nil, tt.term)
		if th.Name != tt.want || th.Dark != (tt.want == "nord") {
			t.Errorf("%s: chose %s, dark %t; want %s", tt.name, th.Name, th.Dark, tt.want)
		}
		if th.Page.Ground != th.Back {
			t.Errorf("%s: the page is %v, not that of the theme", tt.name, th.Page.Ground)
		}
	}
	for _, tt := range [][3]string{{"dim", "nord", "github-light"}, {Dark, "github-light", "github-light"}, {Light, "nord", "nord"}, {Auto, "mine", "mine"}} {
		if th, err := Choose(tt[0], tt[1], tt[2], nil, Terminal{}); err == nil {
			t.Errorf("Choose(%q) = %s, want an error", tt, th.Name)
		}
	}
}

// The terminal's own colors are left to it, by number, where nothing has to be
// mixed, and its background is not painted.
func TestTerminalByNumber(t *testing.T) {
	th := choose(t, Auto, terminalName, terminalName, nil, Terminal{})
	got := hexes(th.Page.Ground, th.Page.Text, th.Heading, th.Accent, th.Link, th.Muted, th.Tab.Ground, th.Tab.Text, th.TabActive.Ground, th.Thumb,
		th.Syntax.Keyword, th.Syntax.String, th.Syntax.Number, th.Syntax.Function, th.Syntax.Comment,
		th.Alert.Note, th.Alert.Tip, th.Alert.Important, th.Alert.Warning, th.Alert.Caution, th.Error, th.Changed)
	if want := "none none 4 4 6 8 none 8 4 8 5 2 3 4 8 4 2 5 3 1 1 3"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if th.BackKnown {
		t.Error("the background is known though nothing told it")
	}
	// Fixing the mode does not change them: they can be read on the terminal's
	// own background only.
	light := terminals()["Tomorrow"][1]
	if a, b := choose(t, Dark, terminalName, terminalName, nil, light), choose(t, Auto, terminalName, terminalName, nil, light); !reflect.DeepEqual(a, b) {
		t.Error("the mode changes the terminal's own colors")
	}
}

// A terminal set to the colors of a theme, and that theme, look the same.
func TestTerminalColorsAndThemesAreAlike(t *testing.T) {
	for name, themes := range map[string][2]string{"Tokyo Night": {"tokyonight", "tokyonight-day"}, "GitHub": {"github-dark", "github-light"}} {
		for i, term := range terminals()[name] {
			own, named := choose(t, Auto, terminalName, terminalName, nil, term), on(t, themes[i])
			if own.Back != named.Back || own.Front != named.Front || own.RGB(own.Accent) != named.RGB(named.Accent) || own.RGB(own.Muted) != named.RGB(named.Muted) {
				t.Errorf("%s: %s and %s", themes[i], hexes(own.Back, own.Front, own.RGB(own.Accent)), hexes(named.Back, named.Front, named.Accent))
			}
		}
	}
}

// colorsOf are all colors of a theme that are not left to the terminal.
func colorsOf(th Theme) map[string]string {
	out := map[string]string{}
	var walk func(name string, v reflect.Value)
	walk = func(name string, v reflect.Value) {
		for i := range v.NumField() {
			f, field := v.Field(i), v.Type().Field(i)
			if !field.IsExported() {
				continue
			}
			switch c := f.Interface().(type) {
			case color.RGBA:
				out[name+field.Name] = hex(c)
			case ansi.BasicColor, string, bool, nil:
			default:
				if f.Kind() == reflect.Struct {
					walk(name+field.Name+".", f)
				}
			}
		}
	}
	walk("", reflect.ValueOf(th))
	return out
}

// Nothing of a dark screen is left after the terminal turned light: the mixed
// colors come from the new background too.
func TestLightAndDarkFollow(t *testing.T) {
	for name, sides := range terminals() {
		for _, theme := range [][2]string{{terminalName, terminalName}, {"tokyonight", "tokyonight-day"}, {"github-dark", "github-light"}} {
			was := colorsOf(choose(t, Auto, theme[0], theme[1], nil, sides[0]))
			is := colorsOf(choose(t, Auto, theme[0], theme[1], nil, sides[1]))
			for _, part := range slices.Sorted(maps.Keys(is)) {
				// Solarized has the same blue on both sides
				if name == "Solarized" && theme[0] == terminalName && part == "Diagram.Line" {
					continue
				}
				if was[part] == is[part] && is[part] != "#000000" && is[part] != "#ffffff" {
					t.Errorf("%s, %s: %s is still %s", name, theme[1], part, is[part])
				}
			}
		}
	}
}

// The looks of GitHub, as github-markdown-css has them.
func TestGitHub(t *testing.T) {
	for name, want := range map[string]string{
		"github-light": "#ffffff #1f2328 #1f2328 #0969da #59636e #1f2328 #eff1f2 #f6f8fa #d1d9e0 #fff8c5 #cf222e #0a3069 #0550ae #6639ba #0969da #ffffff",
		"github-dark":  "#0d1117 #f0f6fc #f0f6fc #4493f8 #9198a1 #f0f6fc #1f242b #151b23 #3d444d #272215 #ff7b72 #a5d6ff #79c0ff #d2a8ff #4493f8 #0d1117",
	} {
		th := on(t, name)
		got := hexes(th.Page.Ground, th.Page.Text, th.Heading, th.Link, th.Muted, th.Code.Text, th.Code.Ground, th.CodeBlock.Ground, th.Line, th.Mark.Ground,
			th.Syntax.Keyword, th.Syntax.String, th.Syntax.Number, th.Syntax.Function, th.TabActive.Ground, th.TabActive.Text)
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
		if !th.HeadingRules || !th.CodeFilled {
			t.Errorf("%s has no rules below its headings, or bars at its code", name)
		}
	}
	if th := on(t, "nord"); th.HeadingRules || th.CodeFilled {
		t.Error("nord looks like GitHub")
	}
}

// What is written is used as it is, and what is left out follows from it.
func TestCustom(t *testing.T) {
	dark := Terminal{SchemeKnown: true, SchemeDark: true, Background: rgb("#101010")}
	mine := func(base string, colors ...string) Theme {
		c := Custom{Base: base, Colors: map[string]color.RGBA{}}
		for i := 0; i < len(colors); i += 2 {
			c.Colors[colors[i]] = rgb(colors[i+1])
		}
		return choose(t, Auto, "mine", terminalName, map[string]Custom{"mine": c}, dark)
	}
	base := on(t, "tokyonight")

	th := mine("tokyonight")
	if th.Name != "mine" {
		t.Errorf("it is called %s", th.Name)
	}
	if th.Name, th.BackKnown = base.Name, base.BackKnown; !reflect.DeepEqual(th, base) {
		t.Error("with nothing written it is not its base")
	}
	for _, tt := range []struct {
		name string
		th   Theme
		get  func(Theme) string
		want string
	}{
		{"the colors that are told", mine("tokyonight", "tab_active", "#7aa2f7", "tab_active_bg", "#7aa2f7"),
			func(th Theme) string { return hexes(th.TabActive.Text, th.TabActive.Ground) }, "#7aa2f7 #7aa2f7"},
		{"the chosen tab follows the heading", mine("tokyonight", "heading", "#ff0000"),
			func(th Theme) string { return hexes(th.Heading, th.TabActive.Ground, th.Accent) }, "#ff0000 #ff0000 #ff0000"},
		{"also where the two differ", mine("github-dark", "heading", "#ff0000"),
			func(th Theme) string { return hexes(th.Heading, th.TabActive.Ground) }, "#ff0000 #ff0000"},
		{"the text on a ground can be read", mine("tokyonight", "tab_active_bg", "#333333", "selected_bg", "#c0caf5", "button_bg", "#c0caf5"),
			func(th Theme) string { return hexes(th.TabActive.Text, th.Selected.Text, th.Button.Text) }, "#ffffff #000000 #000000"},
		{"another tab has a ground only when told", mine("tokyonight", "tab_bg", "#6b7394"),
			func(th Theme) string { return hexes(th.Tab.Ground, th.Tab.Text) }, "#6b7394 #ffffff"},
		{"another tab can be read where the muted text cannot", mine("tokyonight", "muted", "#1a1b26"),
			func(th Theme) string { return hexes(th.Muted, th.Tab.Text) }, "#1a1b26 #ffffff"},
		{"a line", mine("tokyonight", "line", "#ffffff"),
			func(th Theme) string { return hexes(th.Frame, th.Line, th.Thumb, th.Track, th.Faint) }, "#ffffff #ffffff #ffffff #6a6b72 #a3a4a8"},
		{"text", mine("github-dark", "text", "#dddddd"),
			func(th Theme) string { return hexes(th.Page.Text, th.Heading, th.Code.Text, th.Selected.Text) }, "#dddddd #dddddd #dddddd #dddddd"},
		{"syntax", mine("terminal", "keyword", "#010203", "string", "#040506", "number", "#070809", "function", "#0a0b0c", "muted", "#0d0e0f", "link", "#101112", "code", "#131415"),
			func(th Theme) string {
				return hexes(th.Syntax.Keyword, th.Syntax.String, th.Syntax.Number, th.Syntax.Function, th.Syntax.Comment, th.Link, th.Code.Text)
			}, "#010203 #040506 #070809 #0a0b0c #0d0e0f #101112 #131415"},
		{"the terminal's page is not painted", mine("terminal", "link", "#ff0000"),
			func(th Theme) string { return hexes(th.Page.Ground, th.Page.Text, th.Link) }, "none none #ff0000"},
		{"a background is painted", mine("terminal", "background", "#223344"),
			func(th Theme) string { return hexes(th.Page.Ground) }, "#223344"},
	} {
		if got := tt.get(tt.th); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
	}

	// On another background the inks of the base may be lost.
	th = mine("tokyonight", "background", "#ffffff")
	if th.Dark {
		t.Error("a theme on white is dark")
	}
	for name, c := range map[string]color.Color{"text": th.Page.Text, "heading": th.Heading, "link": th.Link, "muted": th.Muted, "keyword": th.Syntax.Keyword,
		"string": th.Syntax.String, "number": th.Syntax.Number, "function": th.Syntax.Function} {
		if got := contrast(th.RGB(c), white); got < enough {
			t.Errorf("%s has a contrast of %.2f on the background that was set", name, got)
		}
	}
	if th := mine("tokyonight", "background", "#ffffff", "link", "#eeeeee"); hex(th.Link) != "#eeeeee" {
		t.Errorf("a link that was written is %s", hex(th.Link))
	}
}

// Every name that can be written changes something.
func TestEveryColorKeyIsUsed(t *testing.T) {
	base := on(t, "tokyonight")
	for _, key := range ColorKeys() {
		c := map[string]Custom{"mine": {Base: "tokyonight", Colors: map[string]color.RGBA{key: rgb("#abcdef")}}}
		th := choose(t, Dark, "mine", terminalName, c, Terminal{})
		if th.Name = base.Name; reflect.DeepEqual(th, base) {
			t.Errorf("%s changes nothing", key)
		}
	}
}

// What is left out can be read on whatever ground the user wrote.
func TestReadable(t *testing.T) {
	for v := 0; v < 1<<24; v += 0x050307 {
		ground := color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 0xff}
		c := map[string]Custom{"mine": {Base: "gruvbox-light", Colors: map[string]color.RGBA{"tab_active_bg": ground, "tab_bg": ground, "button_bg": ground, "selected_bg": ground}}}
		th := choose(t, Light, terminalName, "mine", c, Terminal{})
		for _, f := range []Fill{th.TabActive, th.Tab, th.Button, th.Selected} {
			if got := contrast(th.RGB(f.Text), ground); got < enough {
				t.Fatalf("%s has a contrast of %.2f on %s", hex(f.Text), got, hex(ground))
			}
		}
	}
}

func TestParseColor(t *testing.T) {
	if c, ok := ParseColor("#1A2b3c"); !ok || c != (color.RGBA{0x1a, 0x2b, 0x3c, 0xff}) {
		t.Errorf("got %v, %t", c, ok)
	}
	for _, s := range []string{"", "#", "red", "1a2b3c", "#abc", "#1a2b3g", "#1a2b3c4d", "#+a2b3c", "#1_2b3c", "＃1a2b3c"} {
		if c, ok := ParseColor(s); ok {
			t.Errorf("%q is %v", s, c)
		}
	}
}

func TestMix(t *testing.T) {
	a, b := rgb("#1e1e2e"), rgb("#a6e3a1")
	for share, want := range map[float64]color.RGBA{0: a, 1: b, 0.16: rgb("#343e40")} {
		if got := Mix(a, b, share); got != want {
			t.Errorf("Mix(%.2f) = %v, want %v", share, got, want)
		}
	}
	if c := contrast(white, black); c < 20.9 || c > 21.1 {
		t.Errorf("black on white has a contrast of %.2f, want 21", c)
	}
}
