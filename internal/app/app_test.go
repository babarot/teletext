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
		{"escape sequence in a flag", []string{"--\x1b[31mred\nline"}, 2, "", "teletext: unknown flag: --[31mred line\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := run(tt.args...)
			if code != tt.code || stdout != tt.stdout || stderr != tt.stderr {
				t.Errorf("got %d, %q, %q; want %d, %q, %q", code, stdout, stderr, tt.code, tt.stdout, tt.stderr)
			}
		})
	}
}

func TestHelp(t *testing.T) {
	code, stdout, stderr := run("--help")
	if code != 0 || stderr != "" {
		t.Errorf("got %d and %q on stderr", code, stderr)
	}
	for _, want := range []string{
		"teletext reads Markdown in the terminal",
		"teletext [flags]",
		"-h, --help      help for teletext",
		"-v, --version   print the version and revision",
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
		code, stdout, stderr := run(args...)
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "Usage:\n  teletext [flags]\n") {
			t.Errorf("with %q got %d, %q, %q", args, code, stdout, stderr)
		}
	}
}

func run(args ...string) (code int, stdout, stderr string) {
	var out, err bytes.Buffer
	code = Run(args, &out, &err)
	return code, out.String(), err.String()
}
