package config

import (
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/babarot/teletext/internal/editor"
	"github.com/babarot/teletext/internal/near"
)

// set gives the setting the value v of the file, unless v is wrong: then it
// says why, and s is as it was.
func (d Setting) set(s *Settings, v any) (reason, didYouMean string) {
	switch p := d.field(s).(type) {
	case *bool:
		b, ok := v.(bool)
		if !ok {
			return "must be true or false, not " + show(v), unquoted(v, func(t string) bool { return t == "true" || t == "false" })
		}
		*p = b
	case *int:
		if v == "full" {
			*p = FullWidth
			return "", ""
		}
		n, ok := v.(int64)
		if !ok || n < MinWidth || n > math.MaxInt32 {
			return fmt.Sprintf(`must be a whole number, %d or more, or "full", not %s`, MinWidth, show(v)), unquoted(v, func(t string) bool {
				n, err := strconv.Atoi(t)
				return err == nil && n >= MinWidth
			})
		}
		*p = int(n)
	case *string:
		t, ok := v.(string)
		if !ok {
			return "must be text in quotes, not " + show(v), ""
		}
		if d.Kind == Choice && !slices.Contains(d.values(*s), t) {
			return d.notChoice(d.values(*s), t)
		}
		if d.check != nil && t != "" {
			if reason, didYouMean = d.check(t); reason != "" {
				return reason, didYouMean
			}
		}
		*p = t
	}
	return "", ""
}

func (d Setting) notChoice(values []string, v string) (reason, didYouMean string) {
	if n, ok := near.Closest(v, values); ok {
		didYouMean = strconv.Quote(n)
	}
	what := "one of " + strings.Join(values, ", ")
	switch d.Name {
	case "theme.light":
		what = "a light theme, " + what
	case "theme.dark":
		what = "a dark theme, " + what
	}
	return fmt.Sprintf("must be %s, not %q", what, v), didYouMean
}

// unquoted is the text v when it would be right without its quotes.
func unquoted(v any, right func(string) bool) string {
	if t, ok := v.(string); ok && right(t) {
		return t
	}
	return ""
}

// show is a value of the file as a message writes it.
func show(v any) string {
	switch v := v.(type) {
	case string:
		return strconv.Quote(v)
	case bool, int64:
		return fmt.Sprint(v)
	case float64:
		s := strconv.FormatFloat(v, 'g', -1, 64)
		if !strings.ContainsAny(s, ".eIN") {
			s += ".0" // 3.0 is no whole number, and must not look like one
		}
		return s
	case []any:
		return "a list"
	case map[string]any:
		return "a table"
	case time.Time:
		return "a date"
	}
	return "a date or a time"
}

// checkFont takes the name of a font, whether or not there is such a font here.
func checkFont(font string) (reason, didYouMean string) {
	if strings.TrimSpace(font) != font || strings.ContainsFunc(font, unicode.IsControl) {
		return fmt.Sprintf("must be the name of a font, not %q", font), ""
	}
	return "", ""
}

// checkPath takes a path that leads to the same file wherever teletext runs.
func checkPath(path string) (reason, didYouMean string) {
	if filepath.IsAbs(path) || strings.HasPrefix(path, "~/") {
		return "", ""
	}
	return fmt.Sprintf("must be a full path or begin with ~/, not %q", path), ""
}

// placeholder is {name}. The ${name} of a shell is not one, since the editor
// command is run by a shell.
var placeholder = regexp.MustCompile(`\$?\{[A-Za-z_]+\}`)

// checkPlaceholders finds a name in braces that teletext does not fill in. The
// program would be given it as it is, and open a file of that name.
func checkPlaceholders(command string, known ...string) (reason, didYouMean string) {
	for _, m := range placeholder.FindAllString(command, -1) {
		if strings.HasPrefix(m, "$") || slices.Contains(known, m) {
			continue
		}
		didYouMean, _ = near.Closest(m, known)
		return fmt.Sprintf("%s is not filled in, only %s", m, strings.Join(known, " and ")), didYouMean
	}
	return "", ""
}

func checkEditor(command string) (reason, didYouMean string) {
	if strings.TrimSpace(command) == "" {
		return "names no program", ""
	}
	if reason, didYouMean = checkPlaceholders(command, "{file}", "{line}"); reason != "" {
		return reason, didYouMean
	}
	if err := editor.Check(command); err != nil {
		return err.Error(), ""
	}
	return "", ""
}

func checkURLOpener(command string) (reason, didYouMean string) {
	words := Words(command)
	if len(words) == 0 || words[0] == "" || strings.Contains(words[0], "{url}") {
		return "names no program before the URL", ""
	}
	env := false
	for _, w := range words {
		// Several words in one are for a program that takes them apart again,
		// as env does when it is told to
		inside := strings.Contains(w, "{url}") && strings.ContainsFunc(w, unicode.IsSpace)
		splits := env && splitsWords.MatchString(w)
		env = env || filepath.Base(w) == "env"
		if inside || splits || slices.ContainsFunc(Words(w), func(w string) bool { return slices.Contains(shells, filepath.Base(w)) }) {
			return "runs a shell, which would read the URL as a command: name the program itself", ""
		}
	}
	return checkPlaceholders(command, "{url}")
}

// splitsWords is the option of env to take a word apart: -S or --split-string.
var splitsWords = regexp.MustCompile(`^(-[A-Za-z0]*S|--s)`)

// shells are the programs that would run a part of an address as a command.
var shells = []string{"sh", "bash", "zsh", "dash", "ksh", "mksh", "ash", "fish", "csh", "tcsh", "nu", "pwsh", "eval"}

// Words splits a command at its spaces, but for those in quotes. No shell reads
// it, so nothing else in it is special.
func Words(command string) []string {
	var out []string
	var word strings.Builder
	var quote rune
	in := false
	for _, r := range command {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote, in = r, true
		case quote == 0 && unicode.IsSpace(r):
			if in {
				out = append(out, word.String())
				word.Reset()
			}
			in = false
		default:
			word.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, word.String())
	}
	return out
}
