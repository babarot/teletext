package render

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/xo/okage/svg"
)

// fonts are the fonts that text in a picture is drawn with. Reading every font
// of the system takes a while and a lot of memory, so there are a few to begin
// with, read once when the first text comes: one for Latin letters and one for
// Japanese. The rest is read when a character is in none of them.
//
// It is the font resolver of the SVG renderer, which asks it from one
// goroutine.
type fonts struct {
	latin, japanese []face
	dirs            func() []string         // where fonts are
	readAll         func(*svg.FontDatabase) // reads every font of the system

	db       *svg.FontDatabase // nil until the first text
	japan    string            // the family of the Japanese font, if there is one
	complete bool              // readAll was called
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
	dirs := f.dirs()
	if family := f.read(f.latin, dirs); family != "" {
		f.db.SetSerifFamily(family)
		f.db.SetSansSerifFamily(family)
		f.db.SetMonospaceFamily(family)
		f.db.SetCursiveFamily(family)
		f.db.SetFantasyFamily(family)
	} else {
		f.all()
	}
	f.japan = f.read(f.japanese, dirs)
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
			if key, ok := f.query(name, want); ok {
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
	if key, ok := f.query(f.japan, want); f.japan != "" && ok && !slices.Contains(used, key) {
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

func (f *fonts) query(family string, want *svg.Font) (svg.FontKey, bool) {
	return f.db.Query(svg.FontQuery{
		Families: []svg.FontFamily{{Kind: svg.FontFamilyNamed, Name: family}},
		Weight:   want.Weight(),
		Stretch:  want.Stretch(),
		Style:    want.Style(),
	})
}

// Load gives a font that was chosen.
func (f *fonts) Load(key svg.FontKey) (svg.FontData, bool) { return f.db.Load(key) }
