package release

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/babarot/teletext/internal/text"
)

const (
	// maxTitle is how much of a title or a paragraph is shown, in characters.
	maxTitle = 500
	// maxParts is how many lines of the notes are shown in all.
	maxParts = 5000
	// maxDepth is how deep one item can be in others.
	maxDepth = 2
)

// Release is what changed in one version.
type Release struct {
	Version Version
	// Date is the day it was released, 2026-12-20, and empty when the notes do
	// not tell.
	Date  text.Line
	Parts []Part
}

// Kind is what a part of the notes is.
type Kind uint8

const (
	// Paragraph is running text.
	Paragraph Kind = iota
	// Heading names the changes below it, such as the bug fixes.
	Heading
	// Item is one change.
	Item
)

// Part is a heading, a paragraph or an item of the notes. Its text is shown as it
// is written: whatever is Markdown or HTML in it means nothing.
type Part struct {
	Kind Kind
	// Depth is how many items an item is in.
	Depth int
	Text  text.Line
	// Number is that of the pull request of an item, 0 when the notes do not tell.
	Number int
}

// URL is the address of the pull request, empty when there is none. It is made of
// the number alone, so it leads nowhere else whatever the notes say.
func (p Part) URL() string {
	if p.Number == 0 {
		return ""
	}
	return github + "/pull/" + strconv.Itoa(p.Number)
}

// newer are the notes that were read from the network.
type newer struct {
	at       Version
	releases []Release
}

// Notes are the release notes this teletext was built with, up to the version
// that runs, the newest first. They need no network.
func (c *Client) Notes() []Release {
	out := parseNotes(c.changelog, false)
	if c.TakesPart() {
		out = slices.DeleteFunc(out, func(r Release) bool { return r.Version.Compare(c.running) > 0 })
	}
	return out
}

// Newer are the notes of the releases after the one that runs, up to at, the
// newest first. They are read from the network once, and again only for another
// version or after an error.
func (c *Client) Newer(ctx context.Context, at Version) ([]Release, error) {
	if !c.TakesPart() || at.Compare(c.running) <= 0 {
		return nil, nil
	}
	c.mu.Lock()
	was := c.newer
	c.mu.Unlock()
	if was.at == at {
		return was.releases, nil
	}
	src, cut, err := c.notesAt(ctx, at)
	if err != nil {
		return nil, err
	}
	out := slices.DeleteFunc(parseNotes(src, cut), func(r Release) bool {
		return r.Version.Compare(c.running) <= 0 || r.Version.Compare(at) > 0
	})
	if len(out) == 0 || out[0].Version != at {
		return nil, fmt.Errorf("the release notes of %s do not have it", at)
	}
	c.mu.Lock()
	c.newer = newer{at, out}
	c.mu.Unlock()
	return out, nil
}

var (
	releaseLine = regexp.MustCompile(`^## \[?(v?[0-9.]+)\]?(?:\([^)]*\))?(?: - ([0-9]{4}-[0-9]{2}-[0-9]{2}))?$`)
	itemLine    = regexp.MustCompile(`^([ \t]*)[-*+] +(.+)$`)
	// byWhom is what follows the title of a pull request.
	byWhom = regexp.MustCompile(` by @\S+ in (https?://\S+)$`)
	pull   = regexp.MustCompile(`^` + regexp.QuoteMeta(github) + `/pull/([1-9][0-9]{0,8})$`)
	// noText is a line that is there for its look: a rule, a fence, a comment.
	noText = regexp.MustCompile("^(?:[-*_=]{3,}|(?:```|~~~).*|<!--.*)$")
)

// newcomers is a list of people that GitHub adds, and not of changes.
const newcomers = "New Contributors"

// parseNotes reads a CHANGELOG.md as the release tooling writes it:
//
//	## [v0.5.0](https://github.com/…/compare/v0.4.0...v0.5.0) - 2026-12-20
//	### Bug fixes
//	- Keep the box on the screen by @someone in https://github.com/…/pull/60
//
// and what is written by hand below such a heading: paragraphs, and items in
// items. A section whose heading is no version is left out, a pre-release too.
// Of a source that was cut, the last release is left out as well, as its end is
// not known.
func parseNotes(src string, cut bool) []Release {
	var out []Release
	p := parser{room: maxParts}
	for line := range strings.Lines(src) {
		line = strings.TrimRight(line, " \t\r\n")
		if strings.HasPrefix(line, "## ") {
			p.end()
			if m := releaseLine.FindStringSubmatch(line); m != nil {
				if v, err := ParseVersion(m[1]); err == nil && !slices.ContainsFunc(out, func(r Release) bool { return r.Version == v }) {
					out = append(out, Release{Version: v, Date: text.Code(m[2])})
					p.begin(&out[len(out)-1])
				}
			}
			continue
		}
		p.line(line)
	}
	p.end()
	if cut && len(out) > 0 {
		out = out[:len(out)-1]
	}
	// A fix of an older version can stand above a newer one
	slices.SortStableFunc(out, func(a, b Release) int { return b.Version.Compare(a.Version) })
	return out
}

// parser reads the lines of one release.
type parser struct {
	room  int
	into  *Release // nil outside of one
	skips bool     // in a group that is left out
	open  bool     // the next line goes on with the last part
	raw   string   // the text of the last part as it is written
	deep  []int    // the indents of the items the last one is in, and its own
}

func (p *parser) begin(r *Release) { *p = parser{room: p.room, into: r} }

func (p *parser) end() {
	if p.into == nil {
		return
	}
	p.close()
	// A heading with nothing below it says nothing
	parts := p.into.Parts
	kept := parts[:0]
	for i, part := range parts {
		if part.Kind != Heading || i+1 < len(parts) && parts[i+1].Kind != Heading {
			kept = append(kept, part)
		}
	}
	p.into.Parts = kept
	p.into = nil
}

func (p *parser) line(line string) {
	if p.into == nil {
		return
	}
	bare := strings.TrimSpace(line)
	if name, ok := strings.CutPrefix(line, "### "); ok {
		p.close()
		p.deep = nil
		if p.skips = strings.TrimSpace(name) == newcomers; !p.skips {
			p.add(Part{Kind: Heading}, name)
			p.close()
		}
		return
	}
	if p.skips {
		return
	}
	if bare == "" || strings.HasPrefix(bare, "#") || noText.MatchString(bare) {
		p.close()
		return
	}
	if m := itemLine.FindStringSubmatch(line); m != nil {
		p.close()
		p.add(Part{Kind: Item, Depth: p.depth(width(m[1]))}, m[2])
		return
	}
	if p.open {
		if len(p.raw) < 4*maxTitle { // what is longer is cut anyway
			p.raw += " " + bare
		}
		return
	}
	p.deep = nil
	p.add(Part{Kind: Paragraph}, bare)
}

// width is how far an indent goes, with a tab as four.
func width(indent string) int { return len(strings.ReplaceAll(indent, "\t", "    ")) }

func (p *parser) depth(indent int) int {
	for len(p.deep) > 0 && p.deep[len(p.deep)-1] >= indent {
		p.deep = p.deep[:len(p.deep)-1]
	}
	p.deep = append(p.deep, indent)
	return min(len(p.deep)-1, maxDepth)
}

func (p *parser) add(part Part, raw string) {
	if p.room == 0 {
		return
	}
	p.room--
	p.into.Parts = append(p.into.Parts, part)
	p.raw, p.open = raw, true
}

// close reads the text of the last part, which is whole now.
func (p *parser) close() {
	if !p.open {
		return
	}
	p.open = false
	last := len(p.into.Parts) - 1
	part := &p.into.Parts[last]
	if part.Kind == Item {
		if m := byWhom.FindStringSubmatchIndex(p.raw); m != nil {
			if n := pull.FindStringSubmatch(p.raw[m[2]:m[3]]); n != nil {
				part.Number, _ = strconv.Atoi(n[1])
			}
			p.raw = p.raw[:m[0]]
		}
	}
	if part.Text = title(p.raw); part.Text.String() == "" {
		p.into.Parts = p.into.Parts[:last]
	}
}

// title is one line of text from the notes, fit to draw, and cut when it is
// longer than any title should be.
func title(s string) text.Line {
	l := text.Clean(s).Line()
	if utf8.RuneCountInString(l.String()) <= maxTitle {
		return l
	}
	return text.Clean(string([]rune(l.String())[:maxTitle-1]) + "…").Line()
}
