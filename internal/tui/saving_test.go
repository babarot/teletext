package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/text"
)

func TestSave(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, numbered(0, 60), plain, func(x *world) {
		x.keys(",", "s")
		x.has("Nothing to save")
		x.goes("text.width")
		x.keys("l", "down", "l", "s")
		x.says("text.width", "text.width 120")
		x.says("text.align", "text.align left")
		x.has("Saved 2 settings")
		x.hasNot("not saved")
		if x.setting() != "text.align" || x.conf.saved() != 1 {
			t.Errorf("%v is chosen, after %d saves", x.setting(), x.conf.saved())
		}
		x.keys("l")
		x.clickOn("s save")
		x.has("Saved 1 setting")
	})
}

// TestSaveTakesLong goes on with everything while a save is on its way.
func TestSaveTakesLong(t *testing.T) {
	t.Parallel()
	for _, w := range []int{50, 150} {
		in(t, w, 44, numbered(0, 60), plain, savesSlowly)
	}
}

func savesSlowly(x *world) {
	t := x.t
	x.conf.waits(3 * time.Second)
	x.goes("text.width")
	x.keys("l", "s", "s", "s")
	x.hasNot("Saving…")
	if x.pass(time.Second); x.conf.saved() != 1 {
		t.Errorf("it is saved %d times", x.conf.saved())
	}
	x.has("Saving…")
	title := x.lines()[x.m.over.box.Rect(x.m.popupScreen()).Y]
	if wide := x.m.w >= narrow; strings.Contains(title, "Settings  Saving…") != wide {
		t.Errorf("%d columns: the title is %q", x.m.w, title)
	}
	x.says("text.width", "● text.width 120")
	x.keys("l", "down", "l") // more, and another value for the same
	x.says("text.width", "● text.width full")
	x.pass(3 * time.Second)
	x.has("Saved 1 setting", "2 settings not saved")
	x.says("text.width", "● text.width full")
	x.keys("up", "r")
	x.says("text.width", "text.width 120")
	x.keys("l", "s", "esc")
	if x.pass(4 * time.Second); x.m.saving != nil {
		t.Error("it does not end when the panel is closed")
	}
	x.has("Saved 1 setting")
}

// TestSaveByHand has what to put in the file be told when it cannot be written.
func TestSaveByHand(t *testing.T) {
	t.Parallel()
	unwritable := &config.Unwritable{Path: "/nix/store/0123456789-home-manager-files/.config/teletext/config.toml", Err: config.ErrNix}
	for name, tt := range map[string]struct {
		err  error
		wait time.Duration
		has  []string
	}{
		"nix":       {unwritable, 0, []string{"it cannot be written: it is in", "/nix/store/0123456789", "Put these in your Nix config:"}},
		"no right":  {&config.Unwritable{Path: "/k/\x1b[2Jconfig.toml", Err: fs.ErrPermission}, 0, []string{"permission", "/k/", "Add these lines to it yourself:"}},
		"locked":    {errors.New("another teletext has been saving it for 5s"), 5 * time.Second, []string{"another teletext"}},
		"a mistake": {config.ErrNotTOML, 0, []string{"mistake"}},
		"slow":      {nil, 20 * time.Second, []string{"the disk does not answer"}},
	} {
		for _, w := range []int{50, 150} {
			t.Run(fmt.Sprint(name, " ", w), func(t *testing.T) {
				in(t, w, 44, numbered(0, 60), plain, func(x *world) {
					x.conf.fail(tt.err)
					x.conf.waits(tt.wait)
					x.goes("text.width")
					x.keys("l", "s")
					x.pass(11 * time.Second)
					checkScreen(x)
					x.has(append(tt.has, "Not saved:", "[text]", "width = 120", "y copy", "Esc back", "1 setting not saved",
						"Cannot write config.toml. Add the lines yourself")...)
					if x.keys("h", "l", "r", "s", "down"); x.m.settings.Text.Width != 120 {
						t.Error("a setting changes that is not in sight")
					}
					x.keys("up", "y")
					x.has("Copied 2 lines", "width = 120")
					if want := "[text]\nwidth = 120\n"; x.conf.clip != want || config.Parse([]byte(x.conf.clip)).Settings.Text.Width != 120 {
						t.Errorf("copied is %q", x.conf.clip)
					}
					x.keys("esc")
					x.says("text.width", "● text.width 120")
					if x.setting() != "text.width" {
						t.Errorf("%v is chosen", x.setting())
					}
					if name == "slow" { // once more tells the same, and writes nothing twice
						x.keys("s")
						if x.has("Not saved:"); x.conf.saved() != 1 {
							t.Errorf("%d saves are on their way", x.conf.saved())
						}
						x.pass(9 * time.Second)
						x.says("text.width", "text.width 120")
						x.has("Saved 1 setting")
						x.hasNot("Not saved:")
						return
					}
					x.keys("s")
					x.pass(11 * time.Second)
					x.sets("text.width = 120\n") // someone did
					x.says("text.width", "text.width 120")
					x.hasNot("Not saved:")
					x.keys(",")
					x.hasNot("Settings")
				})
			})
		}
	}
}

// TestSaveFailsLater has the panel be closed by then.
func TestSaveFailsLater(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, numbered(0, 60), plain, func(x *world) {
		x.conf.fail(errors.New("no"))
		x.conf.waits(time.Second)
		x.goes("text.width")
		x.keys("l", "s", "esc")
		x.pass(2 * time.Second)
		x.has("Cannot write config.toml. Add the lines yourself")
		x.hasNot("Settings")
		x.keys(",")
		x.has("Not saved: no", "width = 120")
		x.keys("esc", "esc", ",")
		x.told("files.view")
		x.keys("r", "s")
		x.has("Nothing to save")
	})
}

// TestSaveAndNews has the file be read before a save, and told of after it.
func TestSaveAndNews(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, "text\n", plain, func(x *world) {
		old := config.Parse([]byte("text.width = 60\n"))
		old.Reading = 1
		x.conf.is.Reading = 1
		x.goes("text.width")
		x.keys("l", "s")
		x.do(x.m.onConfig(old))
		x.send(nil)
		x.settle()
		x.says("text.width", "text.width 120")
	})
}

// TestSettingsSavedAreRead saves every setting in a real file, which keeps what
// else it says.
func TestSettingsSavedAreRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	const mine = "# mine\nodd = 1 # kept\n\n[text]\n# as wide as I like\nwidth = 90 # columns\n"
	write(t, path, mine)
	follow, file := config.Follow(path, filepath.Join(dir, "lock"))
	begins := len(file.Problems)
	ctx, end := context.WithTimeout(t.Context(), 20*time.Second)
	defer end()
	var after config.Settings
	in(t, 150, 44, "text\n", func(s setup) { *s.options.Live = *config.NewLive(file.Settings) }, func(x *world) {
		for _, d := range config.All() {
			if d.Choices(x.m.settings) != nil {
				x.goes(d.Name)
				x.keys("l")
			}
		}
		after = x.m.settings
	})
	var changes []config.Change
	for _, d := range config.All() {
		if v := d.Get(after); v != d.Get(file.Settings) {
			changes = append(changes, config.Change{Name: d.Name, Value: v})
		}
	}
	saved, err := follow.Save(ctx, changes)
	if err != nil {
		t.Fatal(err)
	}
	src := sample(t, path)
	again := config.Parse([]byte(src))
	for _, d := range config.All() {
		if v := d.Get(after); d.Get(again.Settings) != v || d.Get(saved.Settings) != v {
			t.Errorf("%s was %v, and is %v", d.Name, v, d.Get(again.Settings))
		}
	}
	if len(again.Problems) != begins {
		t.Errorf("the file has %v", again.Problems)
	}
	for _, s := range []string{"# mine\n", "odd = 1 # kept", "# as wide as I like\n", "# columns"} {
		if !strings.Contains(src, s) {
			t.Errorf("%q is gone from\n%s", s, src)
		}
	}
}

// TestEndWaitsForASave ends the program while the settings are being saved.
func TestEndWaitsForASave(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		wait  time.Duration
		fails error
		err   string
		ends  time.Duration
	}{
		{time.Second, nil, "<nil>", time.Second},
		{time.Second, errors.New("no"), "the settings were not saved: no", time.Second},
		{time.Hour, nil, "the settings may not be saved: the disk does not answer", saveWait},
	} {
		synctest.Test(t, func(t *testing.T) {
			conf := newConfigFile()
			conf.fail(tt.fails)
			conf.waits(tt.wait)
			live := config.NewLive(config.Default())
			trying(t, live, "text.width", 80)
			ctx, end := context.WithCancel(t.Context())
			m := &model{ctx: ctx, config: conf, live: live}
			_ = m.save() // the program ends before this is begun
			end()
			began := time.Now()
			if err := m.finishSave(); fmt.Sprint(err) != tt.err || time.Since(began) != tt.ends {
				t.Errorf("after %v it gives %v", time.Since(began), err)
			}
			time.Sleep(time.Hour)
			if conf.saved() != 1 {
				t.Errorf("it is saved %d times", conf.saved())
			}
			if tt.fails == nil && conf.is.Settings.Text.Width != 80 {
				t.Error("it is not saved")
			}
		})
	}
}

func TestCopy(t *testing.T) {
	t.Parallel()
	in(t, 80, 20, "text\n", nil, func(x *world) {
		x.do(x.m.copy("one\ntwo", text.Const("Copied 2 lines")))
		x.settle()
		x.send(nil)
		if x.has("Copied 2 lines"); x.conf.clip != "one\ntwo" {
			t.Errorf("copied is %q", x.conf.clip)
		}
	})
}

func TestByHandScreens(t *testing.T) {
	t.Parallel()
	for _, w := range []int{50, 100, 150} {
		in(t, w, 44, sample(t, walkthrough), plain, func(x *world) {
			x.pass(time.Second)
			x.conf.fail(&config.Unwritable{Path: "/nix/store/0123456789-home-manager-files/.config/teletext/config.toml", Err: config.ErrNix})
			x.goes("text.width")
			x.keys("h")
			x.goes("code.wrap")
			x.keys("l", "s")
			golden(t, fmt.Sprintf("by-hand-%d", w), x.screen())
		})
	}
}

func write(t *testing.T, path, src string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
}
