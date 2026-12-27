package render

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"

	"golang.org/x/image/webp"
)

// notImage is told of what is none of the formats.
const notImage = Failure("Not a PNG, JPEG, GIF, WebP or SVG image")

// images draws image files.
type images struct{ fonts *fonts }

// format is a format of pixels. The functions are called by name, and not
// through image.Decode: a package can add a format to that by being imported,
// and the SVG renderer does, reading any file that an SVG names.
type format struct {
	name   string
	magic  string // what a file starts with; a ? is any byte
	config func(io.Reader) (image.Config, error)
	decode func(io.Reader) (image.Image, error)
}

func formats() []format {
	return []format{
		{"PNG", "\x89PNG\r\n\x1a\n", png.DecodeConfig, png.Decode},
		{"JPEG", "\xff\xd8\xff", jpeg.DecodeConfig, jpeg.Decode},
		{"GIF", "GIF8?a", gif.DecodeConfig, gif.Decode}, // Decode gives the first frame
		{"WebP", "RIFF????WEBP", webp.DecodeConfig, webp.Decode},
	}
}

func formatOf(data []byte) (format, bool) {
	for _, f := range formats() {
		if matches(data, f.magic) {
			return f, true
		}
	}
	return format{}, false
}

func matches(data []byte, magic string) bool {
	if len(data) < len(magic) {
		return false
	}
	for i := range len(magic) {
		if magic[i] != '?' && magic[i] != data[i] {
			return false
		}
	}
	return true
}

func (f format) broken() Failure { return Failure("The " + f.name + " image is broken") }

// pixels is the size of the image, which is no more than MaxPixels.
func (f format) pixels(data []byte) (image.Point, error) {
	c, err := f.config(bytes.NewReader(data))
	if err != nil || c.Width <= 0 || c.Height <= 0 {
		return image.Point{}, f.broken()
	}
	if c.Width > MaxPixels/c.Height {
		return image.Point{}, Failure(fmt.Sprintf("Too large: %d x %d pixels", c.Width, c.Height))
	}
	return image.Pt(c.Width, c.Height), nil
}

func (im *images) draw(r Request, data []byte) (Picture, error) {
	f, ok := formatOf(data)
	if !ok {
		return im.svg(r, data)
	}
	if f.name == "WebP" && isAnimated(data) {
		return Picture{}, Failure("Animated WebP is not supported")
	}
	full, err := f.pixels(data)
	if err != nil {
		return Picture{}, err
	}
	src, err := f.decode(bytes.NewReader(data))
	if err != nil {
		return Picture{}, f.broken()
	}
	if b := src.Bounds(); b != (image.Rectangle{Max: full}) {
		// A frame of a GIF can be a part of the image
		all := image.NewRGBA(image.Rectangle{Max: full})
		draw.Draw(all, b, src, b.Min, draw.Src)
		src = all
	}
	turn := upright
	if f.name == "JPEG" {
		turn = orientation(data)
	}
	size := r.size(float64(turn.swap(full).X), float64(turn.swap(full).Y))
	// The size it has before it is turned
	to := turn.swap(drawn(size))
	to = image.Pt(min(to.X, full.X), min(to.Y, full.Y))
	return Picture{Image: turn.apply(shrink(src, to)), Size: size}, nil
}

// isAnimated reads the flag of a WebP file that has more than one image. The
// decoder knows only files of one.
func isAnimated(data []byte) bool {
	return matches(data, "RIFF????WEBPVP8X?????") && data[20]&(1<<1) != 0
}

// shrink makes src smaller, to a size that is no larger in either direction.
// Each pixel is the average of the part of src it stands for. It reads a row
// at a time, so it needs little memory besides the result.
func shrink(src image.Image, to image.Point) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rectangle{Max: to})
	if to == b.Size() {
		draw.Draw(out, out.Rect, src, b.Min, draw.Src)
		return out
	}
	row := image.NewRGBA(image.Rect(0, 0, w, 1))
	across := make([]uint64, 4*to.X) // row at the new width, each value times w
	down := make([]uint64, 4*to.X)   // the same, added up over the rows of one new row, times h
	area := uint64(w) * uint64(h)
	for y := range h {
		draw.Draw(row, row.Rect, src, image.Pt(b.Min.X, b.Min.Y+y), draw.Src)
		clear(across)
		for x := range w {
			p := row.Pix[4*x : 4*x+4 : 4*x+4]
			spread(x, to.X, w, func(i, weight int) {
				a := across[4*i : 4*i+4 : 4*i+4]
				a[0] += uint64(p[0]) * uint64(weight)
				a[1] += uint64(p[1]) * uint64(weight)
				a[2] += uint64(p[2]) * uint64(weight)
				a[3] += uint64(p[3]) * uint64(weight)
			})
		}
		spread(y, to.Y, h, func(j, weight int) {
			for i, v := range across {
				down[i] += v * uint64(weight)
			}
			if (y+1)*to.Y < (j+1)*h {
				return
			}
			line := out.Pix[j*out.Stride:]
			for i, v := range down {
				line[i] = uint8((v + area/2) / area)
			}
			clear(down)
		})
	}
	return out
}

// spread calls f with the new pixels that pixel i of from becomes a part of,
// when from pixels become to, and how much of each, of from in all. These are
// one or two, since to is not more than from.
func spread(i, to, from int, f func(i, weight int)) {
	start, end := i*to, (i+1)*to
	first := start / from
	if edge := (first + 1) * from; end > edge {
		f(first, edge-start)
		f(first+1, end-edge)
		return
	}
	f(first, end-start)
}

// turn is how a photo has to be turned, by the numbers of EXIF: 1 to 8.
type turn int

const upright turn = 1

// swap is a size with its sides changed over when t turns by a quarter.
func (t turn) swap(p image.Point) image.Point {
	if t >= 5 {
		return image.Pt(p.Y, p.X)
	}
	return p
}

func (t turn) apply(src *image.RGBA) *image.RGBA {
	if t == upright {
		return src
	}
	size := src.Rect.Size()
	out := image.NewRGBA(image.Rectangle{Max: t.swap(size)})
	w, h := size.X-1, size.Y-1
	for y := range size.Y {
		for x := range size.X {
			var to image.Point
			switch t {
			case 2:
				to = image.Pt(w-x, y)
			case 3:
				to = image.Pt(w-x, h-y)
			case 4:
				to = image.Pt(x, h-y)
			case 5:
				to = image.Pt(y, x)
			case 6:
				to = image.Pt(h-y, x)
			case 7:
				to = image.Pt(h-y, w-x)
			case 8:
				to = image.Pt(y, w-x)
			}
			copy(out.Pix[out.PixOffset(to.X, to.Y):][:4], src.Pix[src.PixOffset(x, y):][:4])
		}
	}
	return out
}

// orientation reads how the camera was held from a JPEG file. Whatever is
// not as it should be counts as upright.
func orientation(data []byte) turn {
	data = data[2:]
	for len(data) >= 4 && data[0] == 0xff && data[1] != 0xda { // up to the pixels
		size := int(binary.BigEndian.Uint16(data[2:]))
		if size < 2 || len(data) < 2+size {
			break
		}
		if exif, ok := bytes.CutPrefix(data[4:2+size], []byte("Exif\x00\x00")); ok && data[1] == 0xe1 {
			return exifOrientation(exif)
		}
		data = data[2+size:]
	}
	return upright
}

func exifOrientation(tiff []byte) turn {
	var order binary.ByteOrder = binary.BigEndian
	if len(tiff) < 8 {
		return upright
	}
	if string(tiff[:2]) == "II" {
		order = binary.LittleEndian
	}
	at := int64(order.Uint32(tiff[4:]))
	if at+2 > int64(len(tiff)) {
		return upright
	}
	fields := tiff[at:]
	n := int(order.Uint16(fields))
	fields = fields[2:]
	for ; n > 0 && len(fields) >= 12; n, fields = n-1, fields[12:] {
		const tag, short = 0x0112, 3
		if order.Uint16(fields) != tag {
			continue
		}
		if v := turn(order.Uint16(fields[8:])); order.Uint16(fields[2:]) == short && v >= 1 && v <= 8 {
			return v
		}
		break
	}
	return upright
}
