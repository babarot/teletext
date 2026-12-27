package doc

import (
	"bytes"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	mdtext "github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

// run is a part of a text that stands in the source as it reads: n bytes from
// at in the text are those from src on. When n is 0 it does not read as it is
// written, and src is where that starts. What follows the n bytes was added,
// and counts to their end.
type run struct{ at, src, n int32 }

// buffer is a text that is being put together, and where it comes from.
type buffer struct {
	b    []byte
	runs []run
}

// exact adds what is at src in the source.
func (t *buffer) exact(s string, src int) {
	if s == "" {
		return
	}
	if n := len(t.runs); n > 0 {
		r := &t.runs[n-1]
		if int(r.at+r.n) == len(t.b) && int(r.src+r.n) == src {
			r.n += int32(len(s))
			t.b = append(t.b, s...)
			return
		}
	}
	t.mark(src)
	t.runs[len(t.runs)-1].n = int32(len(s))
	t.b = append(t.b, s...)
}

// other adds what is written in another way at src.
func (t *buffer) other(s string, src int) {
	if s != "" {
		t.mark(src)
		t.b = append(t.b, s...)
	}
}

// mark makes what is added next count to src.
func (t *buffer) mark(src int) {
	r := run{int32(len(t.b)), int32(src), 0}
	if n := len(t.runs); n > 0 && t.runs[n-1].at == r.at {
		t.runs[n-1] = r
		return
	}
	t.runs = append(t.runs, r)
}

// extra adds what is not in the source.
func (t *buffer) extra(s string) { t.b = append(t.b, s...) }

// cut takes away what is after the first n bytes.
func (t *buffer) cut(n int) {
	if n >= len(t.b) {
		return
	}
	t.b = t.b[:n]
	for i := len(t.runs) - 1; i >= 0 && int(t.runs[i].at) > n; i-- {
		t.runs = t.runs[:i]
	}
	if i := len(t.runs) - 1; i >= 0 {
		t.runs[i].n = min(t.runs[i].n, int32(n)-t.runs[i].at)
	}
}

// places tells where in the source the bytes of a string are that was put
// together from several parts of it.
type places []place

// place is n bytes from at on that are those from src on. Those after them are
// not in the source.
type place struct{ at, src, n int }

func (p places) of(at int) int {
	i := sort.Search(len(p), func(i int) bool { return p[i].at > at }) - 1
	if i < 0 {
		if len(p) == 0 {
			return 0
		}
		return p[0].src
	}
	return p[i].src + min(at-p[i].at, p[i].n)
}

// end is where what ends before byte at does.
func (p places) end(at int) int {
	if at <= 0 {
		return p.of(0)
	}
	if last, next := p.of(at-1), p.of(at); next != last+1 && next != last {
		return last + 1 // a new line starts here
	}
	return p.of(at)
}

// run is where byte at is in the source, and how many bytes from there on are
// as in the source. When there are none, more is how many are not.
func (p places) run(at int) (src, n, more int) {
	i := max(sort.Search(len(p), func(i int) bool { return p[i].at > at })-1, 0)
	if i >= len(p) {
		return 0, 0, 0
	}
	in := at - p[i].at
	if in < p[i].n {
		return p[i].src + in, p[i].n - in, 0
	}
	if i+1 < len(p) {
		more = p[i+1].at - at
	}
	return p[i].src + p[i].n, 0, more
}

// view is a text the parser reads: a part of the source, or what an HTML block
// has of it in lines that are apart.
type view struct {
	s  string
	at places
}

// from is the part of a view from byte i to byte j.
func (v view) from(i, j int) view {
	out := view{s: v.s[i:j]}
	k := max(sort.Search(len(v.at), func(k int) bool { return v.at[k].at > i })-1, 0)
	for ; k < len(v.at) && v.at[k].at < j; k++ {
		p := v.at[k]
		skip := max(i-p.at, 0)
		out.at = append(out.at, place{p.at + skip - i, p.src + min(skip, p.n), max(min(p.n, j-p.at)-skip, 0)})
	}
	return out
}

func (v view) of(at int) int { return v.at.of(at) }

// lines is the view of some lines in v.
func (v view) lines(segs []mdtext.Segment) view {
	var out view
	var b strings.Builder
	for _, s := range segs {
		if s.Padding > 0 {
			out.at = append(out.at, place{b.Len(), v.of(s.Start), 0})
		}
		out.at = append(out.at, place{b.Len() + s.Padding, v.of(s.Start), s.Stop - s.Start})
		b.WriteString(s.Str(util.StringToReadOnlyBytes(v.s)))
	}
	out.s = b.String()
	return out
}

var decoder = mdtext.NewDecoder()

// decoded goes through text as Markdown and HTML have it. Each part reads as
// is says, and stands at at; same tells that it is written so. Backslashes
// count only with escapes.
func decoded(s string, escapes bool, emit func(is string, at int, same bool)) {
	from := 0
	flush := func(to int) {
		if from < to {
			emit(s[from:to], from, true)
		}
	}
	for i := 0; i < len(s); {
		n := strings.IndexAny(s[i:], `&\`)
		if n < 0 {
			break
		}
		i += n
		if s[i] == '\\' {
			if escapes && i+1 < len(s) && util.IsPunct(s[i+1]) {
				flush(i)
				from = i + 1
				i++
			}
			i++
			continue
		}
		const longest = 40 // of the names of characters
		end := strings.IndexByte(s[i:min(len(s), i+longest)], ';')
		if end < 0 {
			i++
			continue
		}
		raw := []byte(s[i : i+end+1])
		if is := decoder.Decode(raw); bytes.IndexByte(raw[1:], '&') < 0 && !bytes.Equal(is, raw) &&
			(string(is) == ";" || !bytes.HasSuffix(is, []byte(";"))) {
			flush(i)
			emit(string(is), i, false)
			i += end + 1
			from = i
			continue
		}
		i++
	}
	flush(len(s))
}

// isSpace is what Markdown takes for a space in a line.
func isSpace(c byte) bool { return c == ' ' || c >= '\t' && c <= '\r' }

// joins reports whether two lines go on without a space between them, as they
// do in the scripts that write none.
func joins(before, after rune) bool { return unspaced(before) && unspaced(after) }

// unspaced reports whether r is of a script written without spaces.
func unspaced(r rune) bool {
	return r >= 0x2e80 && (unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) ||
		r >= 0x3000 && r <= 0x303f || r == 'ー' || r >= 0xff01 && r <= 0xff60)
}

func lastRune(b []byte) rune {
	r, _ := utf8.DecodeLastRune(b)
	return r
}
