package render

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
)

var (
	red   = color.RGBA{R: 255, A: 255}
	green = color.RGBA{G: 255, A: 255}
	blue  = color.RGBA{B: 255, A: 255}
	white = color.RGBA{255, 255, 255, 255}
	empty = color.RGBA{}
)

// quarters is an image of four parts, each with a color of its own.
func quarters(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, c := range []color.Color{red, green, blue, white} {
		at := image.Pt(i%2*w/2, i/2*h/2)
		draw.Draw(img, image.Rectangle{Min: at, Max: at.Add(image.Pt(w/2, h/2))}, image.NewUniform(c), image.Point{}, draw.Src)
	}
	return img
}

// corners are the colors a quarter into img from its corners: top left, top
// right, bottom left, bottom right.
func corners(img *image.RGBA) [4]color.RGBA {
	s := img.Rect.Size()
	at := func(x, y int) color.RGBA { return img.RGBAAt(s.X*x/4, s.Y*y/4) }
	return [4]color.RGBA{at(1, 1), at(3, 1), at(1, 3), at(3, 3)}
}

func near(a, b [4]color.RGBA) bool {
	for i := range a {
		for _, d := range [][2]uint8{{a[i].R, b[i].R}, {a[i].G, b[i].G}, {a[i].B, b[i].B}, {a[i].A, b[i].A}} {
			if math.Abs(float64(d[0])-float64(d[1])) > 8 {
				return false
			}
		}
	}
	return true
}

func encode(t *testing.T, f func(*bytes.Buffer) error) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := f(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	return encode(t, func(b *bytes.Buffer) error { return png.Encode(b, img) })
}

func jpegOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	return encode(t, func(b *bytes.Buffer) error { return jpeg.Encode(b, img, &jpeg.Options{Quality: 100}) })
}

// webpOf is quarters(32, 32) as a WebP file without loss, which Go cannot
// write.
func webpOf(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/quarters.webp")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func ask(w, h int) Request {
	return Request{Kind: KindImage, Scale: 1, Max: image.Pt(w, h)}
}

// drawImage draws with the fonts of the tests.
func drawImage(t *testing.T, r Request, data []byte) (Picture, error) {
	t.Helper()
	return (&images{fonts: testFonts(t)}).draw(r, data)
}

func TestFormats(t *testing.T) {
	img := quarters(32, 32)
	palette := image.NewPaletted(img.Rect, color.Palette{red, green, blue, white})
	draw.Draw(palette, img.Rect, img, image.Point{}, draw.Src)
	other := image.NewPaletted(img.Rect, color.Palette{color.Black})
	for name, data := range map[string][]byte{
		"WebP": webpOf(t),
		"PNG":  pngOf(t, img),
		"JPEG": jpegOf(t, img),
		"GIF": encode(t, func(b *bytes.Buffer) error {
			return gif.EncodeAll(b, &gif.GIF{Image: []*image.Paletted{palette, other}, Delay: []int{1, 1}})
		}),
		"SVG": []byte(`<?xml version="1.0"?><!-- a comment --><svg xmlns="http://www.w3.org/2000/svg" width="32" height="32">
			<path fill="#f00" d="M0 0h16v16H0z"/><path fill="#0f0" d="M16 0h16v16H16z"/>
			<path fill="#00f" d="M0 16h16v16H0z"/><path fill="#fff" d="M16 16h16v16H16z"/></svg>`),
	} {
		for _, r := range []Request{ask(100, 100), ask(16, 100)} {
			p, err := drawImage(t, r, data)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			side := min(32, r.Max.X)
			if p.Size != image.Pt(side, side) || p.Image.Rect.Size() != p.Size {
				t.Errorf("%s: size %v with %v pixels, want %d", name, p.Size, p.Image.Rect, side)
			}
			if got := corners(p.Image); !near(got, [4]color.RGBA{red, green, blue, white}) {
				t.Errorf("%s at %d: got %v", name, side, got)
			}
		}
	}
}

// The first frame of a GIF can cover a part of it only.
func TestGIFWithSmallFrame(t *testing.T) {
	frame := image.NewPaletted(image.Rect(16, 16, 32, 32), color.Palette{red})
	data := encode(t, func(b *bytes.Buffer) error {
		return gif.EncodeAll(b, &gif.GIF{Image: []*image.Paletted{frame}, Delay: []int{0}, Config: image.Config{Width: 32, Height: 32}})
	})
	p, err := drawImage(t, ask(100, 100), data)
	if err != nil {
		t.Fatal(err)
	}
	if got := corners(p.Image); got != [4]color.RGBA{empty, empty, empty, red} {
		t.Errorf("got %v", got)
	}
}

func TestSize(t *testing.T) {
	for _, tt := range []struct {
		name string
		r    Request
		w, h float64
		want image.Point
	}{
		{"as it is", Request{Scale: 1, Max: image.Pt(100, 100)}, 40, 20, image.Pt(40, 20)},
		{"larger", Request{Scale: 2, Max: image.Pt(100, 100)}, 40, 20, image.Pt(80, 40)},
		{"no wider than there is room", Request{Scale: 2, Max: image.Pt(60, 100)}, 40, 20, image.Pt(60, 30)},
		{"no higher than there is room", Request{Scale: 1, Max: image.Pt(100, 10)}, 40, 20, image.Pt(20, 10)},
		{"the width asked for", Request{Scale: 2, Width: 10, Max: image.Pt(100, 100)}, 40, 20, image.Pt(20, 10)},
		{"very flat", Request{Scale: 1, Max: image.Pt(100, 100)}, 100000, 1, image.Pt(100, 1)},
		{"no scale", Request{Max: image.Pt(100, 100)}, 40, 20, image.Pt(40, 20)},
		{"a scale that is no number", Request{Scale: math.NaN(), Max: image.Pt(100, 100)}, 40, 20, image.Pt(40, 20)},
		{"no room", Request{Scale: 1}, 40, 20, image.Pt(1, 1)},
		{"a little higher than a line", Request{Scale: 1, Max: image.Pt(100, 100), Cell: image.Pt(10, 20)}, 60, 30, image.Pt(40, 20)},
		{"that high once it is narrow enough", Request{Scale: 1, Max: image.Pt(200, 1000), Cell: image.Pt(10, 20)}, 800, 100, image.Pt(160, 20)},
		{"much higher than a line", Request{Scale: 1, Max: image.Pt(100, 100), Cell: image.Pt(10, 20)}, 62, 31, image.Pt(62, 31)},
		{"lower than a line", Request{Scale: 1, Max: image.Pt(100, 100), Cell: image.Pt(10, 20)}, 40, 10, image.Pt(40, 10)},
	} {
		if got := tt.r.size(tt.w, tt.h); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

// TestOver mixes only what is half clear: the ground of the terminal, which may be
// more than a color, stays to be seen through the rest.
func TestOver(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 1))
	for x, c := range []color.RGBA{{}, {0x80, 0, 0, 0x80}, {0, 0, 1, 1}, {1, 2, 3, 0xff}} {
		img.SetRGBA(x, 0, c)
	}
	draws := map[string]Draw{KindImage: func(Request, []byte) (Picture, error) {
		is := *img
		is.Pix = slices.Clone(img.Pix)
		return Picture{Image: &is, Size: img.Rect.Size()}, nil
	}}
	for _, tt := range []struct {
		over color.RGBA
		want [4]color.RGBA
	}{
		{color.RGBA{}, [4]color.RGBA{{}, {0x80, 0, 0, 0x80}, {0, 0, 1, 1}, {1, 2, 3, 0xff}}},
		{color.RGBA{0xff, 0xff, 0xff, 0xff}, [4]color.RGBA{{}, {0xff, 0x7f, 0x7f, 0xff}, {0xfe, 0xfe, 0xff, 0xff}, {1, 2, 3, 0xff}}},
		{color.RGBA{0, 0, 0, 0xff}, [4]color.RGBA{{}, {0x80, 0, 0, 0xff}, {0, 0, 1, 0xff}, {1, 2, 3, 0xff}}},
	} {
		p, failure := serve(draws, Request{Kind: KindImage, Over: tt.over}, nil)
		if failure != "" {
			t.Fatal(failure)
		}
		for x, want := range tt.want {
			if got := p.Image.RGBAAt(x, 0); got != want {
				t.Errorf("pixel %d over %v is %v, want %v", x, tt.over, got, want)
			}
		}
	}
}

func BenchmarkOver(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 4000, 4000)) // MaxDrawn
	for b.Loop() {
		b.StopTimer()
		for i := range img.Pix {
			img.Pix[i] = 0x40
		}
		b.StartTimer()
		over(img, color.RGBA{0xfa, 0xfa, 0xfa, 0xff})
	}
}

func TestDrawn(t *testing.T) {
	for _, size := range []image.Point{{4000, 4000}, {8000, 8000}, {1 << 20, 1 << 20}, {1 << 30, 1}, {1, 1 << 30}} {
		got := drawn(size)
		if got.X < 1 || got.Y < 1 || got.X > size.X || got.Y > size.Y || got.X*got.Y > MaxDrawn {
			t.Errorf("%v: got %v", size, got)
		}
	}
	if got := drawn(image.Pt(4000, 4000)); got != image.Pt(4000, 4000) {
		t.Errorf("one that fits became %v", got)
	}
}

// A small image is shown larger by the terminal, not sent larger.
func TestSmallImageStaysSmall(t *testing.T) {
	r := ask(1000, 1000)
	r.Scale = 10
	p, err := drawImage(t, r, pngOf(t, quarters(32, 32)))
	if err != nil {
		t.Fatal(err)
	}
	if p.Size != image.Pt(320, 320) || p.Image.Rect.Size() != image.Pt(32, 32) {
		t.Errorf("got %v with %v pixels", p.Size, p.Image.Rect)
	}
}

// hugePNG says that it is of w by h pixels and has none.
func hugePNG(w, h uint32) []byte {
	head := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32([]byte("IHDR"), w), h)
	head = append(head, 8, 6, 0, 0, 0)
	data := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0d"), head...)
	return binary.BigEndian.AppendUint32(data, crc32.ChecksumIEEE(head))
}

func TestRefuses(t *testing.T) {
	whole := pngOf(t, quarters(32, 32))
	for _, tt := range []struct {
		name string
		data []byte
		want Failure
	}{
		{"too many pixels", hugePNG(12000, 9000), "Too large: 12000 x 9000 pixels"},
		{"sides whose product is over 32 bits", hugePNG(65536, 65536), "Too large: 65536 x 65536 pixels"},
		{"an animated WebP", []byte("RIFF\x20\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x02\x00\x00\x00\x1f\x00\x00\x1f\x00\x00"), "Animated WebP is not supported"},
		{"half a PNG", whole[:len(whole)/2], "The PNG image is broken"},
		{"a PNG in name only", []byte("\x89PNG\r\n\x1a\nxxxxxxxxxxxxxxxxxxxxxxxxx"), "The PNG image is broken"},
		{"nothing", nil, notImage},
		{"text", []byte("hello"), notImage},
		{"a web page", []byte("<!DOCTYPE html><html><body>404</body></html>"), notImage},
		{"a compressed SVG", []byte("\x1f\x8b\x08"), notImage},
		{"a broken SVG", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><g>`), brokenSVG},
		{"an SVG of no size", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="0" height="0"/>`), brokenSVG},
	} {
		if _, err := drawImage(t, ask(100, 100), tt.data); !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, err, tt.want)
		}
	}
}

// TestShrink compares with the average worked out the plain way.
func TestShrink(t *testing.T) {
	src := image.NewRGBA(image.Rect(3, 5, 3+13, 5+11))
	rnd := rand.New(rand.NewPCG(1, 2))
	for i := range src.Pix {
		src.Pix[i] = uint8(rnd.Uint32())
	}
	for _, to := range []image.Point{{13, 11}, {5, 4}, {12, 10}, {1, 1}, {13, 3}, {6, 11}} {
		got := shrink(src, to)
		for y := range to.Y {
			for x := range to.X {
				for c := range 4 {
					var sum float64
					for sy := range 11 {
						for sx := range 13 {
							over := func(i, from, j, n int) float64 {
								a, b := float64(i)/float64(from), float64(i+1)/float64(from)
								return max(0, min(b, float64(j+1)/float64(n))-max(a, float64(j)/float64(n))) * float64(n)
							}
							sum += float64(src.Pix[src.PixOffset(3+sx, 5+sy)+c]) * over(sx, 13, x, to.X) * over(sy, 11, y, to.Y)
						}
					}
					if g := float64(got.Pix[got.PixOffset(x, y)+c]); math.Abs(g-sum) > 0.51 {
						t.Fatalf("to %v: pixel %d,%d,%d is %v, want %.2f", to, x, y, c, g, sum)
					}
				}
			}
		}
	}
}

// exif is a JPEG with the orientation v, in the byte order given.
func exif(data []byte, order binary.AppendByteOrder, v uint16) []byte {
	tiff := []byte("MM")
	if order.String() == "LittleEndian" {
		tiff = []byte("II")
	}
	tiff = order.AppendUint16(tiff, 42)
	tiff = order.AppendUint32(tiff, 8)
	tiff = order.AppendUint16(tiff, 2) // fields
	for _, f := range [][2]uint16{{0x0100, 7}, {0x0112, v}} {
		tiff = order.AppendUint16(tiff, f[0])
		tiff = order.AppendUint16(tiff, 3)
		tiff = order.AppendUint32(tiff, 1)
		tiff = order.AppendUint16(tiff, f[1])
		tiff = append(tiff, 0, 0)
	}
	return withExif(data, tiff)
}

func withExif(data, tiff []byte) []byte {
	seg := append([]byte("Exif\x00\x00"), tiff...)
	out := append([]byte{}, data[:2]...)
	out = append(out, 0xff, 0xe1)
	out = binary.BigEndian.AppendUint16(out, uint16(len(seg)+2))
	out = append(out, seg...)
	return append(out, data[2:]...)
}

func TestOrientation(t *testing.T) {
	photo := jpegOf(t, quarters(64, 32))
	for v, want := range map[uint16][4]color.RGBA{
		1: {red, green, blue, white},
		2: {green, red, white, blue},
		3: {white, blue, green, red},
		4: {blue, white, red, green},
		5: {red, blue, green, white},
		6: {blue, red, white, green},
		7: {white, green, blue, red},
		8: {green, white, red, blue},
		0: {red, green, blue, white}, // no such thing
		9: {red, green, blue, white},
	} {
		size := image.Pt(64, 32)
		if v >= 5 && v <= 8 {
			size = image.Pt(32, 64)
		}
		for _, order := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
			for _, scale := range []float64{1, 0.5} {
				r := ask(1000, 1000)
				r.Scale = scale
				p, err := drawImage(t, r, exif(photo, order, v))
				if err != nil {
					t.Fatal(err)
				}
				if s := size.Mul(int(scale * 2)).Div(2); p.Size != s || p.Image.Rect.Size() != s {
					t.Errorf("%d: %v with %v pixels, want %v", v, p.Size, p.Image.Rect, s)
				}
				if got := corners(p.Image); !near(got, want) {
					t.Errorf("%d in %v at %v: got %v, want %v", v, order, scale, got, want)
				}
			}
		}
	}
}

func TestBrokenExif(t *testing.T) {
	photo := jpegOf(t, quarters(64, 32))
	good := exif(photo, binary.BigEndian, 6)
	start := bytes.Index(good, []byte("MM"))
	tiff := good[start : start+34]
	for n := range len(tiff) {
		if got := orientation(withExif(photo, tiff[:n])); got != upright && got != 6 {
			t.Errorf("cut to %d: got %d", n, got)
		}
	}
	far := bytes.Clone(tiff)
	binary.BigEndian.PutUint32(far[4:], math.MaxUint32)
	if got := orientation(withExif(photo, far)); got != upright {
		t.Errorf("fields outside: got %d", got)
	}
	for n := 2; n < 40; n++ {
		orientation(good[:n])
	}
}

func FuzzImage(f *testing.F) {
	f.Add([]byte("\xff\xd8\xff\xe1\x00\x10Exif\x00\x00MM\x00*\x00\x00\x00\x08"))
	f.Add([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"><text>a</text></svg>`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) >= 2 {
			orientation(data)
		}
		if g, ok := formatOf(data); ok {
			_, _ = g.pixels(data)
		}
	})
}
