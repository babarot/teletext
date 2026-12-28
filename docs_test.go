package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/babarot/teletext/internal/app"
	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	usagePath    = "docs/usage.md"
	settingsPath = "docs/settings.md"
)

// guides are the documents for the user.
var guides = []string{"README.md", usagePath, settingsPath, "docs/safety.md"}

var (
	inCode    = regexp.MustCompile("`([^`\n]+)`")
	tomlBlock = regexp.MustCompile("(?s)```toml\n(.*?)```")
	// linked is where a link or an image leads, in Markdown or in HTML.
	linked   = regexp.MustCompile(`\]\(([^)\s]+)\)|(?:src|srcset|href)="([^"]+)"`)
	heading  = regexp.MustCompile(`(?m)^#+ (.+)$`)
	noAnchor = regexp.MustCompile(`[^\p{L}\p{N} _-]`)
	// dotted is what looks like the name of a setting, and other is what does so
	// and is a file or a host.
	dotted = regexp.MustCompile(`^[a-z_]+\.[a-z_.-]+$`)
	other  = regexp.MustCompile(`\.(md|json|toml|log|lock|com)$`)
	// aFlag is one on a command line, and helpFlag one that --help lists.
	aFlag    = regexp.MustCompile(`(?:^|[\s(])(--?[a-z][a-z-]*)`)
	helpFlag = regexp.MustCompile(`(?m)^ +(?:(-[a-z]), )?(--[a-z-]+)`)
	// helpCommand is a command that --help lists.
	helpCommand = regexp.MustCompile(`(?m)^  ([a-z]+) {2,}\S`)
	// ours is a command line of teletext, in code.
	ours = regexp.MustCompile(`(?m)(?:^|[\s|])teletext( [^|#\n]*)?`)
)

func document(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// table gives the cells of the table between the marks with a name, without its
// head. A | in a cell is written \|.
func table(t *testing.T, path, name string) [][]string {
	t.Helper()
	_, rest, _ := strings.Cut(document(t, path), "<!-- "+name+":start -->\n")
	src, _, ok := strings.Cut(rest, "<!-- "+name+":end -->")
	if !ok {
		t.Fatalf("%s has no table of the %s", path, name)
	}
	var rows [][]string
	for l := range strings.Lines(src) {
		if strings.HasPrefix(l, "|") {
			rows = append(rows, cells(l))
		}
	}
	if len(rows) < 3 {
		t.Fatalf("the table of the %s in %s is empty", name, path)
	}
	return rows[2:]
}

func cells(l string) []string {
	l = strings.ReplaceAll(strings.TrimSpace(l), `\|`, "\x00")
	out := strings.Split(strings.TrimSuffix(strings.TrimPrefix(l, "|"), "|"), "|")
	for i := range out {
		out[i] = strings.ReplaceAll(strings.TrimSpace(out[i]), "\x00", "|")
	}
	return out
}

// codes are the parts of s that are code.
func codes(s string) []string {
	var out []string
	for _, m := range inCode.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

// run is what teletext answers in a home of its own, without a terminal.
func run(t *testing.T, args ...string) (code int, out string) {
	t.Helper()
	var b bytes.Buffer
	code = app.Build{}.Run(args, []string{"HOME=" + t.TempDir()}, nil, &b, &b)
	return code, b.String()
}

// TestDocumentedSettings checks that every setting the documents name is one,
// and that the config files in them have no mistakes.
func TestDocumentedSettings(t *testing.T) {
	var names []string
	for _, s := range config.All() {
		names = append(names, s.Name)
	}
	for _, d := range keymap.Defs() {
		names = append(names, d.Name())
	}
	for _, path := range guides {
		src := document(t, path)
		for _, c := range codes(src) {
			name, _, _ := strings.Cut(c, " = ")
			if dotted.MatchString(name) && !other.MatchString(name) && !slices.Contains(names, name) {
				t.Errorf("%s names %s, which is no setting", path, name)
			}
		}
		for _, m := range tomlBlock.FindAllStringSubmatch(src, -1) {
			for _, p := range config.Parse([]byte(m[1])).Problems {
				t.Errorf("%s has a config file with a mistake: %s", path, p.Message())
			}
		}
	}
}

// TestSettingsTable checks that every setting is in the table, with its default
// and with the values to choose from.
func TestSettingsTable(t *testing.T) {
	var want, got []string
	rows := map[string][]string{}
	for _, r := range table(t, settingsPath, "settings") {
		name := strings.Trim(r[0], "`")
		got, rows[name] = append(got, name), r
	}
	for _, s := range config.All() {
		want = append(want, s.Name)
		r := rows[s.Name]
		if len(r) != 3 {
			t.Errorf("no row of three cells for %s", s.Name)
			continue
		}
		def := fmt.Sprintf("`%v`", s.Get(config.Default()))
		if v, ok := s.Get(config.Default()).(string); ok {
			def = fmt.Sprintf("`%q`", v)
		}
		if r[1] != def {
			t.Errorf("the default of %s is %s, not %s", s.Name, def, r[1])
		}
		if s.Kind != config.Choice {
			continue
		}
		// Those in code are the values, whatever else is told
		told := codes(r[2])
		for _, v := range s.Values {
			if !slices.Contains(told, v) {
				t.Errorf("%s can be %s as well", s.Name, v)
			}
		}
		for _, v := range told {
			if !slices.Contains(s.Values, v) && !strings.ContainsAny(v, "[]<") {
				t.Errorf("%s cannot be %s", s.Name, v)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the table has\n%q\nand the settings are\n%q", got, want)
	}
}

// TestKeysTable checks that every action is in the table, with its keys.
func TestKeysTable(t *testing.T) {
	var want, got []string
	for _, d := range keymap.Defs() {
		want = append(want, fmt.Sprintf("%s %q %s", d.Action, d.Keys, d.Does))
	}
	for _, r := range table(t, settingsPath, "keys") {
		if len(r) != 3 {
			t.Fatalf("%q does not have three cells", r)
		}
		got = append(got, fmt.Sprintf("%s %q %s", strings.Trim(r[0], "`"), codes(r[1]), r[2]))
	}
	if !slices.Equal(got, want) {
		t.Errorf("the table has\n%s\nand the keys are\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, f := range keymap.Fixed() {
		if !slices.Contains(codes(document(t, settingsPath)), f.Key) {
			t.Errorf("%s does not tell of %s, which cannot be changed", settingsPath, f.Key)
		}
	}
}

// TestDocumentedKeys checks that each key in a table of keys does something by
// default. What it does is for the reader to compare with the list of ?.
func TestDocumentedKeys(t *testing.T) {
	known := map[string]bool{}
	for _, d := range keymap.Defs() {
		for _, k := range d.Keys {
			known[k] = true
		}
	}
	for _, f := range keymap.Fixed() {
		known[f.Key] = true
	}
	for _, path := range []string{"README.md", usagePath} {
		n, in := 0, false
		for l := range strings.Lines(document(t, path)) {
			if !strings.HasPrefix(l, "|") {
				in = false
				continue
			}
			first := cells(l)[0]
			in = in || first == "Key"
			if !in {
				continue
			}
			for _, k := range codes(first) {
				n++
				if !known[k] {
					t.Errorf("%s has the key %s, which does nothing", path, k)
				}
			}
		}
		if n == 0 {
			t.Errorf("%s has no table of keys", path)
		}
	}
}

// TestDocumentedThemes checks the names of the colors, and that a theme is
// named only where the settings are told.
func TestDocumentedThemes(t *testing.T) {
	var got []string
	for _, r := range table(t, settingsPath, "colors") {
		got = append(got, codes(r[0])...)
	}
	if want := theme.ColorKeys(); !slices.Equal(got, want) {
		t.Errorf("the table has the colors\n%q\nand they are\n%q", got, want)
	}
}

// TestDocumentedFlags checks that the documents have every flag and command that
// --help has, and none besides.
func TestDocumentedFlags(t *testing.T) {
	long, short, commands := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, args := range [][]string{{}, {"open"}, {"config"}, {"config", "show"}} {
		_, help := run(t, append(args, "--help")...)
		for _, m := range helpFlag.FindAllStringSubmatch(help, -1) {
			long[m[2]] = true
			if m[1] != "" {
				short[m[1]] = true
			}
		}
		_, list, _ := strings.Cut(help, "Available Commands:\n")
		list, _, _ = strings.Cut(list, "\n\n")
		for _, m := range helpCommand.FindAllStringSubmatch(list, -1) {
			commands[strings.TrimSpace(strings.Join(args, " ")+" "+m[1])] = true
		}
	}
	if len(long) < 5 || len(commands) < 5 {
		t.Fatalf("--help was not read: %v, %v", long, commands)
	}
	seen := map[string]bool{}
	for _, path := range guides {
		src := document(t, path)
		for _, m := range ours.FindAllStringSubmatch(code(src), -1) {
			for _, f := range aFlag.FindAllStringSubmatch(m[1], -1) {
				if seen[f[1]] = true; !long[f[1]] && !short[f[1]] {
					t.Errorf("%s has the flag %s, which is not there", path, f[1])
				}
			}
			words := strings.Fields(m[1])
			for n := 1; n <= min(2, len(words)); n++ {
				seen[strings.Join(words[:n], " ")] = true
			}
			if len(words) > 1 && words[0] == "config" && !commands["config "+words[1]] {
				t.Errorf("%s has teletext config %s, which is not there", path, words[1])
			}
		}
		for _, c := range codes(src) { // a flag by itself
			if strings.HasPrefix(c, "--") {
				name, _, _ := strings.Cut(c, " ")
				if seen[name] = true; !long[name] {
					t.Errorf("%s has the flag %s, which is not there", path, name)
				}
			}
		}
	}
	for _, has := range []map[string]bool{long, commands} {
		for name := range has {
			if !seen[name] {
				t.Errorf("%s is in --help, and the documents do not tell of it", name)
			}
		}
	}
	for _, r := range table(t, usagePath, "flags") {
		for _, c := range codes(r[0]) {
			if name, _, _ := strings.Cut(c, " "); !long[name] && !short[name] {
				t.Errorf("the table has the flag %s, which is not there", name)
			}
		}
	}
}

// code is all code of a document, with a line for each piece.
func code(src string) string {
	var b strings.Builder
	in := false
	for l := range strings.Lines(src) {
		switch {
		case strings.HasPrefix(l, "```"):
			in = !in
		case in:
			b.WriteString(l)
		default:
			for _, c := range codes(l) {
				b.WriteString(c + "\n")
			}
		}
	}
	return b.String()
}

// TestDocumentedExitCodes ends teletext with each code of the table.
func TestDocumentedExitCodes(t *testing.T) {
	calls := map[int][][]string{
		0: {{"--version"}, {"config", "check"}},
		1: {{"nope.md"}, {"--config", "nope.toml", "README.md"}, {"open", "--socket", "nope.sock", "nope.md"}},
		2: {{"--nope"}, {"--theme", "nope", "README.md"}, {}, {"open", "README.md"}},
		3: {{"open", "--socket", filepath.Join(t.TempDir(), "s"), "README.md"}},
	}
	told := map[int]bool{}
	for _, r := range table(t, usagePath, "codes") {
		n, err := strconv.Atoi(strings.Trim(r[0], "`"))
		if err != nil {
			t.Fatal(err)
		}
		told[n] = true
		if calls[n] == nil {
			t.Errorf("nothing ends with %d", n)
		}
	}
	for want, all := range calls {
		if !told[want] {
			t.Errorf("the table does not have %d", want)
		}
		for _, args := range all {
			if got, out := run(t, args...); got != want {
				t.Errorf("teletext %s ended with %d, want %d: %s", strings.Join(args, " "), got, want, out)
			}
		}
	}
}

// TestDocumentLinks checks that what the documents link to is there.
func TestDocumentLinks(t *testing.T) {
	for _, path := range guides {
		for _, m := range linked.FindAllStringSubmatch(document(t, path), -1) {
			target := m[1] + m[2]
			if strings.Contains(target, "://") {
				continue
			}
			file, anchor, _ := strings.Cut(target, "#")
			to := path
			if file != "" {
				to = filepath.Join(filepath.Dir(path), file)
			}
			if _, err := os.Stat(to); err != nil {
				t.Errorf("%s links to %s: %v", path, target, err)
				continue
			}
			if anchor == "" {
				continue
			}
			var anchors []string
			for _, h := range heading.FindAllStringSubmatch(document(t, to), -1) {
				a := noAnchor.ReplaceAllString(strings.ToLower(h[1]), "")
				anchors = append(anchors, strings.ReplaceAll(a, " ", "-"))
			}
			if !slices.Contains(anchors, anchor) {
				t.Errorf("%s links to %s, and there is no such heading", path, target)
			}
		}
	}
}
