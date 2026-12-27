package render

import (
	"errors"
	"image"
	"math"
	"reflect"
	"strings"

	"github.com/xo/okage"
	"github.com/xo/okage/texmath"
	"github.com/xo/okage/texmath/stixtwomath"
	"github.com/xo/okage/typesetting/font"
)

const (
	formulaMistake = Failure("The formula has a mistake")
	unknownCommand = Failure("The formula has an unknown command")
	formulaSize    = Failure("The formula is too large")
	noFormula      = Failure("The formula is empty")
	tooTall        = Failure("Too tall for a line")
	tooWide        = Failure("Too wide for a line")
)

const (
	// formulaEm is the size of the letters of a formula of its own, in pixels
	// of the source. Those of a diagram are 16.
	formulaEm = 20
	// margin is for the edges that lie between two pixels.
	margin = 1

	// The letters of a formula in a sentence are as large as those of the
	// terminal, and stand as high. Where these are is not known exactly: this
	// is how most fonts have it.
	lineEm   = 1 / 1.2 // of the height of a line
	baseline = 0.78    // the same, from its top
	// minShrink is how much smaller a formula may be made to fit in a line,
	// before it is too small to read.
	minShrink = 0.6

	// spaces defines the names of spaces that the library does not know, with
	// those it does. It goes before each formula, so that one that defines such
	// a name itself has its own. Each stands for one argument, as \enspace in
	// braces.
	spaces = `\def\space{\ }\def\nobreakspace{\ }\def\thinspace{\,}\def\medspace{\:}\def\>{\:}\def\thickspace{\;}\def\enspace{{\mkern9mu}}`
)

// formulas draws math.
type formulas struct{ fonts *fonts }

// formula is one laid out, with the baseline at 0 and y going down.
type formula struct {
	box                      *texmath.Box
	left, top, right, bottom float64 // around all of it
}

func (d *formulas) lay(r Request, source []byte, em float64, style texmath.Style) (formula, error) {
	d.fonts.use(r.Fonts)
	stix, err := stixtwomath.Font()
	if err != nil {
		return formula{}, err
	}
	face := font.NewFace(stix)
	tree, err := texmath.Parse(spaces + string(source))
	if err != nil {
		return formula{}, formulaFailure(err)
	}
	others := others{face: face}
	node := others.node(tree)
	options := []texmath.Option{texmath.WithColor(okage.ColorFromRGBA8(r.Colors.Text.R, r.Colors.Text.G, r.Colors.Text.B, 255))}
	if c := others.first; c != 0 {
		regular, bold := d.fonts.face(glyph{c, false}), d.fonts.face(glyph{c, true})
		options = append(options, texmath.WithTextFamily(othersFamily, regular, bold, regular, bold))
	}
	box, err := texmath.Layout(node, face, em, style, options...)
	if err != nil {
		return formula{}, formulaFailure(err)
	}
	ink := box.Path()
	if ink == nil {
		return formula{}, noFormula
	}
	b := ink.Bounds()
	f := formula{
		box:    box,
		left:   min(0, float64(b.Left())),
		right:  max(box.Width, float64(b.Right())),
		top:    float64(b.Top()),
		bottom: float64(b.Bottom()),
	}
	// Lengths and factors can be written that lead beyond any number
	if w, h := f.right-f.left, f.bottom-f.top; !(w > 0 && h > 0 && w < 1e7 && h < 1e7) {
		return formula{}, formulaSize
	}
	return f, nil
}

func formulaFailure(err error) error {
	switch {
	case errors.Is(err, okage.ErrTeXMathUnknownCommand):
		return unknownCommand
	case errors.Is(err, okage.ErrTeXMathSyntax):
		return formulaMistake
	case errors.Is(err, okage.ErrMathLimit):
		return formulaSize
	}
	return err
}

// paint draws f at a scale, with its origin at x and y.
func (f formula) paint(size image.Point, scaleX, scaleY, x, y float64) (*image.RGBA, error) {
	pixmap, ok := okage.NewPixmap(uint32(size.X), uint32(size.Y))
	if !ok {
		return nil, formulaSize
	}
	paint := okage.DefaultPaint()
	paint.AntiAlias = true
	f.box.Draw(pixmap, okage.TransformFromRow(float32(scaleX), 0, 0, float32(scaleY), float32(x), float32(y)), &paint)
	return pixmap.AsRGBA(), nil
}

// display draws a formula that stands by itself.
func (d *formulas) display(r Request, source []byte) (Picture, error) {
	f, err := d.lay(r, source, formulaEm, texmath.Display)
	if err != nil {
		return Picture{}, err
	}
	f.left, f.top, f.right, f.bottom = f.left-margin, f.top-margin, f.right+margin, f.bottom+margin
	w, h := f.right-f.left, f.bottom-f.top
	size := r.size(w, h)
	pixels := drawn(size)
	x, y := float64(pixels.X)/w, float64(pixels.Y)/h
	img, err := f.paint(pixels, x, y, -f.left*x, -f.top*y)
	return Picture{Image: img, Size: size, Missing: d.fonts.missing}, err
}

// inline draws a formula in a sentence. The picture is as high as a line and
// a whole number of characters wide.
func (d *formulas) inline(r Request, source []byte) (Picture, error) {
	cell := r.Cell
	if cell.X <= 0 || cell.Y <= 0 || cell.Y > r.Max.Y || cell.Y > MaxDrawn {
		return Picture{}, tooTall
	}
	height := float64(cell.Y)
	f, err := d.lay(r, source, height*lineEm, texmath.Text)
	if err != nil {
		return Picture{}, err
	}
	scale := min(1, height/(f.bottom-f.top))
	if scale < minShrink {
		return Picture{}, tooTall
	}
	width := (f.right - f.left) * scale
	columns := math.Ceil(width / float64(cell.X))
	if most := min(r.Max.X, MaxDrawn/cell.Y); columns*float64(cell.X) > float64(most) {
		return Picture{}, tooWide
	}
	size := image.Pt(int(columns)*cell.X, cell.Y)
	// Moved up or down as far as it needs to be
	y := min(max(math.Round(height*baseline), -f.top*scale), height-f.bottom*scale)
	x := (float64(size.X)-width)/2 - f.left*scale
	img, err := f.paint(size, scale, scale, x, y)
	return Picture{Image: img, Size: size, Missing: d.fonts.missing}, err
}

// othersFamily is the family of text that is drawn in another font.
const othersFamily = texmath.FamilySans

// others makes text of the characters that the font of formulas does not have,
// Japanese ones above all: text is what can be drawn in another font. They can
// be anywhere in a formula. It is done after the formula was read, since
// changing what is read would change where an argument ends.
type others struct {
	face  *font.Face
	first rune // that was found
}

func (o *others) lacks(c rune) bool {
	if c < 0x80 {
		return false
	}
	_, ok := o.face.NominalGlyph(c)
	return !ok
}

func (o *others) node(n texmath.Node) texmath.Node {
	switch n := n.(type) {
	case nil:
		return nil
	case texmath.TextRun:
		return o.text(n)
	case texmath.Atom:
		if strings.ContainsFunc(n.Text, o.lacks) {
			n.Body = o.text(texmath.TextRun{Text: n.Text, Bold: n.Variant == texmath.Bold || n.Variant == texmath.BoldItalic})
			n.Text = ""
			return n
		}
	}
	// There are some thirty types of nodes, and all that matters of the
	// others is that they have nodes in them
	v := reflect.New(reflect.TypeOf(n)).Elem()
	v.Set(reflect.ValueOf(n))
	o.inside(v)
	out, _ := reflect.TypeAssert[texmath.Node](v)
	return out
}

func (o *others) inside(v reflect.Value) {
	switch v.Kind() {
	case reflect.Interface:
		if n, ok := reflect.TypeAssert[texmath.Node](v); ok && v.CanSet() {
			v.Set(reflect.ValueOf(o.node(n)))
		}
	case reflect.Struct:
		for _, field := range v.Fields() {
			if field.CanSet() {
				o.inside(field)
			}
		}
	case reflect.Slice:
		for i := range v.Len() {
			o.inside(v.Index(i))
		}
	}
}

// text cuts a text where another font begins or ends.
func (o *others) text(t texmath.TextRun) texmath.Node {
	var out texmath.List
	from, other := 0, false
	add := func(to int) {
		if to > from {
			run := t
			run.Text = t.Text[from:to]
			if other {
				run.Family = othersFamily
			}
			out = append(out, run)
		}
		from = to
	}
	for i, c := range t.Text {
		if lacks := o.lacks(c); lacks != other {
			add(i)
			other = lacks
			if o.first == 0 {
				o.first = c
			}
		}
	}
	add(len(t.Text))
	if len(out) == 1 {
		return out[0]
	}
	return out
}
