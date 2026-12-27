package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/theme"
)

// Show is s as a config file, or with onlyChanged only what is not at its
// default, which is empty when all is.
func Show(s Settings, onlyChanged bool) string {
	var b strings.Builder
	def := Default()
	for _, t := range Tables() {
		var lines []string
		for _, d := range settingsOf(t.Name) {
			v := d.Get(s)
			if onlyChanged && v == d.Get(def) {
				continue
			}
			_, key := d.split()
			lines = append(lines, key+" = "+literal(v))
		}
		for _, d := range actionsOf(t.Name) {
			if !onlyChanged || s.Keys.Changed(d.Action) {
				lines = append(lines, string(d.Action)+" = "+literal(s.Keys.Bound(d.Action)))
			}
		}
		writeTable(&b, t.Name, "", lines)
	}
	showThemes(&b, s)
	return b.String()
}

// writeTable adds a table to a file, with nothing for one without lines.
func writeTable(b *strings.Builder, name, comment string, lines []string) {
	if len(lines) == 0 {
		return
	}
	if b.Len() > 0 {
		b.WriteByte('\n')
	}
	b.WriteString(comment)
	if name != "" {
		b.WriteString("[" + name + "]\n")
	}
	b.WriteString(strings.Join(lines, "\n") + "\n")
}

func settingsOf(table string) []Setting {
	return slices.DeleteFunc(All(), func(d Setting) bool { t, _ := d.split(); return t != table })
}

func actionsOf(table string) []keymap.Def {
	return slices.DeleteFunc(keymap.Defs(), func(keymap.Def) bool { return table != keymap.Table })
}

// Reference tells what the settings do, as a config file that has each at its
// default.
func Reference() string {
	var b strings.Builder
	for _, t := range Tables() {
		var lines []string
		for _, d := range settingsOf(t.Name) {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, d.reference())
		}
		does := t.Does
		if t.Name == keymap.Table {
			does += " " + howToBind()
		}
		for _, d := range actionsOf(t.Name) {
			lines = append(lines, fmt.Sprintf("%s = %s  # %s", d.Action, literal(d.Keys), d.Does))
		}
		writeTable(&b, t.Name, comment(does), lines)
	}
	b.WriteString(themesReference())
	return b.String()
}

// howToBind tells how the keys of an action are written.
func howToBind() string {
	var fixed []string
	for _, f := range keymap.Fixed() {
		fixed = append(fixed, f.Key)
	}
	return `Each action has a list of keys, such as ["a", "A", "ctrl+u", "space", "pgup"], and [] leaves it without one. ` +
		"These keys cannot be changed: " + strings.Join(fixed, ", ") + "."
}

// reference is the setting at its default, below what it does.
func (d Setting) reference() string {
	does := d.Does
	switch d.Kind {
	case Choice:
		does += " One of " + strings.Join(d.Values, ", ") + "."
	case Columns:
		does += fmt.Sprintf(" A whole number, %d or more, or \"full\" for the whole screen.", MinWidth)
	case Bool, String:
		// The value shows it.
	}
	_, key := d.split()
	return comment(does) + key + " = " + literal(d.Get(Default()))
}

// comment is s as lines of comments, wrapped, with a line end after each.
func comment(s string) string {
	const width = 78
	var b strings.Builder
	line := "#"
	for w := range strings.FieldsSeq(s) {
		if len(line) > 1 && len(line)+1+len(w) > width {
			b.WriteString(line + "\n")
			line = "#"
		}
		line += " " + w
	}
	if len(line) > 1 {
		b.WriteString(line + "\n")
	}
	return b.String()
}

// Schema is the JSON Schema of the config file, by which an editor completes
// and checks it. It is of draft 7, which the editors know. It says less than
// Parse, as it knows nothing of keys that clash or of the commands.
func Schema() []byte {
	type object = map[string]any
	table := func(does string, properties object) object {
		return object{"type": "object", "description": does, "additionalProperties": false, "properties": properties}
	}
	tables := object{}
	for _, t := range Tables() {
		properties := object{}
		for _, d := range settingsOf(t.Name) {
			_, key := d.split()
			properties[key] = d.schema()
		}
		for _, d := range actionsOf(t.Name) {
			properties[string(d.Action)] = object{
				"description": d.Does, "default": d.Keys,
				"type": []string{"array", "string"}, "minLength": 1,
				"items": object{"type": "string", "minLength": 1}, "uniqueItems": true,
			}
		}
		if t.Name == "" {
			maps.Copy(tables, properties)
			continue
		}
		tables[t.Name] = table(t.Does, properties)
	}
	colors := object{baseKey: object{"type": "string", "enum": theme.Names(), "default": "terminal", "description": "The built-in theme that this one is made from."}}
	for _, key := range theme.ColorKeys() {
		colors[key] = object{"type": "string", "pattern": "^#[0-9A-Fa-f]{6}$"}
	}
	tables[themesTable] = object{
		"type": "object", "description": "Themes of your own, for theme.dark and theme.light to name.",
		"propertyNames":        object{"pattern": bare.String(), "not": object{"enum": theme.Names()}},
		"additionalProperties": table("A built-in theme with other colors.", colors),
	}
	root := table("The settings of teletext.", tables)
	root["$schema"] = "http://json-schema.org/draft-07/schema#"
	root["$id"] = SchemaURL
	root["title"] = "teletext " + FileName

	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		panic(err) // strings, numbers and maps of them always encode
	}
	return b.Bytes()
}

func (d Setting) schema() map[string]any {
	s := map[string]any{"description": d.Does}
	switch d.Kind {
	case Choice:
		s["type"], s["enum"] = "string", d.Values
		if len(d.values(Settings{Themes: map[string]theme.Custom{"x": {}}})) > len(d.Values) {
			// The names of the themes in the file cannot be known here. The
			// built-in ones are still offered.
			delete(s, "enum")
			s["anyOf"] = []any{map[string]any{"enum": d.Values}, map[string]any{"pattern": bare.String()}}
		}
	case Bool:
		s["type"] = "boolean"
	case Columns:
		s["anyOf"] = []any{map[string]any{"type": "integer", "minimum": MinWidth}, map[string]any{"enum": []string{"full"}}}
	case String:
		s["type"] = "string"
	}
	s["default"] = d.Get(Default())
	return s
}
