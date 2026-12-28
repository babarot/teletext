package release

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

const pullBy = " by @someone in https://github.com/babarot/teletext/pull/"

const changelog = "# Changelog\n\n" +
	"## [v0.6.0](https://github.com/babarot/teletext/compare/v0.5.0...v0.6.0) - 2026-12-20\n\n" +
	"### New Features\n" +
	"- Keep lines in sight with `scroll_off`" + pullBy + "61\n" +
	"* Read [the notes](javascript:alert) <b>here</b>" + pullBy + "58\n" +
	"### Bug fixes\n" +
	"- Keep the box on the screen by @renovate[bot] in https://github.com/babarot/teletext/pull/60\r\n" +
	"### New Contributors\n" +
	"- @someone made their first contribution in https://github.com/babarot/teletext/pull/58\n\n" +
	"## [v0.6.0-rc.1](https://github.com/babarot/teletext/compare/v0.5.0...v0.6.0-rc.1) - 2026-12-18\n" +
	"- Of a pre-release" + pullBy + "57\n" +
	"## [v0.4.1](https://github.com/babarot/teletext/compare/v0.4.0...v0.4.1) - 2026-12-05\n" +
	"- An old fix" + pullBy + "52\n" +
	"## [0.5.0](https://github.com/babarot/teletext/compare/v0.4.0...v0.5.0) - 2026-12-02\n" +
	"### Empty\n### Improvements\n" +
	"- From elsewhere by @x in https://github.com/x/y/pull/9\n" +
	"- One by @x in https://github.com/babarot/teletext/pull/999 more" + pullBy + "53\n" +
	"## [v0.1.0](https://github.com/babarot/teletext/commits/v0.1.0) - 2026-11-01\n\n" +
	"The first release, a viewer for\nthe terminal.\n\n" +
	"### What it does\n\n" +
	"- Panes and tabs\n" +
	"  - One for each file,\n    kept in order\n" +
	"    - And deeper\n" +
	"      - And deeper still\n" +
	"- Images\n\n" +
	"---\n<!-- by hand -->\nMore is to come.\n" +
	"### Nothing\n"

func notes(src string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(src)) }
}

// told is the releases as short text.
func told(rs []Release) string {
	var b strings.Builder
	for _, r := range rs {
		fmt.Fprintf(&b, "%s %s\n", r.Version, r.Date)
		for _, p := range r.Parts {
			switch p.Kind {
			case Heading:
				b.WriteString("# ")
			case Item:
				b.WriteString(strings.Repeat("  ", p.Depth) + "- ")
			}
			b.WriteString(p.Text.String())
			if p.Number != 0 {
				fmt.Fprintf(&b, " #%d", p.Number)
			}
			b.WriteByte('\n')
		}
	}
	return b.String()
}

const (
	notes6 = `v0.6.0 2026-12-20
# New Features
- Keep lines in sight with ` + "`scroll_off`" + ` #61
- Read [the notes](javascript:alert) <b>here</b> #58
# Bug fixes
- Keep the box on the screen #60
`
	notes5 = `v0.5.0 2026-12-02
# Improvements
- From elsewhere
- One by @x in https://github.com/babarot/teletext/pull/999 more #53
v0.4.1 2026-12-05
- An old fix #52
v0.1.0 2026-11-01
The first release, a viewer for the terminal.
# What it does
- Panes and tabs
  - One for each file, kept in order
    - And deeper
    - And deeper still
- Images
More is to come.
`
)

func TestParseNotes(t *testing.T) {
	if got := told(parseNotes(changelog, false)); got != notes6+notes5 {
		t.Errorf("got\n%s", got)
	}
	p := Part{Number: 61}
	if p.URL() != "https://github.com/babarot/teletext/pull/61" || (Part{}).URL() != "" {
		t.Errorf("the addresses are %q and %q", p.URL(), Part{}.URL())
	}
	for _, src := range []string{"", "# Changelog\n", "- A change\n", "## Unreleased\n- A change\n", "<!doctype html>"} {
		if got := parseNotes(src, false); len(got) != 0 {
			t.Errorf("%q: %+v", src, got)
		}
	}
}

// The file of this repository is what the release workflow builds with.
func TestOwnChangelog(t *testing.T) {
	b, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(parseNotes(string(b), false)), strings.Count("\n"+string(b), "\n## "); got != want {
		t.Errorf("%d of %d releases are read", got, want)
	}
}

func TestNotes(t *testing.T) {
	h := newHub(t, notes(changelog))
	p := open(t.TempDir(), h, "0.5.0", func(o *Options) { o.Changelog = changelog })
	if got := told(p.Notes()); got != notes5 || h.asked.Load() != 0 {
		t.Errorf("after %d requests:\n%s", h.asked.Load(), got)
	}
	for range 2 { // the second time without the network
		got, err := p.Newer(t.Context(), v(6))
		if err != nil || told(got) != notes6 || h.asked.Load() != 1 {
			t.Errorf("%v after %d requests:\n%s", err, h.asked.Load(), told(got))
		}
	}
	for _, at := range []Version{{}, v(4), v(5)} {
		if got, err := p.Newer(t.Context(), at); len(got) != 0 || err != nil || h.asked.Load() != 1 {
			t.Errorf("up to %v: %v, %v", at, got, err)
		}
	}
	// A newer one is read again, and after an error it is tried again
	h.say(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	if got, err := p.Newer(t.Context(), v(7)); err == nil || len(got) != 0 {
		t.Errorf("when it fails: %v, %v", got, err)
	}
	h.say(notes("## v0.8.0 - 2026-12-23\n- Later\n## v0.7.0 - 2026-12-22\n- More" + pullBy + "70\n" + changelog))
	if got, err := p.Newer(t.Context(), v(7)); err != nil || told(got) != "v0.7.0 2026-12-22\n- More #70\n"+notes6 {
		t.Errorf("%v:\n%s", err, told(got))
	}
}

func TestNewerFails(t *testing.T) {
	elsewhere := newHub(t, notes(changelog))
	for name, answer := range map[string]http.HandlerFunc{
		"not found":       func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) },
		"another host":    leads(elsewhere.URL + "/files/v0.6.0/CHANGELOG.md"),
		"a web page":      notes("<!doctype html><title>Sign in</title>"),
		"empty":           notes(""),
		"without its own": notes("## v0.5.0 - 2026-12-02\n- Old\n"),
		"too large, with nothing in it": func(w http.ResponseWriter, _ *http.Request) {
			for range 9 {
				_, _ = w.Write(make([]byte, maxNotes/8))
			}
		},
		"slow": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(changelog))
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := open(t.TempDir(), newHub(t, answer), "0.5.0")
			if name == "slow" {
				p.notesTime = 50 * time.Millisecond
			}
			if got, err := p.Newer(t.Context(), v(6)); err == nil || len(got) != 0 {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
	if n := elsewhere.asked.Load(); n != 0 {
		t.Errorf("the other host was asked %d times", n)
	}
}

// Of a long file, the releases that are whole in what is read are there.
func TestLongNotes(t *testing.T) {
	head := "## v0.6.0 - 2026-12-20\n- " + strings.Repeat("長", 2*maxTitle) + pullBy + "1\n## v0.5.1 - 2026-12-19\n"
	for name, tt := range map[string]struct {
		size, want int
	}{"just fits": {maxNotes, 2}, "one too many": {maxNotes + 1, 1}} {
		t.Run(name, func(t *testing.T) {
			src := head + strings.Repeat("- Do one more thing\n", maxNotes/20)
			src = src[:tt.size-1] + "\n"
			got, err := open(t.TempDir(), newHub(t, notes(src)), "0.5.0").Newer(t.Context(), v(6))
			if err != nil || len(got) != tt.want {
				t.Fatalf("%d releases, %v", len(got), err)
			}
			first := got[0].Parts[0]
			if first.Text.String() != strings.Repeat("長", maxTitle-1)+"…" || first.Number != 1 {
				t.Errorf("the title is %q, #%d", first.Text, first.Number)
			}
			parts := 0
			for _, r := range got {
				parts += len(r.Parts)
			}
			if parts > maxParts {
				t.Errorf("%d parts", parts)
			}
		})
	}
}

func FuzzParseNotes(f *testing.F) {
	f.Add(changelog, false)
	f.Add("## v0.5.0\n### A\x1b[31m\n- b\x1b]8;;http://x\x07\u202ec"+pullBy+"7\n\t- d\n", true)
	f.Add("## v1.0.0\n- \x00 by @x in https://github.com/babarot/teletext/pull/1\n- by @x in http://y\n", false)
	f.Fuzz(func(t *testing.T, src string, cut bool) {
		seen := map[Version]bool{}
		parts := 0
		for _, r := range parseNotes(src, cut) {
			if r.Version.IsZero() || seen[r.Version] {
				t.Errorf("%v is there twice, or no version", r.Version)
			}
			seen[r.Version] = true
			parts += len(r.Parts)
			for i, p := range r.Parts {
				s := p.Text.String()
				if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxTitle || strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == '\u202e' }) {
					t.Errorf("a text is %q", s)
				}
				if p.Depth < 0 || p.Depth > maxDepth || p.Number < 0 || p.Kind != Item && p.Number != 0 {
					t.Errorf("a part is %+v", p)
				}
				if p.Kind == Heading && (i+1 == len(r.Parts) || r.Parts[i+1].Kind == Heading) {
					t.Errorf("nothing is below %q", s)
				}
			}
		}
		if parts > maxParts {
			t.Errorf("%d parts", parts)
		}
	})
}
