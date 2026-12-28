package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/picture"
	"github.com/babarot/teletext/internal/picture/render"
)

// TestSampleHasAll has every kind of block, and of text in one, be in it.
func TestSampleHasAll(t *testing.T) {
	t.Parallel()
	d, err := doc.Parse(t.Context(), sampleText)
	if err != nil {
		t.Fatal(err)
	}
	kinds, pictures, styles := map[doc.Kind]bool{}, map[doc.PictureKind]bool{}, doc.Style(0)
	for b := range d.All() {
		kinds[b.Kind] = true
		if b.Kind == doc.Picture {
			pictures[b.Picture.Kind] = true
		}
		for _, s := range b.Spans {
			styles |= s.Style
		}
	}
	for k := range doc.Source { // that is for what cannot be shown
		if !kinds[k] {
			t.Errorf("no block of kind %d", k)
		}
	}
	for k := doc.FromImage; k <= doc.FromMath; k++ {
		if !pictures[k] {
			t.Errorf("no picture of kind %d", k)
		}
	}
	if want := doc.Bold | doc.Italic | doc.Strike | doc.CodeSpan | doc.Kbd | doc.Math | doc.NoteRef; styles&want != want {
		t.Errorf("the styles are %b, of %b", styles, want)
	}
	if strings.ContainsFunc(sampleText, func(r rune) bool { return r > 0x7e }) {
		t.Error("it is not in English")
	}
	for _, part := range panelParts() {
		for _, name := range part.names {
			if at := samplePart(name); at != "" {
				if _, ok := d.Target(at); !ok {
					t.Errorf("%s: there is no part %s", name, at)
				}
			}
		}
	}
}

// TestSamplePictures draws them with what draws those of a document. Nothing of
// it is on the web, nor on the disk.
func TestSamplePictures(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, "text\n", all(plain, func(s setup) { s.world.easel.draw = drawsBySize }), func(x *world) {
		x.keys(",", "p")
		x.pass(5 * time.Second)
		kinds := render.Kinds()
		seen := map[string]bool{}
		for _, w := range x.easel.wanted() {
			r := w.Request
			seen[r.Kind] = true
			if r.Source.URL != "" || r.Source.File != "" {
				t.Errorf("%+v is looked for", r.Source)
			}
			if p, err := kinds[r.Kind](r, []byte(r.Source.Data)); err != nil || p.Image == nil {
				t.Errorf("%s: %v", r.Kind, err)
			}
		}
		if len(seen) != 3 {
			t.Errorf("only %v are asked for", seen)
		}
	})
}

func TestSample(t *testing.T) {
	t.Parallel()
	src := numbered(0, 40) + "```go\nfunc a\n```\n\n" + numbered(40, 60)
	in(t, 150, 44, src, all(plain, beside("/k/b.md", "# Beside\n")), func(x *world) {
		x.keys("space", "space", "j")
		x.pass(5 * time.Second)
		before, tabs := x.screen(), x.tabRow()
		x.goes("code.frame")
		x.keys("p")
		x.has("func Hello", "p document")
		x.hasNot("Paragraph")
		if !strings.HasPrefix(strings.TrimSpace(x.lines()[2]), "Code ") {
			t.Errorf("the code is not the first:\n%s", x.screen())
		}
		if x.tabRow() != tabs || len(x.m.docs) != 2 {
			t.Errorf("the tabs are %s", x.tabRow())
		}
		x.keys("l")
		x.has("╭─ go ─")
		x.goes("end_space")
		x.keys("l")
		x.has("Only the notes come after this.")
		x.goes("theme.dark")
		x.keys("l")
		x.has("front matter", "Sample heading")
		x.keys("r", "p")
		x.has("p sample", "Paragraph")
		x.keys("esc")
		if x.pass(5 * time.Second); x.screen() != before {
			t.Errorf("the document is not as it was:\n%s", x.screen())
		}
		if x.m.sample != nil || x.m.aside != nil {
			t.Error("the sample stays")
		}
		// However the panel is closed, the document is there again
		for name, leave := range map[string]func(){
			"esc": func() { x.keys("esc") }, ",": func() { x.keys(",") }, "q": func() { x.keys("q") },
			"a click": func() { x.click(1, 20) }, "another": func() { x.do(x.m.openPopup(filesPopup)); x.send(nil); x.keys("esc") },
		} {
			x.keys(",", "p")
			x.has("Sample heading")
			if leave(); x.m.over != nil {
				t.Fatalf("%s leaves something there", name)
			}
			if x.pass(5 * time.Second); x.screen() != before {
				t.Errorf("%s: the document is not as it was:\n%s", name, x.screen())
			}
		}
	})
}

// TestSampleMeanwhile has the document, the screen and the settings change while
// the sample is there.
func TestSampleMeanwhile(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, story(80), plain, func(x *world) {
		x.keys("space", "space")
		key, off := first(x)
		x.keys(",", "p")
		x.resize(90, 30)
		x.keys("j", "l")
		x.goes("details.start")
		x.keys("l")
		x.pass(time.Second)
		x.keys("p")
		x.pass(time.Second)
		if !reads(x, key, off) {
			t.Errorf("another place is read:\n%s", x.screen())
		}
		x.keys("p")
		x.disk.write(strings.Replace(story(80), "Paragraph 0.", "New.", 1))
		x.pass(5 * time.Second)
		x.has("Closed at first")
		x.hasNot("reloaded")
		x.keys("p")
		x.pass(time.Second)
		x.has("Paragraph", "File changed, reloaded")
		x.keys("p")
		x.disk.lose(errGone)
		x.pass(5 * time.Second)
		x.hasNot("Deleted", "File deleted")
		x.keys("p")
		x.pass(5 * time.Second)
		if !x.m.doc().lostIt() {
			t.Error("the file is gone, and nothing tells")
		}
	})
}

// TestSampleOfNoFile leaves a document that can be read only once.
func TestSampleOfNoFile(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, "", func(s setup) {
		plain(s)
		s.options.Sources = []Source{{Name: s.options.Sources[0].Name, Read: once("Piped words.\n")}}
	}, func(x *world) {
		x.has("Piped words.")
		x.keys(",", "p")
		x.has("Sample heading")
		x.keys("p")
		x.has("Piped words.")
	})
}

// TestSampleKeepsPictures has those of the document be there at once after it.
func TestSampleKeepsPictures(t *testing.T) {
	t.Parallel()
	in(t, 150, 44, diagram, all(plain, func(s setup) {
		s.world.easel.draw = func(r render.Request) (s picture.State, wait time.Duration) {
			s, _ = drawsBySize(r)
			return s, time.Second
		}
	}), func(x *world) {
		x.pass(3 * time.Second)
		was := fmt.Sprint(x.covered())
		x.keys(",", "p")
		x.pass(3 * time.Second)
		if n := slices.IndexFunc(x.easel.wanted(), func(w picture.Want) bool { return w.Behind }); n < 0 {
			t.Error("the diagram of the document may be let go")
		}
		x.keys("p", "esc")
		if is := fmt.Sprint(x.covered()); is != was {
			t.Errorf("images are on %s, not %s", is, was)
		}
	})
}

func TestSampleScreens(t *testing.T) {
	t.Parallel()
	for _, w := range []int{50, 100, 150} {
		in(t, w, 44, "text\n", all(plain, func(s setup) { s.world.easel.draw = drawsBySize }), func(x *world) {
			var b strings.Builder
			for _, name := range []string{"text.width", "images.size"} {
				x.goes(name)
				if x.m.sample == nil {
					x.keys("p")
				} else {
					x.keys("l", "h")
				}
				x.pass(5 * time.Second)
				b.WriteString(x.screen())
			}
			x.keys("esc")
			golden(t, fmt.Sprintf("sample-%d", w), b.String())
		})
	}
}
