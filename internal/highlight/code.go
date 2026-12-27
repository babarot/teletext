package highlight

import (
	"context"
	"strings"
)

// maxLang is the longest name of a language looked up. What is longer is no
// name.
const maxLang = 64

// Code is what is known of a piece of code in a text. The zero value is code
// in no known language.
type Code struct {
	Lines Lines
	// Marks say of each line what it is in a diff. There are none when the
	// code is not one.
	Marks []Mark
}

// Mark is what a line is in a diff.
type Mark uint8

const (
	Same Mark = iota
	Added
	Removed
	Head // what is about the diff itself: names of files, places
)

// Code is Lines for a piece of code that is not a file, as one in a text. info
// is what the text says of it: a name of its language such as "go" or
// "Python", or the ending its files have, and maybe more after that. Code in
// no known language has no spans, and that is no error.
//
// After "diff" a second name is the language of what changed: "diff go". The
// spans are then those of that language, placed after the first character of
// each line.
func (h *Highlighter) Code(ctx context.Context, info, src string) (Code, error) {
	lang, more := language(info)
	if lang == "" {
		return Code{}, nil
	}
	if len(src) > maxBytes {
		return Code{}, ErrTooLarge
	}
	switch strings.ToLower(lang) {
	case "diff", "patch", "udiff":
		return h.diff(ctx, more, src)
	}
	lines, err := h.read(ctx, called(lang), src)
	return Code{Lines: lines}, err
}

// language is the name that info starts with, and what follows it. The name
// ends at a comma too, as in "rust,ignore", and is a class in "{.go}".
func language(info string) (lang, more string) {
	info = strings.TrimLeft(strings.TrimSpace(info), "{.")
	i := strings.IndexAny(info, " \t,}")
	if i < 0 {
		i = len(info)
	}
	if i > maxLang {
		return "", ""
	}
	return info[:i], strings.TrimLeft(info[i:], " \t,}")
}

// diff marks the lines of a diff, and finds the syntax of what changed when
// info names its language. The version before and the one after are read each
// by itself: together they are no program, and what one of them leaves open
// would run on into the other.
func (h *Highlighter) diff(ctx context.Context, info, src string) (Code, error) {
	all := strings.Split(src, "\n")
	c := Code{Marks: marks(all)}
	lang, _ := language(info)
	lexer := called(lang)
	if lexer == nil {
		return c, nil
	}
	c.Lines = make(Lines, len(all))
	for _, version := range []Mark{Removed, Added} {
		var b strings.Builder
		var from []int // the line in src of each line of the version
		for i, line := range all {
			if m := c.Marks[i]; m == Same || m == version {
				b.WriteString(line[min(1, len(line)):])
				b.WriteByte('\n')
				from = append(from, i)
			}
		}
		lines, err := h.read(ctx, lexer, b.String())
		// A line that did not change is in both. The version after is read
		// last, and has the word on it.
		for i, at := range from {
			if i >= len(lines) {
				break // the lexer stopped before it
			}
			spans := lines[i]
			for j := range spans {
				spans[j].Start++
				spans[j].End++
			}
			c.Lines[at] = spans
		}
		if err != nil {
			return c, err
		}
	}
	return c, nil
}

// marks tells the lines of a diff apart.
func marks(lines []string) []Mark {
	out := make([]Mark, len(lines))
	top := false // between "diff --git" and the changes
	for i, line := range lines {
		next := ""
		if i+1 < len(lines) {
			next = lines[i+1]
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			top = true
			out[i] = Head
		case strings.HasPrefix(line, "@@"):
			top = false
			out[i] = Head
		case strings.HasPrefix(line, "--- ") && strings.HasPrefix(next, "+++ "),
			strings.HasPrefix(line, "+++ ") && i > 0 && out[i-1] == Head && strings.HasPrefix(lines[i-1], "--- "),
			strings.HasPrefix(line, `\ `), top:
			out[i] = Head
		case strings.HasPrefix(line, "+"):
			out[i] = Added
		case strings.HasPrefix(line, "-"):
			out[i] = Removed
		}
	}
	return out
}
