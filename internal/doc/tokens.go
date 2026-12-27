package doc

import (
	"html"
	"iter"
	"strings"
)

// commentName is the name of the token of a comment and of the like, which are
// not drawn: <!doctype>, <?xml?>.
const commentName = "!"

// token is a tag of HTML, or the text between two when it has no name.
type token struct {
	name       string // in lower case
	closes     bool
	raw        string
	start, end int // its bytes
}

// tokens goes through HTML. What only looks like a tag is text.
func tokens(s string) iter.Seq[token] {
	return func(yield func(token) bool) {
		at := 0 // where the text before the next tag starts
		flush := func(to int) bool {
			return at >= to || yield(token{raw: s[at:to], start: at, end: to})
		}
		for i := 0; i < len(s); {
			n := strings.IndexByte(s[i:], '<')
			if n < 0 {
				break
			}
			i += n
			if n := commentLen(s[i:]); n > 0 {
				if !flush(i) || !yield(token{name: commentName, raw: s[i : i+n], start: i, end: i + n}) {
					return
				}
				i += n
				at = i
				continue
			}
			t, ok := scanTag(s, i)
			if !ok {
				i++
				continue
			}
			if !flush(i) || !yield(t) {
				return
			}
			i, at = t.end, t.end
		}
		flush(len(s))
	}
}

// commentLen is how long the comment is that s starts with, or what a browser
// takes for one, and 0 when there is none. Only a real comment can have a ">"
// in it. One that is never closed takes the rest.
func commentLen(s string) int {
	if !strings.HasPrefix(s, "<!--") {
		if strings.HasPrefix(s, "<!") || strings.HasPrefix(s, "<?") {
			if n := strings.IndexByte(s, '>'); n >= 0 {
				return n + 1
			}
			return len(s)
		}
		return 0
	}
	for i := 2; ; {
		n := strings.Index(s[i:], "--")
		if n < 0 {
			return len(s)
		}
		i += n
		switch rest := s[i+2:]; {
		case strings.HasPrefix(rest, ">"):
			return i + 3
		case strings.HasPrefix(rest, "!>") && i >= 4:
			return i + 4
		}
		i++
	}
}

// scanTag reads the tag at a "<". It looks no further than the next "<"
// outside of quotes. When there is no tag, its end is how far it looked.
func scanTag(s string, start int) (token, bool) {
	t := token{start: start}
	i := start + 1
	if i < len(s) && s[i] == '/' {
		t.closes = true
		i++
	}
	name := i
	for i < len(s) && (isLetter(s[i]) || i > name && (s[i] >= '0' && s[i] <= '9' || s[i] == '-')) {
		i++
	}
	if i == name {
		t.end = i
		return t, false
	}
	t.name = strings.ToLower(s[name:i])
	value := false // after a "="
	for ; i < len(s); i++ {
		switch c := s[i]; c {
		case '>':
			t.end = i + 1
			t.raw = s[start:t.end]
			return t, true
		case '<':
			t.end = i
			return t, false
		case '"', '\'':
			if value {
				n := strings.IndexByte(s[i+1:], c)
				if n < 0 {
					t.end = len(s)
					return t, false
				}
				i += n + 1
			}
			value = false
		case '=':
			value = true
		case ' ', '\t', '\n':
		default:
			value = false
		}
	}
	t.end = len(s)
	return t, false
}

func isLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// attribute is one of a tag, and its bytes in the tag.
type attribute struct {
	name, value string // the value as it is written
	start, end  int
}

func (t token) attrs() iter.Seq[attribute] {
	return func(yield func(attribute) bool) {
		s := strings.TrimSuffix(strings.TrimSuffix(t.raw, ">"), "/")
		skip := func(i int, set string) int {
			for i < len(s) && strings.IndexByte(set, s[i]) >= 0 {
				i++
			}
			return i
		}
		until := func(i int, set string) int {
			if n := strings.IndexAny(s[i:], set); n >= 0 {
				return i + n
			}
			return len(s)
		}
		// The name of the tag ends before anything that is not of a name.
		i := strings.Index(s, "/") + 1
		if !t.closes {
			i = 1
		}
		for i += len(t.name); ; {
			i = skip(i, " \t\n/")
			if i >= len(s) {
				return
			}
			a := attribute{start: i}
			i = until(i+1, " \t\n=/") // a "=" at the start is of the name
			a.name, a.end = s[a.start:i], i
			if at := skip(i, " \t\n"); at < len(s) && s[at] == '=' {
				i = skip(at+1, " \t\n")
				from := i
				switch {
				case i < len(s) && (s[i] == '"' || s[i] == '\''):
					quote := s[i : i+1]
					from++
					i = until(from, quote)
					a.value = s[from:i]
					i = min(i+1, len(s))
				default:
					i = until(i, " \t\n")
					a.value = s[from:i]
				}
				a.end = i
			}
			if !yield(a) {
				return
			}
		}
	}
}

// attr is the value of an attribute, and empty when there is none.
func (t token) attr(name string) string {
	for a := range t.attrs() {
		if strings.EqualFold(a.name, name) {
			return html.UnescapeString(a.value)
		}
	}
	return ""
}

// The tags that put what is in them on a line of its own.
const blockTags = " address article aside blockquote body center dd details div dl dt fieldset figcaption figure footer form " +
	"header hr html li main nav ol p section summary table tbody td tfoot th thead tr ul "
