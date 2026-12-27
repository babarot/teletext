package editor

import (
	"errors"
	"path/filepath"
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
	errTmux      = errors.New("a pane of tmux does not get the environment by itself: use " + tmuxWords)
)

// Check is the mistake in a setting, if any: mostly a place where a shell would
// read the name of a file as code, in the ways it knows. The line is a number, and
// can stand anywhere.
//
// Quoting the name is right for one shell only. A word with other things in it,
// as in sh -c "vi {file}", can be a script for the next one, so the word of a
// placeholder has nothing in it that means something to a shell.
func Check(setting string) error {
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
	)
	twice := false
	bare := false // the file is put in where a shell splits it at its spaces
	quoted := 0   // where the open quote is
	end := func() {
		twice = twice || named && odd
		evals = evals || word.String() == "eval"
		named, odd = false, false
		word.Reset()
	}
	for i := 0; i < len(setting); i++ {
		c, rest := setting[i], setting[i:]
		if strings.HasPrefix(rest, "{file}") {
			filled, named = true, true
			i += len("{file}") - 1
			continue
		}
		if n := numeral(rest, open); n > 0 {
			word.WriteByte('0')
			i += n - 1
			continue
		}
		if n := variable(rest); n > 0 && !strings.HasPrefix(rest, "${"+lineVar) {
			bare = bare || open == 0
		}
		if n := variable(rest); n > 0 && open != '\'' {
			named, expanded = true, true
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
				if err := Check(inner); err != nil {
					return err
				}
			}
			open = 0
		case open == 0 && (c == '\'' || c == '"'):
			open, quoted = c, i
		case open == 0 && strings.IndexByte(" \t\n;|&<>()", c) >= 0:
			end()
		case c == '\\' && open != '\'':
			odd = true
			i++
		default:
			odd = odd || !plain(c)
			word.WriteByte(c)
		}
	}
	end()
	appended := !filled && !strings.Contains(setting, fileVar)
	if twice || filled && (unquoted || evals) || evals && (appended || expanded) {
		if filepath.Base(name) == "tmux" {
			return errTwiceTmux
		}
		return errTwice
	}
	if bare {
		return errBare
	}
	if filepath.Base(name) == "tmux" && strings.Contains(setting, fileVar) && !strings.Contains(setting, " -e") {
		return errTmux
	}
	return nil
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
