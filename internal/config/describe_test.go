package config

import (
	"encoding/json"
	"flag"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/theme"
)

func TestShow(t *testing.T) {
	if got := Show(Default(), true); got != "" {
		t.Errorf("the defaults differ from the defaults by\n%s", got)
	}
	src := `scrollbar = "never"

[text]
width = "full"

[themes.mine]
heading = "#0a0B0c"
base = "nord"

[themes.other]

[open]
editor = 'code -g "{file}:{line}"'

[search]
migemo_dict = "/a 'b' \"c\"\n\u202E"

[keys]
quit = ["q", "ctrl+q"]
outline = []
`
	f := Parse([]byte(src))
	if len(f.Problems) > 0 {
		t.Fatal(f.Problems)
	}
	// In the order of the tables, whatever that of the file was
	want := `scrollbar = "never"

[text]
width = "full"

[open]
editor = 'code -g "{file}:{line}"'

[search]
migemo_dict = "/a 'b' \"c\"\n\u202E"

[keys]
outline = []
quit = ["q", "ctrl+q"]

[themes.mine]
base = "nord"
heading = "#0a0b0c"

[themes.other]
base = "terminal"
`
	if got := Show(f.Settings, true); got != want {
		t.Errorf("only what changed is\n%s\nwant\n%s", got, want)
	}
	f.Settings.Themes["other"] = theme.Custom{Base: "terminal", Colors: map[string]color.RGBA{}}
	for _, only := range []bool{true, false} {
		if again := Parse([]byte(Show(f.Settings, only))); len(again.Problems) > 0 || !reflect.DeepEqual(again.Settings, f.Settings) {
			t.Errorf("what is shown reads as %+v, %v", again.Settings, again.Problems)
		}
	}
	doc, err := decode([]byte(Show(Default(), false)))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range everyPath() {
		if !has(doc, path) {
			t.Errorf("%s is not shown", strings.Join(path, "."))
		}
	}
}

// everyPath is where every setting and every key is in a file.
func everyPath() [][]string {
	var out [][]string
	for _, d := range All() {
		out = append(out, d.path())
	}
	for _, d := range keymap.Defs() {
		out = append(out, []string{keymap.Table, string(d.Action)})
	}
	return out
}

func has(doc map[string]any, path []string) bool {
	v, ok := doc[path[0]]
	if t, table := v.(map[string]any); table && len(path) > 1 {
		return has(t, path[1:])
	}
	return ok && len(path) == 1
}

// Whatever text a setting has, it is written so that it reads as the same, and
// nothing in it does anything to a terminal.
func FuzzQuoted(f *testing.F) {
	for _, s := range []string{"", `a"b`, `it's "so"`, "\\", "\x00\x1b[31m\x7f", "\u202e\U000e0001", "'''\r\n\t"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return
		}
		q := quoted(s)
		if got := decodeValue([]byte(q)); got != s {
			t.Errorf("%q is written as %s, which reads as %q", s, q, got)
		}
		if strings.ContainsAny(q, "\x1b\n\r\x7f\u202e") {
			t.Errorf("%q is written as %q", s, q)
		}
	})
}

func TestReference(t *testing.T) {
	all := Reference()
	// It is a config file with the defaults, and so is it with what is only
	// shown as an example.
	if f := Parse([]byte(all)); len(f.Problems) > 0 || !reflect.DeepEqual(f.Settings, Default()) {
		t.Errorf("it reads as %+v, %v", f.Settings, f.Problems)
	}
	_, example, _ := strings.Cut(all, "\n# [themes.mine]")
	if f := Parse([]byte("[themes.mine]" + strings.ReplaceAll(example, "\n# ", "\n"))); len(f.Problems) > 0 || len(f.Settings.Themes["mine"].Colors) != 1 {
		t.Errorf("the example reads as %+v, %v", f.Settings.Themes, f.Problems)
	}
	doc, err := decode([]byte(all))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range everyPath() {
		if !has(doc, path) {
			t.Errorf("%s is not in it", strings.Join(path, "."))
		}
	}
	unwrapped := strings.ReplaceAll(all, "\n# ", " ")
	for _, d := range All() {
		if !strings.Contains(unwrapped, d.Does) {
			t.Errorf("%s is not told of", d.Name)
		}
		for _, v := range d.Values {
			if !strings.Contains(unwrapped, v) {
				t.Errorf("%s: %s is not told of", d.Name, v)
			}
		}
	}
	for _, key := range theme.ColorKeys() {
		if !strings.Contains(unwrapped, key) {
			t.Errorf("the color %s is not told of", key)
		}
	}
	for l := range strings.Lines(all) {
		if strings.HasPrefix(l, "#") && len(l) > 80 {
			t.Errorf("too long: %s", l)
		}
	}
	if want := "\n[text]\n# The columns of the text at most. A whole number, 20 or more, or \"full\" for\n# the whole screen.\nwidth = 100\n"; !strings.Contains(all, want) {
		t.Errorf("without\n%s\nit is\n%s", want, all)
	}
}

var update = flag.Bool("update", false, "rewrite docs/config.schema.json")

func TestSchemaFile(t *testing.T) {
	const path = "../../docs/config.schema.json"
	// The URL is that of a file of the release, which has the name it has here.
	release, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(SchemaURL, "/"+filepath.Base(path)) || strings.Count(string(release), "- glob: "+strings.TrimPrefix(path, "../../")+"\n") != 2 {
		t.Errorf("the config file names the schema %s, and no release has %s, or not in its checksums", SchemaURL, path)
	}
	if *update {
		if err := os.WriteFile(path, Schema(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(Schema()) {
		t.Errorf("%s is behind the settings; run go test ./internal/config -run TestSchemaFile -update", path)
	}
}

// The schema takes what Parse takes, and refuses the mistakes that it can know
// of.
func TestSchema(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal(Schema(), &schema); err != nil {
		t.Fatal(err)
	}
	valid := func(src string) bool {
		doc, err := decode([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		return conforms(t, schema, doc)
	}
	good := []string{"", NewFile, defaults, Show(Default(), false), "keys.quit = \"x\"\nkeys.close_tab = []", "text.width = 20", "text.width = \"full\"",
		"theme.dark = \"mine\"\n[themes.mine]", "[themes.a_B-1]\nbase = \"nord\"\ntab_bg = \"#aAbB09\""}
	bad := []string{"[cod]", "code = 1", "keys = []", "[keys]\nquit = [\"\"]", "[keys]\nquit = [\"X\", \"X\"]", "text.width = 19", "text.width = 80.5", "text.width = \"80\"",
		"themes = 1", "[themes.nord]", "[themes.\"a b\"]", "[themes.a]\nbase = \"b\"", "[themes.a]\ntext = \"red\"", "[themes.a]\nx = \"#000000\"", "theme.dark = \"a b\""}
	for _, d := range All() {
		for _, v := range d.Values {
			good = append(good, d.Name+" = "+quoted(v))
		}
		wrong := `"no such value"`
		if d.Kind == String {
			wrong = "1"
		}
		bad = append(bad, d.Name+" = "+wrong, d.Name+"x = true")
	}
	for _, d := range keymap.Defs() {
		bad = append(bad, d.Name()+" = 1")
	}
	for _, src := range good {
		if ps := Parse([]byte(src)).Problems; len(ps) > 0 || !valid(src) {
			t.Errorf("%v, valid is %v, for\n%s", ps, valid(src), src)
		}
	}
	for _, src := range bad {
		if ps := Parse([]byte(src)).Problems; len(ps) == 0 || valid(src) {
			t.Errorf("%v, valid is %v, for\n%s", ps, valid(src), src)
		}
	}
}

// conforms reports whether v is as the schema says. It knows only what Schema
// uses.
func conforms(t *testing.T, schema map[string]any, v any) bool {
	t.Helper()
	as := func(name string) map[string]any { m, _ := schema[name].(map[string]any); return m }
	kind := map[string]string{"string": "string", "int64": "integer", "float64": "number", "bool": "boolean", "[]interface {}": "array", "map[string]interface {}": "object"}[fmt.Sprintf("%T", v)]
	for word, want := range schema {
		ok := true
		switch word {
		case "$schema", "$id", "title", "description", "default":
		case "type":
			ok = want == kind
			if several, is := want.([]any); is {
				ok = slices.Contains(several, any(kind))
			}
		case "enum":
			list, _ := want.([]any)
			ok = slices.Contains(list, v)
		case "minimum":
			least, _ := want.(float64)
			n, is := v.(int64)
			ok = !is || float64(n) >= least
		case "anyOf":
			list, _ := want.([]any)
			ok = slices.ContainsFunc(list, func(one any) bool {
				m, _ := one.(map[string]any)
				return conforms(t, m, v)
			})
		case "not":
			ok = !conforms(t, as("not"), v)
		case "pattern":
			p, _ := want.(string)
			s, is := v.(string)
			ok = !is || regexp.MustCompile(p).MatchString(s)
		case "propertyNames":
			m, _ := v.(map[string]any)
			for name := range m {
				ok = ok && conforms(t, as("propertyNames"), name)
			}
		case "minLength":
			least, _ := want.(float64)
			s, is := v.(string)
			ok = !is || float64(len(s)) >= least
		case "items":
			list, _ := v.([]any)
			for _, item := range list {
				ok = ok && conforms(t, as("items"), item)
			}
		case "uniqueItems":
			list, _ := v.([]any)
			for i, item := range list {
				ok = ok && !slices.Contains(list[:i], item)
			}
		case "properties", "additionalProperties":
			m, _ := v.(map[string]any)
			for name, inner := range m {
				p, there := as("properties")[name].(map[string]any)
				if !there {
					p, there = schema["additionalProperties"].(map[string]any)
				}
				ok = ok && there && conforms(t, p, inner)
			}
		default:
			t.Errorf("the schema has %s, which is not checked here", word)
		}
		if !ok {
			return false
		}
	}
	return true
}

func TestGetAndSet(t *testing.T) {
	for name, v := range map[string]any{"code.frame": "box", "scrollbar": "never", "code.wrap": false, "text.width": FullWidth, "open.url": "firefox {url}", "theme.light": "mine"} {
		d, ok := Find(name)
		s := Default()
		s.Themes = map[string]theme.Custom{"mine": {}}
		if err := d.Set(&s, v); !ok || err != nil || d.Get(s) != v {
			t.Errorf("%s is %v after it was set to %v: %v", name, d.Get(s), v, err)
		}
	}
	for name, v := range map[string]any{"code.frame": "x", "scrollbar": true, "code.wrap": "true", "text.width": 1, "search.migemo_dict": "/\xff", "text.urls": math.Inf(1), "theme.light": "mine"} {
		d, _ := Find(name)
		s := Default()
		if err := d.Set(&s, v); err == nil || !strings.HasPrefix(err.Error(), name+": must ") || !reflect.DeepEqual(s, Default()) {
			t.Errorf("%s is %v after it was set to %v: %v", name, d.Get(s), v, err)
		}
	}
	if _, ok := Find("keys.quit"); ok {
		t.Error("the keys are not in the table")
	}
}
