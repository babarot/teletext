package render

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/xo/okage/svg"
)

func dataURL(mime string, data []byte) string {
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func svgOf(body string) []byte {
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="40" height="40">` + body + `</svg>`)
}

// TestSVGOpensNoFile names a pipe that nobody writes to, so that looking into
// it would never end.
func TestSVGOpensNoFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipe.svg")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	image := func(href string) string {
		return fmt.Sprintf(`<image width="40" height="40" href="%s"/>`, href)
	}
	inside := svgOf(image(path))
	for name, body := range map[string]string{
		"a path":                              image(path),
		"a file URL":                          image("file://" + path),
		"the older attribute":                 fmt.Sprintf(`<image width="40" height="40" xlink:href="%s"/>`, path),
		"a filter":                            fmt.Sprintf(`<filter id="f"><feImage href="%s"/></filter><rect width="40" height="40" filter="url(#f)"/>`, path),
		"an SVG inside":                       image(dataURL("image/svg+xml", inside)),
		"an SVG inside that says it is a PNG": image(dataURL("image/png", inside)),
		"an SVG inside that says it is text":  image(dataURL("text/plain", inside)),
		"an SVG in an SVG inside":             image(dataURL("image/svg+xml", svgOf(image(dataURL("image/jpeg", inside))))),
		"a style sheet":                       fmt.Sprintf(`<style>@import url("%s"); rect{fill:url("%s")}</style><rect width="9" height="9"/>`, path, path),
		"a part of another file":              fmt.Sprintf(`<use href="%s#a"/>`, path),
	} {
		done := make(chan error, 1)
		go func() {
			_, err := drawImage(t, ask(100, 100), svgOf(body))
			done <- err
		}()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the file was opened", name)
		}
	}
}

// An entity can name a file as well.
func TestSVGEntity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(`<rect width="40" height="40" fill="red"/>`), 0o600); err != nil {
		t.Fatal(err)
	}
	data := fmt.Sprintf(`<!DOCTYPE svg [<!ENTITY e SYSTEM "file://%s">]><svg xmlns="http://www.w3.org/2000/svg" width="40" height="40">&e;</svg>`, path)
	p, err := drawImage(t, ask(100, 100), []byte(data))
	if err == nil && p.Image.RGBAAt(20, 20) != empty {
		t.Error("the file is in the picture")
	}
}

// Entities made of entities must not grow without end.
func TestSVGOfEntities(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE svg [<!ENTITY a0 "aaaaaaaaaa">`)
	for i := range 20 {
		fmt.Fprintf(&b, `<!ENTITY a%d "%s">`, i+1, strings.Repeat(fmt.Sprintf("&a%d;", i), 10))
	}
	b.WriteString(`]><svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"><text>&a20;</text></svg>`)
	if _, err := drawImage(t, ask(100, 100), []byte(b.String())); err == nil {
		t.Error("it was drawn")
	}
}

func TestImagesInsideSVG(t *testing.T) {
	img := quarters(40, 40)
	want := corners(img)
	body := func(mime string, data []byte) []byte {
		return svgOf(fmt.Sprintf(`<image width="40" height="40" href="%s"/>`, dataURL(mime, data)))
	}
	for name, data := range map[string][]byte{
		"a PNG":                        body("image/png", pngOf(t, img)),
		"a WebP":                       body("image/webp", webpOf(t)),
		"a JPEG":                       body("image/jpeg", jpegOf(t, img)),
		"a PNG that says it is a JPEG": body("image/jpeg", pngOf(t, img)),
		"a PNG in an SVG":              body("image/svg+xml", body("image/png", pngOf(t, img))),
	} {
		p, err := drawImage(t, ask(100, 100), data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if got := corners(p.Image); !near(got, want) {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestPixelsInsideSVG(t *testing.T) {
	resolve := func(sizes ...[2]uint32) (taken int) {
		opts := svgOptions(testFonts(t))
		body := ""
		for _, s := range sizes {
			body += fmt.Sprintf(`<image href="%s"/>`, dataURL("image/png", hugePNG(s[0], s[1])))
		}
		tree, err := svg.FromData(svgOf(body), opts...)
		if err != nil {
			t.Fatal(err)
		}
		return len(tree.Root().Children())
	}
	if n := resolve([2]uint32{8000, 8000}); n != 0 {
		t.Error("one that is too large was taken")
	}
	if n := resolve([2]uint32{5000, 5000}, [2]uint32{5000, 5000}, [2]uint32{5000, 5000}); n != 2 {
		t.Errorf("%d of three were taken, want the two that fit", n)
	}
}

func testFonts(t *testing.T) *fonts {
	t.Helper()
	return &fonts{
		latin:    []face{{"missing.ttf"}, {"latin.ttf"}},
		japanese: []face{{"japanese-regular.ttf", "japanese-bold.ttf"}},
		dirs:     func() []string { return []string{"/nonexistent", "testdata"} },
		readAll:  func(*svg.FontDatabase) { t.Error("every font of the system was read") },
	}
}

// height is how much of the em a character covers: each font of the tests has
// a height of its own.
func height(t *testing.T, f *fonts, attrs, text string) int {
	t.Helper()
	data := fmt.Appendf(nil, `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><text x="0" y="100" font-size="100" %s>%s</text></svg>`, attrs, text)
	p, err := (&images{fonts: f}).draw(ask(100, 100), data)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for y := range 100 {
		if p.Image.RGBAAt(50, y).A > 127 {
			n++
		}
	}
	return n
}

func TestFonts(t *testing.T) {
	f := testFonts(t)
	for _, tt := range []struct {
		name, attrs, text string
		want              int
	}{
		{"Latin", ``, "a", 20},
		{"Latin in a font that is not there", `font-family="Nowhere, sans-serif"`, "a", 20},
		{"Japanese", `font-family="sans-serif"`, "漢", 40},
		{"bold Japanese", `font-family="sans-serif" font-weight="bold"`, "漢", 60},
	} {
		if got := height(t, f, tt.attrs, tt.text); got != tt.want {
			t.Errorf("%s: %d high, want %d", tt.name, got, tt.want)
		}
	}

	// A character that none of them has
	read := 0
	f.readAll = func(db *svg.FontDatabase) {
		read++
		data, err := os.ReadFile("testdata/other.ttf")
		if err != nil {
			t.Fatal(err)
		}
		db.LoadFontData(data)
	}
	for range 2 {
		if got := height(t, f, "", "한"); got != 80 {
			t.Errorf("another script: %d high, want 80", got)
		}
	}
	if got := height(t, f, "", "\u0e01"); got != 0 {
		t.Errorf("a character that no font has: %d high", got)
	}
	if read != 1 {
		t.Errorf("all fonts were read %d times", read)
	}
}

func TestNoFontIsKnown(t *testing.T) {
	f := testFonts(t)
	f.latin, f.japanese = nil, nil
	f.readAll = func(db *svg.FontDatabase) {
		data, err := os.ReadFile("testdata/latin.ttf")
		if err != nil {
			t.Fatal(err)
		}
		db.LoadFontData(data)
	}
	if got := height(t, f, "", "a"); got != 20 {
		t.Errorf("%d high, want 20", got)
	}
	f = testFonts(t)
	f.latin, f.japanese = nil, nil
	f.readAll = func(*svg.FontDatabase) {}
	if got := height(t, f, "", "a"); got != 0 {
		t.Errorf("with no font at all: %d high", got)
	}
}

// Shapes alone need no font.
func TestFontsAreReadForTextOnly(t *testing.T) {
	f := testFonts(t)
	p, err := (&images{fonts: f}).draw(ask(100, 100), svgOf(`<rect width="40" height="40" fill="#00f"/>`))
	if err != nil || p.Image.RGBAAt(20, 20) != (color.RGBA{B: 255, A: 255}) || p.Size != image.Pt(40, 40) {
		t.Errorf("got %v, %v", p.Size, err)
	}
	if f.db != nil {
		t.Error("fonts were read")
	}
}

// chosen draws text with fonts of the user's own, of all that are in testdata.
func chosen(t *testing.T, f *fonts, fonts Fonts, text string) (int, Missing) {
	t.Helper()
	r := ask(100, 100)
	r.Fonts = fonts
	data := fmt.Appendf(nil, `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><text x="0" y="100" font-size="100" font-family="sans-serif">%s</text></svg>`, text)
	p, err := (&images{fonts: f}).draw(r, data)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for y := range 100 {
		if p.Image.RGBAAt(50, y).A > 127 {
			n++
		}
	}
	return n, p.Missing
}

func TestChosenFonts(t *testing.T) {
	f := testFonts(t)
	read := 0
	f.readAll = func(db *svg.FontDatabase) {
		read++
		db.LoadFontsFS(os.DirFS("testdata"), ".")
	}
	for _, tt := range []struct {
		name, text string
		fonts      Fonts
		want       int
		missing    Missing
	}{
		{"none", "a", Fonts{}, 20, Missing{}},
		{"Latin, in other letters of the same name", "a", Fonts{Latin: "test WIDE"}, 90, Missing{}},
		{"by its Japanese name", "a", Fonts{Latin: "幅広"}, 90, Missing{}},
		{"Japanese beside one's own", "漢", Fonts{Japanese: "Test Other"}, 80, Missing{}},
		{"Latin does not change with it", "a", Fonts{Japanese: "Test Other"}, 20, Missing{}},
		{"one that is not there", "a", Fonts{Latin: "Nowhere"}, 20, Missing{Latin: true}},
		{"neither is there", "漢", Fonts{Latin: "Nowhere", Japanese: "Nor here"}, 40, Missing{true, true}},
		{"none again", "a", Fonts{}, 20, Missing{}},
	} {
		if got, missing := chosen(t, f, tt.fonts, tt.text); got != tt.want || missing != tt.missing {
			t.Errorf("%s: %d high, %+v; want %d, %+v", tt.name, got, missing, tt.want, tt.missing)
		}
	}
	if read != 5 {
		t.Errorf("the names of all fonts were read %d times, want once for each choice", read)
	}
}

func TestTextWidth(t *testing.T) {
	f := testFonts(t)
	if got := f.width("ab漢", true); got != 3 {
		t.Errorf("got %v, want 3", got)
	}
	f.use(Fonts{Latin: "Test Wide"})
	f.readAll = func(db *svg.FontDatabase) { db.LoadFontsFS(os.DirFS("testdata"), ".") }
	if got := f.width("ab漢", false); got != 5 {
		t.Errorf("in a wide font: got %v, want 5", got)
	}
}
