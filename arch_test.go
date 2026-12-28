package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// packages are the packages and what each may import, from the bottom layer
// up. A package imports only from lower layers, only the outside modules
// listed for it, and only the parts of the standard library that reach outside
// the process that are listed for it. docs/architecture.md is written from
// this, and TestArchitectureDoc keeps the two the same. Test files are not
// checked: a test may import what helps it.
//
// A package that is not here fails the test, so a new one is placed on
// purpose. One that is planned has its place already, so that packages written
// at the same time do not all add lines at one spot. Whoever writes it takes
// the mark away and lists what it imports.
var packages = []pkg{
	{
		path:  "internal/editor",
		layer: 0,
		does:  "The command that opens a file at a line in the editor of the user, whatever the file is called",
	},

	{
		path:  "internal/flock",
		layer: 0,
		does:  "The lock of a file, for what several teletext must not do at the same moment",
		std:   []string{"syscall"},
	},

	{
		path:  "internal/formula",
		layer: 0,
		does:  "How a formula in a sentence is shown: as text, as a picture or as its TeX",
	},

	{
		path:     "internal/highlight",
		layer:    0,
		does:     "What the parts of source code are: keywords, comments and so on, whatever their colors",
		external: []string{"github.com/alecthomas/chroma"},
	},

	{
		path:  "internal/logging",
		layer: 0,
		does:  "The slog logger, the log file and the attribute keys",
	},

	{
		path:  "internal/match",
		layer: 0,
		does:  "Where the words one searches for are in a text, by one rule for every search",
	},

	{
		path:  "internal/migemo",
		layer: 0,
		does:  "Finding Japanese text by how it is written in Latin letters",
	},

	{
		path:  "internal/near",
		layer: 0,
		does:  "The name closest to a mistyped one, for did-you-mean",
	},

	{
		path:  "internal/text",
		layer: 0,
		does:  "Text that others wrote made fit to draw or to copy, as types only it can make",
	},

	{
		path:     "internal/tui/theme",
		layer:    0,
		does:     "The built-in themes, and every color of the screen by what it means",
		external: []string{"github.com/charmbracelet/x/ansi"},
	},

	{
		path:  "internal/version",
		layer: 0,
		does:  "The release version, which the release tooling updates",
	},

	{
		path:  "internal/whole",
		layer: 0,
		does:  "Reading and writing the small files that teletext keeps for itself, each of them whole",
		std:   []string{"syscall"},
	},

	{
		path:  "internal/xdg",
		layer: 0,
		does:  "Where teletext keeps its files, from the environment it is given",
	},

	{
		path:     "internal/doc",
		layer:    1,
		does:     "Markdown as a tree of blocks that know their place in the source, and which block is which after the file changed",
		local:    []string{"internal/text"},
		external: []string{"github.com/yuin/goldmark"},
	},

	{
		path:  "internal/remote",
		layer: 1,
		does:  "The socket another process opens files in a running viewer through, on both ends",
		local: []string{"internal/flock"},
		std:   []string{"net", "syscall"},
	},

	{
		path:  "internal/run",
		layer: 1,
		does:  "Running other programs, the editor in the terminal among them",
		local: []string{"internal/xdg"},
		std:   []string{"os/exec", "syscall"},
	},

	{
		path:     "internal/tui/draw",
		layer:    1,
		does:     "What every part of the screen draws with: styled rows, frames, the scrollbar and the places to press",
		local:    []string{"internal/text", "internal/tui/theme"},
		external: []string{"github.com/charmbracelet/x/ansi"},
	},

	{
		path:  "internal/tui/keymap",
		layer: 1,
		does:  "The actions and their keys",
		local: []string{"internal/near"},
	},

	{
		path:     "internal/config",
		layer:    2,
		does:     "The settings: their table, and the config file: its mistakes, saving to it and reading it again when it changed",
		local:    []string{"internal/editor", "internal/flock", "internal/near", "internal/tui/keymap", "internal/tui/theme"},
		external: []string{"github.com/pelletier/go-toml/v2"},
	},

	{
		path:  "internal/files",
		layer: 2,
		does:  "The files: reading them, telling when they changed, their order by name, and what is in a directory",
		std:   []string{"syscall"},
	},

	{
		path:  "internal/layout",
		layer: 2,
		does:  "The rows of a document at a width, as text that says what it is, with no colors and no terminal",
		local: []string{"internal/doc", "internal/highlight", "internal/text"},
	},

	{
		path:  "internal/picture/fetch",
		layer: 2,
		does:  "Getting images from the web, from public addresses only",
		std:   []string{"net", "net/http", "syscall"},
	},

	{
		path:     "internal/picture/render",
		layer:    2,
		does:     "What the drawing process does: images, SVG, diagrams and formulas made into pixels",
		local:    []string{"internal/version"},
		external: []string{"github.com/dop251/goja", "github.com/xo/okage", "golang.org/x/image"},
	},

	{
		path:  "internal/release",
		layer: 2,
		does:  "Whether a newer teletext is out, what changed in each release, and what to tell after an update",
		local: []string{"internal/flock", "internal/text", "internal/whole"},
		std:   []string{"net/http"},
	},

	{
		path:  "internal/picture",
		layer: 3,
		does:  "The drawing process seen from the viewer: starting it, talking to it, its limits of time and memory, and which image is which",
		local: []string{"internal/logging", "internal/picture/fetch", "internal/picture/render", "internal/text", "internal/version"},
		std:   []string{"os/exec"},
	},

	{
		path:  "internal/state",
		layer: 2,
		does:  "The places read up to, what was folded and the bookmarks, kept for the next time",
		local: []string{"internal/doc", "internal/flock", "internal/whole"},
	},

	{
		path:  "internal/tui/field",
		layer: 2,
		does:  "A place to write a line of text in",
		local: []string{"internal/text", "internal/tui/draw"},
	},

	{
		path:  "internal/tui/keyhelp",
		layer: 3,
		does:  "The list of every key",
		local: []string{"internal/text", "internal/tui/draw", "internal/tui/keymap", "internal/tui/theme"},
	},

	{
		path:  "internal/tui/pick",
		layer: 3,
		does:  "The text that a drag of the mouse chooses, and what of it is copied",
		local: []string{"internal/doc", "internal/layout", "internal/text"},
	},

	{
		path:     "internal/tui/popup",
		layer:    3,
		does:     "What is laid over the document: where it goes and how large it is, its keys and the mouse, and how it is closed",
		local:    []string{"internal/text", "internal/tui/draw", "internal/tui/field", "internal/tui/keymap", "internal/tui/theme"},
		external: []string{"charm.land/bubbletea/v2"},
	},

	{
		path:  "internal/tui/whatsnew",
		layer: 3,
		does:  "The release notes on the screen",
		local: []string{"internal/release", "internal/text", "internal/tui/draw", "internal/tui/theme"},
	},

	{
		path:  "internal/tui",
		layer: 4,
		does:  "The program on the screen: the tabs, the lists of files, the keys and the mouse",
		local: []string{
			"internal/config", "internal/doc", "internal/editor", "internal/files", "internal/formula", "internal/highlight", "internal/layout",
			"internal/logging", "internal/match", "internal/migemo", "internal/picture", "internal/picture/render", "internal/release", "internal/remote", "internal/state", "internal/text",
			"internal/tui/draw", "internal/tui/field", "internal/tui/keyhelp", "internal/tui/keymap", "internal/tui/pick", "internal/tui/popup", "internal/tui/theme",
			"internal/tui/whatsnew",
		},
		external: []string{"charm.land/bubbletea/v2", "github.com/charmbracelet/ultraviolet", "github.com/charmbracelet/x/ansi"},
	},

	{
		path:  "internal/app",
		layer: 5,
		does:  "Putting it together: the command line, and what each part is given",
		local: []string{
			"internal/config", "internal/editor", "internal/files", "internal/highlight", "internal/logging", "internal/migemo", "internal/near",
			"internal/picture", "internal/picture/render", "internal/release", "internal/remote", "internal/run", "internal/state", "internal/text", "internal/tui", "internal/tui/theme",
			"internal/version", "internal/xdg",
		},
		external: []string{"github.com/charmbracelet/x/term", "github.com/spf13/cobra"},
		std:      []string{"syscall"},
	},

	{
		path:  "",
		layer: 6,
		does:  "Calls app.Run, or draws the pictures when it is the drawing process",
		local: []string{"internal/app", "internal/picture/render"},
	},
}

// pkg is a package's place.
type pkg struct {
	path     string   // in this module; empty for main
	layer    int      // it may import from lower ones
	does     string   // what it is for
	planned  bool     // it is not written yet
	local    []string // packages of this module, by their path in it
	external []string // outside modules
	std      []string // parts of the standard library, as reaches names them
}

// owners are who may have what belongs to a few packages only, whatever the
// entries above allow. A path that ends in /... is for those below it too.
var owners = []owner{
	{"net", []string{"internal/picture/fetch", "internal/remote"}},
	{"net/http", []string{"internal/picture/fetch", "internal/release"}},
	{"os/exec", []string{"internal/picture", "internal/run"}},
	{"charm.land/bubbletea", []string{"internal/tui/..."}},
	{"github.com/dop251/goja", []string{"internal/picture/render"}},
	{"github.com/xo/okage", []string{"internal/picture/render"}},
	{"github.com/yuin/goldmark", []string{"internal/doc"}},
}

type owner struct {
	what string
	who  []string
}

func (o owner) allows(path string) bool {
	return slices.ContainsFunc(o.who, func(w string) bool {
		below, ok := strings.CutSuffix(w, "/...")
		return path == w || ok && within(path, below)
	})
}

// reaches is the part of the standard library that reaches outside the process
// that imp belongs to, and empty when it does not.
func reaches(imp string) string {
	switch {
	case imp == "net/url", imp == "net/netip", imp == "net/mail":
		return "" // these only read text
	case within(imp, "net/http"), imp == "expvar":
		return "net/http"
	case within(imp, "net"), imp == "crypto/tls", imp == "log/syslog":
		return "net"
	case imp == "os/exec", imp == "syscall", imp == "C":
		return imp
	}
	return ""
}

// within reports whether path is dir or below it.
func within(path, dir string) bool { return path == dir || strings.HasPrefix(path, dir+"/") }

const module = "github.com/babarot/teletext"

// violations are what is wrong with the table, and with the imports of the
// packages that are there, by their path in this module.
func violations(table []pkg, imports map[string][]string) []string {
	var out []string
	report := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }

	places := map[string]pkg{}
	for _, p := range table {
		if _, ok := places[p.path]; ok {
			report("%s has two places", name(p.path))
		}
		places[p.path] = p
	}

	for _, p := range table {
		for _, dep := range p.local {
			if d, ok := places[dep]; !ok {
				report("%s may import %s, which has no place", name(p.path), dep)
			} else if d.layer >= p.layer {
				report("%s (layer %d) may import %s (layer %d), which is not in a lower layer", name(p.path), p.layer, dep, d.layer)
			}
		}
		for _, o := range owners {
			for _, m := range slices.Concat(p.external, p.std) {
				// One that is listed by a part of its path has it as well
				if (m == o.what || !slices.Contains(p.std, m) && (within(m, o.what) || within(o.what, m))) && !o.allows(p.path) {
					report("%s may not have %s: only %s may", name(p.path), m, strings.Join(o.who, ", "))
				}
			}
		}
		if _, ok := imports[p.path]; ok && p.planned {
			report("%s is there and still planned: take the mark away and list what it imports", name(p.path))
		} else if !ok && !p.planned {
			report("%s is not there", name(p.path))
		}
	}

	for _, path := range slices.Sorted(maps.Keys(imports)) {
		p, ok := places[path]
		if !ok {
			report("%s has no place: give it one in arch_test.go", name(path))
			continue
		}
		if p.planned {
			continue // told above
		}
		used := map[string]bool{}
		for _, imp := range imports[path] {
			if dep, ok := strings.CutPrefix(imp, module+"/"); ok {
				used[dep] = true
				if !slices.Contains(p.local, dep) {
					report("%s imports %s, which is not listed for it", name(path), dep)
				}
			} else if first, _, _ := strings.Cut(imp, "/"); strings.Contains(first, ".") {
				i := slices.IndexFunc(p.external, func(m string) bool { return within(imp, m) })
				if i < 0 {
					report("%s imports %s, which is not listed for it", name(path), imp)
					continue
				}
				used[p.external[i]] = true
			} else if part := reaches(imp); part != "" {
				used[part] = true
				if !slices.Contains(p.std, part) {
					report("%s imports %s, and %s is not listed for it", name(path), imp, part)
				}
			}
		}
		for _, m := range slices.Concat(p.local, p.external, p.std) {
			if !used[m] {
				report("%s does not import %s, which is listed for it", name(path), m)
			}
		}
	}
	return out
}

func TestArchitecture(t *testing.T) {
	for _, v := range violations(packages, readImports(t, ".")) {
		t.Error(v)
	}
}

// TestViolations checks that each rule is kept, on a table of its own.
func TestViolations(t *testing.T) {
	const tea = "charm.land/bubbletea/v2"
	for _, tt := range []struct {
		name    string
		table   []pkg
		imports map[string][]string
		want    []string // a part of each message
	}{
		{
			"nothing wrong",
			[]pkg{
				{path: "internal/low", std: []string{"syscall"}},
				{path: "internal/later", layer: 1, planned: true},
				{path: "internal/run", layer: 1, local: []string{"internal/low"}, std: []string{"os/exec"}},
				{path: "internal/tui/draw", layer: 2, external: []string{tea}},
				{layer: 3, local: []string{"internal/run"}},
			},
			map[string][]string{
				"internal/low":      {"fmt", "net/url", "syscall"},
				"internal/run":      {"os/exec", module + "/internal/low"},
				"internal/tui/draw": {tea + "/key"},
				"":                  {module + "/internal/run"},
			},
			nil,
		},
		{
			"imports from the same layer",
			[]pkg{{path: "internal/a", local: []string{"internal/b"}}, {path: "internal/b"}},
			map[string][]string{"internal/a": {module + "/internal/b"}, "internal/b": nil},
			[]string{"internal/a (layer 0) may import internal/b (layer 0)"},
		},
		{
			"imports from a higher layer",
			[]pkg{{path: "internal/a", local: []string{"internal/b"}}, {path: "internal/b", layer: 1}},
			map[string][]string{"internal/a": {module + "/internal/b"}, "internal/b": nil},
			[]string{"internal/a (layer 0) may import internal/b (layer 1)"},
		},
		{
			"allows a package that has no place",
			[]pkg{{path: "internal/a", layer: 1, local: []string{"internal/b"}}},
			map[string][]string{"internal/a": {module + "/internal/b"}},
			[]string{"internal/a may import internal/b, which has no place"},
		},
		{
			"imports what is not listed",
			[]pkg{{path: "internal/a", layer: 1}, {path: "internal/b"}},
			map[string][]string{"internal/a": {module + "/internal/b", "example.com/m/sub", "syscall"}, "internal/b": nil},
			[]string{"internal/a imports internal/b", "internal/a imports example.com/m/sub", "internal/a imports syscall"},
		},
		{
			"lists what is not imported",
			[]pkg{{path: "internal/a", layer: 1, local: []string{"internal/b"}, external: []string{"example.com/m"}, std: []string{"syscall"}}, {path: "internal/b"}},
			map[string][]string{"internal/a": {"example.com/more"}, "internal/b": nil},
			[]string{
				"internal/a imports example.com/more",
				"internal/a does not import internal/b", "internal/a does not import example.com/m", "internal/a does not import syscall",
			},
		},
		{
			"a package without a place",
			nil,
			map[string][]string{"internal/new": nil},
			[]string{"internal/new has no place"},
		},
		{
			"a place twice",
			[]pkg{{path: "internal/a"}, {path: "internal/a"}},
			map[string][]string{"internal/a": nil},
			[]string{"internal/a has two places"},
		},
		{
			"a planned package that is there",
			[]pkg{{path: "internal/a", planned: true}},
			map[string][]string{"internal/a": nil},
			[]string{"internal/a is there and still planned"},
		},
		{
			"a package that is gone",
			[]pkg{{path: "internal/a"}},
			nil,
			[]string{"internal/a is not there"},
		},
		{
			"the network and programs outside their owners",
			[]pkg{{path: "internal/a", std: []string{"net", "net/http", "os/exec"}}},
			map[string][]string{"internal/a": {"net/smtp", "net/http/httputil", "os/exec"}},
			[]string{"internal/a may not have net:", "internal/a may not have net/http:", "internal/a may not have os/exec:"},
		},
		{
			"outside modules outside their owners",
			[]pkg{{path: "internal/tuition", external: []string{tea, "github.com/yuin/goldmark/v2", "github.com/xo/okage", "github.com/dop251/goja"}}},
			map[string][]string{"internal/tuition": {tea, "github.com/yuin/goldmark/v2/ast", "github.com/xo/okage", "github.com/dop251/goja"}},
			[]string{"may not have " + tea, "may not have github.com/yuin/goldmark/v2", "may not have github.com/xo/okage", "may not have github.com/dop251/goja"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := violations(tt.table, tt.imports)
			for _, want := range tt.want {
				if !slices.ContainsFunc(got, func(v string) bool { return strings.Contains(v, want) }) {
					t.Errorf("nothing says %q", want)
				}
			}
			if len(got) != len(tt.want) {
				t.Errorf("got %d messages, want %d:\n%s", len(got), len(tt.want), strings.Join(got, "\n"))
			}
		})
	}
}

// releases are the systems that a release is built for, as GOOS and GOARCH.
var releases = [][2]string{{"darwin", "amd64"}, {"darwin", "arm64"}, {"linux", "amd64"}, {"linux", "arm64"}}

// goList is what go list prints in dir for a build. Those of a release are
// without cgo, "0"; go install has it, "1", where there is a C compiler.
func goList(dir string, system [2]string, cgo string, args ...string) ([]byte, error) {
	cmd := exec.Command("go", append([]string{"list"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS="+system[0], "GOARCH="+system[1], "CGO_ENABLED="+cgo)
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		err = fmt.Errorf("%w: %s", err, exit.Stderr)
	}
	return out, err
}

// readImports are the imports of every package of the module in dir, by its
// path in it: those of every build together, since a file can be for some of
// them only.
func readImports(t *testing.T, dir string) map[string][]string {
	t.Helper()
	readSources(t)
	outs, errs := make([][]byte, 2*len(releases)), make([]error, 2*len(releases))
	var wg sync.WaitGroup
	for i := range outs {
		wg.Go(func() {
			outs[i], errs[i] = goList(dir, releases[i/2], []string{"0", "1"}[i%2], "-json=ImportPath,Imports,GoFiles,CgoFiles", "./...")
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatalf("go list: %v", err)
	}
	imports := map[string][]string{}
	dec := json.NewDecoder(bytes.NewReader(bytes.Join(outs, nil)))
	for {
		var p struct {
			ImportPath                 string
			Imports, GoFiles, CgoFiles []string
		}
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if len(p.GoFiles)+len(p.CgoFiles) > 0 { // not one of tests alone
			path := strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, module), "/")
			imports[path] = append(imports[path], p.Imports...)
		}
	}
	for path, imps := range imports {
		slices.Sort(imps)
		imports[path] = slices.Compact(imps)
	}
	return imports
}

// TestReadImports checks that an import is seen that only some builds
// have.
func TestReadImports(t *testing.T) {
	dir := t.TempDir()
	for path, src := range map[string]string{
		"go.mod":        "module " + module + "\n",
		"a/a.go":        "package a\n",
		"a/a_darwin.go": "package a\n\nimport _ \"os/exec\"\n",
		"a/a_linux.go":  "package a\n\nimport _ \"net\"\n",
		"a/nocgo.go":    "//go:build !cgo\n\npackage a\n\nimport _ \"net/http\"\n",
		"a/cgo.go":      "//go:build cgo\n\npackage a\n\nimport _ \"log/syslog\"\n",
		"b/b_amd64.go":  "package b\n\nimport _ \"syscall\"\n",
		"c/c_test.go":   "package c\n",
	} {
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := readImports(t, dir)
	want := map[string][]string{"a": {"log/syslog", "net", "net/http", "os/exec"}, "b": {"syscall"}}
	if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// readSources reads every Go file. go test keeps a result until a file that
// the test read changes, and does not see what go list reads, a process of its
// own.
func readSources(t *testing.T) {
	t.Helper()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && path != "." && strings.HasPrefix(d.Name(), "."):
			return filepath.SkipDir
		case !d.IsDir() && filepath.Ext(path) == ".go":
			_, err = os.ReadFile(path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// name is a package as people call it.
func name(path string) string {
	if path == "" {
		return "main"
	}
	return path
}

var update = flag.Bool("update", false, "write the files again that a test keeps true")

const (
	docPath  = "docs/architecture.md"
	docStart = "<!-- packages:start -->\n"
	docEnd   = "<!-- packages:end -->\n"
)

// docPackages is what docs/architecture.md has of the packages: a section
// each, since the rows of one table conflict when two branches change those
// next to each other.
func docPackages() string {
	quoted := func(ss []string) string { return "`" + strings.Join(ss, "`, `") + "`" }
	var b strings.Builder
	for _, p := range packages {
		planned := ""
		if p.planned {
			planned = ", not written yet"
		}
		fmt.Fprintf(&b, "\n### `%s`\n\nLayer %d%s. %s.\n", name(p.path), p.layer, planned, p.does)
		sep := "\n"
		for _, l := range []struct {
			what string
			of   []string
		}{{"Imports", p.local}, {"Outside modules", p.external}, {"Reaches outside the process with", p.std}} {
			if len(l.of) > 0 {
				fmt.Fprintf(&b, "%s- %s: %s\n", sep, l.what, quoted(l.of))
				sep = ""
			}
		}
	}
	b.WriteString("\n### What belongs to a few packages\n\n| | Only in |\n|---|---|\n")
	for _, o := range owners {
		fmt.Fprintf(&b, "| `%s` | %s |\n", o.what, quoted(o.who))
	}
	b.WriteString("\n")
	return b.String()
}

func TestArchitectureDoc(t *testing.T) {
	src, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	before, rest, ok := strings.Cut(string(src), docStart)
	got, after, ok2 := strings.Cut(rest, docEnd)
	if !ok || !ok2 {
		t.Fatalf("%s has no %s ... %s", docPath, strings.TrimSpace(docStart), strings.TrimSpace(docEnd))
	}
	want := docPackages()
	if got == want {
		return
	}
	if !*update {
		t.Fatalf("%s differs from the packages in arch_test.go; run go test -run TestArchitectureDoc -update .", docPath)
	}
	if err := os.WriteFile(docPath, []byte(before+docStart+want+docEnd+after), 0o644); err != nil {
		t.Fatal(err)
	}
}
