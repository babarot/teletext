package app

import (
	"bytes"
	"strings"
	"testing"

	"github.com/babarot/teletext/internal/version"
)

func TestRun(t *testing.T) {
	line := "teletext " + version.String() + "\n"
	for _, tt := range []struct {
		name           string
		args           []string
		code           int
		stdout, stderr string // all that is printed
	}{
		{"version", []string{"--version"}, 0, line, ""},
		{"version by its letter", []string{"-v"}, 0, line, ""},
		{"unknown flag", []string{"--nope"}, 2, "", "teletext: unknown flag: --nope\n"},
		{"unknown letter", []string{"-x"}, 2, "", "teletext: unknown shorthand flag: 'x' in -x\n"},
		{"no file", []string{"nope.md#a"}, 1, "", "teletext: File not found: nope.md\n"},
		{"no files", []string{"help", "\x1b[31mb", "."}, 1, "", "teletext: File not found: help\nteletext: File not found: \"\\x1b[31mb\"\nteletext: Cannot read .: it is a directory\n"},
		{"stdin twice", []string{"-", "-"}, 2, "", "teletext: - stands for the standard input, and can be given once\n"},
		{"no screen", []string{"nope.md", "app.go"}, 1, "", "teletext: the output is not a terminal, and teletext has nowhere to draw\n"},
		{"stdin and no screen", nil, 1, "", "teletext: the output is not a terminal, and teletext has nowhere to draw\n"},
		{"stdin by its name", []string{"-"}, 1, "", "teletext: the output is not a terminal, and teletext has nowhere to draw\n"},
		{"narrow", []string{"-w", "19", "app.go"}, 2, "", "teletext: invalid argument \"19\" for \"-w, --width\" flag: must be a whole number, 20 or more, or full\n"},
		{"no width", []string{"--width", "wide", "app.go"}, 2, "", "teletext: invalid argument \"wide\" for \"-w, --width\" flag: must be a whole number, 20 or more, or full\n"},
		{"width", []string{"--width", "full", "app.go"}, 1, "", "teletext: the output is not a terminal, and teletext has nowhere to draw\n"},
		{"wrong theme before a missing file", []string{"-t", "nrod", "nope.md"}, 2, "", "teletext: --theme: no theme is called \"nrod\", did you mean nord?\n"},
		{"empty theme", []string{"--theme=", "app.go"}, 2, "", "teletext: --theme: no name is given\n"},
		{"no config", []string{"--config", "nope.toml", "app.go"}, 1, "", "teletext: --config: \"nope.toml\" is not there\n"},
		{"escape sequence in a flag", []string{"--\x1b[31mred\nline"}, 2, "", "teletext: unknown flag: --[31mred line\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := call(tt.args...)
			if code != tt.code || stdout != tt.stdout || stderr != tt.stderr {
				t.Errorf("got %d, %q, %q; want %d, %q, %q", code, stdout, stderr, tt.code, tt.stdout, tt.stderr)
			}
		})
	}
}

func TestHelp(t *testing.T) {
	code, stdout, stderr := call("--help")
	if code != 0 || stderr != "" {
		t.Errorf("got %d and %q on stderr", code, stderr)
	}
	if strings.Contains(stdout, "\n  help ") || strings.Contains(stdout, "\n  --help ") {
		t.Errorf("the help has a command for the help:\n%s", stdout)
	}
	for _, want := range []string{
		"teletext reads Markdown in the terminal",
		"Usage:\n  teletext [flags] <file>[#heading]...\n  <command> | teletext [flags]\n",
		"  config      check, show or edit the config file, and list the settings\n",
		"      --config string   path to the config file\n                        (default \"~/.config/teletext/config.toml\")\n",
		"-h, --help            help for teletext",
		"-v, --version         print the version and revision",
		"-w, --width int       widest the text may be, in columns, or full (default 100)",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the help has no %q:\n%s", want, stdout)
		}
	}
}

// Without arguments there is nothing to read, so how to call it is an error's
// text and not the output.
func TestNoArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"--"}} {
		var out, wrong strings.Builder
		code := Build{}.Run(args, []string{"HOME=" + t.TempDir()}, nil, &out, &wrong)
		stdout, stderr := out.String(), wrong.String()
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "Usage:\n  teletext [flags] <file>[#heading]...\n") {
			t.Errorf("with %q got %d, %q, %q", args, code, stdout, stderr)
		}
	}
}

// The shell is offered the commands, and nothing that cannot be typed.
func TestCompletion(t *testing.T) {
	code, stdout, _ := call("__complete", "")
	if want := "--help\thelp for teletext\ncompletion\tGenerate the autocompletion script for the specified shell\nconfig\tcheck, show or edit the config file, and list the settings\n:4\n"; code != 0 || stdout != want {
		t.Errorf("got %d, %q; want %q", code, stdout, want)
	}
	if code, stdout, _ := call("completion", "zsh"); code != 0 || !strings.HasPrefix(stdout, "#compdef teletext\n") {
		t.Errorf("got %d, %.40q", code, stdout)
	}
}

func call(args ...string) (code int, stdout, stderr string) {
	var out, err bytes.Buffer
	code = Build{}.Run(args, []string{"HOME=/nonexistent"}, strings.NewReader(""), &out, &err)
	return code, out.String(), err.String()
}
