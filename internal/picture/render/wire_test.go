package render

import (
	"bytes"
	"errors"
	"image"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWire(t *testing.T) {
	var b bytes.Buffer
	r := Request{Kind: "x", Source: Source{File: "/a/\xff\n.png"}, Scale: 1.5, Width: 3, Max: image.Pt(4, 5), Fonts: Fonts{Latin: "字\n", Japanese: "b"}}
	if err := WriteRequest(&b, r, []byte(r.Source.File)); err != nil {
		t.Fatal(err)
	}
	if got, _, err := readRequest(&b); err != nil || got != r {
		t.Errorf("got %+v, %v", got, err)
	}
	p := Picture{Image: quarters(4, 2), Size: image.Pt(4, 5), Missing: Missing{Japanese: true}}
	if err := writeResult(&b, p, ""); err != nil {
		t.Fatal(err)
	}
	got, err := ReadResult(&b, r)
	if err != nil || got.Size != p.Size || got.Missing != p.Missing || !bytes.Equal(got.Image.Pix, p.Image.Pix) {
		t.Errorf("got %+v, %v", got, err)
	}
	if err := writeResult(&b, Picture{}, "No"); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadResult(&b, r); !errors.Is(err, Failure("No")) {
		t.Errorf("got %v", err)
	}
}

// What comes back is checked before memory is taken for it.
func TestResultOutsideTheRequest(t *testing.T) {
	r := Request{Max: image.Pt(100_000, 100_000)}
	for _, h := range []resultHeader{
		{Pixels: image.Pt(1, 1), Size: image.Pt(100_001, 1)},
		{Pixels: image.Pt(2, 1), Size: image.Pt(1, 1)},
		{Pixels: image.Pt(-1, -1), Size: image.Pt(1, 1)},
		{Pixels: image.Pt(5000, 5000), Size: image.Pt(5000, 5000)},
		{},
	} {
		var b bytes.Buffer
		if err := write(&b, h, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadResult(&b, r); !errors.Is(err, errMessage) {
			t.Errorf("%+v: got %v", h, err)
		}
	}
	for _, s := range []string{"\xff\xff\xff\xff", "\x00\x00\x00\x02no"} {
		if _, err := ReadResult(bytes.NewReader([]byte(s)), r); err == nil {
			t.Errorf("%q was read", s)
		}
	}
}

func TestReadFile(t *testing.T) {
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	if err := os.WriteFile(path("a.png"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path("closed"), nil, 0); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path("pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path("large"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path("large"), MaxSource+1); err != nil {
		t.Fatal(err)
	}
	if got, err := readFile(path("a.png")); err != nil || string(got) != "a" {
		t.Errorf("got %q, %v", got, err)
	}
	for name, want := range map[string]error{path("none"): noFile, path("pipe"): notFile, dir: notFile, "/dev/zero": notFile, path("large"): fileSize, path("closed"): unreadable} {
		if name == path("closed") && os.Getuid() == 0 {
			continue // root reads everything
		}
		if _, err := readFile(name); !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", name, err, want)
		}
	}
}

// A bug in one drawing is not the end of the next.
func TestServeAfterPanic(t *testing.T) {
	kinds := map[string]Draw{"bad": func(Request, []byte) (Picture, error) { panic("the text of a document") }}
	if _, failure := serve(kinds, Request{Kind: "bad"}, nil); failure != string(Halfway) {
		t.Errorf("got %q", failure)
	}
	if _, failure := serve(kinds, Request{Kind: "none"}, nil); failure != "Cannot draw none" {
		t.Errorf("got %q", failure)
	}
}
