package config

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/theme"
)

// defaults is a file with every setting at its default, but for the keys.
const defaults = `#:schema https://example.com/config.schema.json
front_matter = "folded"
scrollbar = "auto"
end_space = true

[theme]
mode = "auto"
dark = "terminal"
light = "terminal"

[text]
width = 100
align = "center"
spacing = "normal"
headings = "underline"
urls = false

[code]
frame = "bar"
numbers = false
wrap = true

[table]
frame = "grid"

[details]
start = "auto"

[images]
size = "normal"
remote = true

[files]
view = "tabs"
open_in = "new_tab"

[tabs]
show = "always"
sort = "none"

[release]
check = true

[fonts]
latin = ""
japanese = ""

[open]
editor = ""
url = ""

[search]
migemo_dict = ""
`

func TestDefaults(t *testing.T) {
	want := []string{
		"front_matter=folded", "scrollbar=auto", "start_space=true", "end_space=true",
		"theme.mode=auto", "theme.dark=terminal", "theme.light=terminal",
		"text.width=100", "text.align=center", "text.spacing=normal", "text.headings=underline", "text.urls=false",
		"code.frame=bar", "code.numbers=false", "code.wrap=true",
		"table.frame=grid", "details.start=auto",
		"images.size=normal", "images.remote=true",
		"files.view=tabs", "files.open_in=new_tab", "tabs.show=always", "tabs.sort=none",
		"tabs.underline=row", "tabs.underline_style=detached", "tabs.fill=false",
		"release.check=true",
		"fonts.latin=", "fonts.japanese=", "open.editor=", "open.url=", "search.migemo_dict=",
	}
	var got []string
	for _, d := range All() {
		got = append(got, fmt.Sprintf("%s=%v", d.Name, d.Get(Default())))
	}
	if !slices.Equal(got, want) {
		t.Errorf("the defaults are\n%q, want\n%q", got, want)
	}
	f := Parse([]byte(defaults))
	if len(f.Problems) > 0 || !reflect.DeepEqual(f.Settings, Default()) {
		t.Errorf("a file with the defaults gives %+v, %+v", f.Settings, f.Problems)
	}
	// As documents are drawn when nobody set anything
	if _, err := theme.Choose(f.Settings.Theme.Mode, f.Settings.Theme.Dark, f.Settings.Theme.Light, nil, theme.Terminal{}); err != nil {
		t.Error(err)
	}
}

func TestValues(t *testing.T) {
	want := map[string]string{
		"front_matter": "folded shown hidden", "scrollbar": "auto always never", "start_space": "true false", "end_space": "true false",
		"theme.mode":  "auto dark light",
		"theme.dark":  "terminal github-dark catppuccin-mocha tokyonight gruvbox-dark nord mine",
		"theme.light": "terminal github-light catppuccin-latte tokyonight-day gruvbox-light mine",
		"text.width":  "60 80 100 120 0", "text.align": "left center", "text.spacing": "compact normal relaxed", "text.headings": "underline band hashes plain",
		"text.urls": "true false", "code.frame": "bar box fill none", "code.numbers": "true false", "code.wrap": "true false",
		"table.frame": "grid lines none", "details.start": "auto open closed", "images.size": "small normal large", "images.remote": "true false",
		"files.view": "tabs sidebar overlay", "files.open_in": "new_tab same_tab", "tabs.show": "always auto", "tabs.sort": "none name",
		"tabs.underline": "none active row", "tabs.underline_style": "attached detached", "tabs.fill": "true false", "release.check": "true false",
		"fonts.latin": "", "fonts.japanese": "", "open.editor": "", "open.url": "", "search.migemo_dict": "",
	}
	s := Default()
	s.Themes = map[string]theme.Custom{"mine": {}}
	for _, d := range All() {
		choices := d.Choices(s)
		if got := strings.Trim(fmt.Sprint(choices), "[]"); got != want[d.Name] {
			t.Errorf("%s can be %q, want %q", d.Name, got, want[d.Name])
		}
		for _, v := range choices {
			f := Parse([]byte(d.Name + " = " + literal(v) + "\n[themes.mine]\n"))
			if len(f.Problems) > 0 || d.Get(f.Settings) != v {
				t.Errorf("%s = %v reads as %v, %v", d.Name, literal(v), d.Get(f.Settings), f.Problems)
			}
		}
	}
}

// The table and Settings have the same settings, each with a field of its own
// and a table that is told.
func TestTableIsWhole(t *testing.T) {
	s := Default()
	fields := map[any]string{}
	var tables, told []string
	for _, d := range All() {
		p := d.field(&s)
		if fields[p] != "" {
			t.Errorf("%s and %s are one field", d.Name, fields[p])
		}
		fields[p] = d.Name
		want := map[Kind]string{Choice: "*string", String: "*string", Bool: "*bool", Columns: "*int"}[d.Kind]
		if got := fmt.Sprintf("%T", p); got != want {
			t.Errorf("%s is kept in a %s, want %s", d.Name, got, want)
		}
		if d.Does == "" || strings.Contains(d.Does, "\n") {
			t.Errorf("%s has the description %q", d.Name, d.Does)
		}
		if table, _ := d.split(); !slices.Contains(tables, table) {
			tables = append(tables, table)
		}
	}
	n := 0
	for part := range reflect.TypeFor[Settings]().Fields() {
		switch {
		case part.Name == "Keys" || part.Name == "Themes":
		case part.Type.Kind() == reflect.Struct:
			n += part.Type.NumField()
		default:
			n++
		}
	}
	if n != len(fields) {
		t.Errorf("Settings has %d fields, the table %d", n, len(fields))
	}
	for _, table := range Tables() {
		told = append(told, table.Name)
	}
	if tables = append(tables, "keys"); !slices.Equal(tables, told) {
		t.Errorf("the settings are in the tables %q, and told are %q", tables, told)
	}
}

func TestProblems(t *testing.T) {
	const builtin = "terminal, github-dark, catppuccin-mocha, tokyonight, gruvbox-dark, nord, github-light, catppuccin-latte, tokyonight-day, gruvbox-light"
	for _, tt := range []struct {
		name, src string
		want      []string // line:column:width message
	}{
		{"a choice", "[code]\nframe = \"bax\"", []string{`2:9:5 code.frame: must be one of bar, box, fill, none, not "bax"; did you mean "bar"?`}},
		{"nothing like it", "[files]\nview = \"3\"", []string{`2:8:3 files.view: must be one of tabs, sidebar, overlay, not "3"`}},
		{"in no table", "scrollbar = \"allways\"", []string{`1:13:9 scrollbar: must be one of auto, always, never, not "allways"; did you mean "always"?`}},
		{"a dark theme as the light one", "[theme]\nlight = \"nord\"", []string{`2:9:6 theme.light: must be a light theme, one of terminal, github-light, catppuccin-latte, tokyonight-day, gruvbox-light, not "nord"`}},
		{"text for a switch", "[code]\nwrap = \"false\"", []string{`2:8:7 code.wrap: must be true or false, not "false"; did you mean false?`}},
		{"text for a number", "[text]\nwidth = \"80\"", []string{`2:9:4 text.width: must be a whole number, 20 or more, or "full", not "80"; did you mean 80?`}},
		{"too narrow", "[text]\nwidth = 19", []string{`2:9:2 text.width: must be a whole number, 20 or more, or "full", not 19`}},
		{"zero is not full", "[text]\nwidth = 0", []string{`2:9:1 text.width: must be a whole number, 20 or more, or "full", not 0`}},
		{"no whole number", "[text]\nwidth = 80.0", []string{`2:9:4 text.width: must be a whole number, 20 or more, or "full", not 80.0`}},
		{"much too wide", "[text]\nwidth = 9000000000", []string{`2:9:10 text.width: must be a whole number, 20 or more, or "full", not 9000000000`}},
		{"other values", "[code]\nframe = [1]\nwrap = 2026-12-23\nnumbers = {a = 1}", []string{
			`2:1:5 code.frame: must be text in quotes, not a list`,
			`3:8:10 code.wrap: must be true or false, not a date or a time`,
			`4:11:1 code.numbers: must be true or false, not a table`}},

		{"a placeholder", "[open]\neditor = \"code {fil}\"", []string{`2:10:12 open.editor: {fil} is not filled in, only {file} and {line}; did you mean {file}?`}},
		{"no program", "[open]\neditor = \" \"\nurl = \"{url}\"", []string{`2:10:3 open.editor: names no program`, `3:7:7 open.url: names no program before the URL`}},
		{"a file read as code", "[open]\neditor = 'sh -c \"vi {file}\"'", []string{`2:10:19 open.editor: {file} works alone or as "{file}:{line}" only, as the name of a file can run as code elsewhere: inside of '…' use "$TELETEXT_FILE" and "$TELETEXT_LINE"`}},
		{"a shell for a URL", "[open]\nurl = \"/bin/sh -c {url}\"", []string{`2:7:18 open.url: runs a shell, which would read the URL as a command: name the program itself`}},
		{"a font", "[fonts]\nlatin = \"a\\u001b\"", []string{`2:9:9 fonts.latin: must be the name of a font, not "a\x1b"`}},
		{"a path that depends on the folder", "[search]\nmigemo_dict = \"dict\"", []string{`2:15:6 search.migemo_dict: must be a full path or begin with ~/, not "dict"`}},
		{"after a byte order mark", "\ufeffcode.wrap = 1", []string{`1:13:1 code.wrap: must be true or false, not 1`}},

		{"a setting that is none", "[code]\nnumber = true", []string{`2:1:6 code.number: not a setting; did you mean code.numbers?`}},
		{"in another table", "[text]\nwrap = true", []string{`2:1:4 text.wrap: not a setting; did you mean code.wrap?`}},
		{"in no table, but of one", "wrap = true", []string{`1:1:4 wrap: not a setting; did you mean code.wrap?`}},
		{"below a table", "[text]\nscrollbar = \"never\"", []string{`2:1:9 text.scrollbar: not a setting of [text]; it goes above the first table`}},
		{"a table that is none", "[file]\nview = \"tabs\"", []string{`1:2:4 file: not a setting; did you mean files?`}},
		{"a value for a table", "theme = \"nord\"", []string{`1:9:6 theme: must be a table of settings, not "nord"`}},
		{"a table for a value", "[scrollbar]", []string{`1:2:9 scrollbar: must be text in quotes, not a table`}},
		{"a strange name", "[code]\n\"a b\\u001b\" = 1", []string{`2:1:11 code."a b\x1b": not a setting`}},
		{"dotted", "code.frame = \"x\"", []string{`1:14:3 code.frame: must be one of bar, box, fill, none, not "x"`}},
		{"inline", "code = { wrap = true, frame = 1 }", []string{`1:31:1 code.frame: must be text in quotes, not 1`}},

		{"a key", "[keys]\nquit = [\"Q\", \"ctrl-q\"]", []string{`2:14:8 keys.quit: "ctrl-q" is not how the key is written; q is used; did you mean "ctrl+q"?`}},
		{"a number for a key", "[keys]\ncopy = [4]", []string{`2:9:1 keys.copy: must be a key in quotes, not 4; did you mean "4"?`}},
		{"no list", "[keys]\ncopy = true", []string{`2:8:4 keys.copy: must be a list of keys, not true`}},
		{"an action", "[keys]\nclose-tab = [\"X\"]", []string{`2:1:9 keys.close-tab: not an action; did you mean keys.close_tab?`}},
		{"no keys", "keys = 1", []string{`1:8:1 keys: must be a table of keys, not 1`}},
		{"a key that is taken", "[keys]\noutline = [\"z\", \"x\"]", []string{`2:17:3 keys.outline: "x" is taken by "Close the tab"; o is used`}},

		{"no such theme", "theme.dark = \"mine\"", []string{`1:14:6 theme.dark: must be a dark theme, one of terminal, github-dark, catppuccin-mocha, tokyonight, gruvbox-dark, nord, not "mine"`}},
		{"no themes", "themes = 1", []string{`1:10:1 themes: must be a table of themes, not 1`}},
		{"no theme", "themes.mine = 1", []string{`1:15:1 themes.mine: must be a table of colors, not 1`}},
		{"the name of a built-in theme", "[themes.nord]", []string{`1:9:4 themes.nord: a built-in theme has this name`}},
		{"a name that is not one", "[themes.\"a b\"]", []string{`1:9:5 themes."a b": the name of a theme has only the letters A to Z, digits, _ and -`}},

		{"in the order of the file", "[files]\nview = 1\n[code]\nwrap = 1\nframe = 1", []string{
			`2:8:1 files.view: must be text in quotes, not 1`,
			`4:8:1 code.wrap: must be true or false, not 1`,
			`5:9:1 code.frame: must be text in quotes, not 1`}},

		// These leave the theme there.
		{"a base that is none", "[themes.mine]\nbase = \"nrd\"", []string{`2:8:5 themes.mine.base: must be a built-in theme, one of ` + builtin + `, not "nrd"; did you mean "nord"?`}},
		{"a color", "[themes.mine]\ntext = \"1e1e2e\"\nlink = \"red\"\nmuted = 1", []string{
			`2:8:8 themes.mine.text: must be a color such as "#1e1e2e", not "1e1e2e"; did you mean "#1e1e2e"?`,
			`3:8:5 themes.mine.link: must be a color such as "#1e1e2e", not "red"`,
			`4:9:1 themes.mine.muted: must be a color such as "#1e1e2e", not 1`}},
		{"a color that is none", "[themes.mine]\nheadings = \"#ffffff\"", []string{`2:1:8 themes.mine.headings: not a color of a theme; did you mean themes.mine.heading?`}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := Parse([]byte(tt.src))
			var got []string
			for _, p := range f.Problems {
				got = append(got, fmt.Sprintf("%d:%d:%d %s", p.Line, p.Column, p.Width, p.Message()))
				if want := strings.Split(strings.TrimPrefix(tt.src, "\ufeff"), "\n")[p.Line-1]; p.Source != want {
					t.Errorf("the line is %q, want %q", p.Source, want)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
			if c, ok := f.Settings.Themes["mine"]; ok && (c.Base != "" || len(c.Colors) > 0) {
				t.Errorf("the theme is %+v", c)
			}
			f.Settings.Themes = nil
			if !reflect.DeepEqual(f.Settings, Default()) {
				t.Errorf("a setting with a mistake was used: %+v", f.Settings)
			}
		})
	}
}

// A mistake takes nothing else of the file with it.
func TestTheRestIsUsed(t *testing.T) {
	f := Parse([]byte(`
nonsense = 1
scrollbar = "never"
end_space = 0
[theme]
dark = "mine"
light = "other"
[code]
frame = "box"
wrap = "no"
[text]
width = "full"
[open]
editor = "FOO=${BAR} code -g {file}:{line}"
url = "open -a Safari {url}"
[search]
migemo_dict = "~/dict"
[keys]
quit = "ctrl+q"
copy = ["enter"]
outline = []
[themes.mine]
base = "tokyonight"
heading = "#FF9e64"
tab = "red"
`))
	want := Default()
	want.Scrollbar, want.Theme.Dark, want.Code.Frame, want.Text.Width = "never", "mine", "box", FullWidth
	want.Open = Open{Editor: "FOO=${BAR} code -g {file}:{line}", URL: "open -a Safari {url}"}
	want.Search.MigemoDict = "~/dict"
	want.Themes = map[string]theme.Custom{"mine": {Base: "tokyonight", Colors: map[string]color.RGBA{"heading": {0xff, 0x9e, 0x64, 0xff}}}}
	want.Keys = f.Settings.Keys
	if !reflect.DeepEqual(f.Settings, want) {
		t.Errorf("got %+v, want %+v", f.Settings, want)
	}
	for a, keys := range map[keymap.Action]string{keymap.Quit: "ctrl+q", keymap.Copy: "y", keymap.Outline: ""} {
		if got := strings.Join(f.Settings.Keys.Bound(a), " "); got != keys {
			t.Errorf("%s has the keys %q, want %q", a, got, keys)
		}
	}
	if len(f.Problems) != 6 {
		t.Errorf("%d problems, want 6: %v", len(f.Problems), f.Problems)
	}
}

func TestNotTOML(t *testing.T) {
	for _, tt := range []struct {
		src  string
		line int
	}{
		{"[code]\nframe = \"box\"\nwrap = \n", 3},
		{"[code]\nwrap = true\nwrap = false\n", 3},
		{"[code\n", 1},
		{"\xff = 1\n", 1},
	} {
		f := Parse([]byte(tt.src))
		if len(f.Problems) != 1 || !reflect.DeepEqual(f.Settings, Default()) {
			t.Errorf("Parse(%q) = %+v", tt.src, f)
			continue
		}
		p := f.Problems[0]
		if p.Line != tt.line || p.Column == 0 || p.Setting != "" || !strings.HasPrefix(p.Reason, "not TOML") {
			t.Errorf("Parse(%q) has the problem %+v, want it on line %d", tt.src, p, tt.line)
		}
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	file := func(name string) string { return filepath.Join(dir, name) }
	for _, err := range []error{
		os.WriteFile(file("good"), []byte("code.wrap = false\r\n"), 0o600),
		os.WriteFile(file("closed"), nil, 0),
		os.WriteFile(file("large"), make([]byte, maxBytes+1), 0o600),
		os.Symlink(file("good"), file("link")),
		os.Symlink(file("gone"), file("broken")),
		syscall.Mkfifo(file("pipe"), 0o600),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		name    string
		missing bool
		problem string
		wrap    bool
	}{
		{"good", false, "", false},
		{"link", false, "", false},
		{"nothing", true, "", true},
		{"nothing/here", true, "", true},
		{"broken", false, "it is a link to a file that is not there", true},
		{"closed", false, "permission denied", true},
		{".", false, "it is a directory", true},
		{"pipe", false, "it is not a regular file", true},
		{"large", false, "it is too large", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.name == "closed" && os.Getuid() == 0 {
				t.Skip("root reads it")
			}
			f := Load(file(tt.name))
			if f.Missing != tt.missing || f.Settings.Code.Wrap != tt.wrap {
				t.Errorf("got %+v", f)
			}
			if tt.problem == "" && len(f.Problems) == 0 {
				return
			}
			if len(f.Problems) != 1 || tt.problem == "" || !strings.HasSuffix(f.Problems[0].Message(), tt.problem) || f.Problems[0].Line != 0 {
				t.Errorf("got the problems %+v, want %q", f.Problems, tt.problem)
			}
		})
	}
}

// Whatever is in the file, reading it ends with settings that can be used.
func FuzzParse(f *testing.F) {
	f.Add(defaults)
	f.Add("[keys]\ndown = [\"x\"]\noutline = [\"j\"]\nquit = [\"o\"]")
	f.Add("a.b.c = [[1, {x = 2}], \"\"\"\nx\"\"\"]\n[[keys]]\n[keys.x.x]")
	f.Add("theme.dark = \"a\"\n[themes.a]\nbase = \"nord\"\ntext = \"#123456\"\n[themes.b.c]\n[[themes.d]]")
	f.Fuzz(func(t *testing.T, src string) {
		got := Parse([]byte(src))
		s := got.Settings
		for _, d := range All() {
			if d.Kind == Choice && !slices.Contains(d.Choices(s), d.Get(s)) {
				t.Errorf("%s is %v", d.Name, d.Get(s))
			}
		}
		for _, term := range []theme.Terminal{{SchemeKnown: true}, {}} {
			if _, err := theme.Choose(s.Theme.Mode, s.Theme.Dark, s.Theme.Light, s.Themes, term); err != nil {
				t.Error(err)
			}
		}
		if s.Text.Width != FullWidth && s.Text.Width < MinWidth {
			t.Errorf("the text is %d wide", s.Text.Width)
		}
		for _, p := range got.Problems {
			if p.Reason == "" || p.Line < 0 || p.Column < 0 {
				t.Errorf("a problem without a reason or outside the file: %+v", p)
			}
		}
	})
}
