package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/config"
)

func TestEditConfig(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, numbered(0, 60), plain, func(x *world) {
		x.keys("space", "j")
		x.goes("text.width")
		x.keys("l")
		x.goes("text.spacing")
		x.keys("l")
		x.has("2 settings not saved", "e edit file")
		key, off := first(x)
		x.editor.do = func() { x.conf.write("# mine\ntext.spacing = \"compact\"\ncode.wrap = 3\n") }
		x.keys("e")
		x.pass(200 * time.Millisecond)
		// What is tried stays, unless the file has another value now
		x.says("text.width", "● text.width ‹ 120 ›")
		x.says("text.spacing", "text.spacing ‹ compact ›")
		x.has("config.toml has 1 mistake", "• line 3: code.wrap", "1 setting not saved")
		if x.setting() != "text.spacing" || !reads(x, key, off) {
			t.Errorf("%v is chosen on\n%s", x.setting(), x.screen())
		}
		// It opens at the mistake now
		x.editor.do = func() { x.conf.write("") }
		x.clickOn("e edit file")
		x.pass(200 * time.Millisecond)
		x.hasNot("mistake")
		if want := []string{"/c/config.toml:1", "/c/config.toml:3"}; !slices.Equal(x.editor.opened, want) {
			t.Errorf("opened are %v", x.editor.opened)
		}
		x.editor.do, x.editor.ends = func() { x.conf.write("text.width = 60\n") }, Exited(2)
		x.keys("e")
		x.pass(200 * time.Millisecond)
		x.has("Editor exited with 2")
		x.says("text.width", "text.width ‹ 60 ›")
	})
}

// TestEditConfigNot has nothing be opened, and no file made that nothing opens.
func TestEditConfigNot(t *testing.T) {
	t.Parallel()
	ran := func(x *world) { x.editor.do = func() { t.Error("the editor runs") } }
	in(t, 150, 44, "text\n", plain, func(x *world) {
		ran(x)
		x.editor.wrong = errors.New("gone is not installed")
		x.keys(",", "e")
		x.has("Cannot open the editor: gone is not installed", "─ Settings ─")
		if x.conf.makes > 0 {
			t.Error("a file is made")
		}
	})
	in(t, 150, 44, "text\n", plain, func(x *world) {
		ran(x)
		x.conf.unmade = errors.New("permission \x1b[2Jdenied")
		x.keys(",", "e")
		x.has("Cannot edit config.toml: permission ", "denied", "─ Settings ─")
		checkScreen(x)
	})
	in(t, 150, 44, "text\n", all(plain, func(s setup) { s.options.Editor = nil }), func(x *world) {
		x.keys(",", "e")
		x.has("─ Settings ─")
	})
}

func TestEditConfigInAWindow(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, "text\n", plain, func(x *world) {
		x.editor.window = true
		x.editor.do = func() { x.conf.write("text.width = 60\n") }
		x.keys(",", "e")
		x.pass(2 * time.Second)
		x.has("Opened in the editor", "─ Settings ─")
		x.says("text.width", "text.width ‹ 60 ›")
	})
}

// TestEditConfigBesideSample leaves the sample there, without a mark: nothing
// changed in it.
func TestEditConfigBesideSample(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, numbered(0, 60), plain, func(x *world) {
		x.goes("code.frame")
		x.keys("p")
		x.has("func Hello")
		was := x.lines()[2]
		x.editor.do = func() { x.conf.write("text.urls = true\ntext.width = 80\n") }
		x.keys("e")
		x.pass(time.Second)
		x.has("func Hello", "p document")
		if x.m.aside == nil || x.m.mark.left != 0 || x.lines()[2] != was {
			t.Errorf("the sample is not as it was:\n%s", x.screen())
		}
		x.says("text.width", "text.width ‹ 80 ›")
		x.keys("p")
		x.has("Paragraph 0.")
	})
}

// TestEditConfigWhileSaving waits for the save: an editor that has the file as it
// was before would take back what is saved.
func TestEditConfigWhileSaving(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, "text\n", plain, func(x *world) {
		x.conf.waits(500 * time.Millisecond)
		x.goes("text.width")
		x.keys("l")
		x.editor.do = func() {
			if x.conf.Read().Settings.Text.Width != 120 {
				t.Error("the editor is open before the settings are saved")
			}
		}
		x.keys("s", "e")
		x.pass(time.Second)
		if len(x.editor.opened) == 0 {
			t.Error("it is not opened")
		}
		x.says("text.width", "text.width ‹ 120 ›")
		// One that takes too long keeps it from being opened
		x.conf.waits(5 * time.Second)
		x.editor.do = func() { t.Error("the editor runs") }
		x.keys("l", "s", "e")
		x.pass(2 * time.Second)
		x.has("Cannot edit, the file does not answer", "Saving…")
		x.pass(3500 * time.Millisecond)
		x.says("text.width", "text.width ‹ full ›")
	})
}

// TestEditConfigByHand has the key do nothing where the lines to add are shown.
func TestEditConfigByHand(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, "text\n", plain, func(x *world) {
		x.conf.fail(errors.New("no"))
		x.goes("text.width")
		x.keys("l", "s", "e")
		if x.pass(time.Second); len(x.editor.opened) > 0 {
			t.Error("the editor is opened")
		}
		x.has("Not saved: no", "width = 120")
	})
}

// TestCopiedIsPlain has what is copied hold no control characters, whatever is
// in a value or in the path of the file.
func TestCopiedIsPlain(t *testing.T) {
	t.Parallel()
	const evil = "a\x1b[2J\x07\u009b\u202eb\nc"
	in(t, 150, 44, "text\n", plain, func(x *world) {
		trying(t, x.m.live, "open.editor", evil+" {file}")
		x.conf.fail(&config.Unwritable{Path: "/k/" + evil, Err: errors.New(evil)})
		x.keys(",", "s", "y")
		checkScreen(x)
		s := x.conf.clip
		if !strings.Contains(s, "editor = ") || strings.ContainsFunc(s, func(r rune) bool { return r != '\n' && (r < ' ' || r == 0x7f || 0x80 <= r && r < 0xa0 || r == 0x202e) }) {
			t.Errorf("copied is %q", s)
		}
		if is := config.Parse([]byte(s)).Settings.Open.Editor; is != evil+" {file}" {
			t.Errorf("it reads as %q", is)
		}
	})
}

// TestSaveAfterEditConfig saves while the file is still being read after the
// editor. What was written there is not to be lost to what was tried before.
func TestSaveAfterEditConfig(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, "text\n", plain, func(x *world) {
		x.conf.reading = 700 * time.Millisecond
		x.goes("text.width")
		x.keys("l", "down", "l")
		x.editor.do = func() { x.conf.writeUnseen("text.width = 80\n") }
		x.keys("e")
		x.pass(200 * time.Millisecond)
		x.keys("s", "s")
		x.has("Not saved, config.toml is still being read", "2 settings not saved")
		if x.conf.saved() > 0 {
			t.Error("it is saved before the file was read")
		}
		x.pass(time.Second)
		x.says("text.width", "text.width ‹ 80 ›")
		x.keys("s")
		x.has("Saved 1 setting")
		if is := x.conf.is.Settings; is.Text.Width != 80 || is.Text.Align != "left" || x.conf.saved() != 1 {
			t.Errorf("saved are %+v, %d times", is.Text, x.conf.saved())
		}
	})
}

// TestEditConfigStuck tries again and again on a disk that does not answer, and
// leaves one call there.
func TestEditConfigStuck(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, "text\n", plain, func(x *world) {
		x.conf.making = time.Hour
		x.keys(",")
		for range 5 {
			x.keys("e")
			x.pass(2 * time.Second)
			x.has("Cannot edit, the file does not answer")
		}
		if x.conf.makes != 1 {
			t.Errorf("%d calls are left", x.conf.makes)
		}
		x.pass(time.Hour)
	})
}
