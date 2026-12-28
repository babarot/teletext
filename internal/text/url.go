package text

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// maxURL is how long an address can be, in bytes. Longer ones are cut by some
// terminals, and would lead elsewhere.
const maxURL = 2083

// URL is the address of a page or a mailbox that can go into an escape sequence:
// ASCII that can be seen. The zero value is none.
type URL struct{ u string }

func (u URL) String() string { return u.u }

// NewURL is the address s as a URL. It is false for one of another kind, that is
// too long, or whose host has other letters than those of ASCII: a terminal
// may show it in a way that passes for another.
func NewURL(s string) (URL, bool) {
	s, ok := Address(s)
	if !ok || len(s) > maxURL || strings.ContainsFunc(s, func(r rune) bool { return r >= utf8.RuneSelf }) {
		return URL{}, false
	}
	return URL{s}, true
}

// Address is what to give to a browser for the address s that a document has. It
// is false for all that is not http, https or mailto. What it gives begins with
// one of these, and has no spaces or characters that cannot be seen.
func Address(s string) (string, bool) {
	u, err := url.Parse(s)
	if err != nil || !utf8.ValidString(s) {
		return "", false
	}
	switch u.Scheme {
	case "http", "https":
		if u.Hostname() == "" || strings.ContainsFunc(u.Host, isInvisible) || strings.ContainsAny(u.Host, " \"<>\\^`{|}") {
			return "", false
		}
	case "mailto":
		if u.Opaque == "" {
			return "", false
		}
	default:
		return "", false
	}
	rest := s[len(u.Scheme):] // which is in small letters now
	at := strings.Index(rest, u.Host)
	host := at + len(u.Host)
	var b strings.Builder
	b.WriteString(u.Scheme)
	for i := range len(rest) {
		c := rest[i]
		if u.Host != "" && i >= at && i < host || c > ' ' && c < 0x7f && !strings.ContainsRune("\"<>\\^`{|}", rune(c)) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte("0123456789ABCDEF"[c>>4])
		b.WriteByte("0123456789ABCDEF"[c&15])
	}
	return b.String(), true
}
