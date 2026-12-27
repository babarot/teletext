package field

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/tui/draw"
)

const (
	family = "👨\u200d👩\u200d👧\u200d👦"
	accent = "e\u0301"
	flag   = "🇯🇵"
)

// marked is the text with "|" where the cursor is.
func marked(f *Field) string {
	at := f.stops[f.cursor].at
	return f.text[:at] + "|" + f.text[at:]
}

// from is a field with the text of s, and the cursor at the "|" in it.
func from(t testing.TB, s string, width int) *Field {
	t.Helper()
	before, after, ok := strings.Cut(s, "|")
	if !ok {
		t.Fatalf("%q has no cursor", s)
	}
	f := New(1000)
	f.Set(draw.Pen{}, width)
	f.Insert(before + after)
	f.goTo(f.stopAt(len(before)))
	return f
}

// TestKeys presses keys one after another.
func TestKeys(t *testing.T) {
	for _, tt := range []struct{ name, start, keys, want string }{
		{"by character", "ab|c", "left left left", "|abc"},
		{"and on", "a|b", "right right ctrl+b", "a|b"},
		{"over an emoji of several parts", "a" + family + "|b", "left", "a|" + family + "b"},
		{"over an accent", accent + "|", "left", "|" + accent},
		{"over a flag", "|" + flag + flag, "right", flag + "|" + flag},
		{"over a wide character", "|日本", "right", "日|本"},
		{"by word", "one two, three|", "alt+left alt+b", "one |two, three"},
		{"by word, on", "|one, two three", "alt+right ctrl+right", "one, two| three"},
		{"by word where there are no spaces", "カートの中身を確認|", "alt+left alt+left alt+left", "カートの|中身を確認"},
		{"to the start", "ab|c", "ctrl+a", "|abc"},
		{"to the end", "a|bc", "end end", "abc|"},
		{"delete back", "日本|語", "backspace", "日|語"},
		{"delete an emoji", family + "|", "backspace", "|"},
		{"delete a letter with its accent", "x" + accent + "|y", "backspace", "x|y"},
		{"delete on", "a|bc", "delete ctrl+d ctrl+d", "a|"},
		{"delete at the start", "|a", "backspace", "|a"},
		{"cut a word", "one two  |three", "ctrl+w", "one |three"},
		{"cut a word on", "one| two three", "alt+d", "one| three"},
		{"cut to the start", "bc|d", "ctrl+u", "|d"},
		{"cut to the end", "a|bc", "ctrl+k", "a|"},
		{"put it back", "one two|", "ctrl+w ctrl+y ctrl+y", "one twotwo|"},
		{"put back all that was cut in a row", "one two three|", "ctrl+w ctrl+w ctrl+y", "one two three|"},
		{"also when cut on", "|one two three", "alt+d alt+d end ctrl+y", " threeone two|"},
		{"only what was cut in a row", "one two|", "ctrl+w left ctrl+w ctrl+y", "one| "},
		{"what is deleted is not cut", "one two|", "ctrl+w backspace ctrl+y", "onetwo|"},
	} {
		f := from(t, tt.start, 40)
		for k := range strings.FieldsSeq(tt.keys) {
			if !f.Key(k) {
				t.Errorf("%s: %s does nothing", tt.name, k)
			}
		}
		if got := marked(f); got != tt.want {
			t.Errorf("%s: %q with %s is %q, want %q", tt.name, tt.start, tt.keys, got, tt.want)
		}
	}
	f := New(9)
	for _, k := range []string{"enter", "esc", "tab", "shift+tab", "ctrl+c", "a", "f1", "up", "down", "ctrl+n", "ctrl+p", "ctrl+o", "ctrl+x", "pgup"} {
		if f.Key(k) {
			t.Errorf("the field takes %s", k)
		}
	}
	seen := map[string]bool{}
	for _, k := range keys() {
		for _, name := range k.keys {
			if seen[name] {
				t.Errorf("%s is for two things", name)
			}
			seen[name] = true
		}
	}
}

// TestInsert has nothing in the text that a terminal takes for more than text.
func TestInsert(t *testing.T) {
	for _, tt := range []struct{ paste, want string }{
		{"a\r\nb\rc\n", "a b c "},
		{"\x1b[31mred\x1b[0m\x00\a", "[31mred[0m"},
		{"\u009b31mred", "31mred"},
		{"a\tb", "a b"},
		{"user\u202egnp.exe\u2066", "usergnp.exe"},
		{"a\u2028b\u2029c\u0085d", "a b c d"},
		{"\xff\xe3\x81a", "\ufffd\ufffd\ufffda"},
		{family + accent, family + accent},
		{" ", " "},
	} {
		f := New(1000)
		if f.Insert(tt.paste); f.Text() != tt.want {
			t.Errorf("%q is %q, want %q", tt.paste, f.Text(), tt.want)
		}
	}
}

// TestInsertJoins has the cursor after what was typed where that joins with
// what is there.
func TestInsertJoins(t *testing.T) {
	for _, tt := range []struct{ start, typed, want string }{
		{"e|x", "\u0301", accent + "|x"},
		{"👨|👩", "\u200d", "👨\u200d👩|"},
		{"🇯|", "🇵", flag + "|"},
		{"|\u0301", "e", accent + "|"},
	} {
		f := from(t, tt.start, 20)
		f.Insert(tt.typed)
		if got := marked(f); got != tt.want {
			t.Errorf("%q in %q is %q, want %q", tt.typed, tt.start, got, tt.want)
		}
	}
}

func TestLimit(t *testing.T) {
	f := New(10)
	f.Insert("12345678")
	f.Insert("90ab")
	f.Insert("x")
	if f.Text() != "1234567890" {
		t.Errorf("the text is %q", f.Text())
	}
	// No half of a character goes in
	f = New(10)
	if f.Insert("abc" + family); f.Text() != "abc" {
		t.Errorf("the text is %q", f.Text())
	}
}

// TestScroll moves the text sideways, with the cursor in sight.
func TestScroll(t *testing.T) {
	f := New(100)
	f.Set(draw.Pen{}, 6)
	want := func(after, view string, x int) {
		t.Helper()
		if got := f.View(draw.Style{}); got.Plain() != view || got.Width() != f.width || f.Cursor() != x {
			t.Errorf("after %s it shows %q with the cursor at %d, want %q and %d", after, got.Plain(), f.Cursor(), view, x)
		}
	}
	f.Insert("abcdef\nghij")
	want("a paste", " ghij ", 5)
	f.Press(0)
	if got := marked(f); got != "abcdef| ghij" {
		t.Errorf("a press on the first cell is %q", got)
	}
	f.Key("ctrl+a")
	want("the start", "abcdef", 0)
	f.Press(99)
	want("a press past the end", " ghij ", 5)
	f.Key("ctrl+w")
	want("a cut", "cdef  ", 5)
	f.Key("ctrl+u")
	f.Insert("日本語日本語")
	f.Set(draw.Pen{Widths: ansi.GraphemeWidth}, 6)
	want("wide text, half of which is cut", " 本語 ", 5)
	f.Set(draw.Pen{}, 0)
	want("no room", "", 0)
}

var pieces = []string{"a", "foo ", " ", "    ", "\n", "\t", "日本", "の", "カート", accent, "\u0301", "\u200d", "\ufe0f",
	family, "👩", flag, "🇯", "\u202e", "\x1b[31m", "\x00", "\xff", "\xe3\x81", "\u0e33", "स्ते", "\u200b", "\u2028", "enter", "."}

func check(t *testing.T, f *Field, did string) {
	t.Helper()
	if !utf8.ValidString(f.text) || clean(f.text) != f.text || len(f.text) > f.limit {
		t.Fatalf("after %s the text is %q", did, f.text)
	}
	if f.cursor < 0 || f.cursor >= len(f.stops) || f.stops[len(f.stops)-1].at != len(f.text) {
		t.Fatalf("after %s the cursor is at stop %d of %v in %q", did, f.cursor, f.stops, f.text)
	}
	l := f.View(draw.Style{})
	if got := f.pen.Widths.StringWidth(l.String()); got != f.width || l.Width() != f.width {
		t.Fatalf("after %s it is %d wide and says %d, and is to be %d: %q", did, got, l.Width(), f.width, l.Plain())
	}
	if strings.ContainsFunc(l.Plain(), func(r rune) bool { return r < ' ' || r == 0x7f || r == 0x202e }) {
		t.Fatalf("it has a character that is not to be drawn: %q", l.Plain())
	}
	if x := f.Cursor(); x < 0 || x > max(f.width-1, 0) {
		t.Fatalf("after %s the cursor is at %d of %d", did, x, f.width)
	}
	for i := 1; i < len(f.stops); i++ {
		if f.stops[i].at <= f.stops[i-1].at {
			t.Fatalf("stop %d is at %d and the one before at %d", i, f.stops[i].at, f.stops[i-1].at)
		}
	}
}

// TestRandom does things at random to a field, and checks after each that it is
// whole.
func TestRandom(t *testing.T) {
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // it is to be the same each time
		f := New(1 + r.IntN(400))
		for range 100 {
			var did string
			switch r.IntN(10) {
			case 0:
				w, m := r.IntN(30), r.IntN(2)
				did = fmt.Sprintf("width %d, %d", w, m)
				f.Set(draw.Pen{Widths: ansi.Method(m)}, w)
			case 1:
				did = "a press"
				f.Press(r.IntN(34) - 2)
				x := f.Cursor()
				if f.Press(x); f.Cursor() != x && f.width > 0 {
					t.Fatalf("a press at the cursor moves it from %d to %d", x, f.Cursor())
				}
			case 2, 3, 4, 5:
				s := pieces[r.IntN(len(pieces))]
				if r.IntN(6) == 0 {
					s = strings.Repeat(s, r.IntN(40))
				}
				did = fmt.Sprintf("%q", s)
				f.Insert(s)
			default:
				ks := keys()
				did = ks[r.IntN(len(ks))].keys[0]
				f.Key(did)
			}
			check(t, f, did)
		}
	}
}

// FuzzPaste puts any bytes into a field, and takes them out one character after
// another.
func FuzzPaste(f *testing.F) {
	for _, p := range pieces {
		f.Add(p, 9)
	}
	f.Fuzz(func(t *testing.T, s string, width int) {
		in := New(300)
		in.Set(draw.Pen{}, width%100)
		in.Insert(s)
		check(t, in, "a paste")
		for range len(in.Text()) {
			in.Key("backspace")
		}
		if in.Text() != "" {
			t.Fatalf("%q is left", in.Text())
		}
	})
}
