package editor

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/teletext/internal/run"
	"github.com/babarot/teletext/internal/xdg"
)

func TestFor(t *testing.T) {
	t.Parallel()
	const file = "/r/a b.md"
	for _, c := range []struct {
		s       Sources
		script  string
		program string
		window  bool
	}{
		{Sources{Setting: "nvim +{line} {file}"}, "nvim +12 '/r/a b.md'", "nvim", false},
		{Sources{Setting: "code -g {file}:{line}"}, "code -g '/r/a b.md':12", "code", true},
		{Sources{Setting: "open -a Zed {file}"}, "open -a Zed '/r/a b.md'", "open", true},
		{Sources{Setting: "mine --at {line}"}, "mine --at 12 '/r/a b.md'", "mine", false},
		// One that is not known may take +12 for the name of a file.
		{Sources{Editor: "mine"}, "mine '/r/a b.md'", "mine", false},
		{Sources{Setting: `sh -c 'vi "$TELETEXT_FILE"'`}, `sh -c 'vi "$TELETEXT_FILE"'`, "sh", false}, // it has the file
		{Sources{Setting: `x "$TELETEXT_FILE" {line}`}, `x "$TELETEXT_FILE" 12`, "x", false},
		// By itself open runs what can run.
		{Sources{Editor: "open"}, "open -t '/r/a b.md'", "open", true},
		{Sources{Editor: "A=b '/usr/bin/open' -W"}, "A=b '/usr/bin/open' -t -W '/r/a b.md'", "/usr/bin/open", true},
		{Sources{Setting: "open {file}"}, "open -t '/r/a b.md'", "open", true},
		{Sources{Editor: "open -nb com.apple.dt.Xcode"}, "open -nb com.apple.dt.Xcode '/r/a b.md'", "open", true},
		{Sources{Setting: "code"}, "code -g '/r/a b.md:12'", "code", true}, // no {file}: as its kind takes it
		{Sources{Editor: "/usr/bin/vim -u NONE"}, "/usr/bin/vim -u NONE +12 '/r/a b.md'", "/usr/bin/vim", false},
		{Sources{Editor: "emacsclient -t"}, "emacsclient -t +12 '/r/a b.md'", "emacsclient", false},
		{Sources{Editor: "hx"}, "hx '/r/a b.md:12'", "hx", false},
		{Sources{Editor: "code --wait"}, "code --wait -g '/r/a b.md:12'", "code", true},
		{Sources{Editor: "subl"}, "subl '/r/a b.md:12'", "subl", true},
		{Sources{Editor: "idea"}, "idea --line 12 '/r/a b.md'", "idea", true},
		{Sources{Editor: "mine --wait"}, "mine --wait '/r/a b.md'", "mine", true},
		{Sources{Editor: `"/Apps/VS Code.app/bin/code" -w`}, `"/Apps/VS Code.app/bin/code" -w -g '/r/a b.md:12'`, "/Apps/VS Code.app/bin/code", true},
		{Sources{Editor: "VAR=1  B='x' vi"}, "VAR=1  B='x' vi +12 '/r/a b.md'", "vi", false},
		// The first that says anything is the one.
		{Sources{Setting: "vi", Visual: "vim", Editor: "nano"}, "vi +12 '/r/a b.md'", "vi", false},
		{Sources{Setting: " ", Visual: "vim", Editor: "nano"}, "vim +12 '/r/a b.md'", "vim", false},
		{Sources{Visual: "\t", Editor: "nano\n"}, "nano +12 '/r/a b.md'", "nano", false},
	} {
		got, err := For(c.s, file, 12)
		if want := (Command{c.script, c.program, c.window, [2]string{"TELETEXT_FILE=" + file, "TELETEXT_LINE=12"}}); got != want || err != nil {
			t.Errorf("For(%+v) = %+v, %v; want %+v", c.s, got, err, want)
		}
	}
	if _, err := For(Sources{Visual: " "}, file, 1); !errors.Is(err, ErrNone) {
		t.Errorf("without an editor: %v", err)
	}
	if _, err := For(Sources{Editor: "''"}, file, 1); err == nil {
		t.Error("an editor without a name is taken")
	}
	for _, s := range []Sources{{Editor: "xdg-open"}, {Setting: "/usr/bin/xdg-open {file}"}, {Setting: `sh -c "vi {file}"`}} {
		if c, err := For(s, file, 1); err == nil {
			t.Errorf("%+v makes %q", s, c.Script)
		}
	}
	if c, err := For(Sources{Editor: "vi"}, "+!sh", 1); err == nil {
		t.Errorf("a name that is no full path makes %q", c.Script)
	}
}

// TestNoNameRunsAnything has sh run each command, with a program that tells its
// arguments as the editor.
func TestNoNameRunsAnything(t *testing.T) {
	t.Parallel()
	env := xdg.Env{"PATH=/usr/bin:/bin"}
	dir := t.TempDir()
	tell := filepath.Join(dir, "tell")
	if err := os.WriteFile(tell, []byte("#!/bin/sh\nfor a; do printf '[%s]' \"$a\"; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"+!touch ran", "-c", "a;touch ran", "$(touch ran)", "`touch ran`", "it's", `"; touch ran; "`,
		"a\ntouch ran\n", `\`, "'$(touch ran)'", "~", "*", "日本 語", "{line}"} {
		file := "/r/" + name
		for _, c := range []struct{ setting, want string }{
			{tell, "[" + file + "]"},
			{tell + " {file}", "[" + file + "]"},
			{tell + " {line} '{file}'", "[7][" + file + "]"},
			{tell + ` "{file}:{line}"`, "[" + file + ":7]"},
			{tell + ` --goto="{file}":'{line}'`, "[--goto=" + file + ":7]"},
			{`sh -c '"$0" "$TELETEXT_FILE" "$TELETEXT_LINE"' ` + tell, "[" + file + "][7]"},
			{tell + ` "$TELETEXT_FILE":{line}`, "[" + file + ":7]"},
		} {
			cmd, err := For(Sources{Setting: c.setting}, file, 7)
			if err != nil {
				t.Fatal(err)
			}
			out, err := run.Output(t.Context(), run.Cmd{Name: "sh", Args: []string{"-c", cmd.Script}, Dir: dir, Env: append(slices.Clip(env), cmd.Vars[:]...)})
			if string(out) != c.want || err != nil {
				t.Errorf("%q gives %q, %v; want %q", cmd.Script, out, err, c.want)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "ran")); err == nil {
		t.Error("the name of a file was run")
	}
}

// TestCheck lets through only what keeps the name of a file a name.
func TestCheck(t *testing.T) {
	t.Parallel()
	for _, s := range []string{
		"vi", "vi {file}", "vi +{line} {file}", `vi "{file}"`, "vi '{file}'", `code --goto "{file}:{line}"`, "code -g '{file}':{line}",
		"X=${Y} vi --at={line} {file}", `"/Apps/VS Code.app/bin/code" -g {file}`, "~/bin/vi {file} && true", "(vi {file})",
		`sh -c 'vi "$TELETEXT_FILE"'`, `tmux split-window -e F="$TELETEXT_FILE" 'nvim "$F"'`, `sh -c 'a "$(b)"' {file}`, "vi # by the way", "open {file}",
		`vim "+call cursor({line},1)" {file}`, "sh -c 'vi +{line} \"$TELETEXT_FILE\"'", `x "at $TELETEXT_LINE" {file}`, "x $(y {line})", `sh -c 'sh -c "$0" "$TELETEXT_FILE"' x`, `sh -c 'true; vi "$TELETEXT_FILE" && exit'`, `eval 'vi "$TELETEXT_FILE"'`, "$(which vi) +{line}",
		`tmux split-window -e TELETEXT_FILE={file} -e TELETEXT_LINE={line} 'vi "$TELETEXT_FILE"'`,
	} {
		if err := Check(s); err != nil {
			t.Errorf("Check(%q) = %v", s, err)
		}
	}
	for _, s := range []string{
		"", "''", "xdg-open", "xdg-open {file}",
		`sh -c "vi {file}"`, `tmux split-window "nvim {file}"`, "vi -c 'e {file}'", `sh -c "vi '{file}'"`,
		"x $(vi {file})", "x `vi {file}`", `x "$(vi {file})"`, `sh -c vi\ {file}`, `x \"{file}`, "x $'{file}'", "x ${Y:-a{file}}",
		"eval vi {file}", "vi # {file}", "vi <<E\n{file}\nE", `sh -c "vi $TELETEXT_FILE"`, `sh -c "vi ${TELETEXT_FILE}"`, `sh -c vi\ $TELETEXT_FILE`,
		`sh -c "vi ${TELETEXT_FILE:-x}"`, "sh -c vi${TELETEXT_FILE:+x}", `sh -c "vi ${TELETEXT_LINE:+x}"`, "vi ${TELETEXT_FILE%x}",
		// Without quotes a name with spaces is several arguments, and +!sh one
		"vi $TELETEXT_FILE", "vi ${TELETEXT_FILE}", "sh -c 'vi $TELETEXT_FILE'", `sh -c 'x "a" $TELETEXT_FILE'`, "vi '${TELETEXT_FILE:-x}'", `sh -c 'x \" $TELETEXT_FILE'`,
		// A script in quotes is held to the same
		`sh -c 'eval vi "$TELETEXT_FILE"'`, `sh -c 'sh -c "vi $TELETEXT_FILE"'`, `eval 'eval vi "$TELETEXT_FILE"'`, `sh -c 'x "$(vi $TELETEXT_FILE)"'`,
		`eval vi "$TELETEXT_FILE"`, "eval vi ${TELETEXT_FILE}", `true && eval vi "$TELETEXT_FILE"`,
		"eval vi +{line}", "true && eval vi", `tmux split-window 'vi "$TELETEXT_FILE"'`,
	} {
		if Check(s) == nil {
			t.Errorf("Check(%q) finds nothing", s)
		}
	}
	if err := Check(`tmux split-window "vi {file}"`); err == nil || !strings.Contains(err.Error(), "split-window -e TELETEXT_FILE={file} -e TELETEXT_LINE={line} '…'") {
		t.Errorf("for tmux it says %v", err)
	}
}

// Whatever the config file has, looking at it ends, and what passes makes a
// command with the file in it.
func FuzzCheck(f *testing.F) {
	for _, s := range []string{"\x00", "\r", "\f\"", "vi\x00'", `sh -c 'vi "$TELETEXT_FILE"'`, "'", `a\`, "vi {file} '{line}", "'$TELETEXT_FILE"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if Check(s) != nil {
			return
		}
		if c, err := For(Sources{Setting: s}, "/r/a b.md", 1); err != nil || strings.Contains(c.Script, "\x00") {
			t.Errorf("%q passes, and gives %q, %v", s, c.Script, err)
		}
	})
}
