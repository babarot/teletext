package config

import (
	"slices"
	"testing"
)

func TestWords(t *testing.T) {
	for in, want := range map[string][]string{
		"open -a Firefox {url}":      {"open", "-a", "Firefox", "{url}"},
		`open -a "Google Chrome" ''`: {"open", "-a", "Google Chrome", ""},
		` a'b c'"d"  e `:             {"ab cd", "e"},
		"a $HOME `b` c;d":            {"a", "$HOME", "`b`", "c;d"},
		"":                           nil,
		"a 'b c":                     {"a", "b c"},
	} {
		if got := Words(in); !slices.Equal(got, want) {
			t.Errorf("Words(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCheckURLOpener(t *testing.T) {
	for _, s := range []string{
		"sh -c {url}", "bash -c 'open {url}'", "/bin/zsh -c {url}", "env sh -c {url}", "env -S 'sh -c {url}'", "eval {url}",
		"env -S 'sh -c' {url}", "env '-Ssh -c' {url}", "/usr/bin/env -iS 'x' {url}", "env --split-string='sh -c' {url}", "wrap 'nice \"sh\" -c' {url}",
		`"sh" -c "{url}"`, "s'h' -c {url}", "nohup fish -c {url}", "{url}", "", "  ", "'' {url}", "open {link}",
	} {
		if reason, _ := checkURLOpener(s); reason == "" {
			t.Errorf("%q is taken", s)
		}
	}
	for _, s := range []string{"open {url}", "firefox", `open -a "Google Chrome" {url}`, "browser --new=1 --url={url}", "/opt/my-sh/open.sh {url}", "env LANG=C open {url}"} {
		if reason, _ := checkURLOpener(s); reason != "" {
			t.Errorf("%q: %s", s, reason)
		}
	}
}
