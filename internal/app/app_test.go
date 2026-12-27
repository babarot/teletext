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
		{"argument", []string{"nope"}, 2, "", "teletext: unknown command \"nope\" for \"teletext\"\n"},
		{"a file called help", []string{"help"}, 2, "", "teletext: unknown command \"help\" for \"teletext\"\n"},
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
		"teletext [flags]",
		"  config      check, show or edit the config file, and list the settings\n",
		"      --config string   path to the config file\n                        (default \"~/.config/teletext/config.toml\")\n",
		"-h, --help            help for teletext",
		"-v, --version         print the version and revision",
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
		code, stdout, stderr := call(args...)
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "Usage:\n  teletext [flags]\n") {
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
	code = Run(args, nil, strings.NewReader(""), &out, &err)
	return code, out.String(), err.String()
}
