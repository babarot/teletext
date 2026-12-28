// Package remote has another process open files in a viewer that is running,
// through a socket. Listen is the end of the viewer, and Open that of the other.
//
// Each connection is for one request and its answer, a line of JSON each. Only
// the user can connect. What is sent is not trusted all the same: nothing in it
// can have the viewer wait, or keep more than a little. All that can be asked for
// is to open a file that is there.
package remote

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	// version is that of the shape of what is sent. One end can be of an older
	// teletext than the other.
	version = 1
	// mostLine is how long a line can be, with its end.
	mostLine = 64 << 10
	// longestPath is more than a system takes.
	longestPath = 4096
	// mostPath is how long the path of a socket can be here.
	mostPath = len(syscall.RawSockaddrUnix{}.Path) - 1
)

type request struct {
	Version int     `json:"version"`
	Open    *target `json:"open"`
}

type target struct {
	// Path is a full one, as bytes: the name of a file need not be UTF-8.
	Path    []byte `json:"path"`
	Heading string `json:"heading,omitempty"`
}

type reply struct {
	Version int `json:"version"`
	// Refused is why the file is not opened, or empty when it is.
	Refused string `json:"refused,omitempty"`
}

// Refused is why a viewer does not open a file, in its own words.
type Refused string

func (r Refused) Error() string { return string(r) }

const (
	unclear      = Refused("it does not understand the request")
	otherVersion = Refused("it is another version of teletext")
	busy         = Refused("it is busy")
	hungDisk     = Refused("the disk does not answer")
)

// address is a path as the system is given it. One that begins with @ would name
// no file on Linux, and be open to everyone.
func address(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return "./" + path
}

func encode(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	return append(b, '\n'), err
}

// readLine reads a line with its end, and never more than mostLine.
func readLine(r io.Reader) ([]byte, error) {
	return bufio.NewReaderSize(r, mostLine).ReadSlice('\n')
}

// decode reads a request, or tells why it is none.
func decode(line []byte) (target, error) {
	var shape struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(line, &shape) != nil {
		return target{}, unclear
	}
	if shape.Version != version {
		return target{}, otherVersion
	}
	var r request
	d := json.NewDecoder(bytes.NewReader(line))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil || r.Open == nil {
		return target{}, unclear
	}
	if path := string(r.Open.Path); !filepath.IsAbs(path) || filepath.Clean(path) != path || len(path) > longestPath || strings.Contains(path, "\x00") {
		return target{}, unclear
	}
	return *r.Open, nil
}

// reason is what the system says, without the call and the path.
func reason(err error) error {
	for {
		in := errors.Unwrap(err)
		if in == nil {
			return err
		}
		err = in
	}
}
