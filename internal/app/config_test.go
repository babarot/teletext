package app

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/config"
)

// patience is for what takes a moment, but more when the computer is busy.
const patience = 15 * time.Second

func check(t *testing.T, what, got, want string) {
	t.Helper()
	if want == "" && got != "" || !strings.Contains(got, want) {
		t.Errorf("%s is\n%s\nwant\n%s", what, got, want)
	}
}

func write(t *testing.T, path, s string, mode os.FileMode) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(s), mode)); err != nil {
		t.Fatal(err)
	}
}

func TestConfig(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	write(t, at("teletext/config.toml"), "[code]\nwrap = 1\n", 0o600)
	write(t, at("other/teletext/config.toml"), "scrollbar = \"never\"\n", 0o600)
	write(t, at("good.toml"), "code.wrap = false\n", 0o600)
	write(t, at("bad.toml"), "[code]\n\tframe = \"both\" # \u202e\n", 0o600)
	t.Chdir(dir)
	env, none := []string{"XDG_CONFIG_HOME=" + dir}, []string{"HOME=" + at("home")}
	for _, tt := range []struct {
		name           string
		args, env      []string
		code           int
		stdout, stderr string // a part of each, or empty for nothing at all
	}{
		{"the user's file", []string{"check"}, env, 1, at("teletext/config.toml") + ":2:8: code.wrap: must be true or false, not 1\n  |\n2 | wrap = 1\n  |        ^\n\n1 mistake\n", ""},
		// The sign after the tab is under the mistake, and nothing hidden is printed.
		{"another file", []string{"check", "--config", at("bad.toml")}, nil, 1, "\n2 |     frame = \"both\" # <U+202E>\n  |             ^^^^^^\n", ""},
		{"no file", []string{"check"}, none, 0, at("home/.config/teletext/config.toml") + " is not there, so the defaults are used\n", ""},
		{"no home", []string{"check"}, nil, 1, "", "teletext: $HOME is not set to an absolute path\n"},
		{"a path needs no home", []string{"check", "--config=good.toml"}, nil, 0, at("good.toml") + " has no mistakes\n", ""},
		{"a path that is not there", []string{"check", "--config", "gone.toml"}, env, 1, "", "teletext: --config: \"gone.toml\" is not there\n"},
		{"the same for show", []string{"show", "--config", "gone.toml"}, env, 1, "", "teletext: --config: \"gone.toml\" is not there\n"},
		{"the same for edit", []string{"edit", "--config", "gone.toml"}, env, 1, "", "teletext: --config: \"gone.toml\" is not there\n"},
		{"an empty path", []string{"check", "--config", ""}, env, 1, "", "teletext: --config: \"\" is not there\n"},
		{"not a file", []string{"check", "--config", dir}, nil, 1, dir + ": cannot be read, so the defaults are used: it is a directory\n", ""},

		{"show", []string{"show"}, none, 0, "scrollbar = \"auto\"\nstart_space = true\nend_space = true\n\n[theme]\nmode = \"auto\"\n", ""},
		{"show what differs", []string{"show", "--diff"}, []string{"XDG_CONFIG_HOME=" + at("other")}, 0, "scrollbar = \"never\"\n", ""},
		{"nothing differs", []string{"show", "--diff"}, none, 0, "", "Every setting is at its default\n"},
		{"show with a mistake", []string{"show"}, env, 0, "\nwrap = true\n", "config.toml has 1 mistake, and what is wrong is not used (teletext config check tells more)\n"},
		{"reference", []string{"reference"}, nil, 0, "\n[keys]\n", ""},
		{"reference with a path that is not there", []string{"reference", "--config", "gone.toml"}, nil, 0, "\n[keys]\n", ""},
		{"schema", []string{"schema"}, nil, 0, "\"$schema\": \"http://json-schema.org/draft-07/schema#\"", ""},

		{"no command", nil, env, 2, "", "Usage:\n  teletext config <command>\n\nAvailable Commands:\n  check       print the mistakes in the config file, and exit 1 when there is one\n"},
		{"another command", []string{"shwo"}, env, 2, "", `teletext: unknown command "shwo" for "teletext config"`},
		{"a word too many", []string{"show", "diff"}, env, 2, "", `teletext: unknown command "diff" for "teletext config show"`},
		{"a flag of another command", []string{"check", "--diff"}, env, 2, "", "teletext: unknown flag: --diff\n"},
		{"help", []string{"--help"}, env, 0, "Check, show or edit the config file, and print what each setting does.\nTo change how documents look, press , in the viewer instead.\n", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := (Build{}).Run(append([]string{"config"}, tt.args...), tt.env, strings.NewReader(""), &stdout, &stderr); code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			check(t, "stdout", stdout.String(), tt.stdout)
			check(t, "stderr", stderr.String(), tt.stderr)
			if strings.ContainsAny(stdout.String()+stderr.String(), "\x1b\u202e") {
				t.Error("something of the file reaches the terminal as it is")
			}
		})
	}
}

// What cannot be written is a failure, as on a full disk.
func TestConfigOutputFails(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	w.Close()
	for _, name := range []string{"reference", "schema"} {
		var stderr bytes.Buffer
		if code := (Build{}).Run([]string{"config", name}, nil, strings.NewReader(""), w, &stderr); code != 1 || !strings.HasPrefix(stderr.String(), "teletext: ") {
			t.Errorf("%s exits with %d and says %q", name, code, stderr.String())
		}
	}
}

// fakeEditor makes a program called name that writes its arguments to
// name.args and then does what script says.
func fakeEditor(t *testing.T, dir, name, script string) {
	t.Helper()
	args := filepath.Join(dir, name+".args")
	write(t, filepath.Join(dir, name), "#!/bin/sh\nfor a; do printf '[%s]' \"$a\"; done > '"+args+"'\n"+script+"\n", 0o700)
}

func TestConfigEdit(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	fakeEditor(t, bin, "mine", "")
	fakeEditor(t, bin, "code", "")
	fakeEditor(t, bin, "vi", "read x; echo \"code.wrap = $x\" >> \"$2\"")
	fakeEditor(t, bin, "fails", "exit 3")
	for _, tt := range []struct {
		name, file     string
		env            []string
		code           int
		stdout, stderr string
		ran, args      string
	}{
		{"none", "", nil, 1, "", "teletext: no editor: set open.editor in config.toml, or $EDITOR\n", "", ""},
		{"the setting", "open.editor = 'mine {file}'\n", nil, 0, "config.toml has no mistakes\n", "", "mine", "[PATH]"},
		{"the environment first", "open.editor = 'fails'\n", []string{"EDITOR=mine"}, 0, "config.toml has no mistakes\n", "", "mine", "[PATH]"},
		{"one with a window", "", []string{"EDITOR=code"}, 0, "if code is still open, run teletext config check after saving\n", "", "code", "[-g][PATH:1]"},
		{"a new file, and a mistake typed", "", []string{"VISUAL=vi", "EDITOR=fails"}, 1, "config.toml:4:13: not TOML", "", "vi", "[+1][PATH]"},
		{"one that fails", "", []string{"EDITOR=fails"}, 1, "config.toml\n", "teletext: fails: exit status 3\n", "fails", "[PATH]"},
		{"one that is not there", "", []string{"EDITOR=gone"}, 1, "", "teletext: gone is not installed\n", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			path := filepath.Join(home, "teletext", config.FileName)
			if tt.file != "" {
				write(t, path, tt.file, 0o600)
			}
			env := append([]string{"PATH=" + bin + ":/usr/bin:/bin", "XDG_CONFIG_HOME=" + home}, tt.env...)
			var stdout, stderr bytes.Buffer
			if code := (Build{}).Run([]string{"config", "edit"}, env, strings.NewReader("maybe\n"), &stdout, &stderr); code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			check(t, "stdout", stdout.String(), tt.stdout)
			check(t, "stderr", stderr.String(), tt.stderr)
			b, err := os.ReadFile(path)
			if tt.ran == "" {
				if err == nil {
					t.Error("a file was made with nothing to edit it")
				}
				return
			}
			if tt.file == "" && !strings.HasPrefix(string(b), config.NewFile) {
				t.Errorf("the new file is\n%s", b)
			}
			args, _ := os.ReadFile(filepath.Join(bin, tt.ran+".args"))
			if want := strings.ReplaceAll(tt.args, "PATH", path); string(args) != want {
				t.Errorf("the editor got %s, want %s", args, want)
			}
		})
	}
}

// A file that is named may be from someone else. It is opened, and has no say in
// what with.
func TestConfigEditRunsNothingOfTheFile(t *testing.T) {
	dir := t.TempDir()
	fakeEditor(t, dir, "mine", "")
	fakeEditor(t, dir, "theirs", "")
	named := filepath.Join(dir, "named.toml")
	write(t, named, "open.editor = 'theirs {file}'\n", 0o600)
	env := []string{"PATH=" + dir + ":/usr/bin:/bin", "XDG_CONFIG_HOME=" + dir}
	edit := func(path string) (int, string) {
		var out bytes.Buffer
		return Build{}.Run([]string{"config", "edit", "--config", path}, env, strings.NewReader(""), &out, &out), out.String()
	}
	if code, out := edit(named); code != 1 || !strings.Contains(out, "no editor") {
		t.Errorf("without an editor of the user it exits with %d and prints\n%s", code, out)
	}
	write(t, filepath.Join(dir, "teletext", config.FileName), "open.editor = 'mine {file}'\n", 0o600)
	if code, out := edit(named); code != 0 {
		t.Errorf("it exits with %d and prints\n%s", code, out)
	}
	if args, _ := os.ReadFile(filepath.Join(dir, "mine.args")); string(args) != "["+named+"]" {
		t.Errorf("the editor got %s", args)
	}
	if _, err := os.Stat(filepath.Join(dir, "theirs.args")); err == nil {
		t.Error("the file said which program to run")
	}

	// An editor would wait for ever to read a pipe that nobody writes to
	fakeEditor(t, dir, "mine", "cat \"$1\"")
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan string, 1)
	go func() { _, out := edit(pipe); done <- out }()
	select {
	case out := <-done:
		if !strings.Contains(out, "pipe is not a regular file") {
			t.Errorf("of a pipe it prints\n%s", out)
		}
	case <-time.After(patience):
		t.Error("it waits for a pipe")
	}
}

// TestConfigEditSignals runs an editor that keeps what it has when it is told
// to end. A shell that stays between the two has signals of its own, and not
// every sh gives its place to the last command by itself.
func TestConfigEditSignals(t *testing.T) {
	if os.Getenv("TELETEXT_TEST_EDIT") != "" { // the process that gets the signal
		os.Exit(Build{}.Run([]string{"config", "edit"}, os.Environ(), os.Stdin, os.Stdout, os.Stderr))
	}
	t.Parallel()
	// ctrl+c goes to all that run in the terminal. It is for the editor, and
	// the file is still checked.
	const checked = "code.wrap: must be true or false, not 1"
	for _, tt := range []struct {
		name, editor string
		all          bool // the signal is for all that run in the terminal
		signal       syscall.Signal
		want         string
	}{
		{"ctrl+c", "vi", true, syscall.SIGINT, checked},
		{"ctrl+c with a variable", "A=b vi", true, syscall.SIGINT, checked},
		{"teletext is told to end with a quoted variable", `A="b" vi`, false, syscall.SIGTERM, "teletext: vi: "},
		{"ctrl+c with more than one command", "true && vi", true, syscall.SIGINT, checked},
		{"teletext is told to end", "vi", false, syscall.SIGTERM, "teletext: vi: "},
		{"teletext is told to end with a variable", "A=b vi", false, syscall.SIGTERM, "teletext: vi: "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			fakeEditor(t, dir, "vi", "for f; do :; done; trap 'echo code.wrap = 1 >> \"$f\"; : > "+dir+"/kept; exit 0' INT HUP; : > '"+dir+"/ready'; while :; do sleep 0.02; done")
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			c := exec.CommandContext(t.Context(), self, "-test.run=^TestConfigEditSignals$")
			c.Env = []string{"TELETEXT_TEST_EDIT=1", "XDG_CONFIG_HOME=" + dir, "PATH=" + dir + ":/usr/bin:/bin", "EDITOR=" + tt.editor}
			c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			var out bytes.Buffer
			c.Stdout, c.Stderr = &out, &out
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			group := -c.Process.Pid
			defer func() { _ = syscall.Kill(group, syscall.SIGKILL) }() // an editor that is left
			stop := time.AfterFunc(patience, func() { _ = syscall.Kill(group, syscall.SIGKILL) })
			defer stop.Stop()
			for until := time.Now().Add(patience); time.Now().Before(until); time.Sleep(10 * time.Millisecond) {
				if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
					break
				}
			}
			to := c.Process.Pid
			if tt.all {
				to = group
			}
			if err := syscall.Kill(to, tt.signal); err != nil {
				t.Error(err)
			}
			err = c.Wait()
			if e, ok := errors.AsType[*exec.ExitError](err); !ok || e.ExitCode() != 1 || !strings.Contains(out.String(), tt.want) {
				t.Errorf("it ended with %v and printed\n%s", err, out.String())
			}
			if _, err := os.Stat(filepath.Join(dir, "kept")); err != nil {
				t.Error("teletext ended before the editor did")
			}
		})
	}
}
