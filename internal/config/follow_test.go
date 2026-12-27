package config

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/babarot/teletext/internal/tui/keymap"
)

func TestFollow(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	must := func(errs ...error) {
		t.Helper()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		follower, f := Follow(at(FileName), at("lock"))
		if !f.Missing {
			t.Errorf("at first it is %+v", f)
		}
		// quiet checks that nothing is told for a while.
		quiet := func(why string) {
			t.Helper()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if f, err := follower.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%s, and it is told of: %+v, %v", why, f, err)
			}
		}
		next := func(width, errs int) File {
			t.Helper()
			start := time.Now()
			f, err := follower.Next(t.Context())
			if err != nil || f.Settings.Text.Width != width || len(f.Problems) != errs {
				t.Errorf("now it is %+v, %v, want width %d and %d errors", f, err, width, errs)
			}
			if took := time.Since(start); took > 4*time.Second {
				t.Errorf("it took %v", took)
			}
			return f
		}
		quiet("there is no file")

		write(t, at(FileName), "text.width = 25")
		next(25, 0)
		write(t, at(FileName), "text.width = 26") // as large, and maybe as old
		next(26, 0)
		write(t, at("new"), "text.width = 27")
		must(os.Rename(at("new"), at(FileName)))
		next(27, 0)
		write(t, at("new"), "text.width = 27")
		must(os.Rename(at("new"), at(FileName)))
		quiet("the same was written again")

		// A mistake keeps what was there before.
		write(t, at(FileName), "text.width = \"8\"")
		next(27, 1)
		write(t, at(FileName), "text.width = ")
		if f := next(27, 1); !strings.Contains(f.Problems[0].Reason, "so the settings from before are used") {
			t.Errorf("the problem is %v", f.Problems)
		}
		write(t, at(FileName), "text.width = 28")
		next(28, 0)

		// As Nix does it: files that are as old as each other, and a link that
		// is taken away and made again.
		for _, n := range []string{"1", "2"} {
			write(t, at("store"+n), "text.width = 2"+n)
			must(os.Chtimes(at("store"+n), time.Unix(1, 0), time.Unix(1, 0)))
		}
		must(os.Remove(at(FileName)), os.Symlink(at("store1"), at(FileName)))
		next(21, 0)
		time.AfterFunc(1500*time.Millisecond, func() { _ = os.Remove(at(FileName)) })
		time.AfterFunc(2500*time.Millisecond, func() { _ = os.Symlink(at("store2"), at(FileName)) })
		next(22, 0)
		must(os.Remove(at("store2")))
		if f := next(22, 1); !strings.HasSuffix(f.Problems[0].Reason, "it is a link to a file that is not there") {
			t.Errorf("the problem is %v", f.Problems)
		}

		// A file is empty for a moment while an editor writes it.
		must(os.Remove(at(FileName)))
		write(t, at(FileName), "")
		time.AfterFunc(1200*time.Millisecond, func() { write(t, at(FileName), "text.wid") })
		time.AfterFunc(1250*time.Millisecond, func() { write(t, at(FileName), "text.width = 29") })
		next(29, 0)

		must(os.Remove(at(FileName)))
		if f := next(100, 0); !f.Missing {
			t.Errorf("without the file it is %+v", f)
		}

		// What Save writes comes back this way.
		if err := Save(t.Context(), at(FileName), at("lock"), []Change{{"text.width", 24}}); err != nil {
			t.Error(err)
		}
		next(24, 0)

		ctx, cancel := context.WithCancelCause(t.Context())
		stop := errors.New("stop")
		cancel(stop)
		if _, err := follower.Next(ctx); !errors.Is(err, stop) {
			t.Errorf("the error is %v", err)
		}
	})
}

// A mistake keeps only what it is about, also one that was there from the start.
func TestFollowWithMistakes(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	const wrong = "nonsense = 1\nend_space = \"x\"\n"
	write(t, path, wrong+"scrollbar = \"never\"\nkeys.quit = [\"X\"]\nkeys.copy = 1\ntext.width = 20\n")
	synctest.Test(t, func(t *testing.T) {
		follower, _ := Follow(path, path+".lock")
		for _, step := range []struct{ name, src, want string }{
			{"another setting is changed", "scrollbar = \"never\"\ncode.wrap = false\nkeys.quit = [\"X\"]\nkeys.copy = 1\ntext.width = 20\n", "never false true 20 X y o"},
			{"right ones become wrong", "scrollbar = \"nevr\"\ncode.wrap = true\nkeys.quit = 1\nkeys.outline = [\"R\"]\ntext.width = 2\n", "never true true 20 X y R"},
			{"a table becomes something else", "text = 1\nkeys = 1\n", "auto true true 20 X y R"},
			{"a key from before is given away", "keys.quit = 1\nkeys.copy = [\"X\"]\n", "auto true true 100 q X o"},
			{"all is taken out", "", "auto true true 100 q y o"},
			{"two have keys", "keys.quit = [\"X\"]\nkeys.outline = [\"R\"]\n", "auto true true 100 X y R"},
			{"one of them is given away, the other not", "keys.quit = 1\nkeys.outline = 1\nkeys.copy = [\"X\"]\n", "auto true true 100 q X R"},
			{"two swap", "keys.quit = [\"o\"]\nkeys.outline = [\"q\"]\n", "auto true true 100 o y q"},
			{"and both become wrong", "keys.quit = 1\nkeys.outline = 1\n", "auto true true 100 o y q"},
		} {
			write(t, path, wrong+step.src)
			f, err := follower.Next(t.Context())
			s := f.Settings
			got := fmt.Sprint(s.Scrollbar, " ", s.Code.Wrap, " ", s.EndSpace, " ", s.Text.Width)
			for _, a := range []keymap.Action{keymap.Quit, keymap.Copy, keymap.Outline} {
				got += " " + strings.Join(s.Keys.Bound(a), ",")
			}
			if err != nil || got != step.want || len(f.Problems) < 2 {
				t.Errorf("%s: got %s, want %s; %v, %v", step.name, got, step.want, f.Problems, err)
			}
		}
	})
}

// TestFollowTellsTheKeysInUse has a mistake in a key tell which keys there are
// then, and those are the ones from before while teletext runs.
func TestFollowTellsTheKeysInUse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	write(t, path, "[keys]\nclose_tab = [\"X\", \"z\"]\nedit = []\noutline = [\"T\"]\nquit = [\"x y\"]\n")
	f, file := Follow(path, "")
	is := func(want string) {
		t.Helper()
		var got []string
		for _, p := range file.Problems {
			got = append(got, p.Message())
		}
		if s := strings.Join(got, "\n"); s != want {
			t.Errorf("it tells\n%s\nand not\n%s", s, want)
		}
	}
	is(`keys.quit: "x y" is not a key; q is used`)
	write(t, path, "[keys]\nclose_tab = \"P\"\nedit = \"P\"\noutline = \"qq\"\nquit = \"x y\"\n")
	file = f.Read()
	is(`keys.close_tab: "P" is taken by "Find a file by name"; X and z are used
keys.edit: "P" is taken by "Find a file by name"; it is left without a key
keys.outline: "qq" is not a key; T is used
keys.quit: "x y" is not a key; q is used`)
}

// The colors on the screen stay while a theme is written.
func TestFollowAThemeWithMistakes(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	const first = "theme.dark = \"mine\"\n[themes.mine]\nbase = \"nord\"\ntext = \"#111111\"\nlink = \"#222222\"\n"
	write(t, path, first)
	synctest.Test(t, func(t *testing.T) {
		follower, _ := Follow(path, path+".lock")
		for _, step := range []struct{ name, src, want string }{
			{"a color is wrong", "theme.dark = \"mine\"\n[themes.mine]\nbase = \"nord\"\ntext = \"#33\"\nlink = \"#444444\"\n", "mine nord #111111 #444444"},
			{"the base is wrong, and a color out", "theme.dark = \"mine\"\n[themes.mine]\nbase = \"n\"\ntext = \"#555555\"\n", "mine nord #555555 -"},
			{"it has no theme", "theme.dark = \"mine\"\nthemes.mine = 1\n", "mine nord #555555 -"},
			{"it is gone, and still named", "theme.dark = \"mine\"\n", "mine nord #555555 -"},
			{"another is named that is none", "theme.dark = \"min\"\n", "mine nord #555555 -"},
			{"it is right again", first, "mine nord #111111 #222222"},
			{"it is gone, and not named", "theme.dark = \"nord\"\n", "nord"},
			{"it comes back half written", "[themes.mine]\nbase = \"nord\"\ntext = \"#33\"\n", "terminal nord #111111 -"},
		} {
			write(t, path, step.src)
			f, err := follower.Next(t.Context())
			s := f.Settings
			got := s.Theme.Dark
			if c, ok := s.Themes["mine"]; ok {
				got += " " + c.Base
				for _, key := range []string{"text", "link"} {
					if v, ok := c.Colors[key]; ok {
						got += " #" + hex(v)
					} else {
						got += " -"
					}
				}
			}
			if err != nil || got != step.want {
				t.Errorf("%s: got %s, want %s; %v, %v", step.name, got, step.want, f.Problems, err)
			}
		}
	})
}

// TestFollowerSaves has what is saved told once, by Save, and what others do to
// the file still told by Next.
func TestFollowerSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	synctest.Test(t, func(t *testing.T) {
		write(t, path, "# mine\ncode.wrap = false\nkeys.quit = \"x y\"\n")
		f, first := Follow(path, path+".lock")
		ctx, stop := context.WithCancel(t.Context())
		told := make(chan File, 10)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				file, err := f.Next(ctx)
				if err != nil {
					return
				}
				told <- file
			}
		}()
		time.Sleep(1050 * time.Millisecond)
		got, err := f.Save(ctx, []Change{{"code.wrap", true}, {"code.frame", "box"}})
		if err != nil || !got.Settings.Code.Wrap || got.Settings.Code.Frame != "box" || len(got.Problems) != 1 {
			t.Fatalf("it gives %+v, %v", got, err)
		}
		if s := f.Settings(); s.Code != got.Settings.Code {
			t.Errorf("the settings are %+v", s.Code)
		}
		time.Sleep(5 * time.Second)
		if len(told) > 0 {
			t.Errorf("Next tells of it too: %+v", <-told)
		}
		write(t, path, "code.wrap = false\n")
		time.Sleep(5 * time.Second)
		if next := <-told; next.Settings.Code.Wrap || next.Reading <= got.Reading || got.Reading <= first.Reading {
			t.Errorf("then it is reading %d, after %d and %d, with %+v", next.Reading, got.Reading, first.Reading, next.Settings.Code)
		}

		write(t, path, "code.wrap = \n")
		if _, err := f.Save(ctx, []Change{{"code.wrap", true}}); !errors.Is(err, ErrNotTOML) {
			t.Errorf("a file that is no TOML gives %v", err)
		}
		if f.Settings().Code.Wrap {
			t.Error("what was not saved is told as if it were")
		}
		stop()
		<-done
	})
}

// TestFollowRead reads the file at once, and has Next not tell of it again.
func TestFollowRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	write(t, path, "text.width = 25")
	synctest.Test(t, func(t *testing.T) {
		follower, before := Follow(path, path+".lock")
		write(t, path, "text.width = 26\ncode.numbers = 1")
		f := follower.Read()
		if f.Settings.Text.Width != 26 || len(f.Problems) != 1 || f.Reading <= before.Reading {
			t.Errorf("it is %+v", f)
		}
		if again := follower.Read(); again.Settings.Text.Width != 26 || len(again.Problems) != 1 {
			t.Errorf("read twice it is %+v", again)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if f, err := follower.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("it is told of again: %+v, %v", f, err)
		}
	})
}
