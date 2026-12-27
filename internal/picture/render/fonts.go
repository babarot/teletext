package render

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/xo/okage/svg"
	"github.com/xo/okage/typesetting/font"
)

// fonts are the fonts that text in a picture is drawn with. Reading every font
// of the system takes a while and a lot of memory, so there are a few to begin
// with, read once when the first text comes: one for Latin letters and one for
// Japanese. The rest is read when a character is in none of them. The names of
// all are read as well when the user chose a font, by its name.
//
// It is the font resolver of the SVG renderer, which asks it from one
// goroutine.
type fonts struct {
	latin, japanese []face
	dirs            func() []string         // where fonts are
	readAll         func(*svg.FontDatabase) // reads every font of the system

	chosen Fonts // by the user
	loaded
}

// loaded is what there is once the first text came.
type loaded struct {
	db       *svg.FontDatabase // nil until then
	main     string            // the family of the Latin font, if there is one
	japan    string            // that of the Japanese one
	missing  Missing
	complete bool // readAll was called
	advances map[glyph]float64
}

type glyph struct {
	char rune
	bold bool
}

// use has the text from now on drawn with the fonts of chosen.
func (f *fonts) use(chosen Fonts) {
	if f.chosen != chosen {
		f.chosen, f.loaded = chosen, loaded{}
	}
}

// face is a font to look for: the names of the files with its regular and bold
// weights. One file can have both.
type face []string

func newFonts() *fonts {
	return &fonts{
		latin: []face{
			{"Helvetica.ttc"},
			{"Arial.ttf", "Arial Bold.ttf"},
		},
		japanese: []face{
			{"IBMPlexSansJP-Regular.otf", "IBMPlexSansJP-Bold.otf"},
			{"IBMPlexSansJP-Regular.ttf", "IBMPlexSansJP-Bold.ttf"},
			{"ヒラギノ角ゴシック W3.ttc", "ヒラギノ角ゴシック W6.ttc"},
		},
		dirs:    fontDirs,
		readAll: (*svg.FontDatabase).LoadOSFonts,
	}
}

// fontDirs are the folders with fonts and those in them.
func fontDirs() []string {
	roots := []string{"/Library/Fonts", "/System/Library/Fonts", "/usr/local/share/fonts", "/usr/share/fonts"}
	if home, err := os.UserHomeDir(); err == nil {
		roots = append([]string{
			filepath.Join(home, "Library/Fonts"), filepath.Join(home, ".local/share/fonts"), filepath.Join(home, ".fonts"),
		}, roots...)
	}
	var out []string
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		out = append(out, dir)
		for _, e := range entries {
			if depth == 0 || !e.IsDir() && e.Type()&os.ModeSymlink == 0 {
				continue
			}
			// A link can lead to a folder
			sub := filepath.Join(dir, e.Name())
			if info, err := os.Stat(sub); err == nil && info.IsDir() {
				walk(sub, depth-1)
			}
		}
	}
	for _, r := range roots {
		walk(r, 3)
	}
	return out
}

func (f *fonts) start() {
	if f.db != nil {
		return
	}
	f.db = svg.NewFontDatabase()
	if f.chosen != (Fonts{}) {
		names := svg.NewFontDatabase() // it reads no more than the names yet
		f.readAll(names)
		f.main, f.missing.Latin = f.take(names, f.chosen.Latin)
		f.japan, f.missing.Japanese = f.take(names, f.chosen.Japanese)
	}
	dirs := f.dirs()
	if f.main == "" {
		f.main = f.read(f.latin, dirs)
	}
	if f.main != "" {
		f.db.SetSerifFamily(f.main)
		f.db.SetSansSerifFamily(f.main)
		f.db.SetMonospaceFamily(f.main)
		f.db.SetCursiveFamily(f.main)
		f.db.SetFantasyFamily(f.main)
	} else {
		f.all()
	}
	if f.japan == "" {
		f.japan = f.read(f.japanese, dirs)
	}
}

// take takes the fonts of a family out of all there are, and returns the name
// to ask for it by.
func (f *fonts) take(all *svg.FontDatabase, name string) (family string, missing bool) {
	if name == "" {
		return "", false
	}
	for info := range all.Faces() {
		if slices.ContainsFunc(info.Families, func(n svg.FontFamilyName) bool { return strings.EqualFold(n.Name, name) }) {
			f.db.PushFaceInfo(*info)
			family = info.Families[0].Name
		}
	}
	return family, family == ""
}

// read reads the first of faces that is there, and returns its family.
func (f *fonts) read(faces []face, dirs []string) string {
	for _, names := range faces {
		family := ""
		for _, name := range names {
			// Joined to each folder, and not looked up in a list of names:
			// the file system knows the two ways to write a Japanese name
			for _, dir := range dirs {
				data, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					continue
				}
				if keys := f.db.LoadFontData(data); len(keys) > 0 {
					if info, ok := f.db.Face(keys[0]); ok && family == "" && len(info.Families) > 0 {
						family = info.Families[0].Name
					}
					break
				}
			}
		}
		if family != "" {
			return family
		}
	}
	return ""
}

// all reads every font there is, once. The renderer keeps the keys of the
// fonts it has seen, which stay the same.
func (f *fonts) all() bool {
	if f.complete {
		return false
	}
	f.complete = true
	f.readAll(f.db)
	return true
}

// SelectFont chooses the font for text by what the SVG asks for.
func (f *fonts) SelectFont(want *svg.Font) (svg.FontKey, bool) {
	f.start()
	if key, ok := f.db.SelectFont(want); ok {
		return key, true
	}
	// None is installed under a name that is known
	f.all()
	for _, names := range [][]string{svg.SansSerifCandidates, svg.SerifCandidates} {
		for _, name := range names {
			if key, ok := f.query(name, looks(want)); ok {
				return key, true
			}
		}
	}
	for info := range f.db.Faces() {
		return info.ID, true
	}
	return 0, false
}

// SelectFallback chooses the font for a character that those in used do not
// have.
func (f *fonts) SelectFallback(c rune, want *svg.Font, used []svg.FontKey) (svg.FontKey, bool) {
	f.start()
	// The database would take the regular weight for bold text as well
	if key, ok := f.query(f.japan, looks(want)); f.japan != "" && ok && !slices.Contains(used, key) {
		if _, ok := f.db.NominalGlyph(key, c); ok {
			return key, true
		}
	}
	key, ok := f.db.SelectFallback(c, want, used)
	if !ok && f.all() {
		key, ok = f.db.SelectFallback(c, want, used)
	}
	return key, ok
}

func (f *fonts) query(family string, q svg.FontQuery) (svg.FontKey, bool) {
	q.Families = []svg.FontFamily{{Kind: svg.FontFamilyNamed, Name: family}}
	return f.db.Query(q)
}

// looks asks for the weight and the style of want, in whatever family.
func looks(want *svg.Font) svg.FontQuery {
	return svg.FontQuery{Weight: want.Weight(), Stretch: want.Stretch(), Style: want.Style()}
}

// width is how wide text is at a size of 1, in the fonts it is drawn with. It
// has no regard for pairs of letters that are set closer.
func (f *fonts) width(text string, bold bool) float64 {
	f.start()
	if f.advances == nil {
		f.advances = map[glyph]float64{}
	}
	sum := 0.0
	for _, c := range text {
		g := glyph{c, bold}
		w, ok := f.advances[g]
		if !ok {
			w = f.advance(g)
			f.advances[g] = w
		}
		sum += w
	}
	return sum
}

func (f *fonts) advance(g glyph) float64 {
	face := f.face(g)
	if face == nil {
		return 1
	}
	id, _ := face.NominalGlyph(g.char)
	return float64(face.HorizontalAdvance(id)) / float64(face.Upem())
}

// face is the font that has a character, and nil when none does.
func (f *fonts) face(g glyph) *font.Face {
	f.start()
	weight := uint16(400)
	if g.bold {
		weight = 700
	}
	q := svg.FontQuery{Weight: weight, Stretch: svg.FontStretchNormal}
	first, known := f.query(f.main, q)
	for _, family := range []string{f.main, f.japan} {
		if key, ok := f.query(family, q); ok {
			if _, ok := f.db.NominalGlyph(key, g.char); ok {
				return f.open(key, weight)
			}
		}
	}
	if !known {
		return nil
	}
	key, ok := f.db.SelectFallback(g.char, nil, []svg.FontKey{first})
	if !ok && f.all() {
		key, ok = f.db.SelectFallback(g.char, nil, []svg.FontKey{first})
	}
	if !ok {
		return nil
	}
	return f.open(key, weight)
}

func (f *fonts) open(key svg.FontKey, weight uint16) *font.Face {
	face, ok := f.db.NewFace(key, []svg.FontVariation{{Tag: [4]byte{'w', 'g', 'h', 't'}, Value: float32(weight)}})
	if !ok {
		return nil
	}
	return face
}

// Load gives a font that was chosen.
func (f *fonts) Load(key svg.FontKey) (svg.FontData, bool) { return f.db.Load(key) }
