package tui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"math"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// canvas is a picture to be sent: its pixels, the box of cells it goes in, and how
// many pixels that is to be made of.
type canvas struct {
	img        *image.RGBA
	cols, rows int
	cell       image.Point
	size       image.Point
}

// draw makes the pixels just as Bubble Tea would, which does the images of the other
// protocols: as large as fits, on whole cells, and each pixel the average of up to
// 3 by 3 of the picture.
func (c canvas) draw() *image.NRGBA {
	w, h := c.size.X, c.size.Y
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	sw, sh := float64(c.img.Rect.Dx()), float64(c.img.Rect.Dy())
	if w <= 0 || h <= 0 || sw <= 0 || sh <= 0 {
		return dst
	}
	px, py := float64(w)/float64(c.cols), float64(h)/float64(c.rows)
	aspect := (float64(c.cell.X) * py) / (float64(c.cell.Y) * px) // of a pixel of dst, 1 at the full size
	scale := min(float64(w)*aspect/sw, float64(h)/sh)
	dw, dh := sw*scale/aspect, sh*scale
	dx := math.Floor(max((float64(w)-dw)/2, 0)/px) * px
	dy := math.Floor(max((float64(h)-dh)/2, 0)/py) * py
	xs, ys := samples(w, dx, dw, sw), samples(h, dy, dh, sh)
	for y, rows := range ys {
		out := dst.Pix[y*dst.Stride:]
		for x, cols := range xs {
			var r, g, b, a, n uint32
			for _, sy := range rows {
				for _, sx := range cols {
					if sx < 0 || sy < 0 {
						continue
					}
					at := sy*c.img.Stride + 4*sx
					p := c.img.Pix[at : at+4 : at+4]
					r, g, b, a, n = r+uint32(p[0]), g+uint32(p[1]), b+uint32(p[2]), a+uint32(p[3]), n+1
				}
			}
			if a == 0 {
				continue
			}
			q := out[4*x : 4*x+4 : 4*x+4]
			q[0], q[1], q[2], q[3] = uint8(r*0xff/a), uint8(g*0xff/a), uint8(b*0xff/a), uint8(a*0x101/n>>8) //nolint:gosec // at most 0xff
		}
	}
	return dst
}

// samples are the pixels of a picture that each of n pixels is made of, along one side
// of it: -1 is none. The picture has size pixels, and takes long pixels from start on.
func samples(n int, start, long, size float64) [][]int {
	f := size / long
	each := min(max(int(math.Ceil(f)), 1), 3)
	from, to := int(math.Floor(start)), min(int(math.Ceil(start+long)), n)
	all, out := make([]int, n*each), make([][]int, n)
	for i := range n {
		out[i] = all[i*each : (i+1)*each]
		for j := range each {
			out[i][j] = -1
			if at := (float64(i) - start + (float64(j)+0.5)/float64(each)) * f; i >= from && i < to && at >= 0 && at < size {
				out[i][j] = int(at)
			}
		}
	}
	return out
}

// upload are the commands that send a picture and put it on the tiles of its box.
func (c canvas) upload(id int, wrap func(string) string) []string {
	var file bytes.Buffer
	// Faster by half than the usual way, and larger by a tenth or less
	_ = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&file, c.draw())
	data := make([]byte, base64.StdEncoding.EncodedLen(file.Len()))
	base64.StdEncoding.Encode(data, file.Bytes())
	options := (&kitty.Options{
		Action: kitty.TransmitAndPut, ID: id, Quiet: 2, Format: kitty.PNG, VirtualPlacement: true, Columns: c.cols, Rows: c.rows,
	}).Options()
	var out []string
	for {
		n := min(len(data), kitty.MaxChunkSize)
		more := "m=1"
		if n == len(data) {
			more = "m=0"
		}
		out = append(out, wrap(ansi.KittyGraphics(data[:n], append(options, more)...)))
		if data, options = data[n:], nil; len(data) == 0 {
			return out
		}
	}
}
