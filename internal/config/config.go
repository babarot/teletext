// Package config reads teletext's config file. It holds the one table of the
// settings, with the default and the allowed values of each.
//
// A mistake never keeps teletext from starting. The setting with the mistake
// takes its default, the rest of the file is used, and the mistake is kept as
// a Problem to show.
package config

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/babarot/teletext/internal/near"
	"github.com/babarot/teletext/internal/tui/keymap"
)

// FileName is the config file in teletext's config directory.
const FileName = "config.toml"

// SchemaURL is the JSON Schema of the config file, for editors. It is that of the
// last release: the one in main can have settings that no release knows yet, and
// one of a certain release would be left behind by an update.
const SchemaURL = "https://github.com/babarot/teletext/releases/latest/download/config.schema.json"

const (
	// NewFile is a config file with no settings in it. It says where to find the
	// names of them, for an editor that does not know the schema.
	NewFile = "#:schema " + SchemaURL + "\n# All settings and keys, with their defaults:\n#   teletext config reference\n"
)

// maxBytes is more than any config file needs. Finding the places in a much
// larger one would keep the screen waiting.
const maxBytes = 64 << 10

// File is a config file as read.
type File struct {
	// Settings are ready to use whatever is wrong with the file.
	Settings Settings
	// Problems are in the order of the file.
	Problems []Problem
	// Missing is set when there is no file, which is no mistake.
	Missing bool
	// Reading counts what a Follower tells, from 1. Of two that come out of
	// order, the higher one is how the file is.
	Reading int
}

// Problem is something wrong in the file. What it quotes from the file is not
// fit to draw as it is; that is for the text package.
type Problem struct {
	// Setting is the setting that is not used, as code.wrap, or empty when it
	// is the whole file.
	Setting string
	// Reason says what is wrong. DidYouMean is what to write instead, or
	// empty.
	Reason, DidYouMean string
	// Line and Column are from 1, the column in bytes, and 0 when the problem
	// has no place in the file. Width is how many bytes it is about, and
	// Source the line itself.
	Line, Column, Width int
	Source              string
}

// Message is the problem in one line, without its place.
func (p Problem) Message() string {
	s := p.Reason
	if p.Setting != "" {
		s = p.Setting + ": " + s
	}
	if p.DidYouMean != "" {
		s += "; did you mean " + p.DidYouMean + "?"
	}
	return s
}

// Load reads the config file at path. With no file there, every setting is at
// its default.
func Load(path string) File { return loaded(read(path)) }

// loaded is the file from what read gave.
func loaded(src []byte, err error) File {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return File{Settings: Default(), Missing: true}
	case err != nil:
		return File{Settings: Default(), Problems: []Problem{{Reason: "cannot be read, " + useDefaults + ": " + err.Error()}}}
	}
	return Parse(src)
}

// What is used in place of a file that cannot be read at all: at the start, and
// while teletext runs.
const (
	useDefaults = "so the defaults are used"
	useLast     = "so the settings from before are used"
)

// errDangling is for a path where settings were meant to be, so it is not a
// missing file.
var errDangling = errors.New("it is a link to a file that is not there")

// read reads a regular file: another, such as a pipe, could keep teletext
// waiting before there is a screen.
func read(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		if _, lerr := os.Lstat(path); lerr == nil {
			return nil, errDangling
		}
	}
	if err != nil {
		return nil, reason(err)
	}
	if fi.IsDir() {
		return nil, errors.New("it is a directory")
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("it is not a regular file")
	}
	if fi.Size() > maxBytes {
		return nil, errors.New("it is too large")
	}
	src, err := os.ReadFile(path)
	return src, reason(err)
}

// reason is err without its paths, which are told anyway.
func reason(err error) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return pe.Err
	}
	if le, ok := errors.AsType[*os.LinkError](err); ok { // of a rename
		return le.Err
	}
	return err
}

// Parse reads the contents of a config file. When it is not TOML, no setting
// of it is used.
func Parse(src []byte) File {
	src = bytes.TrimPrefix(src, []byte("\ufeff")) // some editors put it first
	r := reader{f: File{Settings: Default()}, lines: strings.Split(string(src), "\n")}
	var doc map[string]any
	if err := toml.Unmarshal(src, &doc); err != nil {
		p, s := Problem{Reason: err.Error()}, span{}
		if de, ok := errors.AsType[*toml.DecodeError](err); ok {
			p.Reason = de.Error()
			s.line, s.col = de.Position()
			s.width = 1
		}
		p.Reason = "not TOML, " + useDefaults + ": " + strings.TrimPrefix(p.Reason, "toml: ")
		r.report(p, s)
		return r.f
	}
	r.at = placesOf(src)
	if v, ok := doc[themesTable]; ok { // before the settings, which name them
		r.themes(v)
	}
	r.settings(doc)
	if v, ok := doc[keymap.Table]; ok {
		r.keys(v)
	}
	slices.SortStableFunc(r.f.Problems, func(a, b Problem) int {
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		return a.Column - b.Column
	})
	return r.f
}

type reader struct {
	f     File
	at    places
	lines []string
}

func (r *reader) report(p Problem, s span) {
	p.Line, p.Column, p.Width = s.line, s.col, s.width
	if s.line > 0 && s.line <= len(r.lines) {
		p.Source = strings.TrimSuffix(r.lines[s.line-1], "\r")
	}
	r.f.Problems = append(r.f.Problems, p)
}

// settings reads every table but [keys] and [themes].
func (r *reader) settings(doc map[string]any) {
	for _, key := range slices.Sorted(maps.Keys(doc)) {
		if key == keymap.Table || key == themesTable {
			continue
		}
		if !slices.ContainsFunc(Tables(), func(t Table) bool { return t.Name == key }) {
			r.setting(doc[key], key)
			continue
		}
		t, ok := doc[key].(map[string]any)
		if !ok {
			r.report(Problem{Setting: key, Reason: "must be a table of settings, not " + show(doc[key])}, r.at.value(key))
			continue
		}
		for _, inner := range slices.Sorted(maps.Keys(t)) {
			r.setting(t[inner], key, inner)
		}
	}
}

// setting reads the value v at a path of one or two names.
func (r *reader) setting(v any, path ...string) {
	all := All()
	i := slices.IndexFunc(all, func(d Setting) bool { return slices.Equal(d.path(), path) })
	if i < 0 {
		p := Problem{Setting: name(path...), Reason: "not a setting", DidYouMean: similar(path)}
		// A key below a table is in that table, which is easy to forget
		if _, ok := Find(path[len(path)-1]); ok && len(path) > 1 {
			p.Reason += " of [" + path[0] + "]; it goes above the first table"
			p.DidYouMean = ""
		}
		r.report(p, r.at.key(path...))
		return
	}
	if reason, mean := all[i].set(&r.f.Settings, v); reason != "" {
		r.report(Problem{Setting: all[i].Name, Reason: reason, DidYouMean: mean}, r.at.value(path...))
	}
}

// similar is the setting meant by a path that is none: one spelled nearly so
// in the same table, or the same name in another.
func similar(path []string) string {
	table, key := strings.Join(path[:len(path)-1], "."), path[len(path)-1]
	if n, ok := near.Closest(key, keysOf(table)); ok {
		if table == "" {
			return n
		}
		return table + "." + n
	}
	for _, d := range All() {
		if _, k := d.split(); k == key {
			return d.Name
		}
	}
	return ""
}

// keys reads [keys].
func (r *reader) keys(v any) {
	t, ok := v.(map[string]any)
	if !ok {
		r.report(Problem{Setting: keymap.Table, Reason: "must be a table of keys, not " + show(v)}, r.at.value(keymap.Table))
		return
	}
	var bindings []keymap.Binding
	for _, action := range slices.Sorted(maps.Keys(t)) {
		keys, i, reason, mean := keyList(t[action])
		if reason != "" {
			r.report(Problem{Setting: name(keymap.Table, action), Reason: reason, DidYouMean: mean}, r.at.item(i, keymap.Table, action))
			continue
		}
		bindings = append(bindings, keymap.Binding{Name: action, Keys: keys})
	}
	m, problems := keymap.Bind(bindings)
	r.f.Settings.Keys = m
	for _, p := range problems {
		path := []string{keymap.Table, bindings[p.Binding].Name}
		s := r.at.item(p.Key, path...)
		if p.Key < 0 {
			s = r.at.key(path...)
		}
		r.report(Problem{Setting: name(path...), Reason: p.Reason, DidYouMean: p.DidYouMean}, s)
	}
}

// keyList reads the keys of an action: a list of them, or one alone. When it
// is neither, i is the item that is wrong, or -1.
func keyList(v any) (keys []string, i int, reason, didYouMean string) {
	switch v := v.(type) {
	case string:
		return []string{v}, -1, "", ""
	case []any:
		keys = []string{}
		for i, item := range v {
			k, ok := item.(string)
			if !ok {
				if n, ok := item.(int64); ok && n >= 0 && n <= 9 {
					didYouMean = strconv.Quote(strconv.FormatInt(n, 10)) // [1] for the key 1
				}
				return nil, i, "must be a key in quotes, not " + show(item), didYouMean
			}
			keys = append(keys, k)
		}
		return keys, -1, "", ""
	}
	return nil, -1, "must be a list of keys, not " + show(v), ""
}

var bare = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// name is a path as TOML writes it.
func name(path ...string) string {
	out := make([]string, len(path))
	for i, p := range path {
		if out[i] = p; !bare.MatchString(p) {
			out[i] = strconv.Quote(p)
		}
	}
	return strings.Join(out, ".")
}
