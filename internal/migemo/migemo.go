// Package migemo finds Japanese text by its reading typed in Latin letters, so
// that "kanji" finds 漢字, かんじ and カンジ without an input method. The readings
// come from a dictionary in the format of C/Migemo, in UTF-8: a line has a
// reading in hiragana and the words that are read so, with tabs between them.
//
// The dictionary is a file of the user and may be anything, so there are limits
// to it. Its words are only looked for, and not fit to draw.
package migemo

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	// MaxSize is how many bytes a dictionary has at most.
	MaxSize  = 32 << 20
	maxLines = 2_000_000
	// maxWords is how many words of a dictionary are looked for at once. Two
	// letters begin tens of thousands of a large one.
	maxWords = 200_000
	// maxWord is how many bytes a word has at most. Longer ones are left out.
	maxWord = 200
)

// Dict is a dictionary. It can be used by several goroutines at once.
type Dict struct {
	src string
	// lines are where those with a reading start, in the order of the readings.
	// The words are not taken apart: there are hundreds of thousands.
	lines []uint32
}

// Parse makes a dictionary of what is in its file. Lines that begin with ; are
// comments.
func Parse(src string) (*Dict, error) {
	switch {
	case len(src) > MaxSize:
		return nil, fmt.Errorf("it is larger than %d MB", MaxSize>>20)
	case !utf8.ValidString(src):
		return nil, errors.New("it is not UTF-8")
	}
	src = strings.TrimPrefix(src, "\ufeff")
	d := &Dict{src: src}
	for at, n := 0, 0; at < len(src); n++ {
		if n == maxLines {
			return nil, fmt.Errorf("it has more than %d lines", maxLines)
		}
		line, _, _ := strings.Cut(src[at:], "\n")
		if strings.IndexByte(line, '\t') > 0 && line[0] != ';' {
			d.lines = append(d.lines, uint32(at)) //nolint:gosec // it is below MaxSize
		}
		at += len(line) + 1
	}
	if len(d.lines) == 0 {
		return nil, errors.New("it has no words")
	}
	d.lines = slices.Clip(d.lines)
	byReading := func(a, b uint32) int { return cmp.Compare(d.reading(a), d.reading(b)) }
	if !slices.IsSortedFunc(d.lines, byReading) {
		slices.SortStableFunc(d.lines, byReading)
	}
	return d, nil
}

func (d *Dict) reading(line uint32) string {
	s, _, _ := strings.Cut(d.src[line:], "\t")
	return s
}

// Matcher finds what is read as some letters say, or begins so.
type Matcher struct {
	// words are by their first character, in the order of their bytes.
	words map[rune][]word
	// latin tells that some begin with a letter, as Tシャツ does.
	latin bool
	taken int // the words of the dictionary that were looked at
}

type word struct {
	s string
	// shorter is the longest of the others that s begins with, or -1.
	shorter int
}

// Matcher is for the words that are typed. It is nil, and finds nothing, without
// a dictionary and for what is no reading. One letter is none: it would find
// nearly everything.
func (d *Dict) Matcher(typed string) *Matcher {
	if d == nil || !isReading(typed) {
		return nil
	}
	typed = strings.ToLower(typed)
	m := &Matcher{words: map[rune][]word{}}
	for _, s := range spellings(typed) {
		kana, rest := toHiragana(s)
		for _, end := range completions(rest) {
			m.add(kana + end)
			m.add(toKatakana(kana + end))
			m.addRead(d, kana+end)
		}
	}
	m.addRead(d, typed) // some readings are in letters: test for テスト
	for first, words := range m.words {
		slices.SortFunc(words, func(a, b word) int { return cmp.Compare(a.s, b.s) })
		words = slices.Compact(words)
		for i := range words {
			at := i - 1
			for at >= 0 && !strings.HasPrefix(words[i].s, words[at].s) {
				at = words[at].shorter
			}
			words[i].shorter = at
		}
		m.words[first] = words
	}
	return m
}

func isReading(s string) bool {
	for i := range len(s) {
		letter := s[i]|0x20 >= 'a' && s[i]|0x20 <= 'z'
		if !letter && (i == 0 || s[i] != '-' && s[i] != '\'') {
			return false
		}
	}
	return len(s) > 1
}

// add adds a word, but for one in ASCII. The dictionary has O for さんそ, which
// is in most texts, and what was typed is looked for as it is by others.
func (m *Matcher) add(s string) {
	if len(s) > maxWord || strings.IndexFunc(s, func(r rune) bool { return r >= utf8.RuneSelf }) < 0 {
		return
	}
	first, _ := utf8.DecodeRuneInString(s)
	m.words[first] = append(m.words[first], word{s: s})
	m.latin = m.latin || first < utf8.RuneSelf
}

// addRead adds the words whose reading begins with start.
func (m *Matcher) addRead(d *Dict, start string) {
	from := sort.Search(len(d.lines), func(i int) bool { return d.reading(d.lines[i]) >= start })
	for _, at := range d.lines[from:] {
		line, _, _ := strings.Cut(d.src[at:], "\n")
		if !strings.HasPrefix(line, start) {
			return
		}
		_, words, _ := strings.Cut(strings.TrimSuffix(line, "\r"), "\t")
		for w := range strings.SplitSeq(words, "\t") {
			if m.taken++; m.taken > maxWords {
				return
			}
			m.add(w)
		}
	}
}

// Next is the first part of a text that is found and begins from byte from on
// and before to, the longest one there. Without any, start is -1.
func (m *Matcher) Next(s string, from, to int) (start, end int) {
	if m == nil {
		return -1, -1
	}
	for i := from; i < min(to, len(s)); {
		if s[i] < utf8.RuneSelf && !m.latin {
			i++
			continue
		}
		first, n := utf8.DecodeRuneInString(s[i:])
		if first != utf8.RuneError {
			if n := longest(m.words[first], s[i:min(len(s), i+maxWord)]); n > 0 {
				return i, i + n
			}
		}
		i += n
	}
	return -1, -1
}

// longest is the length of the longest word that s begins with, or 0. Those it
// can be are before s in the order, and the words that the last of them begins
// with.
func longest(words []word, s string) int {
	at := sort.Search(len(words), func(i int) bool { return words[i].s > s }) - 1
	for ; at >= 0; at = words[at].shorter {
		if strings.HasPrefix(s, words[at].s) {
			return len(words[at].s)
		}
	}
	return 0
}
