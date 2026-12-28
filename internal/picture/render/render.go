// Package render makes pictures into pixels. It is what runs in the drawing
// process: decoding an image or an SVG file that others made can take all the
// memory there is or never end, and only a process of its own can be stopped
// then. The viewer starts that process and talks to it through
// internal/picture; the two share the types here.
package render

import (
	"image"
	"image/color"
	"math"
)

// Limits of what is drawn.
const (
	// MaxPixels is how large an image may be, decoded: about 200 MB.
	MaxPixels = 50_000_000
	// MaxDrawn is how many pixels a picture is given back with at most, 64 MB,
	// whatever Request.Max allows.
	MaxDrawn = 16_000_000
	// MaxSource is how much the file of an image may hold.
	MaxSource = 100 << 20
	// MaxMemory is what the process may hold before it gives up.
	MaxMemory = 1 << 30
)

// The kinds of pictures.
const (
	KindImage   = "image"   // a PNG, JPEG, GIF, WebP or SVG image
	KindMermaid = "mermaid" // a diagram, from its text
	// KindMath is a formula of its own, in TeX, and KindInlineMath one in a
	// sentence, which is given as high as a line, or not at all when it cannot
	// be read then.
	KindMath       = "math"
	KindInlineMath = "inline-math"
)

// Request asks for a picture. Everything the pixels depend on is in it, or in
// what its Source leads to, so that a picture can be known by its request.
type Request struct {
	Kind string `json:"kind"`
	// Source is what to draw. It is sent apart from the rest.
	Source Source `json:"-"`
	// Scale is how many pixels of the screen one pixel of the source takes.
	Scale float64 `json:"scale"`
	// Width is the width the document asks for, in pixels of the source, and 0
	// when it asks for none.
	Width int `json:"width,omitempty"`
	// Max is the room there is, in pixels of the screen.
	Max image.Point `json:"max"`
	// Fonts are the fonts for the text in it.
	Fonts Fonts `json:"fonts"`
	// Colors are those of a diagram or a formula. An image has its own.
	Colors Colors `json:"colors"`
	// Cell is the size of a character of the terminal, for KindInlineMath. It
	// takes the place of Scale. An image in a line of text can have it too: one
	// that is up to half again as high is then drawn as high as that.
	Cell image.Point `json:"cell"`
	// Over is the ground to mix the pixels into that are half clear, for a
	// terminal that cannot show them. Those that are all clear stay so. Without
	// it, which is when it is clear itself, nothing is mixed.
	Over color.RGBA `json:"over"`
}

// Colors are what diagrams are drawn with, on a ground that is left clear. A
// formula has that of the text.
type Colors struct {
	Back       color.RGBA `json:"back"` // the ground it will be on
	Text       color.RGBA `json:"text"`
	Muted      color.RGBA `json:"muted"` // text that matters less
	Line       color.RGBA `json:"line"`
	Frame      color.RGBA `json:"frame"`
	Surface    color.RGBA `json:"surface"`    // of a box
	SurfaceAlt color.RGBA `json:"surfaceAlt"` // of what holds boxes
}

// Fonts are the families that the user chose. An empty one is chosen here.
type Fonts struct {
	Latin    string `json:"latin,omitempty"`
	Japanese string `json:"japanese,omitempty"` // for what Latin does not have
}

// Missing tells which of the Fonts asked for are not on this computer.
// Others were taken in their place.
type Missing struct {
	Latin    bool `json:"latin,omitempty"`
	Japanese bool `json:"japanese,omitempty"`
}

// Source is what a picture is made from: one of Data, File and URL.
type Source struct {
	// Data is the source itself.
	Data string
	// File is the absolute path of a file. Only the drawing process touches
	// it, since even looking at a file can take forever.
	File string
	// URL is an address on the web.
	URL string
	// Reading tells apart the readings of the document that names File: a new
	// one has the file read again.
	Reading int
}

// Picture is what was drawn.
type Picture struct {
	// Image has the pixels, with fewer than Size when the source has fewer
	// or Size is very large. The terminal makes them larger.
	Image *image.RGBA
	// Size is how large to show it, in pixels of the screen.
	Size image.Point
	// Missing is set for a picture with text only: fonts are not looked for
	// before they are needed.
	Missing Missing
}

// Failure is a reason not to draw something, for the reader of the document.
type Failure string

func (f Failure) Error() string { return string(f) }

// Draw draws one kind of picture from its source.
type Draw func(r Request, source []byte) (Picture, error)

// Kinds are the kinds there are. What a kind keeps for the next picture, such
// as the fonts, lives as long as the map.
func Kinds() map[string]Draw {
	fonts := newFonts()
	images := &images{fonts: fonts}
	formulas := &formulas{fonts: fonts}
	return map[string]Draw{
		KindImage:      images.draw,
		KindMermaid:    (&mermaid{images: images}).draw,
		KindMath:       formulas.display,
		KindInlineMath: formulas.inline,
	}
}

// size is how large to show a source of w by h pixels: as large as r asks,
// made smaller to fit in r.Max.
func (r Request) size(w, h float64) image.Point {
	scale := r.Scale
	if !(scale > 0) || math.IsInf(scale, 0) {
		scale = 1
	}
	if r.Width > 0 {
		scale *= float64(r.Width) / w
	}
	w, h = w*scale, h*scale
	f := min(1, float64(max(r.Max.X, 1))/w, float64(max(r.Max.Y, 1))/h)
	side := func(v float64, most int) int { return min(max(int(math.Round(v*f)), 1), max(most, 1)) }
	is := image.Pt(side(w, r.Max.X), side(h, r.Max.Y))
	if line := r.Cell.Y; is.Y > line && 2*is.Y <= 3*line {
		is = image.Pt(max(int(math.Round(float64(is.X)*float64(line)/float64(is.Y))), 1), line)
	}
	return is
}

// over mixes the pixels of img that are half clear into ground.
func over(img *image.RGBA, ground color.RGBA) {
	for y := range img.Rect.Dy() {
		row := img.Pix[y*img.Stride:][:4*img.Rect.Dx()]
		for x := 0; x < len(row); x += 4 {
			p := row[x : x+4 : x+4]
			if p[3] == 0 || p[3] == 0xff {
				continue
			}
			rest := 0xff - uint32(p[3])
			for i, c := range [...]uint8{ground.R, ground.G, ground.B} {
				p[i] = uint8(min(uint32(p[i])+(uint32(c)*rest+0x7f)/0xff, 0xff)) //nolint:gosec // it is no more
			}
			p[3] = 0xff
		}
	}
}

// drawn is size, or smaller where that would be more than MaxDrawn pixels.
func drawn(size image.Point) image.Point {
	n := float64(size.X) * float64(size.Y)
	if n <= MaxDrawn {
		return size
	}
	f := math.Sqrt(MaxDrawn / n)
	x := min(max(int(float64(size.X)*f), 1), MaxDrawn)
	return image.Pt(x, min(max(int(float64(size.Y)*f), 1), MaxDrawn/x))
}
