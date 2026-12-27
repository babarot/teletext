package render

import (
	"bytes"
	"errors"

	"github.com/xo/okage"
	"github.com/xo/okage/svg"
)

const brokenSVG = Failure("The SVG image is broken")

// svg draws an SVG image. Mermaid diagrams come through here as well.
func (im *images) svg(r Request, data []byte) (Picture, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	if len(bytes.TrimLeft(data, " \t\r\n")) == 0 || bytes.TrimLeft(data, " \t\r\n")[0] != '<' {
		return Picture{}, notImage // compressed ones too: they can hold any amount
	}
	if _, err := svg.ReadDimensions(data); err != nil {
		if errors.Is(err, okage.ErrXMLNoRootNode) || !bytes.Contains(data, []byte("<svg")) {
			return Picture{}, notImage
		}
		return Picture{}, brokenSVG
	}
	im.fonts.use(r.Fonts)
	tree, err := svg.FromData(data, svgOptions(im.fonts)...)
	if err != nil {
		return Picture{}, brokenSVG
	}
	w, h := tree.Size().Width(), tree.Size().Height()
	size := r.size(float64(w), float64(h))
	pixels := drawn(size)
	pixmap, ok := okage.NewPixmap(uint32(pixels.X), uint32(pixels.Y))
	if !ok {
		return Picture{}, brokenSVG
	}
	canvas := pixmap.AsMut()
	svg.Render(tree, okage.TransformFromScale(float32(pixels.X)/w, float32(pixels.Y)/h), &canvas)
	return Picture{Image: pixmap.AsRGBA(), Size: size, Missing: im.fonts.missing}, nil
}

// svgOptions keep an SVG to itself. It may have images inside it, as the
// logos of badges are, but it leads to no file and no address: left alone, the
// renderer opens any file that is named.
func svgOptions(fonts *fonts) []svg.Option {
	left := MaxPixels // for all the images inside
	var opts []svg.Option
	opts = []svg.Option{
		svg.WithFontResolver(fonts),
		svg.WithImageHrefResolver(svg.ImageHrefResolver{
			ResolveString: func(string) (svg.ImageKind, bool) { return nil, false },
			// The type it says it is of is not looked at. The renderer would
			// find the size of an SVG that calls itself a PNG with options of
			// its own, which open files.
			ResolveData: func(_ string, data []byte) (svg.ImageKind, bool) {
				f, ok := formatOf(data)
				if !ok {
					if bytes.HasPrefix(data, []byte{0x1f, 0x8b}) {
						return nil, false // compressed: it can hold any amount
					}
					tree, err := svg.FromDataNested(data, opts...)
					return svg.ImageKindSVG{Tree: tree}, err == nil
				}
				size, err := f.pixels(data)
				if err != nil || size.X*size.Y > left {
					return nil, false
				}
				left -= size.X * size.Y
				switch f.name {
				case "PNG":
					return svg.ImageKindPNG(data), true
				case "JPEG":
					return svg.ImageKindJPEG(data), true
				case "GIF":
					return svg.ImageKindGIF(data), true
				case "WebP":
					return svg.ImageKindWEBP(data), true
				}
				return nil, false
			},
		}),
	}
	return opts
}
