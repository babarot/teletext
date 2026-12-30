package tui

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/picture"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/tui/popup"
	"github.com/babarot/teletext/internal/tui/theme"
)

// plain has nothing be tried, as when the program is started without flags.
func plain(s setup) { s.options.Live.Revert() }

// goes chooses a setting in the panel, which it opens when it is not there.
func (x *world) goes(name string) {
	x.t.Helper()
	if !x.m.trying() {
		x.keys(",")
	}
	x.keys("g")
	for range 40 {
		if x.setting() == name {
			return
		}
		x.keys("down")
	}
	x.t.Fatalf("%s is not in the panel:\n%s", name, x.screen())
}

// setting is the one that is chosen in the panel.
func (x *world) setting() any {
	x.t.Helper()
	box := x.m.over.box
	if i := box.Choice.Row(); i >= 0 {
		return box.Popup().ID(i)
	}
	return nil
}

// drawsBySize has a picture be as large as it is asked for.
func drawsBySize(r render.Request) (picture.State, time.Duration) {
	return drawn(int(200*r.Scale), int(100*r.Scale)), 0
}

// told is what the panel has on the row of a setting: the mark, the name in the
// config file and the value.
func (x *world) told(name string) string {
	x.t.Helper()
	mark, value, _, _ := x.settingRow(name)
	return strings.TrimSpace(mark + " " + name + " " + value)
}

// settingRow finds the row of a setting: its mark, its value, whether it has the arrows,
// and where on the screen it is.
func (x *world) settingRow(name string) (mark, value string, arrows bool, at image.Point) {
	x.t.Helper()
	short := name
	for _, part := range panelParts() {
		if slices.Contains(part.names, name) && x.m.w >= narrow {
			short = belowTitle(part.title, name).String()
		}
	}
	r := x.m.over.box.Rect(x.m.popupScreen())
	lead := 1 + popup.SideCells
	if x.m.w < narrow {
		lead = 1
	}
	for y, l := range x.lines() {
		if y <= r.Y || y >= r.Y+r.H-1 {
			continue
		}
		l = ansi.Cut(l, r.X+lead, r.X+r.W-1) // what tells of the chosen one begins further left
		rest, ok := strings.CutPrefix(l[min(len(" "), len(l)):], "● ")
		if mark = "●"; !ok {
			if mark = ""; !strings.HasPrefix(l, "   ") {
				continue
			}
			rest = l[len("   "):]
		}
		if rest, ok = strings.CutPrefix(rest, short+" "); !ok {
			continue
		}
		value = strings.TrimSpace(rest)
		if in, ok := strings.CutPrefix(value, "‹ "); ok {
			value, arrows = strings.TrimSpace(strings.TrimSuffix(in, "›")), true
		}
		return mark, value, arrows, image.Pt(r.X+lead+3, y)
	}
	x.t.Fatalf("no %s on the screen:\n%s", name, x.screen())
	return "", "", false, image.Point{}
}

// isArrow reports whether a place is that of an arrow, which is in one of the popup.
func isArrow(target any) bool { return strings.Contains(fmt.Sprintf("%#v", target), "tui.stepPlace{") }

// says looks at that.
func (x *world) says(name, want string) {
	x.t.Helper()
	if got := x.told(name); got != want {
		x.t.Errorf("it tells %q, not %q", got, want)
	}
}

// TestPanelIsWhole has every setting that is a choice have its place, and no
// place be for none.
func TestPanelIsWhole(t *testing.T) {
	t.Parallel()
	var want, got []string
	for _, d := range config.All() {
		if d.Choices(config.Default()) != nil {
			want = append(want, d.Name)
		}
	}
	for _, p := range panelParts() {
		got = append(got, p.names...)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("panelParts has places for\n%v\nand the settings to choose are\n%v", got, want)
	}
	items, _ := panelItems()
	n := 0
	for _, d := range items {
		if d != nil {
			n++
		}
	}
	if n != len(want) {
		t.Errorf("%d are shown, of %d", n, len(want))
	}
}

func TestPanel(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, numbered(0, 60), plain, func(x *world) {
		x.keys("j", "j", "j", "j", "j", "j")
		x.pass(5 * time.Second)
		top := x.lines()[2]
		x.keys(",")
		x.hasNot("●", "not saved")
		is, _, _ := strings.Cut(x.lines()[2], "╭")
		if strings.TrimSpace(is) != strings.TrimSpace(top) || !strings.HasPrefix(is, "    Paragraph") || strings.HasPrefix(top, "    Paragraph") {
			t.Errorf("the text is not at the left, or another:\n%s", x.screen())
		}
		x.goes("text.width")
		x.says("text.width", "text.width 100")
		x.keys("l")
		x.says("text.width", "● text.width 120")
		x.has("1 setting not saved")
		x.keys("enter")
		x.says("text.width", "● text.width full")
		x.keys("right", "h", "left")
		x.says("text.width", "● text.width 120")
		x.keys("h")
		x.says("text.width", "text.width 100")
		x.hasNot("not saved")
		x.keys("left", "down", "l")
		x.says("text.align", "● text.align left")
		x.has("2 settings not saved")
		x.keys("esc")
		if x.m.settings.Text.Width != 80 || x.m.settings.Text.Align != "left" {
			t.Errorf("closed, it is %+v", x.m.settings.Text)
		}
		x.goes("text.align")
		x.keys("r")
		x.hasNot("●", "not saved")
		if x.setting() != "text.align" {
			t.Errorf("%v is chosen", x.setting())
		}
		for _, close := range []string{",", "q", "esc"} {
			if x.keys(close); x.m.over != nil {
				t.Errorf("%s does not close it", close)
			}
			x.keys(",")
		}
		x.keys("esc")
		x.pass(5 * time.Second)
		if x.lines()[2] != top {
			t.Errorf("the text is not where it was:\n%s", x.screen())
		}
	})
}

// TestPanelMouse presses the arrows, the rows and the hints.
func TestPanelMouse(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, numbered(0, 60), plain, func(x *world) {
		x.keys(",")
		at := func(name, s string) (int, int) { // of the name, or of an arrow right of it
			t.Helper()
			_, _, _, p := x.settingRow(name)
			if s != "" {
				p.X += ansi.StringWidth(strings.Split(ansi.Cut(x.lines()[p.Y], p.X, x.m.w), s)[0])
			}
			return p.X, p.Y
		}
		x.click(at("code.frame", ""))
		x.says("code.frame", "code.frame bar")
		if x.setting() != "code.frame" {
			t.Errorf("%v is chosen", x.setting())
		}
		x.click(at("table.frame", "grid")) // the value of another one only chooses it
		x.click(at("table.frame", "grid"))
		x.says("table.frame", "table.frame grid")
		x.click(at("table.frame", "›"))
		x.says("table.frame", "● table.frame lines")
		if x.setting() != "table.frame" {
			t.Errorf("%v is chosen", x.setting())
		}
		x.click(at("table.frame", "‹"))
		x.click(at("table.frame", "‹"))
		x.says("table.frame", "● table.frame none")
		col, row := at("table.frame", "")
		x.send(tea.MouseWheelMsg{X: col, Y: row, Button: tea.MouseWheelDown})
		if x.setting() != "images.size" {
			t.Errorf("%v is chosen", x.setting())
		}
		x.clickOn("revert")
		x.hasNot("●")
	})
}

// TestPanelLowScreens goes to every setting where they do not all fit.
func TestPanelLowScreens(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{150, 24}, {100, 14}, {72, 10}, {60, 24}, {48, 14}} {
		in(t, size[0], size[1], "text\n", plain, func(x *world) {
			for _, part := range panelParts() {
				for _, name := range part.names {
					x.goes(name)
					x.told(name)
				}
			}
		})
	}
}

// TestPanelOddWidth has a width that is not among the values.
func TestPanelOddWidth(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ now, next, before any }{
		{90, 100, 80}, {30, 60, config.FullWidth}, {200, config.FullWidth, 120}, {60, 80, config.FullWidth}, {config.FullWidth, 60, 120},
	} {
		d, _ := config.Find("text.width")
		values := d.Choices(config.Default())
		if n, b := stepped(values, tt.now, 1), stepped(values, tt.now, -1); n != tt.next || b != tt.before {
			t.Errorf("after %v comes %v, and before it %v", tt.now, n, b)
		}
	}
	in(t, 150, 44, "text\n", plain, func(x *world) {
		x.sets("text.width = 90\n")
		x.goes("text.width")
		x.says("text.width", "text.width 90")
		x.keys("l")
		x.says("text.width", "● text.width 100")
	})
}

// TestPanelTellsOfAll has what the flags and the other keys changed be marked
// too, and follow the file.
func TestPanelTellsOfAll(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, "text\n", all(beside("/k/0.md", "# B\n"), with(t, "theme.dark", "nord")), func(x *world) {
		x.keys(">", "s", ",")
		x.says("theme.dark", "● theme.dark nord")
		x.says("text.width", "● text.width 120")
		x.says("tabs.sort", "● tabs.sort name")
		x.keys("esc", "{", ",")
		x.says("tabs.sort", "tabs.sort none")
		x.goes("table.frame")
		x.sets("table.frame = \"lines\"\ntext.width = 60\n") // what changed there is used, and the rest stays
		x.says("table.frame", "table.frame lines")
		x.says("text.width", "text.width 60")
		x.says("theme.dark", "● theme.dark nord")
		if x.setting() != "table.frame" {
			t.Errorf("%v is chosen", x.setting())
		}
	})
}

// TestPanelThemes chooses a theme of the user, whose name can be anything.
func TestPanelThemes(t *testing.T) {
	t.Parallel()
	long := "mine-" + strings.Repeat("e", 60)
	in(t, 150, 44, "# Title\n", nil, func(x *world) {
		x.sets("theme.mode = \"dark\"\n[themes.\"odd\\u001b[2J\\u202e\"]\n[themes." + long + "]\nbase = \"nord\"\n[themes.other]\nbase = \"tokyonight\"\nheading = \"#ff0000\"\n")
		x.goes("theme.dark")
		seen := map[string]bool{}
		for range len(theme.DarkNames()) + 2 {
			x.keys("l")
			checkScreen(x)
			seen[x.told("theme.dark")] = true
			if x.m.settings.Theme.Dark == "other" && !strings.Contains(x.styles(), "255;0;0") {
				t.Error("it is not used")
			}
		}
		if len(seen) != len(theme.DarkNames())+2 || x.m.settings.Theme.Dark != config.Default().Theme.Dark {
			t.Errorf("it went through %v", seen)
		}
	})
}

// TestEverySettingChangesTheScreen tries every value of every setting there is,
// with the panel, and looks at the screen without it.
func TestEverySettingChangesTheScreen(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("many words ", 40)
	code := "# Title\n\nwords\n\n```go\nfunc a() { " + long + " }\nreturn\n```\n"
	type scene struct {
		src  string
		with func(setup)
		// then is what makes the difference be seen.
		then func(x *world)
		// panel tells that only the panel tells of it, and why.
		panel string
	}
	scenes := map[string]scene{
		"front_matter":  {src: "---\ntitle: One\n---\n\ntext\n"},
		"scrollbar":     {src: numbered(0, 60), then: func(x *world) { x.keys("j") }},
		"start_space":   {src: "text\n"},
		"end_space":     {src: numbered(0, 60), then: func(x *world) { x.keys("G") }},
		"theme.mode":    {src: "# Title\n", with: with(t, "theme.dark", "nord", "theme.light", "github-light")},
		"theme.dark":    {src: code, with: with(t, "theme.mode", "dark")},
		"theme.light":   {src: code, with: with(t, "theme.mode", "light")},
		"text.width":    {src: long + long},
		"text.align":    {src: "text\n"},
		"text.spacing":  {src: "# Title\n\none\n\n- two\n- three\n\nfour\n"},
		"text.headings": {src: "# Title\n\n## Other\n"},
		"text.urls":     {src: "[there](https://example.com)\n"},
		"code.frame":    {src: code},
		"code.numbers":  {src: code},
		"code.wrap":     {src: code},
		"table.frame":   {src: "| a | b |\n|---|---|\n| 1 | 2 |\n"},
		"details.start": {src: "<details><summary>One</summary>\n\nwords\n\n</details>\n\n<details open><summary>Two</summary>\n\nwords\n\n</details>\n"},
		"images.size":   {src: diagram},
		"images.remote": {src: "![one](https://example.com/a.png)\n"},
		"files.view": {src: "text\n", with: manyFiles(3), then: func(x *world) {
			if strings.Contains(x.screen(), " Files 1 ") { // there is no button beside the column
				x.clickOn(" Files 1 ")
			}
		}},
		"files.open_in":        {src: "text\n", with: manyFiles(3), then: func(x *world) { x.keys("P", "down", "enter") }},
		"tabs.show":            {src: "text\n"},
		"tabs.sort":            {src: "text\n", with: all(shown, beside("/k/0.md", "other\n"))},
		"tabs.underline":       {src: "text\n", with: shown},
		"tabs.underline_style": {src: "text\n", with: shown},
		"tabs.fill":            {src: "text\n", with: shown},
		"release.check":        {src: "text\n", panel: "nothing looks for releases yet"},
	}
	// What is no choice of a few is not in the panel. It is tested where it is
	// used.
	elsewhere := map[string]string{
		"fonts.latin": "TestMissingFonts", "fonts.japanese": "TestMissingFonts",
		"open.editor": "nothing on the screen", "open.url": "nothing on the screen",
		"search.migemo_dict": "TestDictionaryChanges",
	}
	for _, d := range config.All() {
		sc, ok := scenes[d.Name]
		if _, other := elsewhere[d.Name]; ok == other || other != (d.Choices(config.Default()) == nil) {
			t.Errorf("%s: tell how it changes the screen", d.Name)
			continue
		}
		if !ok {
			continue
		}
		t.Run(d.Name, func(t *testing.T) {
			t.Parallel()
			seen := map[string]any{}
			values := d.Choices(config.Default())
			for n := range len(values) {
				in(t, 170, 40, sc.src, all(plain, func(s setup) {
					s.world.easel.draw = drawsBySize
				}, func(s setup) {
					if sc.with != nil {
						sc.with(s)
					}
				}), func(x *world) {
					x.goes(d.Name)
					for range n {
						x.keys("l")
						x.pass(time.Second)
					}
					v := d.Get(x.m.settings)
					if told := x.told(d.Name); !strings.HasSuffix(told, " "+valueName(v).String()) {
						t.Errorf("with %v it tells %q", v, told)
					}
					var all string
					if sc.panel != "" {
						all = x.styles()
					} else {
						x.keys("esc")
						x.pass(5 * time.Second)
						if sc.then != nil {
							sc.then(x)
						}
						all = x.styles() + fmt.Sprint(x.covered())
						x.pass(5 * time.Second)
						all += x.styles() + fmt.Sprint(x.covered())
					}
					other, is := seen[all]
					if mode := d.Name == "theme.mode" && (v == "auto" || other == "auto"); is && !mode { // auto is one of the others
						t.Errorf("%v is as %v:\n%s", v, other, x.screen())
					}
					seen[all] = v
				})
			}
		})
	}
}

// TestPanelKeepsThePlace changes everything, and stays at what is read.
func TestPanelKeepsThePlace(t *testing.T) {
	t.Parallel()
	for _, w := range []int{60, 100, 170} {
		in(t, w, 30, sample(t, walkthrough)+"\n\n"+story(60), all(beside("/k/b.md", "# Beside\n"), manyFiles(3)), func(x *world) {
			for range 6 {
				x.keys("space")
			}
			key, off := first(x)
			stays := func(what string) {
				t.Helper()
				if !reads(x, key, off) {
					k, o := first(x)
					t.Fatalf("%d wide, %s: %v at %d is read, and not %v at %d", w, what, k, o, key, off)
				}
			}
			x.keys(",")
			stays("open")
			for _, d := range config.All() {
				values := d.Choices(x.m.settings)
				if values == nil {
					continue
				}
				x.goes(d.Name)
				for i := range values {
					x.keys("l")
					x.pass(time.Second)
					stays(fmt.Sprint(d.Name, " ", i))
				}
				x.keys("h")
			}
			x.keys("r")
			x.pass(time.Second)
			stays("revert")
			x.keys("esc")
			stays("closed")
		})
	}
}

// TestPanelMistakes tells above the settings what is wrong in the file.
func TestPanelMistakes(t *testing.T) {
	t.Parallel()
	for _, w := range []int{50, 150} {
		in(t, w, 44, "text\n", nil, func(x *world) {
			x.keys(",")
			x.hasNot("mistake")
			x.sets("text.widht = 80\ncode.wrap = 3\n")
			x.keys("g")
			x.has("config.toml has 2 mistakes", "• line 1: text.widht", "• line 2: code.wrap", "did you", "code.wrap", " Files ")
			x.told("files.view")
			var many strings.Builder
			for i := range 30 {
				fmt.Fprintf(&many, "\"odd\\u001b[2J%d\" = 1\n", i)
			}
			x.sets(many.String())
			x.keys("G", "g")
			x.has("config.toml has 30 mistakes", "… teletext config check lists them all")
			x.told("files.view")
			checkScreen(x)
			x.sets("")
			x.hasNot("mistake")
			x.goes("text.width")
		})
	}
}

func TestPanelScreens(t *testing.T) {
	t.Parallel()
	for _, w := range []int{50, 100, 150} {
		in(t, w, 44, sample(t, walkthrough), plain, func(x *world) {
			x.pass(time.Second)
			var b strings.Builder
			x.keys(",")
			b.WriteString(x.screen())
			x.goes("text.width")
			x.keys("h")
			x.pass(3 * time.Second)
			b.WriteString(x.screen())
			x.sets("text.widht = 80\ncode.wrap = 3\n")
			x.keys("g")
			b.WriteString(x.screen())
			golden(t, fmt.Sprintf("panel-%d", w), b.String())
		})
	}
}

// TestPanelTellsTheKeysInUse has a key that was written wrong while the program
// runs, which leaves the one from before.
func TestPanelTellsTheKeysInUse(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")
	write := func(src string) {
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("[keys]\nclose_tab = \"X\"\n")
	f, _ := config.Follow(path, "")
	write("[keys]\nclose_tab = \"P\"\n")
	file := f.Read()
	in(t, 150, 44, "text\n", nil, func(x *world) {
		x.conf.news <- file
		x.settle()
		x.keys(",")
		x.has("config.toml has 1 mistake", "X is used")
		x.hasNot("x is used")
	})
}

// wideSizes are screens that differ in what there is room for in a popup.
var wideSizes = [][2]int{{150, 60}, {150, 30}, {100, 29}, {150, 20}, {72, 19}, {150, 16}, {72, 15}, {72, 10}}

// TestPanelNames has the heading say what the name leaves out, and no two of the
// same below one heading.
func TestPanelNames(t *testing.T) {
	t.Parallel()
	for _, tt := range [][3]string{
		{"Tabs", "tabs.fill", "fill"}, {"Blocks", "code.frame", "code.frame"}, {"Text", "front_matter", "front_matter"},
		{"Text", "details.start", "details.start"}, {"", "code.wrap", "code.wrap"},
	} {
		if got := belowTitle(tt[0], tt[1]).String(); got != tt[2] {
			t.Errorf("below %q %s is %s, not %s", tt[0], tt[1], got, tt[2])
		}
	}
	for _, part := range panelParts() {
		seen := map[string]bool{}
		for _, name := range part.names {
			short := belowTitle(part.title, name).String()
			if seen[short] {
				t.Errorf("%s: %s is there twice", part.title, short)
			}
			seen[short] = true
		}
	}
}

// TestPanelTellsWhatItIs has the name in the config file, the default and all that
// the setting does be read below the list.
func TestPanelTellsWhatItIs(t *testing.T) {
	t.Parallel()
	in(t, 72, 44, "text\n", plain, func(x *world) {
		x.keys(",")
		r := x.m.over.box.Rect(x.m.popupScreen())
		for _, part := range panelParts() {
			for _, name := range part.names {
				x.goes(name)
				if is := x.m.over.box.Rect(x.m.popupScreen()); is != r {
					t.Errorf("%s: it is at %v, and was at %v", name, is, r)
				}
				d, _ := config.Find(name)
				var about []string
				for _, l := range x.lines()[r.Y+r.H-7 : r.Y+r.H-4] {
					about = append(about, strings.Fields(strings.NewReplacer("│", "", "┃", "").Replace(ansi.Cut(l, r.X, r.X+r.W)))...)
				}
				want := name + " default " + valueName(d.Get(config.Default())).String() + " " + strings.TrimSuffix(d.Does, ".")
				if got := strings.Join(about, " "); got != want {
					t.Errorf("it tells %q, not %q", got, want)
				}
			}
		}
	})
}

// TestPanelArrows has the arrows be on the chosen row alone, and stay where they are
// for one who goes on pressing.
func TestPanelArrows(t *testing.T) {
	t.Parallel()
	long := "mine-" + strings.Repeat("e", 60)
	in(t, 100, 60, "text\n", nil, func(x *world) {
		x.sets("theme.mode = \"dark\"\n[themes." + long + "]\nbase = \"nord\"\n")
		x.keys(",")
		for _, part := range panelParts() {
			for _, name := range part.names {
				x.goes(name)
				for _, other := range part.names {
					if _, _, arrows, _ := x.settingRow(other); arrows != (other == name) {
						t.Errorf("%s is chosen, and %s has arrows %v", name, other, arrows)
					}
				}
				_, _, _, at := x.settingRow(name)
				row := func() string { return ansi.Cut(x.lines()[at.Y], at.X, x.m.w) }
				right := at.X + ansi.StringWidth(strings.Split(row(), "›")[0])
				d, _ := config.Find(name)
				was := x.told(name)
				values := d.Choices(x.m.settings)
				from := slices.Index(values, d.Get(x.m.settings))
				for i := range values {
					x.click(right, at.Y)
					checkScreen(x)
					if got, want := d.Get(x.m.settings), values[(from+i+1)%len(values)]; got != want {
						t.Fatalf("%s: press %d leads to %v, not %v", name, i+1, got, want)
					}
					if got := at.X + ansi.StringWidth(strings.Split(row(), "›")[0]); got != right {
						t.Fatalf("%s: after %d the arrow is at %d, and was at %d", name, i+1, got, right)
					}
				}
				if got := x.told(name); got != was {
					t.Errorf("once around it tells %q, and told %q", got, was)
				}
			}
		}
	})
}

// TestPanelPresses presses every cell of it, and what is read there twice. A row is
// chosen by that, and nothing changes: an arrow comes only to where there was nothing.
func TestPanelPresses(t *testing.T) {
	t.Parallel()
	in(t, 100, 30, "text\n", plain, func(x *world) {
		x.keys(",")
		r := x.m.over.box.Rect(x.m.popupScreen())
		for y := r.Y + 1; y < r.Y+r.H-1; y++ {
			if _, _, _, at := x.settingRow("files.view"); y == at.Y || strings.Contains(x.lines()[y], "s save") {
				continue // the chosen one has its arrows, and the hints are keys
			}
			for col := r.X + 1; col < r.X+r.W-1; col++ {
				x.keys("g")
				if isArrow(x.m.screen().Places.At(col, y).Target) {
					t.Fatalf("an arrow on row %d of what is not chosen", y)
				}
				was, blank := x.m.settings, ansi.Cut(x.lines()[y], col, col+1) == " "
				if x.click(col, y); !blank {
					x.click(col, y)
				}
				if fmt.Sprintf("%+v", x.m.settings) != fmt.Sprintf("%+v", was) {
					t.Fatalf("a press at %d of row %d changes something:\n%s", col-r.X, y-r.Y, x.screen())
				}
			}
		}
	})
}

// TestPanelShades has what is not the default stand out, and the mark tell what is
// not saved.
func TestPanelShades(t *testing.T) {
	t.Parallel()
	in(t, 100, 60, "text\n", plain, func(x *world) {
		x.sets("tabs.sort = \"name\"\ntext.width = 80\ntext.align = \"center\"\ntext.urls = 3\n")
		x.goes("code.wrap")
		x.keys("l")
		x.goes("text.width")
		x.keys("l")
		x.keys("g")
		th := &x.m.theme
		for name, want := range map[string]struct {
			mark, value string
			usual       bool
		}{
			"files.open_in": {"", "new_tab", true}, "text.align": {"", "center", true}, "tabs.sort": {"", "name", false},
			"code.wrap": {"●", "off", false}, "text.width": {"●", "100", true}, "text.urls": {"", "off", true},
			"files.view": {"", "tabs", false}, // it is chosen
		} {
			mark, value, _, at := x.settingRow(name)
			var ink any
			cells := 0
			for _, r := range x.m.screen().Lines[at.Y].Runs() {
				if cells >= at.X && r.Text.String() == value {
					ink = r.Ink
				}
				cells += x.m.pen.Width(r.Text)
			}
			color := any(th.Popup.Text)
			if want.usual {
				color = th.Muted
			} else if name == "files.view" {
				color = th.Selected.Text
			}
			if mark != want.mark || value != want.value || ink != color {
				t.Errorf("%s is %q %q in %v, not %+v", name, mark, value, ink, want)
			}
		}
	})
}

// TestPanelRoom has the chosen setting and the mistakes be read on every screen, and
// the panel stay as it is from row to row.
func TestPanelRoom(t *testing.T) {
	t.Parallel()
	for _, size := range wideSizes {
		in(t, size[0], size[1], "text\n", plain, func(x *world) {
			x.keys(",")
			r := x.m.over.box.Rect(x.m.popupScreen())
			first := func() string { return x.lines()[x.m.over.box.Rect(x.m.popupScreen()).Y+1+min(1, size[1]/30)] }
			if !strings.Contains(first(), "│  Files ") {
				t.Errorf("%v: it begins with %q", size, first())
			}
			for _, key := range []string{"pgdown", "pgup", "G", "g", "j", "k"} {
				for range 5 {
					x.keys(key)
					x.told(fmt.Sprint(x.setting()))
					checkScreen(x)
					if is := x.m.over.box.Rect(x.m.popupScreen()); is != r {
						t.Fatalf("%v: it is at %v, and was at %v", size, is, r)
					}
				}
				if key == "pgup" || key == "g" || key == "k" {
					if x.setting() != "files.view" || !strings.Contains(first(), "│  Files ") {
						t.Errorf("%v, %s: back at %v it begins with %q", size, key, x.setting(), first())
					}
				}
			}
			var many strings.Builder
			for i := range 30 {
				fmt.Fprintf(&many, "odd%d = 1\n", i)
			}
			x.sets(many.String())
			x.keys("G", "g")
			x.told("files.view")
			if size[1] >= 16 {
				x.has("config.toml has 30 mistakes", "… teletext config check lists them all")
			}
		})
	}
}
