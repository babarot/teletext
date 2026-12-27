package config

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/babarot/teletext/internal/tui/keymap"
	"github.com/babarot/teletext/internal/tui/theme"
)

const (
	// lookEvery is the time between two looks at the file.
	lookEvery = time.Second
	// settle is how long the file has to stay the same before it is taken, as
	// an editor may be writing it.
	settle = 100 * time.Millisecond
)

// Follower reads the config file again when it changed, and saves to it. It
// keeps nothing open and needs no closing. Its methods can be called at the same
// time, but for Next, of which one can wait.
//
// It reads the file at every look and compares what is in it. The file is
// small, and so nothing about how it was changed matters: written in place,
// replaced by another, or a link that now leads elsewhere, also when the times
// and sizes are the same, as those of files from the Nix store are.
type Follower struct {
	path, lockFile string

	mu   sync.Mutex // held while the file is looked at or saved
	last version
	good Settings
	// known are the themes as they were last, also those that are gone: one can
	// come back half written.
	known    map[string]theme.Custom
	readings int
}

// version is what one look at the file found.
type version struct {
	src []byte
	err string // why it could not be read, or empty
	// missing is set for no file at all, which is no mistake.
	missing bool
}

func (v version) same(w version) bool {
	return bytes.Equal(v.src, w.src) && v.err == w.err && v.missing == w.missing
}

// Follow reads the config file at path as Load does, and follows it from there.
// lockFile is that of Save.
func Follow(path, lockFile string) (*Follower, File) {
	f := &Follower{path: path, lockFile: lockFile}
	v, file := f.look()
	return f, f.take(v, file)
}

// take has v be the file as it is known, and file what is told of it.
func (f *Follower) take(v version, file File) File {
	if f.readings > 0 {
		f.keep(&file)
	}
	f.readings++
	file.Reading = f.readings
	f.last, f.good = v, file.Settings
	if f.known == nil {
		f.known = map[string]theme.Custom{}
	}
	maps.Copy(f.known, file.Settings.Themes)
	return file
}

// Settings are those that were told last.
func (f *Follower) Settings() Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.good
}

// Save is the function Save for the file that is followed. It gives the file as
// it is with the changes, which Next does not tell of again.
func (f *Follower) Save(ctx context.Context, changes []Change) (File, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	src, err := saved(ctx, f.path, f.lockFile, changes)
	if err != nil {
		return File{}, err
	}
	return f.take(version{src: src}, loaded(src, nil)), nil
}

// Read reads the file now, without the wait that Next has for one that may be
// half written. It is for when its editor has ended. Next does not tell of it
// again.
func (f *Follower) Read() File {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.take(f.look())
}

// Path is where the file is, or would be.
func (f *Follower) Path() string { return f.path }

// Make has a file be there for an editor, as Init does. The error tells why none
// can be edited there.
func (f *Follower) Make() error {
	if _, err := Init(f.path); err != nil {
		return err
	}
	is, err := os.Stat(f.path)
	switch {
	case err != nil:
		return reason(err)
	case !is.Mode().IsRegular():
		return errors.New("it is not a regular file") // to open a pipe would wait
	}
	return nil
}

func (f *Follower) look() (version, File) {
	src, err := read(f.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return version{missing: true}, loaded(nil, err)
	case err != nil:
		return version{err: err.Error()}, loaded(nil, err)
	}
	return version{src: src}, loaded(src, nil)
}

// Next waits until the file is not as it was when the last call returned, and
// reads it. A setting with a mistake stays as it was before, since it may be
// half written; the others are those of the file. When nothing can be read of
// it, all of them stay. The Problems are those of the file as it is now. The
// error is for the end of ctx only, and is its cause.
func (f *Follower) Next(ctx context.Context) (File, error) {
	f.mu.Lock()
	seen, wait := f.last, lookEvery
	f.mu.Unlock()
	for {
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return File{}, context.Cause(ctx)
		}
		file, changed := f.lookAgain(&seen)
		switch {
		case file != nil:
			return *file, nil
		case !changed:
			wait = lookEvery
		case len(seen.src) == 0:
			// Many ways to write a file begin with none or an empty one, and
			// taking that would put every setting back for a moment.
			wait = lookEvery
		default:
			wait = settle
		}
	}
}

// lookAgain looks at the file once more, and gives it when it is not as it was
// told last and still as in seen, which is the look before.
func (f *Follower) lookAgain(seen *version) (file *File, changed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now, read := f.look()
	settled := now.same(*seen)
	*seen = now
	switch {
	case now.same(f.last):
		return nil, false
	case !settled:
		return nil, true
	}
	read = f.take(now, read)
	return &read, true
}

// keep puts the settings from before in place of those with a mistake. One that
// had it from the start is at its default there too.
func (f *Follower) keep(file *File) {
	wrong := func(name string) bool {
		return slices.ContainsFunc(file.Problems, func(p Problem) bool {
			return p.Setting == "" || p.Setting == name || strings.HasPrefix(name, p.Setting+".")
		})
	}
	if wrong("") { // the whole file
		file.Settings = f.good
		for i := range file.Problems {
			p := &file.Problems[i]
			p.Reason = strings.Replace(p.Reason, useDefaults, useLast, 1)
		}
		return
	}
	keepThemes(&file.Settings, f.good, f.known, wrong)
	for _, d := range All() {
		if v := d.Get(f.good); wrong(d.Name) && v != d.Get(file.Settings) {
			_ = d.Set(&file.Settings, v) // it was right before
		}
	}
	file.Settings.Keys = keepKeys(file.Settings.Keys, f.good.Keys, wrong)
	for i := range file.Problems {
		p := &file.Problems[i]
		for _, d := range keymap.Defs() {
			if says, ok := strings.CutSuffix(p.Reason, keymap.InUse(d.Keys)); ok && p.Setting == d.Name() {
				p.Reason = says + keymap.InUse(file.Settings.Keys.Bound(d.Action))
			}
		}
	}
}

// keepKeys is now, with the keys that the actions with a mistake had in good. A
// key from before may be another action's in the file by now. That one has it
// then, and only the action that would need it is at its default.
func keepKeys(now, good keymap.Map, wrong func(setting string) bool) keymap.Map {
	var bindings []keymap.Binding
	kept := map[string]bool{}
	for _, d := range keymap.Defs() {
		from := now
		if wrong(d.Name()) {
			from, kept[string(d.Action)] = good, true
		}
		if from.Changed(d.Action) {
			bindings = append(bindings, keymap.Binding{Name: string(d.Action), Keys: from.Bound(d.Action)})
		}
	}
	for {
		m, problems := keymap.Bind(bindings)
		if len(problems) == 0 {
			return m
		}
		clash := map[string]bool{}
		for _, p := range problems {
			if name := bindings[p.Binding].Name; kept[name] {
				clash[name] = true
			}
		}
		if len(clash) == 0 { // the file alone has none
			return now
		}
		bindings = slices.DeleteFunc(bindings, func(b keymap.Binding) bool { return clash[b.Name] })
	}
}
