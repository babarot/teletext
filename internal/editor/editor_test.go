package editor

import (
	"errors"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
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

func TestArgs(t *testing.T) {
	t.Parallel()
	for command, want := range map[string]string{
		"vi":                             "exec vi +1 '/r/a'",
		"A=b C= vi -u NONE":              "A=b C= exec vi -u NONE +1 '/r/a'",
		`'/a b/vi'`:                      "exec '/a b/vi' +1 '/r/a'",
		`x=1 "/a b/vi" 'a;b' "c&d" e\;f`: `x=1 exec "/a b/vi" 'a;b' "c&d" e\;f +1 '/r/a'`,
		`A="b" C='d' vi`:                 `A="b" C='d' exec vi +1 '/r/a'`,
		// What is not surely a program after variables is left as it is.
		"${X:=vi}": "${X:=vi} '/r/a'", "A=b ${X:=vi}": "A=b ${X:=vi} '/r/a'", "A=${B:-x y} vi": "A=${B:-x y} vi '/r/a'",
		`A=b\ c vi`:  `A=b\ c vi '/r/a'`,
		`A=" c" vi`:  `A=" c" vi '/r/a'`,
		"true && vi": "true && vi '/r/a'",
		"vi | cat":   "vi | cat +1 '/r/a'",
		"true\nvi":   "true\nvi '/r/a'",
		"\\\n! vi":   "\\\n! vi '/r/a'",
		"command vi": "command vi '/r/a'",
		"exec\tvi":   "exec\tvi '/r/a'",
		"exec vi":    "exec vi '/r/a'",
		`A="b c" vi`: `A="b c" vi '/r/a'`,
	} {
		c, err := For(Sources{Editor: command}, "/r/a", 1)
		if got := c.Args(); err != nil || len(got) != 2 || got[0] != "-c" || got[1] != want {
			t.Errorf("%q gives %q, %v; want %q", command, got, err, want)
		}
	}
}

// TestArgsRunTheSame has sh run commands put together from pieces, as they are
// and as Args has them: the same program gets the same arguments and variables.
func TestArgsRunTheSame(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"one", "two"} {
		script := "#!/bin/sh\nprintf '" + name + " [%s] [%s]' \"$A\" \"$B\"; for a; do printf ' <%s>' \"$a\"; done; echo\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	pieces := []string{"one", "two", " ", " ", " ", "A=", "B=", "x", `"`, `"`, "'", "'", `\`, "$A", "${B:-", "${B:=", "}", "=", ";", "&&", "#", "\t", "\n", "!", "one ", " two", "A=x "}
	r := rand.New(rand.NewPCG(1, 2))
	const enough = 40
	taken := 0
	for tries := 0; taken < enough && tries < 200000; tries++ {
		var b strings.Builder
		for range 2 + r.IntN(9) {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		c, err := For(Sources{Editor: b.String()}, "/r/a", 1)
		if err != nil || c.Args()[1] == c.Script {
			continue
		}
		run := func(script string) string {
			cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", script)
			cmd.Dir, cmd.Env = dir, []string{"PATH=" + dir}
			out, err := cmd.Output()
			if err != nil {
				return "failed" // in words of the shell that need not be the same
			}
			return string(out)
		}
		was := run(c.Script)
		if was == "failed" {
			continue
		}
		taken++
		if is := run(c.Args()[1]); is != was {
			t.Errorf("%q gives %q, and as %q %q", c.Script, was, c.Args()[1], is)
		}
	}
	if taken < enough {
		t.Errorf("only %d commands ran", taken)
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
			out, err := run.Output(t.Context(), run.Cmd{Name: "sh", Args: cmd.Args(), Dir: dir, Env: append(slices.Clip(env), cmd.Vars[:]...)})
			if string(out) != c.want || err != nil {
				t.Errorf("%q gives %q, %v; want %q", cmd.Script, out, err, c.want)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "ran")); err == nil {
		t.Error("the name of a file was run")
	}
}

// hostile are names that run a program called ran when a shell or an editor
// reads them as code.
var hostile = []string{"+!ran", ";ran;$(ran)`ran`|ran&ran&", "a -c ran +!ran", `"; ran; "`, "';ran;'", "a\nran\nb"}

var theEditor = regexp.MustCompile(`\bvi\b`)

// victim is where editors open files of such names, in directories of such
// names. Its vi runs what vi would.
type victim struct {
	files     []string
	cwd, root string
	vi        string
	env       []string
	opened    atomic.Int64
}

func newVictim(t *testing.T) *victim {
	t.Helper()
	root := t.TempDir()
	v := &victim{cwd: filepath.Join(root, "cwd"), root: root}
	bin := filepath.Join(root, "bin")
	v.vi = filepath.Join(bin, "vi")
	v.env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "HOME="+v.cwd)
	for _, dir := range []string{v.cwd, bin} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, script := range map[string]string{
		"ran": `: >"$MARK"`,
		"vi": `code=
for a; do
	printf '[%s]' "$a"
	case $code$a in
	run*) eval "$a" ;;
	+!*) eval "${a#+!}" ;;
	esac
	code=
	case $a in -c) code=run ;; esac
done`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range hostile {
		dir := filepath.Join(root, "docs", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		v.files = append(v.files, filepath.Join(dir, name))
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return v
}

// open runs the command that a setting makes for a file, whether Check allows
// it or not, and reports what it printed and whether the name ran.
func (v *victim) open(t *testing.T, setting, file string) (out string, ran bool) {
	t.Helper()
	mark := filepath.Join(v.root, "ran"+strconv.FormatInt(v.opened.Add(1), 10))
	// By its full path: a zsh can set PATH anew, and a real vi would wait for keys
	setting = theEditor.ReplaceAllLiteralString(setting, v.vi)
	c := Command{Script: fill(setting, file, 7)}
	cmd := exec.CommandContext(t.Context(), "/bin/sh", c.Args()...)
	cmd.Dir, cmd.Env = v.cwd, append(slices.Clip(v.env), "MARK="+mark, fileVar+"="+file, lineVar+"=7")
	b, _ := cmd.Output() // it can fail in any way but one
	_, err := os.Stat(mark)
	return string(b), err == nil
}

// TestNamesStayNames has real shells open files whose names, and those of their
// directories, are code.
func TestNamesStayNames(t *testing.T) {
	t.Parallel()
	v := newVictim(t)
	settings := []string{
		"vi {file}", `cd "$(dirname "$TELETEXT_FILE")" && vi {file}`, `cd "$(dirname "$TELETEXT_FILE")" || exit; vi "$TELETEXT_FILE"`,
		`echo "Opening ${TELETEXT_FILE}"; vi '{file}'`,
	}
	refused := []string{
		`sh -c "$TELETEXT_FILE"`, "sh -c -- {file}", `eval vi "$TELETEXT_FILE"`, `vi $(realpath "$TELETEXT_FILE")`,
		`cd "$(dirname "$TELETEXT_FILE")" && vi "$(basename "$TELETEXT_FILE")"`, `cd "$(dirname "$TELETEXT_FILE")" && vi *`,
		`cd "$(dirname "$TELETEXT_FILE")" && vi $PWD/a`, `sh -c 'echo "vi $TELETEXT_FILE"; true' | sh`,
	}
	for _, shell := range []string{"sh", "bash", "zsh", "dash", "fish"} {
		if _, err := exec.LookPath(shell); err != nil {
			continue
		}
		refused = append(refused, shell+" -c {file}")
		settings = append(settings,
			shell+` -c 'vi "$TELETEXT_FILE"'`,
			shell+` -c 'cd "$(dirname "$TELETEXT_FILE")" && vi "$TELETEXT_FILE"'`,
			shell+` -c 'echo "Opening $TELETEXT_FILE"; vi "$TELETEXT_FILE"'`,
			shell+" -c 'cd \"$(dirname \"$TELETEXT_FILE\")\"\necho \"At $TELETEXT_FILE\" && vi \"$TELETEXT_FILE\"'")
	}
	for _, s := range settings {
		t.Run(s, func(t *testing.T) {
			t.Parallel()
			if err := Check(s); err != nil {
				t.Error(err)
			}
			for _, file := range v.files {
				if out, ran := v.open(t, s, file); ran || !strings.HasSuffix(out, "["+file+"]") {
					t.Errorf("with %q it prints %q, and runs the name: %t", file, out, ran)
				}
			}
		})
	}
	// What is refused does run one of them, so this would be seen
	for _, s := range refused {
		t.Run(s, func(t *testing.T) {
			t.Parallel()
			if Check(s) == nil {
				t.Error("Check finds nothing")
			}
			if !slices.ContainsFunc(v.files, func(file string) bool { _, ran := v.open(t, s, file); return ran }) {
				t.Error("it runs no name")
			}
		})
	}
}

// TestNothingAllowedRunsNames puts settings together from pieces, and has sh run
// those that Check allows.
func TestNothingAllowedRunsNames(t *testing.T) {
	t.Parallel()
	v := newVictim(t)
	pieces := []string{
		"vi ", "vi ", "sh -c ", "bash -lc ", "sh ", "-c ", "-o errexit ", "eval ", "exec ", "A=", "x", " ", " ", "'", "'", `"`, `"`, `\`, "; ", "&& ", "\n", "(", ")", "$(", "`",
		"{file}", "{file} ", `"$TELETEXT_FILE"`, `"$TELETEXT_FILE" `, "$TELETEXT_FILE", "{line}", `$(basename "$TELETEXT_FILE") `, "* ", "$PWD ", "2>&1 ",
		`cd "$(dirname "$TELETEXT_FILE")" && `, `cd "$(dirname "$TELETEXT_FILE")"; `, `echo "Opening $TELETEXT_FILE"; `, `echo "At $TELETEXT_FILE" && `, `'vi "$TELETEXT_FILE"' `,
	}
	r := rand.New(rand.NewPCG(3, 4))
	const enough = 40
	taken := 0
	for tries := 0; taken < enough && tries < 200000; tries++ {
		var b strings.Builder
		for range 2 + r.IntN(7) {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		s := strings.TrimSpace(b.String())
		if !strings.Contains(s, fileVar) && !strings.Contains(s, "{file}") || Check(s) != nil || strings.Contains(s, `\$`) {
			continue // a \$ is for the next shell, and Check does not follow it there
		}
		taken++
		t.Run(s, func(t *testing.T) {
			t.Parallel()
			for _, file := range v.files {
				if _, ran := v.open(t, s, file); ran {
					t.Errorf("it runs the name %q", file)
				}
			}
		})
	}
	if taken < enough {
		t.Errorf("only %d settings were allowed", taken)
	}
}

// What the errors say to write passes.
func TestAdvicePasses(t *testing.T) {
	t.Parallel()
	const script = `'vi "$TELETEXT_FILE" "$TELETEXT_LINE"'`
	for _, c := range []struct {
		wrong string
		says  error
		right []string
	}{
		{`sh -c "vi {file}"`, errTwice, []string{"vi {file}", `vi "{file}:{line}"`, "sh -c " + script}},
		{`tmux split-window "vi {file}"`, errTwiceTmux, []string{"tmux split-window -e TELETEXT_FILE={file} -e TELETEXT_LINE={line} " + script}},
		{"vi $TELETEXT_FILE", errBare, []string{`vi "$TELETEXT_FILE"`}},
		{`sh -c 'vi $TELETEXT_FILE'`, errBare, []string{`sh -c 'vi "$TELETEXT_FILE"'`}},
		{"sh -c {file}", errScript, []string{`sh -c 'vi "$TELETEXT_FILE"'`}},
		{`vi $(realpath "$TELETEXT_FILE")`, errMade, []string{`cd "$(dirname "$TELETEXT_FILE")" && vi "$TELETEXT_FILE"`}},
		{`vi "$(basename "$TELETEXT_FILE")"`, errMade, []string{`sh -c 'cd "$(dirname "$TELETEXT_FILE")" && vi "$TELETEXT_FILE"'`}},
		{`tmux split-window ` + script, errTmux, []string{"tmux split-window -e TELETEXT_FILE={file} -e TELETEXT_LINE={line} " + script}},
	} {
		if err := Check(c.wrong); !errors.Is(err, c.says) {
			t.Errorf("Check(%q) = %v; want %v", c.wrong, err, c.says)
		}
		for _, s := range c.right {
			if err := Check(s); err != nil {
				t.Errorf("Check(%q) = %v", s, err)
			}
		}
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
		// To the directory of the file, and a text with its name
		`sh -c 'cd "$(dirname "$TELETEXT_FILE")" && vi "$TELETEXT_FILE"'`, `cd -- "$(dirname -- "${TELETEXT_FILE}")" || exit; vi +{line} {file}`,
		`sh -c 'echo "Opening $TELETEXT_FILE"; vi "$TELETEXT_FILE"'`, `echo "It's ${TELETEXT_FILE}:$TELETEXT_LINE" && vi '{file}'`,
		"sh -c 'cd \"$(dirname \"$TELETEXT_FILE\")\"\necho \"At $TELETEXT_FILE\"\nvi +\"$TELETEXT_LINE\" \"$TELETEXT_FILE\"'",
		`tmux split-window -e TELETEXT_FILE={file} 'cd "$(dirname "$TELETEXT_FILE")" && vi "$TELETEXT_FILE"'`,
		// A -c that has its script, or is none
		"nvim -c 'set nu' {file}", "vi -c startinsert {file}", "bash -lc 'vi \"$TELETEXT_FILE\"'", `sh -c 'x "$0"' {file}`, "sh -c '' {file}",
		`vi "$TELETEXT_FILE:$TELETEXT_LINE"`, `vi "$TELETEXT_FILE:{line}"`, `vi "$TELETEXT_FILE:12"`,
		"emacsclient -c {file}", `sh -c 'exec emacsclient -nc "$TELETEXT_FILE"'`, "env TERM=x emacsclient -c", "nano -c {file}",
		`tmux split-window -c $PWD -e TELETEXT_FILE={file} 'vi "$TELETEXT_FILE"'`, "code --sync {file}", "sh -c 'x' 2>&1; vi {file}",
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
		// The name is the script
		"sh -c {file}", `sh -c "$TELETEXT_FILE"`, "sh -c '{file}'", "bash -lc {file}", `zsh -ilc "$TELETEXT_FILE"`, "fish -c {file}", "fish -c{file}",
		"fish --command={file}", "fish --command {file}", "fish -C {file}", "/bin/bash -ce {file}", "sh -c -- {file}", `bash -c -o errexit +x "$TELETEXT_FILE"`,
		"$SHELL -c {file}", "vim -c {file}", "vi -c 'set nu' -c {file}", `sh -c 'sh -c "$TELETEXT_FILE"'`, "true && exec sh -c {file}", "x | sh -c {file}",
		"sh -c {file}:{line}", "sh -c 2>/dev/null {file}", "sh -c 2>&1 {file}", "sh -c $X {file}", "sh -c $(x) \"$TELETEXT_FILE\"", `sh \-c {file}`,
		`tmux new -n nano sh -c {file}`, "sh -c", "bash -l -c", "sh -c -e", `\eval vi`, `vi "`, "vi 'x", `vi \{file} '`,
		// What a $(…) makes of it is several words, or no full path
		`vi $(realpath "$TELETEXT_FILE")`, `vi $(basename "$TELETEXT_FILE")`, "vi `basename \"$TELETEXT_FILE\"`", `vi +$(x "$TELETEXT_FILE")`,
		`vi "$(basename "$TELETEXT_FILE")"`, `vi "$(dirname "$TELETEXT_FILE")"`, `vi $(sh -c 'basename "$TELETEXT_FILE"')`, `N=$(basename "$TELETEXT_FILE"); vi "$N"`,
		`cd "$(dirname "$TELETEXT_FILE")" && vi "$(basename "$TELETEXT_FILE")"`, `cd "$(dirname "$TELETEXT_FILE")" && vi "${TELETEXT_FILE##*/}"`,
		`zsh -c 'vi "$TELETEXT_FILE:t"'`, `zsh -c 'cd "$(dirname "$TELETEXT_FILE")" && vi "$TELETEXT_FILE:t"'`,
		// In the directory of the file the names there are relative, and $PWD has its name
		`cd "$(dirname "$TELETEXT_FILE")" && vi *`, `cd "$(dirname "$TELETEXT_FILE")" && vi $(ls)`, `cd "$(dirname "$TELETEXT_FILE")" && ls | xargs vi`,
		`cd "$(dirname "$TELETEXT_FILE")" && vi $PWD/a`, `cd "$(dirname "$TELETEXT_FILE")" && sh -c "vi $PWD/a"`, `cd "$(dirname "$TELETEXT_FILE")/x" && vi {file}`,
		"sh <<E\ncd \"$(dirname \"$TELETEXT_FILE\")\"\nE", `eval cd "$(dirname "$TELETEXT_FILE")"; vi {file}`, `sh -c "$(dirname "$TELETEXT_FILE")"; x`,
		// What is printed is read by another, or is read again before
		`echo "vi $TELETEXT_FILE"; true | sh`, `sh -c 'echo "vi $TELETEXT_FILE"; true' | sh`, `eval "$(sh -c 'echo "vi $TELETEXT_FILE"; true')"`,
		`echo "vi $TELETEXT_FILE" > x; sh x`, `eval echo "vi $TELETEXT_FILE"; true`, `echo "$(vi $TELETEXT_FILE)"; true`, `echo "vi {file}"; true`,
		`echo "vi $TELETEXT_FILE"; sh -c "$_"`, `bash -c 'echo "at $TELETEXT_FILE"; vi $_'`,
		`vim -c 'echo "vi $TELETEXT_FILE"; x' {file}`, `printf "vi $TELETEXT_FILE"; true`, `sh -c 'tmux split-window "vi $TELETEXT_FILE"'`, `sh -c 'vim "+e $TELETEXT_FILE"'`,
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
	for _, s := range []string{"\x00", "\r", "\f\"", "vi\x00'", `sh -c 'vi "$TELETEXT_FILE"'`, "'", `a\`, "vi {file} '{line}", "'$TELETEXT_FILE",
		`cd "$(dirname "$TELETEXT_FILE")" && vi {file}`, `sh -c 'echo "At $TELETEXT_FILE"; x'`, "sh -c -o x {file}", "x $(y `z` 2>&1) \\"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if Check(s) != nil {
			return
		}
		if c, err := For(Sources{Setting: s}, "/r/a b.md", 1); err != nil || strings.Contains(c.Script, "\x00") {
			t.Errorf("%q passes, and gives %q, %v", s, c.Script, err)
		} else if args := c.Args(); !strings.Contains(args[1], c.Script) && strings.Replace(args[1], "exec ", "", 1) != c.Script && !strings.Contains(c.Script, "exec ") {
			t.Errorf("%q becomes %q", c.Script, args[1])
		}
	})
}
