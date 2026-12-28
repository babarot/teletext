package doc

import (
	"encoding/binary"
	"hash/fnv"
	"strconv"
	"strings"
	"unicode"
)

// Key names a block so that it can be found again after the document changed,
// or on another day. No two blocks of a document have the same.
type Key struct {
	Trail uint64 `json:"trail"` // the headings it is under
	Kind  Kind   `json:"kind"`
	Hash  uint64 `json:"hash"`        // what it says
	N     int    `json:"n,omitempty"` // which one it is of those that are else the same
}

// Place is a place in a document.
type Place struct {
	Key Key `json:"key"`
	Off int `json:"off,omitempty"` // a byte of the text of the block
	// Part is how far down it is in a picture, from 0 to 1, where there is no
	// text to tell it by.
	Part float64 `json:"part,omitempty"`
}

func hash(parts ...string) uint64 {
	h := fnv.New64a()
	for _, p := range parts {
		_, _ = h.Write([]byte(p)) // it never fails
		_, _ = h.Write([]byte{0})
	}
	return h.Sum64()
}

func trailOf(over [7]uint64) uint64 {
	h := fnv.New64a()
	for _, n := range over {
		_, _ = h.Write(binary.LittleEndian.AppendUint64(nil, n))
	}
	return h.Sum64()
}

// hashOf is that of what a block says. A container has that of the first block
// in it, so that a change further down makes no other of it.
func (d *Doc) hashOf(b *Block) uint64 {
	first := uint64(0)
	if len(b.Kids) > 0 {
		first = b.Kids[0].Key.Hash
	}
	switch {
	case isContainer(b.Kind), b.bare:
		return hash(strconv.FormatUint(first, 16), b.Label)
	case b.Kind == Heading:
		return hash(strconv.Itoa(b.Level), b.Text)
	case b.Picture != nil && b.Picture.Image >= 0:
		return hash(d.Images[b.Picture.Image].Src)
	}
	return hash(b.Lang, b.Text)
}

// index gives the blocks their keys, and notes what links can go to.
func (d *Doc) index(names []name) {
	d.blocks, d.names, d.notes = map[Key]*Block{}, map[string]Place{}, map[string]*Block{}
	var hashes func([]*Block)
	hashes = func(blocks []*Block) {
		for _, b := range blocks {
			hashes(b.Kids)
			b.Key.Kind, b.Key.Hash = b.Kind, d.hashOf(b)
		}
	}
	hashes(d.Blocks)

	var over [7]uint64 // the headings it is under, by level
	trail := trailOf(over)
	count := map[Key]int{}
	slugs := map[string]int{}
	for b := range d.All() {
		if b.Kind == Heading {
			for i := b.Level; i < len(over); i++ {
				over[i] = 0
			}
			trail = trailOf(over)
		}
		b.Key.Trail = trail
		k := b.Key
		b.Key.N = count[k]
		count[k]++
		d.blocks[b.Key] = b
		switch b.Kind {
		case Heading:
			over[b.Level] = b.Key.Hash
			trail = trailOf(over)
			b.Slug = unique(slug(b), slugs)
			d.Headings = append(d.Headings, b)
			if b.Slug != "" {
				d.names[b.Slug] = Place{Key: b.Key}
			}
		case Footnote:
			if d.notes[b.Label] == nil {
				d.notes[b.Label] = b
			}
		}
	}
	for _, n := range names {
		if _, ok := d.names[n.name]; !ok {
			d.names[n.name] = Place{Key: n.block.Key, Off: n.off}
		}
	}
}

// slug is the name of a heading in a link, as the forges make it.
func slug(b *Block) string {
	var s strings.Builder
	from := 0
	add := func(part string) {
		for _, r := range part {
			switch {
			case r == ' ' || r == '\n':
				s.WriteByte('-')
			case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
				s.WriteRune(unicode.ToLower(r))
			}
		}
	}
	text := b.Text
	for _, sp := range b.Spans {
		if sp.Style&Alt != 0 {
			add(text[from:sp.From])
			from = int(sp.To)
		}
	}
	add(text[from:])
	if from > 0 {
		return strings.Trim(s.String(), "-")
	}
	return s.String()
}

// unique adds a number to a slug that was there before.
func unique(slug string, seen map[string]int) string {
	if slug == "" {
		return ""
	}
	n, again := seen[slug]
	if !again {
		seen[slug] = 0
		return slug
	}
	for {
		n++
		s := slug + "-" + strconv.Itoa(n)
		if _, ok := seen[s]; !ok {
			seen[slug], seen[s] = n, 0
			return s
		}
	}
}
