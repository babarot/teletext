// Package formula tells how a formula in the middle of a sentence is shown:
// as text, where Unicode has the characters for it, as a picture of the height
// of a line, or as the TeX it was written in. It runs in the viewer, on
// formulas that anyone may have written, so it reads each once from the
// start to the end and leaves all that is hard to the drawing process.
package formula

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Form is how a formula is shown.
type Form int

// The forms of a formula.
const (
	// Source is the TeX as it was written: for what cannot be read in the
	// height of a line, such as a fraction, and for what is not a formula.
	Source Form = iota
	// Picture is a picture as high as a line. It may turn out that it cannot
	// be drawn; the TeX is shown then as well.
	Picture
	// Text is the text that Inline returns.
	Text
)

func (f Form) String() string { return [...]string{"Source", "Picture", "Text"}[f] }

// maxDepth is how deep the groups of a formula may be in each other.
const maxDepth = 20

// Inline tells how to show the formula src, given without its dollar signs,
// and gives the text when that is Text. The text can have any character of
// src in it, so it has to be made fit for the screen just as src.
func Inline(src string) (string, Form) {
	if !utf8.ValidString(src) {
		// Bytes that are no character by themselves could become one when what
		// is between them is left out
		return "", Source
	}
	p := parser{src: src, form: Text}
	atoms := p.list(end, 0)
	if p.form != Text {
		return "", p.form
	}
	s := strings.TrimSpace(p.join(atoms))
	if p.form != Text {
		return "", p.form
	}
	if s == "" {
		return "", Source
	}
	return s, Text
}

// class is what a symbol is, which decides on the spaces around it.
type class int

const (
	ordinary class = iota
	function       // log
	big            // a sum: its scripts go above and below
	binary
	relation
	opening
	closing
	comma
	space
)

type atom struct {
	class  class
	text   string
	sup    string // the scripts, as the characters for them
	sub    string
	hasSup bool
	hasSub bool
	number bool // it is a digit
	tight  bool // nothing was between it and the next
	root   bool // it ends with a root, which has no line above it
}

type parser struct {
	src  string
	form Form // the lowest of all the parts
}

// be lowers the form of the formula to f.
func (p *parser) be(f Form) { p.form = min(p.form, f) }

// stop gives the formula up.
func (p *parser) stop() {
	p.form = Source
	p.src = ""
}

// What ends a list.
const (
	end      = ""
	brace    = "}"
	rightCmd = `\right`
)

// skip leaves out spaces and comments, and reports whether there were any.
func (p *parser) skip() bool {
	before := len(p.src)
	for p.src != "" {
		switch p.src[0] {
		case ' ', '\t', '\n', '\r':
			p.src = p.src[1:]
			continue
		case '%':
			if _, after, ok := strings.Cut(p.src, "\n"); ok {
				p.src = after
			} else {
				p.src = ""
			}
			continue
		}
		break
	}
	return len(p.src) != before
}

// command takes the name of a command, whose backslash is next.
func (p *parser) command() string {
	s := p.src[1:]
	n := 0
	for n < len(s) && (s[n] >= 'a' && s[n] <= 'z' || s[n] >= 'A' && s[n] <= 'Z') {
		n++
	}
	if n == 0 {
		_, n = utf8.DecodeRuneInString(s)
	}
	p.src = s[n:]
	return s[:n]
}

// list reads up to what ends it, and takes that as well.
func (p *parser) list(until string, depth int) []atom {
	if depth > maxDepth {
		p.stop()
		return nil
	}
	var atoms []atom
	for {
		if p.skip() && len(atoms) > 0 {
			atoms[len(atoms)-1].tight = false
		}
		if p.form == Source {
			return nil // nothing makes it better
		}
		if p.src == "" {
			if until != end {
				p.stop()
			}
			return atoms
		}
		switch c := p.src[0]; c {
		case '}':
			p.src = p.src[1:]
			if until != brace {
				p.stop()
			}
			return atoms
		case '^', '_':
			p.src = p.src[1:]
			if len(atoms) == 0 {
				atoms = append(atoms, atom{})
			}
			p.script(&atoms[len(atoms)-1], c == '^', depth)
			continue
		case '\'':
			n := 0
			for p.src != "" && p.src[0] == '\'' {
				n++
				p.src = p.src[1:]
				p.skip()
			}
			if len(atoms) == 0 {
				atoms = append(atoms, atom{})
			}
			if n > 3 {
				p.be(Picture)
				continue
			}
			a := &atoms[len(atoms)-1]
			if a.hasSup {
				p.stop()
				return nil
			}
			if a.root || a.class == space || a.sup != "" {
				p.be(Picture)
				continue
			}
			a.sup += []string{"′", "″", "‴"}[n-1]
			continue
		case '\\':
			if strings.HasPrefix(p.src, rightCmd) && !letterAt(p.src, len(rightCmd)) {
				p.src = p.src[len(rightCmd):]
				if until != rightCmd {
					p.stop()
				}
				return atoms
			}
		}
		next := p.atom(depth)
		if len(atoms) > 0 && len(next) > 0 && atoms[len(atoms)-1].root {
			// It would look as if this were below the root as well
			switch {
			case next[0].class == space:
				next[0].root = true
			case next[0].class == closing && next[0].text != "!" && next[0].text != "?",
				next[0].class == binary, next[0].class == relation, next[0].class == comma:
			default:
				p.be(Picture)
			}
		}
		atoms = append(atoms, next...)
	}
}

func letterAt(s string, i int) bool {
	return i < len(s) && (s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z')
}

// script reads what follows ^ or _ and puts it on a.
func (p *parser) script(a *atom, up bool, depth int) {
	if up && a.hasSup || !up && a.hasSub {
		p.stop()
		return
	}
	if a.root || a.class == space {
		// It is not that of what is below the root, and a space cannot have one
		p.be(Picture)
	}
	p.skip()
	if p.src == "" || strings.IndexByte("}^_&", p.src[0]) >= 0 {
		p.stop()
		return
	}
	atoms := p.atom(depth)
	if a.class == big {
		p.be(Picture)
	}
	var b strings.Builder
	for _, x := range atoms {
		if x.sup != "" || x.sub != "" {
			p.be(Picture)
		}
		b.WriteString(x.text)
	}
	s := b.String()
	if up {
		a.hasSup = true
		if s == "∘" {
			a.sup += "°"
			return
		}
		if s == "′" {
			a.sup += s
			return
		}
	} else {
		a.hasSub = true
	}
	out, ok := raise(s, up)
	if !ok {
		p.be(Picture)
	}
	if up {
		a.sup += out
	} else {
		a.sub = out
	}
}

// The characters that there are small ones of, and these.
const (
	belowFrom = "0123456789+-=()aehijklmnoprstuvx"
	below     = "₀₁₂₃₄₅₆₇₈₉₊₋₌₍₎ₐₑₕᵢⱼₖₗₘₙₒₚᵣₛₜᵤᵥₓ"
	aboveFrom = "0123456789+-=()abcdefghijklmnoprstuvwxyzT"
	above     = "⁰¹²³⁴⁵⁶⁷⁸⁹⁺⁻⁼⁽⁾ᵃᵇᶜᵈᵉᶠᵍʰⁱʲᵏˡᵐⁿᵒᵖʳˢᵗᵘᵛʷˣʸᶻᵀ"
)

// raised is 1 for a small character above, -1 for one below and 0 for others.
func raised(r rune) int {
	switch {
	case r < utf8.RuneSelf:
		return 0
	case strings.ContainsRune(above, r):
		return 1
	case strings.ContainsRune(below, r):
		return -1
	}
	return 0
}

// raise writes s in small characters, if there are such for all of it.
func raise(s string, up bool) (string, bool) {
	from, to := belowFrom, []rune(below)
	if up {
		from, to = aboveFrom, []rune(above)
	}
	var b strings.Builder
	s = strings.TrimSpace(s)
	for i, r := range s {
		if r == ' ' {
			// Scripts are set tight, but two words stay two
			if strings.IndexByte("+-=", s[i-1]) >= 0 || strings.IndexByte("+-=", s[i+1]) >= 0 {
				continue
			}
			return "", false
		}
		if r >= utf8.RuneSelf {
			return "", false
		}
		i := strings.IndexByte(from, byte(r))
		if i < 0 {
			return "", false
		}
		b.WriteRune(to[i])
	}
	return b.String(), true
}

func one(c class, s string) []atom { return []atom{{class: c, text: s, tight: true}} }

// atom reads one symbol, command or group. A group is several.
func (p *parser) atom(depth int) []atom {
	if depth > maxDepth {
		p.stop()
		return nil
	}
	c := p.src[0]
	switch c {
	case '{':
		p.src = p.src[1:]
		return p.group(p.list(brace, depth+1))
	case '\\':
		return p.run(p.command(), depth)
	case '&', '#', '$':
		p.stop()
		return nil
	}
	r, n := utf8.DecodeRuneInString(p.src)
	s := p.src[:n]
	p.src = p.src[n:]
	switch {
	case c >= '0' && c <= '9':
		return []atom{{text: s, number: true, tight: true}}
	case strings.ContainsRune("+-*", r):
		if c == '*' {
			s = "∗"
		}
		return one(binary, s)
	case strings.ContainsRune("=<>:", r):
		return one(relation, s)
	case strings.ContainsRune("([", r):
		return one(opening, s)
	case strings.ContainsRune(")]!?", r):
		return one(closing, s)
	case strings.ContainsRune(",;", r):
		return one(comma, s)
	case r == '~' || unicode.IsSpace(r):
		return one(space, " ")
	}
	return one(ordinary, s)
}

// group is what is in braces, which counts as an ordinary symbol. What has
// several parts is kept as one text, so that a script goes to all of it.
func (p *parser) group(atoms []atom) []atom {
	if len(atoms) == 1 {
		return atoms
	}
	return []atom{{text: p.join(atoms), tight: true, root: len(atoms) > 0 && atoms[len(atoms)-1].root}}
}

// argument is the next symbol or group.
func (p *parser) argument(depth int) []atom {
	p.skip()
	if p.src == "" || strings.IndexByte("}^_", p.src[0]) >= 0 {
		p.stop()
		return nil
	}
	return p.atom(depth)
}

// words takes what is in a group of text, as it is.
func (p *parser) words(depth int) string {
	p.skip()
	if p.src == "" || p.src[0] != '{' {
		p.stop()
		return ""
	}
	i := strings.IndexAny(p.src[1:], `{}\$%`)
	if i < 0 {
		p.stop()
		return ""
	}
	i++
	if p.src[i] != '}' {
		p.be(Picture) // it has commands or groups of its own
		p.src = p.src[1:]
		p.list(brace, depth+1)
		return ""
	}
	s := p.src[1:i]
	p.src = p.src[i+1:]
	return s
}

// name takes the name of a function. Spaces do not count in it.
func (p *parser) name(depth int) string {
	s := strings.Join(strings.Fields(p.words(depth)), "")
	if strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		p.be(Picture)
	}
	return s
}

// run does what the command name says.
func (p *parser) run(name string, depth int) []atom {
	if s, ok := symbols[name]; ok {
		return one(s.class, s.text)
	}
	if functions[name] {
		return one(function, name)
	}
	if tall[name] {
		p.stop()
		return nil
	}
	switch name {
	case "":
		p.stop()
		return nil
	case "text", "textrm", "textnormal", "mbox":
		s := strings.ReplaceAll(p.words(depth), "~", " ")
		if p.form != Text || s == "" {
			return nil
		}
		// The spaces at its ends count
		words := strings.Join(strings.Fields(s), " ")
		if words == "" {
			return one(space, " ")
		}
		first, _ := utf8.DecodeRuneInString(s)
		last, _ := utf8.DecodeLastRuneInString(s)
		atoms := one(ordinary, words)
		if unicode.IsSpace(first) {
			atoms = append(one(space, " "), atoms...)
		}
		if unicode.IsSpace(last) {
			atoms = append(atoms, one(space, " ")...)
		}
		return atoms
	case "operatorname":
		return one(function, p.name(depth))
	case "mathrm":
		atoms := p.group(p.argument(depth + 1))
		atoms[0].class = ordinary
		return atoms
	case "mathbb":
		p.skip()
		from := p.src
		p.argument(depth + 1)
		// Only a letter that is there as such: \mathbb{\mathrm{R}} is an R
		s := strings.Trim(from[:max(0, len(from)-len(p.src))], "{} \t\r\n")
		if d, ok := doubled[s]; ok && p.form == Text {
			return one(ordinary, d)
		}
		p.be(Picture)
		return nil
	case "sqrt":
		p.skip()
		if strings.HasPrefix(p.src, "[") {
			p.be(Picture)
			return nil
		}
		s := p.join(p.argument(depth + 1))
		if utf8.RuneCountInString(s) != 1 && strings.Trim(s, "0123456789") != "" {
			p.be(Picture)
		}
		return []atom{{text: "√" + s, tight: true, root: true}}
	case "left":
		open := p.delimiter()
		inside := p.list(rightCmd, depth+1)
		if p.form == Source {
			return nil
		}
		shut := p.delimiter()
		var atoms []atom
		if open != "" {
			atoms = one(opening, open)
		}
		atoms = append(atoms, inside...)
		if shut != "" {
			atoms = append(atoms, one(closing, shut)...)
		}
		return atoms
	}
	// The drawing process knows many more, and whether this is one of them
	p.be(Picture)
	return nil
}

// delimiter reads what follows \left or \right.
func (p *parser) delimiter() string {
	p.skip()
	if p.src == "" {
		p.stop()
		return ""
	}
	if p.src[0] == '\\' {
		s, ok := symbols[p.command()]
		if !ok {
			p.be(Picture)
		}
		return s.text
	}
	_, n := utf8.DecodeRuneInString(p.src)
	s := p.src[:n]
	p.src = p.src[n:]
	switch s {
	case ".":
		return ""
	case "<":
		return "⟨"
	case ">":
		return "⟩"
	case "(", ")", "[", "]", "|", "/":
		return s
	}
	p.stop()
	return ""
}

// join writes atoms one after the other, with the spaces that TeX has between
// them, as far as they can be told in text.
func (p *parser) join(atoms []atom) string {
	var b strings.Builder
	last := opening // at the start, a minus is a sign
	spaced := true  // whether there is a space already, or none is wanted
	small := 0      // whether the last character is a small one: up 1, down -1
	write := func(s string) {
		if strings.HasSuffix(b.String(), " ") {
			s = strings.TrimPrefix(s, " ")
		}
		if s == "" {
			return
		}
		first, _ := utf8.DecodeRuneInString(s)
		if small != 0 && raised(first) == small {
			p.be(Picture) // the scripts of two would look like that of one
		}
		b.WriteString(s)
		end, _ := utf8.DecodeLastRuneInString(s)
		small = raised(end)
	}
	gap := func() {
		if !spaced {
			write(" ")
			spaced = true
		}
	}
	for i, a := range atoms {
		c := a.class
		if c == binary {
			// One with nothing on one of its sides is a sign
			switch last {
			case ordinary, closing:
			default:
				c = ordinary
			}
			if i+1 == len(atoms) {
				c = ordinary
			}
		}
		switch {
		case c == space:
			if b.Len() == 0 {
				spaced = false // in a group, it counts at the start as well
			}
			gap()
			continue
		case c == binary, c == relation:
			gap()
		case c == function && (last == ordinary || last == closing || last == function || last == big),
			(last == function || last == big) && (c == ordinary || c == big || c == function):
			gap()
		}
		write(a.text)
		write(a.sub)
		write(a.sup)
		spaced = a.text == "" && spaced || strings.HasSuffix(a.text, " ") && a.sub == "" && a.sup == ""
		switch c {
		case binary, relation:
			gap()
		case comma:
			// 1,000 is one number
			number := i > 0 && atoms[i-1].number && a.tight && i+1 < len(atoms) && atoms[i+1].number
			if i+1 < len(atoms) && !number {
				gap()
			}
		case opening:
			spaced = true
		}
		last = c
	}
	return b.String()
}
