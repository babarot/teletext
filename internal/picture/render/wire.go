package render

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"io"
)

// The drawing process answers a request with a byte when it has read it, and
// with a message when it is done. A message is the length of its header in 4 bytes, the header in JSON, and
// the bytes the header tells the number of.

const maxHeader = 64 << 10

var errMessage = errors.New("not a message of the drawing process")

type requestHeader struct {
	Request
	File bool `json:"file,omitempty"` // the bytes are a path, which JSON would change were it not UTF-8
	Size int  `json:"size"`
}

type resultHeader struct {
	Failure string      `json:"failure,omitempty"`
	Pixels  image.Point `json:"pixels"`
	Size    image.Point `json:"size"`
	Missing Missing     `json:"missing"`
}

// WriteRequest writes r with source, which is what it is drawn from, or the
// path when r.Source is a file.
func WriteRequest(w io.Writer, r Request, source []byte) error {
	return write(w, requestHeader{Request: r, File: r.Source.File != "", Size: len(source)}, source)
}

func readRequest(in io.Reader) (Request, []byte, error) {
	var h requestHeader
	if err := readHeader(in, &h); err != nil {
		return Request{}, nil, err
	}
	if h.Size < 0 || h.Size > MaxSource {
		return Request{}, nil, errMessage
	}
	source := make([]byte, h.Size)
	if _, err := io.ReadFull(in, source); err != nil {
		return Request{}, nil, err
	}
	if h.File {
		h.Source.File = string(source)
	}
	return h.Request, source, nil
}

func writeResult(w io.Writer, p Picture, failure string) error {
	if failure != "" {
		return write(w, resultHeader{Failure: failure}, nil)
	}
	size := p.Image.Rect.Size()
	return write(w, resultHeader{Pixels: size, Size: p.Size, Missing: p.Missing}, p.Image.Pix[:4*size.X*size.Y])
}

// began is the byte that tells that a request was read.
const began = 1

// ReadBegan waits until the drawing process has a request. When it ends
// before that, the request is not to blame.
func ReadBegan(in io.Reader) error {
	var b [1]byte
	if _, err := io.ReadFull(in, b[:]); err != nil {
		return err
	}
	if b[0] != began {
		return errMessage
	}
	return nil
}

// ReadResult reads the answer to r. A Failure is what the drawing process
// answered; any other error means that it can no longer be talked to.
func ReadResult(in io.Reader, r Request) (Picture, error) {
	var h resultHeader
	if err := readHeader(in, &h); err != nil {
		return Picture{}, err
	}
	if h.Failure != "" {
		return Picture{}, Failure(h.Failure)
	}
	// Checked before any memory is taken for it
	within := func(p, most image.Point) bool { return p.X > 0 && p.Y > 0 && p.X <= most.X && p.Y <= most.Y }
	if !within(h.Size, image.Pt(max(r.Max.X, 1), max(r.Max.Y, 1))) || !within(h.Pixels, h.Size) || h.Pixels.X > MaxDrawn/h.Pixels.Y {
		return Picture{}, errMessage
	}
	img := image.NewRGBA(image.Rectangle{Max: h.Pixels})
	if _, err := io.ReadFull(in, img.Pix); err != nil {
		return Picture{}, err
	}
	return Picture{Image: img, Size: h.Size, Missing: h.Missing}, nil
}

func write(w io.Writer, header any, body []byte) error {
	h, err := json.Marshal(header)
	if err != nil {
		return err
	}
	if len(h) > maxHeader {
		return errMessage
	}
	if _, err := w.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(h))), h...)); err != nil {
		return err
	}
	_, err = w.Write(body)
	return err
}

func readHeader(in io.Reader, header any) error {
	var n [4]byte
	if _, err := io.ReadFull(in, n[:]); err != nil {
		return err
	}
	size := binary.BigEndian.Uint32(n[:])
	if size > maxHeader {
		return errMessage
	}
	h := make([]byte, size)
	if _, err := io.ReadFull(in, h); err != nil {
		return err
	}
	return json.Unmarshal(h, header)
}
