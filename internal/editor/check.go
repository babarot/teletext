package editor

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const twiceWords = `{file} works alone or as "{file}:{line}" only, as the name of a file can run as code elsewhere: `

const tmuxWords = `tmux split-window -e TELETEXT_FILE={file} -e TELETEXT_LINE={line} '…' with "$TELETEXT_FILE" inside`

var (
	errNUL       = errors.New("has a NUL character in it")
	errTwice     = errors.New(twiceWords + `inside of '…' use "$TELETEXT_FILE" and "$TELETEXT_LINE"`)
	errTwiceTmux = errors.New(twiceWords + "use " + tmuxWords)
	errBare      = errors.New(`the name of a file can have spaces in it: put "$TELETEXT_FILE" in quotes`)
	errOpen      = errors.New("a quote is not closed")
	errScript    = errors.New(`what comes after -c is run as code, and cannot be the name of a file: use sh -c 'vi "$TELETEXT_FILE"'`)
	errMade      = errors.New(`what a $(…) makes of the name of a file can run as code: only cd "$(dirname "$TELETEXT_FILE")" works`)
	errTmux      = errors.New("a pane of tmux does not get the environment by itself: use " + tmuxWords)
)

// Check is the mistake in a setting, if any: mostly a place where a shell would
// read the name of a file as code, in the ways it knows. The line is a number, and
// can stand anywhere.
//
// Two commands may do more with the name: cd "$(dirname "$TELETEXT_FILE")", and
// an echo that has it in a text. They are known by their exact form, and only
// where nothing reads on what they lead to.
//
// Quoting the name is right for one shell only. A word with other things in it,
// as in sh -c "vi {file}", can be a script for the next one, so the word of a
// placeholder has nothing in it that means something to a shell.
func Check(setting string) error {
	var allowed []*regexp.Regexp
	rest := strings.ReplaceAll(anyGoesThere.ReplaceAllString(setting, ""), "||", "")
	rest = ours.ReplaceAllString(rest, "")
	// Nothing reads what is printed, and no other variable has the name in it, as
	// $_ has after an echo and $PWD after a cd
	if !strings.ContainsAny(rest, "|<>()`$") {
		allowed = append(allowed, tells)
		if !strings.ContainsAny(rest, "*?[") { // the names there would come without their path
			allowed = append(allowed, goesThere)
		}
	}
	return check(setting, allowed)
}

// check is Check for a setting, or for a script in one. The commands that are
// allowed can have the file in them in ways that no others can.
func check(setting string, allowed []*regexp.Regexp) error {
	if strings.Contains(setting, "\x00") {
		return errNUL // which no argument of a program can have
	}
	setting = strings.TrimSpace(setting) // as For takes it
	name, _ := program(setting)
	if name == "" {
		return errNoProgram
	}
	if err := opensAnything(name); err != nil {
		return err
	}
	var (
		open     byte // the quote that is open, or 0
		filled   bool // there is a {file}
		named    bool // the word has the file in it
		odd      bool // the word has something that a shell reads
		unquoted bool // there is a part in which quotes do not help
		expanded bool // the shell puts the file in for a variable
		evals    bool // a shell reads the rest once more, with a file put at its end
		word     strings.Builder
		full     strings.Builder // word, and the characters after a backslash

		any   bool     // there is a word, which can be empty
		loose bool     // the word can be nothing, as that of an empty $X
		cmd   simple   // the command that the word is of
		outer []simple // those that a ( is in
		subs  int      // how many of these are a $(
		ticks bool     // in `…`
		ran   bool     // the file is where a script belongs
		made  bool     // a $(…) has the file in it
	)
	twice := false
	bare := false // the file is put in where a shell splits it at its spaces
	quoted := 0   // where the open quote is
	end := func() {
		if any || named || full.Len() > 0 {
			ran = cmd.take(full.String(), named, loose) || ran
		}
		any, loose = false, false
		twice = twice || named && odd
		evals = evals || word.String() == "eval" || full.String() == "eval"
		named, odd = false, false
		word.Reset()
		full.Reset()
	}
	for i := 0; i < len(setting); i++ {
		c, rest := setting[i], setting[i:]
		if open == 0 && cmd == (simple{}) && full.Len() == 0 && !any && !named {
			if n := begins(rest, allowed); n > 0 {
				expanded = true
				i += n - 1
				continue
			}
		}
		if strings.HasPrefix(rest, "{file}") {
			filled, named = true, true
			i += len("{file}") - 1
			continue
		}
		if n := numeral(rest, open); n > 0 {
			word.WriteByte('0')
			full.WriteByte('0')
			i += n - 1
			continue
		}
		if n := variable(rest); n > 0 && !strings.HasPrefix(rest, "${"+lineVar) {
			bare = bare || open == 0
		}
		if n := variable(rest); n > 0 && open != '\'' {
			named, expanded = true, true
			made = made || subs > 0 || ticks
			odd = odd || modified.MatchString(rest)
			i += n - 1
			continue
		}
		if open != '\'' {
			unquoted = unquoted || c == '`' || slices.ContainsFunc([]string{"$(", "<<", "(("}, func(s string) bool { return strings.HasPrefix(rest, s) }) ||
				open == 0 && c == '#' && word.Len() == 0 && !named
		}
		switch {
		case open != 0 && open == c:
			// What is in '…' can be a script for another shell, and is held to
			// the same.
			if inner := setting[quoted+1 : i]; c == '\'' && strings.Contains(inner, fileVar) {
				made = made || subs > 0 || ticks
				var inside []*regexp.Regexp // unless a shell reads it
				if cmd.shell && cmd.script || filepath.Base(name) == "tmux" {
					inside = allowed
				}
				if err := check(inner, inside); err != nil {
					return err
				}
			}
			open = 0
		case open == 0 && (c == '\'' || c == '"'):
			open, quoted, any = c, i, true
		case open == 0 && strings.IndexByte(" \t\n;|&<>()", c) >= 0:
			sub := c == '(' && strings.HasSuffix(full.String(), "$")
			if (c == '<' || c == '>') && !any && !named && strings.Trim(full.String(), "0123456789") == "" {
				full.Reset() // as in 2>
			}
			end()
			redirects := (c == '&' || c == '|') && i > 0 && strings.IndexByte("<>", setting[i-1]) >= 0 || strings.HasPrefix(rest, "&>")
			switch {
			case c == '<' || c == '>':
				cmd.target = true
			case c == '(':
				cmd.target = false
				cmd.subst = sub
				outer, cmd = append(outer, cmd), simple{}
				if sub {
					subs++
				}
			case c == ')' && len(outer) > 0:
				cmd, outer = outer[len(outer)-1], outer[:len(outer)-1]
				if cmd.subst {
					subs--
				}
				cmd.subst = false
			case c != ' ' && c != '\t' && !redirects:
				cmd = simple{}
			}
		case c == '\\' && open != '\'':
			odd = true
			i++
			if i < len(setting) && setting[i] != '\n' {
				full.WriteByte(setting[i])
			}
		default:
			odd = odd || !plain(c)
			loose = loose || open == 0 && (c == '$' || c == '`')
			ticks = ticks != (c == '`' && open == 0)
			word.WriteByte(c)
			full.WriteByte(c)
		}
	}
	end()
	appended := !filled && !strings.Contains(setting, fileVar)
	if appended && open != 0 {
		return errOpen // the file would be put into the quote, and its own would end it
	}
	if made || !filled && (twice || bare) && makes.MatchString(anyGoesThere.ReplaceAllString(setting, "")) {
		return errMade
	}
	if twice || filled && (unquoted || evals) || evals && (appended || expanded) {
		if filepath.Base(name) == "tmux" {
			return errTwiceTmux
		}
		return errTwice
	}
	if ran || appended && cmd.script {
		return errScript
	}
	if bare {
		return errBare
	}
	if filepath.Base(name) == "tmux" && strings.Contains(setting, fileVar) && !strings.Contains(setting, " -e") {
		return errTmux
	}
	return nil
}

const (
	aFile = `(?:\$` + fileVar + `|\$\{` + fileVar + `\})`
	goes  = `cd[ \t]+(?:--[ \t]+)?"\$\(dirname[ \t]+(?:--[ \t]+)?"` + aFile + `"[ \t]*\)"[ \t]*(?:;|&&|\|\||\n)`
)

var (
	// goesThere goes to the directory of the file. That is a full path as the
	// file is, in quotes, and nothing but cd gets it.
	goesThere    = regexp.MustCompile("^" + goes)
	anyGoesThere = regexp.MustCompile(goes)
	// tells prints a text with the name of the file in it.
	tells = regexp.MustCompile("^echo[ \\t]+\"(?:[^\"$`\\\\{]|" + aFile + `|\$` + lineVar + `|\$\{` + lineVar + `\}|\{line\})*"[ \t]*(?:;|&&|\n)`)
	// ours are the variables that Command.Vars has.
	ours = regexp.MustCompile(`\$(?:` + fileVar + `|` + lineVar + `)\b|\$\{(?:` + fileVar + `|` + lineVar + `)\}`)
	// modified is the file as a zsh changes it: "$X:t" is its name alone.
	modified = regexp.MustCompile(`^\$` + fileVar + `:[A-Za-z]`)
	// makes is a $(…) or `…` with the file in it.
	makes = regexp.MustCompile("(?:\\$\\(|`)[^()`]*" + fileVar)
	// sets is the setting of a variable.
	sets = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

	shells = []string{"sh", "bash", "zsh", "dash", "ksh", "mksh", "ash", "fish", "csh", "tcsh", "nu", "pwsh"}
	// noShells have a -c that means something else: a new frame, and to show
	// where the cursor is.
	noShells = []string{"emacsclient", "nano"}
)

// begins is how much of s one of the commands is that it can begin with.
func begins(s string, commands []*regexp.Regexp) int {
	for _, c := range commands {
		if n := len(c.FindString(s)); n > 0 {
			return n
		}
	}
	return 0
}

// simple is what is known of one command in a script.
type simple struct {
	begun   bool // there is a program
	shell   bool // one of the words is a shell
	noShell bool // or, after that, a program of noShells
	script  bool // there was a -c, and what it runs is still to come
	value   bool // but before it the value of a -o
	target  bool // the next word is that of a redirection
	subst   bool // it goes on after a $(…)
}

// take has the command go on with a word, and reports whether the name of the
// file, which it has if named, is where a script belongs. That is after the -c
// of any program, as there is no list of all that run it.
func (s *simple) take(word string, named, loose bool) bool {
	if s.target {
		s.target = false
		return false
	}
	if !s.begun && sets.MatchString(word) {
		return false
	}
	s.begun = true
	switch base := filepath.Base(strings.Trim(word, "`")); {
	case slices.Contains(shells, base):
		s.shell, s.noShell = true, false
	case slices.Contains(noShells, base) && !strings.Contains(word, "="):
		s.noShell = true
	}
	switch {
	case s.noShell:
		s.script = false
	case named:
		return s.script || s.runs(strings.TrimSuffix(word, "="))
	case s.script && s.value:
		s.value = false
	case s.script && (strings.HasPrefix(word, "-") || strings.HasPrefix(word, "+")):
		s.value = strings.HasSuffix(strings.ToLower(word), "o")
	case s.script:
		s.script = loose && s.shell
	default:
		s.script = s.runs(word)
	}
	return false
}

// runs reports whether an option is a -c, by itself or with others as in -lc.
func (s *simple) runs(option string) bool {
	switch {
	case strings.HasPrefix(option, "--"):
		return option == "--command" || option == "--init-command"
	case !strings.HasPrefix(option, "-"):
		return false
	case s.shell:
		return strings.ContainsAny(option, "cC")
	}
	return len(option) <= len("-ilc") && strings.HasSuffix(option, "c")
}

// numeral is how long the use of the line is that s begins with.
func numeral(s string, open byte) int {
	for _, use := range []string{"{line}", "$" + lineVar, "${" + lineVar + "}"} {
		if strings.HasPrefix(s, use) && (use[0] == '{' || open != '\'') {
			return len(use)
		}
	}
	return 0
}

// variable is how long the use of a variable is that s begins with. With an
// operator, as in ${X:-…}, it is up to that, which no word can have in it.
func variable(s string) int {
	for _, use := range []string{"$" + fileVar, "${" + fileVar + "}", "${" + fileVar, "${" + lineVar} {
		if strings.HasPrefix(s, use) {
			return len(use)
		}
	}
	return 0
}

// plain reports whether c is nothing but itself to a shell.
func plain(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("_@%+=:,./-", c) >= 0
}

// opensAnything is an error for a program that opens a file with whatever is
// set for its kind, and so can run it.
func opensAnything(program string) error {
	switch name := filepath.Base(program); name {
	case "xdg-open", "gnome-open", "kde-open", "kde-open5", "exo-open":
		return errors.New(name + " is no editor, and can run the file: name the editor itself")
	}
	return nil
}

// namesApp reports whether the arguments of open say which application gets the
// file: -a, -b, -t for the text editor and -e for TextEdit, or -R, which only
// shows it in the Finder.
func namesApp(args string) bool {
	return slices.ContainsFunc(strings.Fields(args), func(w string) bool {
		return len(w) > 1 && w[0] == '-' && w[1] != '-' && strings.ContainsAny(w, "abteR")
	})
}
