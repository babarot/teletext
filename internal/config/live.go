package config

import (
	"maps"
	"slices"

	"github.com/babarot/teletext/internal/tui/theme"
)

// Live is the settings in use: those of the file, with what is being tried in
// this process on top. What is tried comes from the flags, from the keys that
// change a setting and from the screen of the settings, and is in the file only
// once it was saved.
//
// It is for one goroutine, that of the screen.
type Live struct {
	file    Settings
	reading int // the Reading of that
	// saving is on its way to the file, by the name of the setting, and nil when
	// nothing is. What is tried is on top of it.
	saving map[string]any
	tried  map[string]try
	// held are themes that are being tried and not in the file now. Someone may
	// be writing them, and the screen keeps their colors.
	held map[string]theme.Custom
	// heard is what Update brought while something was being saved. Which came
	// first is known only once the save has ended.
	heard []File
}

// try is a value that is being tried.
type try struct {
	v any // as Setting.Get returns it
	// after is the Reading of the last file that was heard of before it was
	// chosen, while something was being saved, or else -1.
	after int
}

// NewLive is the settings of the file with nothing tried.
func NewLive(file Settings) *Live { return &Live{file: file, tried: map[string]try{}} }

// Settings are the ones to use.
func (l *Live) Settings() Settings {
	s := withThemes(l.file, l.held)
	for _, d := range All() {
		if v, ok := l.on(d.Name); ok {
			_ = d.Set(&s, v) // Try and settle keep only what can be set
		}
	}
	return s
}

// on is the value of a setting that is on top of that of the file, if there is
// one.
func (l *Live) on(name string) (any, bool) {
	if t, ok := l.tried[name]; ok {
		return t.v, true
	}
	v, ok := l.saving[name]
	return v, ok
}

// Try uses the value v for a setting. The value of the file ends the try, but
// not while something is being saved, when that value may be about to change.
func (l *Live) Try(d Setting, v any) error {
	s := withThemes(l.file, l.held)
	if err := d.Set(&s, v); err != nil {
		return err
	}
	after := -1
	if n := len(l.heard); n > 0 {
		after = l.heard[n-1].Reading
	}
	if l.saving == nil && v == d.Get(l.file) {
		delete(l.tried, d.Name)
	} else {
		l.tried[d.Name] = try{v, after}
	}
	return nil
}

// Update takes the file as it is now. What changed in it is no longer tried,
// and the rest is. While something is being saved this has to wait for the end
// of that.
func (l *Live) Update(file File) {
	if l.saving != nil {
		l.heard = append(l.heard, file)
		return
	}
	l.settle([]File{file}, func(string, File) bool { return true })
}

// Save gives what is to be written to the file. It is what Revert goes back to
// from now on, and Saved or NotSaved has to follow.
func (l *Live) Save() []Change {
	changes := l.Unsaved()
	l.saving = map[string]any{}
	for _, c := range changes {
		l.saving[c.Name] = c.Value
	}
	clear(l.tried)
	return changes
}

// Saved ends a save with the file as it is then. What was tried since stays,
// unless someone else changed it in the file after that.
func (l *Live) Saved(file File) { l.end(&file) }

// NotSaved ends a save that wrote nothing. It is all tried again.
func (l *Live) NotSaved() { l.end(nil) }

func (l *Live) end(is *File) {
	saved, files := l.saving, l.heard
	if is != nil {
		files = append(files, *is)
	}
	slices.SortStableFunc(files, func(a, b File) int { return a.Reading - b.Reading })
	if is == nil {
		for name, v := range saved {
			if _, ok := l.tried[name]; !ok {
				l.tried[name] = try{v, -1}
			}
		}
	}
	l.settle(files, func(name string, f File) bool {
		if _, ok := saved[name]; ok && is != nil && f.Reading <= is.Reading {
			return false // this very save has written over it
		}
		return f.Reading > l.tried[name].after
	})
}

// settle goes through the versions of the file in their order, and ends any save.
// What one of them changed is no longer tried, if ends says so.
func (l *Live) settle(files []File, ends func(name string, f File) bool) {
	themes, held := l.Settings().Themes, map[string]theme.Custom{}
	l.saving, l.heard = nil, nil
	for _, f := range files {
		if f.Reading < l.reading { // one that came later was faster
			continue
		}
		for _, d := range All() {
			if _, ok := l.tried[d.Name]; ok && d.Get(f.Settings) != d.Get(l.file) && ends(d.Name, f) {
				delete(l.tried, d.Name)
			}
		}
		l.file, l.reading = f.Settings, f.Reading
	}
	for _, d := range All() {
		t, ok := l.tried[d.Name]
		if !ok {
			continue
		}
		if d.Get(l.file) == t.v {
			delete(l.tried, d.Name)
			continue
		}
		l.tried[d.Name] = try{t.v, -1}
		if s := l.file; d.Set(&s, t.v) != nil { // only a theme that is gone cannot be set
			name, _ := t.v.(string)
			held[name] = themes[name]
		}
	}
	l.held = held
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

// Unsaved are the settings in use that are not those of the file.
func (l *Live) Unsaved() []Change {
	var out []Change
	for _, d := range All() {
		if v, ok := l.on(d.Name); ok && v != d.Get(l.file) {
			out = append(out, Change{d.Name, v})
		}
	}
	return out
}

// Revert goes back to the settings of the file, or to what is on its way there.
func (l *Live) Revert() {
	clear(l.tried)
	if l.saving == nil {
		l.held = nil
	}
}
