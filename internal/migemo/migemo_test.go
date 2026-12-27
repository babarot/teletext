package migemo

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// small is a dictionary for the tests. Its readings are not in order.
const small = `;; a comment
しんぶん	新聞
かんじ	漢字	感じ	漢
かんじゃ	患者
きって	切手
しゃしん	写真
とうきょう	東京	東京都
おんな	女
まっちゃ	抹茶
さんそ	O
てぃーしゃつ	Tシャツ
test	テスト
`

func dict(t testing.TB, src string) *Dict {
	t.Helper()
	d, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// all are the parts of a text that are found.
func all(m *Matcher, s string) (out []string) {
	for at := 0; ; {
		from, to := m.Next(s, at, len(s))
		if from < 0 {
			return out
		}
		out = append(out, s[from:to])
		at = to
	}
}

func TestNext(t *testing.T) {
	d := dict(t, small)
	for _, tt := range []struct {
		words, text string
		want        []string
	}{
		{"kanji", "a漢字b感じ、かんじとカンジ", []string{"漢字", "感じ", "かんじ", "カンジ"}},
		{"KANJI", "漢字", []string{"漢字"}},
		{"kan", "患者と漢", []string{"患者", "漢"}}, // かんじゃ begins with かん
		{"kan", "写真", nil},
		{"sha", "写真.jpg", []string{"写真"}},
		{"kitte", "切手、きって", []string{"切手", "きって"}},
		{"toukyou", "東京と東京都", []string{"東京", "東京都"}},
		{"tokyo", "東京", nil}, // とうきょう, and not ときょ
		{"onna", "女の子", []string{"女"}},
		{"onnna", "女の子", []string{"女"}},
		{"shimbun", "新聞", []string{"新聞"}},
		{"matcha", "抹茶", []string{"抹茶"}},
		{"test", "テスト結果", []string{"テスト"}},
		{"ti-shatsu", "Tシャツ、ちーしゃつ", []string{"ちーしゃつ"}},
		{"thi-shatsu", "Tシャツ", []string{"Tシャツ"}},
		{"sanso", "foo.go O さんそ", []string{"さんそ"}}, // a word in letters is left out
		{"kanji", "kanji", nil},                    // which is not for this to find
	} {
		if got := all(d.Matcher(tt.words), tt.text); !slices.Equal(got, tt.want) {
			t.Errorf("%q in %q finds %q, want %q", tt.words, tt.text, got, tt.want)
		}
	}
}

// TestNextPart has only what begins in a part of the text be found, though it may
// end after that.
func TestNextPart(t *testing.T) {
	m, s := dict(t, small).Matcher("kanji"), "漢字と感じ"
	for _, tt := range []struct{ from, to, start, end int }{{0, 1, 0, 6}, {1, 9, -1, -1}, {3, 10, 9, 15}, {15, 15, -1, -1}} {
		if from, to := m.Next(s, tt.from, tt.to); from != tt.start || to != tt.end {
			t.Errorf("from %d to %d it finds %d to %d, want %d to %d", tt.from, tt.to, from, to, tt.start, tt.end)
		}
	}
}

func TestNotRomaji(t *testing.T) {
	d := dict(t, small)
	for _, words := range []string{"", "k", "漢字", "kanji 2", "ka.n", "-k", "'n", "kan\x00"} {
		if d.Matcher(words) != nil {
			t.Errorf("%q is read as Japanese", words)
		}
	}
	var none *Dict
	if m := none.Matcher("kanji"); m != nil {
		t.Error("without a dictionary something is found")
	}
	var nothing *Matcher
	if from, _ := nothing.Next("漢字", 0, 6); from != -1 {
		t.Error("no matcher finds something")
	}
}

func TestParse(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"empty", "", "it has no words"},
		{"another kind of file", "# A document\n\nwith text\n", "it has no words"},
		{"another encoding", "\x82\xa9\x82\xf1\t\x8a\xbf\n", "it is not UTF-8"},
		{"too large", strings.Repeat("a", maxSize+1), "it is larger than 32 MB"},
		{"too many lines", strings.Repeat("a\tb\n", maxLines+1), "it has more than 2000000 lines"},
	} {
		if _, err := Parse(tt.src); err == nil || err.Error() != tt.want {
			t.Errorf("%s: %v, want %q", tt.name, err, tt.want)
		}
	}
	d := dict(t, "\ufeffかんじ\t漢字\r\nけん\t県\r\n\tない\nかん\t\t缶")
	if got := all(d.Matcher("ka"), "漢字の缶"); !slices.Equal(got, []string{"漢字", "缶"}) {
		t.Errorf("with other line ends it finds %q", got)
	}
}

func TestToHiragana(t *testing.T) {
	for _, tt := range []struct{ in, kana, rest string }{
		{"kanji", "かんじ", ""},
		{"kitte", "きって", ""},
		// A last n may start な or be ん: it is left for the completions
		{"shashin", "しゃし", "n"},
		{"toukyou", "とうきょう", ""},
		{"kan", "か", "n"},
		{"ky", "", "ky"},
		{"ka-do", "かーど", ""},
		{"kon'ya", "こんや", ""},
	} {
		if kana, rest := toHiragana(tt.in); kana != tt.kana || rest != tt.rest {
			t.Errorf("%q is %q and %q, want %q and %q", tt.in, kana, rest, tt.kana, tt.rest)
		}
	}
}

// FuzzMatcher has whatever is in a dictionary and in a text end, with parts of
// the text that are whole characters.
func FuzzMatcher(f *testing.F) {
	f.Add(small, "kanji", "漢字とカンジ")
	f.Add("か\tか\xe3", "ka", "か\xff")
	f.Add("nn\tん\n\t\t\n", "nnnn", "んん")
	f.Fuzz(func(t *testing.T, src, words, s string) {
		d, err := Parse(src)
		if err != nil {
			return
		}
		m := d.Matcher(words)
		for at := 0; ; {
			from, to := m.Next(s, at, len(s))
			if from < 0 {
				return
			}
			if from < at || to <= from || to > len(s) || !utf8.ValidString(s[from:to]) {
				t.Fatalf("%q in %q finds %d to %d after %d", words, s, from, to, at)
			}
			at = to
		}
	})
}

// whole is a dictionary of everything, for measuring by hand: MIGEMO_DICT=<path>.
func whole(t testing.TB) string {
	path := os.Getenv("MIGEMO_DICT")
	if path == "" {
		t.Skip("MIGEMO_DICT is not set")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestReal(t *testing.T) {
	src := whole(t)
	began := time.Now()
	d := dict(t, src)
	t.Logf("read in %v", time.Since(began))
	for _, tt := range []struct{ words, text, want string }{
		{"onna", "女の子", "女の子"}, {"annai", "案内状", "案内状"}, {"konnichiha", "こんにちは", "こんにちは"},
		{"shimbun", "新聞", "新聞"}, {"test", "テスト結果", "テスト"}, {"settei", "設定する", "設定"}, {"sa", "Documents", ""},
	} {
		if got := strings.Join(all(d.Matcher(tt.words), tt.text), ""); got != tt.want {
			t.Errorf("%q in %q finds %q, want %q", tt.words, tt.text, got, tt.want)
		}
	}
}

func BenchmarkMatcher(b *testing.B) {
	d := dict(b, whole(b))
	text := strings.Repeat("設定は、かなとkanjiの混ざった文で書く。The words are in both.", 2<<20/80)
	for _, words := range []string{"ka", "sh", "settei"} {
		b.Run(fmt.Sprint("make/", words), func(b *testing.B) {
			for b.Loop() {
				d.Matcher(words)
			}
		})
		m := d.Matcher(words)
		b.Run(fmt.Sprint("find/", words), func(b *testing.B) {
			b.SetBytes(int64(len(text)))
			for b.Loop() {
				all(m, text)
			}
		})
	}
}
