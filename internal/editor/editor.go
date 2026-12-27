// Package editor makes the command that opens a file at a line in the editor of
// the user.
//
// The editor is a command for sh, as $EDITOR is everywhere, and comes from the
// user alone. The name of the file can be anything: it goes in quoted, as a full path,
// so that neither the shell nor the editor takes it for something else.
package editor

import (
	"cmp"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ErrNone is the error of For when nothing names an editor.
var ErrNone = errors.New("no editor: set open.editor in config.toml, or $EDITOR")

var errNoProgram = errors.New("the editor names no program")

// Sources are what can name the editor. The first that is not empty does.
type Sources struct {
	// Setting is a command that can have {file} and {line} in it, as Check allows
	// them, or $TELETEXT_FILE and $TELETEXT_LINE.
	Setting string
	// Visual and Editor are commands to put the file after.
	Visual, Editor string
}

// Command is a command that opens a file.
type Command struct {
	Script string // for sh, which is to be run with Args
	// Program is the first word of it, to see whether it is there.
	Program string
	// Window tells that the editor has a window of its own and does not need the
	// terminal.
	Window bool
	// Vars are for the environment of it: the file and the line, for a script
	// that is parsed by another shell once more.
	Vars [2]string
}

const (
	fileVar = "TELETEXT_FILE"
	lineVar = "TELETEXT_LINE"
)

// For is the command that opens file, which is a full path, at line.
func For(s Sources, file string, line int) (Command, error) {
	if !filepath.IsAbs(file) {
		return Command{}, errors.New("not a full path: " + strconv.Quote(file))
	}
	line = max(line, 1)
	setting := strings.TrimSpace(s.Setting)
	command := cmp.Or(setting, strings.TrimSpace(s.Visual), strings.TrimSpace(s.Editor))
	if command == "" {
		return Command{}, ErrNone
	}
	name, end := program(command)
	if name == "" {
		return Command{}, errNoProgram
	}
	if setting != "" {
		if err := Check(setting); err != nil {
			return Command{}, err
		}
	}
	if err := opensAnything(name); err != nil {
		return Command{}, err
	}
	c := Command{Program: name, Vars: [2]string{fileVar + "=" + file, lineVar + "=" + strconv.Itoa(line)}}
	if filepath.Base(name) == "open" && !namesApp(command[end:]) {
		// By itself it runs a file that is a program.
		command = command[:end] + " -t" + command[end:]
	}
	e := known(c.Program)
	c.Window = e.window || waits(command)
	if setting != "" && (strings.Contains(setting, "{file}") || strings.Contains(setting, "{line}") || strings.Contains(setting, fileVar)) {
		c.Script = fill(command, file, line)
		return c, nil
	}
	c.Script = command + " " + e.args(file, line)
	return c, nil
}

// Args are the arguments for sh to run the script with. A shell that waits for
// the editor would come between the two: it ends by the ctrl+c that was for
// the editor, once that has ended, and alone by a signal to it. So the editor
// takes the place of the shell, which only some do by themselves. A script
// that is not surely one program, with variables before it, stays as it is.
func (c Command) Args() []string {
	name, end := program(c.Script)
	start := end - len(name)
	if q := c.Script[max(end-1, 0):end]; (q == `"` || q == "'") && !strings.Contains(name, q) {
		start -= 2
	}
	words := strings.Fields(name) // a tab does not end the name
	if start < 0 || len(words) == 0 || !variables.MatchString(c.Script[:start]) || !single(c.Script[:start]) || !single(c.Script) || slices.Contains(ofShell, words[0]) {
		return []string{"-c", c.Script}
	}
	return []string{"-c", c.Script[:start] + "exec " + c.Script[start:]}
}

// variables are the settings of variables before a program, without the braces,
// backslashes and spaces that would take more than this to read.
var variables = regexp.MustCompile(`^[ \t]*([A-Za-z_][A-Za-z0-9_]*=[^ \t{}\\]*[ \t]+)*$`)

// ofShell are words that only a shell knows, and exec does not.
var ofShell = []string{"!", ".", "builtin", "command", "eval", "exec"}

// single reports whether a script is one command, as far as can be told without
// parsing it: it has nothing outside of quotes that could end one.
func single(script string) bool {
	if strings.Contains(script, "\n") { // after a backslash it joins two lines
		return false
	}
	var open byte // the quote that is open, or 0
	for i := 0; i < len(script); i++ {
		switch c := script[i]; {
		case c == '\\' && open != '\'':
			i++
		case open != 0:
			if c == open {
				open = 0
			}
		case c == '\'' || c == '"':
			open = c
		case strings.IndexByte(";|&<>()`#", c) >= 0:
			return false
		}
	}
	return open == 0
}

// fill puts the file and the line into a command. Inside of quotes the file is
// quoted for those: a quoted word there would end them, and the shell would run
// a $(…) in the name.
func fill(command, file string, line int) string {
	var b strings.Builder
	var open byte // the quote that is open, or 0
	named := strings.Contains(command, fileVar)
	for i := 0; i < len(command); i++ {
		c, rest := command[i], command[i:]
		switch {
		case strings.HasPrefix(rest, "{file}"):
			b.WriteString(quote(open, file))
			named = true
			i += len("{file}") - 1
		case strings.HasPrefix(rest, "{line}"):
			b.WriteString(strconv.Itoa(line))
			i += len("{line}") - 1
		case c == '\\' && open != '\'' && i+1 < len(command):
			b.WriteString(command[i : i+2])
			i++
		default:
			b.WriteByte(c)
			switch {
			case open == 0 && (c == '\'' || c == '"'):
				open = c
			case open == c:
				open = 0
			}
		}
	}
	if !named {
		b.WriteString(" " + quote(0, file))
	}
	return b.String()
}

// quote is s for sh, inside of the quote that is open.
func quote(open byte, s string) string {
	switch open {
	case '\'':
		return strings.ReplaceAll(s, "'", `'\''`)
	case '"':
		return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(s)
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// kind is how an editor is told of the line.
type kind uint8

const (
	none   kind = iota // file
	plus               // +42 file
	suffix             // file:42
	goTo               // -g file:42
	flag               // --line 42 file
)

type dialect struct {
	kind   kind
	window bool
}

func (d dialect) args(file string, line int) string {
	n := strconv.Itoa(line)
	switch d.kind {
	case suffix:
		return quote(0, file+":"+n)
	case goTo:
		return "-g " + quote(0, file+":"+n)
	case flag:
		return "--line " + n + " " + quote(0, file)
	case plus:
		return "+" + n + " " + quote(0, file)
	}
	return quote(0, file)
}

// known is how the editor of that name works. One that is not known is taken
// to be of the terminal, and is not told of the line: it could open a second
// file called +42.
func known(program string) dialect {
	switch filepath.Base(program) {
	case "vi", "vim", "nvim", "view", "vis", "elvis", "nvi", "nano", "pico", "micro", "emacs", "emacsclient", "kak", "joe", "mg", "ne":
		return dialect{plus, false}
	case "hx", "helix", "fresh":
		return dialect{suffix, false}
	case "mvim", "gvim", "bbedit", "gedit":
		return dialect{plus, true}
	case "code", "code-insiders", "codium", "vscodium", "cursor", "windsurf", "positron":
		return dialect{goTo, true}
	case "subl", "sublime_text", "zed", "zeditor", "zedit":
		return dialect{suffix, true}
	case "mate", "kate", "xed", "idea", "pycharm", "webstorm", "goland", "clion", "phpstorm", "rubymine", "rider",
		"datagrip", "rustrover", "fleet":
		return dialect{flag, true}
	case "open":
		return dialect{none, true}
	}
	return dialect{none, false}
}

// waits reports whether a command has the flag by which an editor with a window
// keeps the program that called it waiting.
func waits(command string) bool {
	words := strings.Fields(command)
	return slices.Contains(words, "--wait") || slices.Contains(words, "--block")
}

// program is the program that a command runs, without quotes around it, and
// where its name ends: the first word that sets no variable.
func program(command string) (string, int) {
	for rest := command; ; {
		rest = strings.TrimLeft(rest, " \t")
		at := len(command) - len(rest)
		if q := rest[:min(len(rest), 1)]; q == `"` || q == "'" {
			word, _, _ := strings.Cut(rest[1:], q)
			return word, min(at+len(word)+2, len(command))
		}
		word, after, more := strings.Cut(rest, " ")
		name, _, sets := strings.Cut(word, "=")
		if !sets || !more || strings.ContainsAny(name, "/'\"") || name == "" {
			return word, at + len(word)
		}
		rest = after
	}
}
