package config

import (
	"maps"

	"github.com/babarot/teletext/internal/tui/theme"
)

// Live is the settings in use: those of the file, with what is being tried in
// this process on top. What is tried comes from the flags, from the keys that
// change a setting and from the screen of the settings, and is in the file only
// once it was saved.
//
// It is for one goroutine, that of the screen.
type Live struct {
	file  Settings
	tried map[string]any // by the name of the setting, as Setting.Get returns it
	// held are themes that are being tried and not in the file now. Someone may
	// be writing them, and the screen keeps their colors.
	held map[string]theme.Custom
}

// NewLive is the settings of the file with nothing tried.
func NewLive(file Settings) *Live { return &Live{file: file, tried: map[string]any{}} }

// Settings are the ones to use.
func (l *Live) Settings() Settings {
	s := withThemes(l.file, l.held)
	for _, d := range All() {
		if v, ok := l.tried[d.Name]; ok {
			_ = d.Set(&s, v) // Try and Update keep only what can be set
		}
	}
	return s
}

// Try uses the value v for a setting. The value of the file ends the try.
func (l *Live) Try(d Setting, v any) error {
	s := l.file
	if err := d.Set(&s, v); err != nil {
		return err
	}
	if v == d.Get(l.file) {
		delete(l.tried, d.Name)
	} else {
		l.tried[d.Name] = v
	}
	return nil
}

// Update takes the file as it is now. What changed in it is no longer tried,
// and the rest is. After a save nothing of what was saved is.
func (l *Live) Update(file Settings) {
	before, held := l.Settings().Themes, map[string]theme.Custom{}
	for _, d := range All() {
		v, ok := l.tried[d.Name]
		if !ok {
			continue
		}
		if d.Get(file) != d.Get(l.file) || d.Get(file) == v {
			delete(l.tried, d.Name)
			continue
		}
		if s := file; d.Set(&s, v) != nil { // only a theme that is gone cannot be set
			name, _ := v.(string)
			held[name] = before[name]
		}
	}
	l.file, l.held = file, held
}

// withThemes is s with more themes, which s itself does not get.
func withThemes(s Settings, more map[string]theme.Custom) Settings {
	if len(more) > 0 {
		all := maps.Clone(more)
		maps.Copy(all, s.Themes)
		s.Themes = all
	}
	return s
}

// Unsaved are the settings that are being tried, for Save.
func (l *Live) Unsaved() []Change {
	var out []Change
	for _, d := range All() {
		if v, ok := l.tried[d.Name]; ok {
			out = append(out, Change{d.Name, v})
		}
	}
	return out
}

// Revert goes back to the settings of the file.
func (l *Live) Revert() {
	clear(l.tried)
	l.held = nil
}
