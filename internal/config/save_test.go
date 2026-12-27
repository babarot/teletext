package config

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

var toBox = []Change{{"code.frame", "box"}}

const asBox = "# mine\n[code]\nframe = \"box\" # hm\n"

// lockIn is a lock file that no other test has.
func lockIn(t *testing.T) string { return filepath.Join(t.TempDir(), "state", "config.lock") }

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func wantFile(t *testing.T, path, want string) {
	t.Helper()
	if b, err := os.ReadFile(path); err != nil || string(b) != want {
		t.Errorf("%s is %v\n%s\nwant\n%s", filepath.Base(path), err, b, want)
	}
}

// wantOnly checks what is in a directory, as nothing temporary may stay.
func wantOnly(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if !slices.Equal(got, want) {
		t.Errorf("in the directory are %q, want %q", got, want)
	}
}

func TestSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	was := "# mine\n[code]\nframe = \"bar\" # hm\n"
	write(t, path, was)
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := Save(t.Context(), path, lockIn(t), toBox); err != nil {
		t.Fatal(err)
	}
	wantFile(t, path, asBox)
	wantOnly(t, dir, FileName)
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o640 {
		t.Errorf("the file is %v, %v", fi.Mode(), err)
	}

	if err := Save(t.Context(), path, lockIn(t), toBox); err != nil {
		t.Fatal(err)
	}
	if again, err := os.Stat(path); err != nil || !os.SameFile(fi, again) {
		t.Error("the file was written again without a change")
	}
}

// An editor that writes a file in place empties it first. What it then writes is
// not lost, wherever in a save that falls.
func TestSaveWhileAnEditorWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	for name, last := range map[string]bool{"before": false, "at the last moment": true} {
		t.Run(name, func(t *testing.T) {
			write(t, path, "[code]\n")
			synctest.Test(t, func(t *testing.T) {
				edits := func() {
					write(t, path, "")
					time.AfterFunc(300*time.Millisecond, func() { write(t, path, "# mine\n[code]\n") })
				}
				if last {
					if _, done, err := save(t.Context(), path, lockIn(t), toBox, edits); done || err != nil {
						t.Errorf("done is %v, %v", done, err)
					}
				} else {
					edits()
				}
				if err := Save(t.Context(), path, lockIn(t), toBox); err != nil {
					t.Error(err)
				}
				wantFile(t, path, "# mine\n[code]\nframe = \"box\"\n")
			})
		})
	}
	// One that has nothing in it is saved to all the same.
	write(t, path, "")
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if err := Save(t.Context(), path, lockIn(t), toBox); err != nil || time.Since(start) > time.Second {
			t.Errorf("after %v: %v", time.Since(start), err)
		}
	})
	wantFile(t, path, "[code]\nframe = \"box\"\n")
}

// What a save that was killed left is removed, and nothing else that has nearly
// such a name.
func TestSaveCleans(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	write(t, path, "")
	stay := []string{".config.toml-1.old", ".config.toml-2024", ".config.toml-5.teletext-tmp", ".config.toml-x.teletext-tmp", ".other.toml-1.teletext-tmp", FileName, FileName + ".bak"}
	for _, name := range append([]string{".config.toml-1.teletext-tmp"}, stay...) {
		write(t, filepath.Join(dir, name), "")
		age := time.Hour
		if strings.Contains(name, "-5.") { // of another that is at it
			age = time.Minute
		}
		if err := os.Chtimes(filepath.Join(dir, name), time.Time{}, time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	if err := Save(t.Context(), path, lockIn(t), toBox); err != nil {
		t.Fatal(err)
	}
	wantOnly(t, dir, stay...)
}

func TestReplaceSaysWhy(t *testing.T) {
	dir := t.TempDir()
	err := replace(dir, nil, func() bool { return true }) // a directory is no file to replace
	if err == nil || strings.Contains(err.Error(), "/") {
		t.Errorf("the error is %v", err)
	}
	wantOnly(t, filepath.Dir(dir), filepath.Base(dir))
}

func TestSaveNewFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a", "b", FileName)
	if err := Save(t.Context(), path, lockIn(t), []Change{{"code.wrap", true}, {"code.frame", nil}}); err != nil {
		t.Fatal(err)
	}
	wantOnly(t, dir) // the defaults need no file
	if err := Save(t.Context(), path, lockIn(t), toBox); err != nil {
		t.Fatal(err)
	}
	wantFile(t, path, NewFile+"\n[code]\nframe = \"box\"\n")
	wantOnly(t, filepath.Dir(path), FileName)
	plain, err := os.OpenFile(filepath.Join(dir, "plain"), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	want, werr := plain.Stat()
	if fi, err := os.Stat(path); errors.Join(err, werr) != nil || fi.Mode() != want.Mode() {
		t.Errorf("the mode is %v, and that of any new file %v", fi.Mode(), want.Mode())
	}
}

// A new file is as open as the umask lets it be.
func TestSaveKeepsToTheUmask(t *testing.T) {
	old := syscall.Umask(0o077) // no other test runs beside this one
	defer syscall.Umask(old)
	path := filepath.Join(t.TempDir(), FileName)
	if err := Save(t.Context(), path, lockIn(t), toBox); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the file is %v, %v", fi.Mode(), err)
	}
}

// Every link on the way stays, and what is written is beside the file that
// they lead to.
func TestSaveThroughLinks(t *testing.T) {
	dir := t.TempDir()
	config, dotfiles := filepath.Join(dir, "config"), filepath.Join(dir, "dotfiles")
	for _, err := range []error{
		os.Mkdir(config, 0o700), os.Mkdir(dotfiles, 0o700),
		os.Symlink("middle", filepath.Join(config, FileName)),
		os.Symlink(filepath.Join(dotfiles, "teletext.toml"), filepath.Join(config, "middle")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	was := "# mine\n[code]\nframe = \"bar\" # hm\n"
	write(t, filepath.Join(dotfiles, "teletext.toml"), was)
	if err := Save(t.Context(), filepath.Join(config, FileName), lockIn(t), toBox); err != nil {
		t.Fatal(err)
	}
	wantFile(t, filepath.Join(dotfiles, "teletext.toml"), asBox)
	wantOnly(t, config, FileName, "middle")
	wantOnly(t, dotfiles, "teletext.toml")
	if to, err := os.Readlink(filepath.Join(config, FileName)); err != nil || to != "middle" {
		t.Errorf("the link leads to %q, %v", to, err)
	}
}

func TestSaveRefuses(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	for _, tt := range []struct {
		name, src  string
		prepare    func(dir, path string) error
		want       string
		unwritable error
	}{
		{"read only", "x = 1\n", func(_, path string) error { return os.Chmod(path, 0o444) }, "it cannot be written: permission denied", fs.ErrPermission},
		{"in a closed directory", "x = 1\n", func(dir, _ string) error { return os.Chmod(dir, 0o500) }, "it cannot be written: ", fs.ErrPermission},
		{"not TOML", "[code\nframe = 1", nil, ErrNotTOML.Error(), nil},
		{"no table", "code = 1", nil, "code.frame cannot be put into it", nil},
		{"a link to nothing", "", func(_, path string) error {
			return errors.Join(os.Remove(path), os.Symlink("gone", path))
		}, "it is a link to a file that is not there", nil},
		{"a pipe", "", func(_, path string) error { return errors.Join(os.Remove(path), syscall.Mkfifo(path, 0o600)) }, "it is not a regular file", nil},
		{"one that gets too large", "#" + strings.Repeat("x", maxBytes-2) + "\n", nil, "it would be too large", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, FileName)
			write(t, path, tt.src)
			if tt.prepare != nil {
				if err := tt.prepare(dir, path); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
			}
			err := Save(t.Context(), path, lockIn(t), toBox)
			if err == nil || !strings.HasPrefix(err.Error(), tt.want) || strings.Contains(err.Error(), dir) {
				t.Errorf("the error is %v, want %s", err, tt.want)
			}
			var u *Unwritable
			if errors.As(err, &u) != (tt.unwritable != nil) || !errors.Is(err, tt.unwritable) && tt.unwritable != nil {
				t.Errorf("the error is %#v", err)
			}
			real, _ := filepath.EvalSymlinks(path)
			if u != nil && u.Path != real {
				t.Errorf("the file is %s, want %s", u.Path, real)
			}
			if tt.src != "" {
				wantFile(t, path, tt.src)
			}
			wantOnly(t, dir, FileName)
		})
	}
}

// What Nix made is told of as such, whoever runs teletext.
func TestNixStore(t *testing.T) {
	for _, there := range []bool{true, false} {
		if err := writable("/nix/store/0-config.toml", there); !errors.Is(err, ErrNix) {
			t.Errorf("the error is %v", err)
		}
	}
	if err := writable("/nix/storeroom/none", true); err == nil || errors.Is(err, ErrNix) {
		t.Errorf("the error is %v", err)
	}
}

// Several teletext that save at one moment all get their setting into the file.
func TestSaveAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	write(t, path, "# mine\n")
	want := map[string]any{"theme.mode": "dark", "theme.dark": "nord", "theme.light": "github-light", "code.frame": "box", "code.wrap": false, "text.width": 80,
		"scrollbar": "never", "end_space": false, "front_matter": "hidden", "table.frame": "none", "images.remote": false, "release.check": false}
	lockFile := lockIn(t)
	var all sync.WaitGroup
	for name, v := range want {
		all.Go(func() {
			if err := Save(t.Context(), path, lockFile, []Change{{name, v}}); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		})
	}
	all.Wait()
	f := Load(path)
	for name, v := range want {
		if d, _ := Find(name); d.Get(f.Settings) != v {
			t.Errorf("%s is %v, want %v", name, d.Get(f.Settings), v)
		}
	}
	if len(f.Problems) > 0 {
		t.Error(f.Problems)
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), "# mine\n") {
		t.Errorf("the file is\n%s", b)
	}
	wantOnly(t, filepath.Dir(path), FileName)
}

// An editor that saves just before the new file takes its place is not written
// over: its text gets the change too.
func TestSaveBesideAnEditor(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	for name, change := range map[string]func(s string){
		"in place": func(s string) { write(t, path, s) },
		"by a rename": func(s string) {
			write(t, path+".new", s)
			if err := os.Rename(path+".new", path); err != nil {
				t.Fatal(err)
			}
		},
		"by a link": func(s string) {
			write(t, path+".other", s)
			if err := errors.Join(os.Remove(path), os.Symlink(path+".other", path)); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			write(t, path, "[code]\n")
			const edited = "[code]\nwrap = false # just now\n"
			_, done, err := save(t.Context(), path, lockIn(t), toBox, func() { change(edited) })
			if done || err != nil {
				t.Errorf("done is %v, %v", done, err)
			}
			wantFile(t, path, edited)
			if err := Save(t.Context(), path, lockIn(t), toBox); err != nil {
				t.Error(err)
			}
			wantFile(t, path, edited+"frame = \"box\"\n")
		})
	}
	// Someone made the file while a new one was written.
	path = filepath.Join(t.TempDir(), FileName)
	if _, done, err := save(t.Context(), path, lockIn(t), toBox, func() { write(t, path, NewFile) }); done || err != nil {
		t.Errorf("done is %v, %v", done, err)
	}
	wantFile(t, path, NewFile)
}

// One that waits for its turn takes the file as it is then, and does not wait
// for ever.
func TestSaveWaitsForItsTurn(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	lockFile := lockIn(t)
	write(t, path, "")
	synctest.Test(t, func(t *testing.T) {
		unlock, err := lock(t.Context(), lockFile)
		if err != nil {
			t.Fatal(err)
		}
		if err := Save(t.Context(), path, lockFile, toBox); err == nil || !strings.HasPrefix(err.Error(), "another teletext") {
			t.Errorf("the error is %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)
		if err := Save(ctx, path, lockFile, toBox); !errors.Is(err, context.Canceled) {
			t.Errorf("the error is %v", err)
		}
		wantFile(t, path, "")

		time.AfterFunc(time.Second, func() {
			write(t, path, "# meanwhile\n")
			unlock()
		})
		if err := Save(t.Context(), path, lockFile, toBox); err != nil {
			t.Error(err)
		}
		wantFile(t, path, "# meanwhile\n\n[code]\nframe = \"box\"\n")
	})
}

// Without the lock another save could be written over, so nothing is saved, and
// the user is told what to put in.
func TestSaveNeedsItsLock(t *testing.T) {
	dir := t.TempDir()
	path, notADir := filepath.Join(dir, FileName), filepath.Join(dir, "x")
	write(t, path, "# mine\n")
	write(t, notADir, "")
	err := Save(t.Context(), path, filepath.Join(notADir, "config.lock"), toBox)
	if u, ok := errors.AsType[*Unwritable](err); !ok || !strings.HasPrefix(u.Error(), "it cannot be written: the lock for it: ") || strings.Contains(err.Error(), dir) {
		t.Errorf("the error is %v", err)
	}
	wantFile(t, path, "# mine\n")
	wantOnly(t, dir, FileName, "x")
}

func TestFragment(t *testing.T) {
	got := Fragment([]Change{{"text.width", FullWidth}, {"code.wrap", nil}, {"code.frame", "box"}, {"scrollbar", "never"}})
	want := "scrollbar = \"never\"\n\n[text]\nwidth = \"full\"\n\n[code]\nframe = \"box\"\nwrap = true\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestInit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", FileName)
	for i := range 2 {
		if wrote, err := Init(path); wrote != (i == 0) || err != nil {
			t.Errorf("run %d: %v, %v", i, wrote, err)
		}
		wantFile(t, path, NewFile)
	}
	if wrote, err := Init(filepath.Join(path, "b")); wrote || err == nil {
		t.Error(fmt.Sprint(wrote, err))
	}
}

func TestEditable(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	write(t, at("there"), "")
	write(t, at("fixed"), "")
	if err := os.Chmod(at("fixed"), 0o444); err != nil {
		t.Fatal(err)
	}
	for name, to := range map[string]string{"link": "fixed", "nowhere": "none"} {
		if err := os.Symlink(at(to), at(name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"there", "new/config.toml"} {
		if err := Editable(at(name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := Editable(at("nowhere")); !errors.Is(err, errDangling) {
		t.Errorf("a link to nothing gives %v", err)
	}
	if os.Getuid() == 0 {
		t.Skip("root can write to every file")
	}
	if u, ok := errors.AsType[*Unwritable](Editable(at("link"))); !ok || filepath.Base(u.Path) != "fixed" {
		t.Errorf("a file that is read only gives %+v", u)
	}
}
