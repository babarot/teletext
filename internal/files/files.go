// Package files reads the files that are open, tells when they changed, and puts
// them in order.
//
// It looks at them again and again. What the system offers to be told of a
// change differs from one system to the next, and is silent about some disks.
package files

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"time"
)

const (
	// maxSize is how much of a file is read. A device or a pipe can go on for
	// ever.
	maxSize = 64 << 20
	// every is how long it is between two looks at a file.
	every = 500 * time.Millisecond
)

var (
	errTooLarge  = errors.New("larger than 64 MB")
	errDirectory = errors.New("it is a directory")
	errIrregular = errors.New("it is not a regular file")
)

// Stamp tells one version of a file from another without reading it. Two that
// are equal are the same version. That of no version is the zero value.
type Stamp struct {
	Time, Size int64
	// Mode is there because a change of the permissions leaves the time as it
	// is, and can be why a file cannot be read, or can again.
	Mode     fs.FileMode
	Dev, Ino uint64
}

// Found is what one look at a file tells.
type Found struct {
	Stamp Stamp
	Err   error // it is not there (fs.ErrNotExist), or why it cannot be read
}

// Same reports whether two looks found the same.
func (f Found) Same(g Found) bool {
	if f.Err == nil || g.Err == nil {
		return f.Err == nil && g.Err == nil && f.Stamp == g.Stamp
	}
	return f.Err.Error() == g.Err.Error()
}

// File is a file that is read again when it changes.
type File struct{ path string }

// At is the file at a path.
func At(path string) File { return File{path} }

// Look tells what is at the path now. It follows links.
func (f File) Look() Found {
	info, err := os.Stat(f.path)
	if err != nil {
		return Found{Err: err}
	}
	if err := wrong(info); err != nil {
		return Found{Err: err}
	}
	return Found{Stamp: stamp(info)}
}

func stamp(info fs.FileInfo) Stamp {
	s := Stamp{Time: info.ModTime().UnixNano(), Size: info.Size(), Mode: info.Mode()}
	if sys, ok := info.Sys().(*syscall.Stat_t); ok {
		s.Dev, s.Ino = uint64(sys.Dev), sys.Ino //nolint:gosec,unconvert // its type is not the same on each system
	}
	return s
}

// wrong tells why a file is not to be read again and again.
func wrong(info fs.FileInfo) error {
	switch {
	case info.IsDir():
		return errDirectory
	case !info.Mode().IsRegular():
		return errIrregular
	case info.Size() > maxSize:
		return errTooLarge
	}
	return nil
}

// Read gives all that is in the file, and which version that is. When it changed
// meanwhile that is none, and what was read may be a part of one. The version is
// that of the very file that was read, which another can have taken the place of.
func (f File) Read(ctx context.Context) (string, Stamp, error) {
	r, before, err := regular(f.path)
	if err != nil {
		return "", Stamp{}, err
	}
	defer func() { _ = r.Close() }()
	src, err := Limited(until{ctx, r})
	if err != nil {
		return "", Stamp{}, err
	}
	if after, err := r.Stat(); err != nil || stamp(after) != before {
		return src, Stamp{}, nil //nolint:nilerr // what was read is there
	}
	return src, before, nil
}

// regular opens a file, unless something else has taken its place. A pipe is not
// even opened: one who waits to write to it would begin, and that be lost. One
// that comes at this very moment is, but is not waited for.
func regular(path string) (*os.File, Stamp, error) {
	if err := At(path).Look().Err; err != nil {
		return nil, Stamp{}, err
	}
	r, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) //nolint:gosec // it is what the user asks for
	if err != nil {
		return nil, Stamp{}, err
	}
	info, err := r.Stat()
	if err == nil {
		err = wrong(info)
	}
	if err != nil {
		_ = r.Close()
		return nil, Stamp{}, err
	}
	return r, stamp(info), nil
}

// until reads until ctx ends.
type until struct {
	ctx context.Context //nolint:containedctx // it lives as long as one read
	r   io.Reader
}

func (u until) Read(b []byte) (int, error) {
	if err := u.ctx.Err(); err != nil {
		return 0, err
	}
	return u.r.Read(b)
}

// Check tells why a file cannot be read, as far as that shows before it is.
// again reports whether it is to be read with a File. What is no regular file
// can be read only Once, and is taken to be readable: to open a pipe can wait
// for ever, or lose what is in it.
func Check(path string) (again bool, err error) {
	switch err := At(path).Look().Err; {
	case errors.Is(err, errIrregular):
		return false, nil
	case err != nil:
		return true, err
	}
	r, _, err := regular(path)
	if err != nil {
		return true, err
	}
	return true, r.Close()
}

// Once reads what cannot be read again, such as a pipe. It waits for one who
// writes to it.
func Once(path string) (string, error) {
	r, err := os.Open(path) //nolint:gosec // it is what the user asks for
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	return Limited(r)
}

// Limited reads all of r, unless that is too much.
func Limited(r io.Reader) (string, error) {
	var b strings.Builder
	n, err := io.Copy(&b, io.LimitReader(r, maxSize+1))
	if err == nil && n > maxSize {
		err = errTooLarge
	}
	if err != nil {
		return "", err
	}
	return b.String(), nil
}

// Next waits until look finds something other than what is known, and finds the
// same once more. One that is still being written is another each time, and one
// that is replaced can be gone for a moment.
func Next(ctx context.Context, look func() Found, known Found) (Found, error) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	last := known
	for {
		select {
		case <-tick.C:
		case <-ctx.Done():
			return Found{}, context.Cause(ctx)
		}
		now := look()
		if now.Same(last) && !now.Same(known) {
			return now, nil
		}
		last = now
	}
}
