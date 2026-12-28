package draw

import (
	"image"
	"slices"
)

// Place is a rectangle of the screen that can be pressed. Target says what
// that means, in a type of whoever drew it.
type Place struct {
	X, Y, W, H int
	Target     any
}

// Places are what can be pressed, in the coordinates of what they were drawn
// in. The code that draws a thing adds its place in the same step, so a press
// cannot find anything but what is seen there.
type Places []Place

// Move is p where its drawing starts at column x and row y of a larger one.
func (p Places) Move(x, y int) Places {
	out := make(Places, len(p))
	for i, pl := range p {
		pl.X += x
		pl.Y += y
		out[i] = pl
	}
	return out
}

// Hit is a place that was pressed, and where in it.
type Hit struct {
	Target any
	X, Y   int
}

// View is a part of the screen as it is now: its lines, and what can be pressed
// from its top left corner.
type View struct {
	Lines  []Line
	Places Places
	Images []Image
}

// Image is an image on the screen. The terminal has it over the text, so what is
// to be read has to be kept free of it: see Cover.
type Image struct {
	Image *image.RGBA
	Box   image.Rectangle   // the cells that all of it takes, also off the screen
	Parts []image.Rectangle // those where it is seen
	Of    any               // what it shows, in a type of whoever put it there
}

// Move is i where the row that was the first is row y.
func (i Image) Move(y int) Image {
	i.Box = i.Box.Add(image.Pt(0, y))
	i.Parts = slices.Clone(i.Parts)
	for n, p := range i.Parts {
		i.Parts[n] = p.Add(image.Pt(0, y))
	}
	return i
}

// In is i where only what is in r is seen.
func (i Image) In(r image.Rectangle) Image {
	i.Parts = slices.Clone(i.Parts)
	for n, p := range i.Parts {
		i.Parts[n] = p.Intersect(r)
	}
	return i
}

// Cover keeps the images off a part of the screen, for what is drawn over them.
func (v *View) Cover(over image.Rectangle) {
	for n, i := range v.Images {
		var parts []image.Rectangle
		for _, p := range i.Parts {
			cut := p.Intersect(over)
			if cut.Empty() {
				parts = append(parts, p)
				continue
			}
			for _, rest := range []image.Rectangle{
				{Min: p.Min, Max: image.Pt(p.Max.X, cut.Min.Y)},
				{Min: image.Pt(p.Min.X, cut.Min.Y), Max: image.Pt(cut.Min.X, cut.Max.Y)},
				{Min: image.Pt(cut.Max.X, cut.Min.Y), Max: image.Pt(p.Max.X, cut.Max.Y)},
				{Min: image.Pt(p.Min.X, cut.Max.Y), Max: p.Max},
			} {
				if !rest.Empty() {
					parts = append(parts, rest)
				}
			}
		}
		v.Images[n].Parts = parts
	}
}

// At is what is pressed at column x and row y. Of places over each other it
// is the last, as what is drawn last is seen: a popup adds a place for all of
// itself, and then its buttons. Where there is none, Target is nil.
func (p Places) At(x, y int) Hit {
	for _, pl := range slices.Backward(p) {
		if x >= pl.X && x < pl.X+pl.W && y >= pl.Y && y < pl.Y+pl.H {
			return Hit{Target: pl.Target, X: x - pl.X, Y: y - pl.Y}
		}
	}
	return Hit{}
}
