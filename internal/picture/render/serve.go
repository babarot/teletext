package render

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"runtime/debug"
	"runtime/metrics"
	"time"

	"github.com/babarot/teletext/internal/version"
)

// Env is the variable of the environment that makes teletext the drawing
// process. Its value is the version of the viewer.
const Env = "TELETEXT_DRAW"

// How the drawing process ends when it is not told to.
const (
	ExitMemory  = 3 // it needed more than MaxMemory
	ExitVersion = 4 // the viewer is of another version: the program was replaced under it
)

// What is told of a file that cannot be drawn, and of a drawing that fails
// with no reason of its own.
const (
	noFile     = Failure("No such file")
	notFile    = Failure("Not a file")
	fileSize   = Failure("Larger than 100 MB")
	unreadable = Failure("Cannot read the file")

	// Halfway is for a drawing that ended with a crash.
	Halfway = Failure("The drawing stopped halfway")
)

// Main is the drawing process: it answers the requests on the standard input
// until that ends. viewer is the value of Env. It returns the exit code.
func Main(viewer string) int { return Serve(os.Stdin, os.Stdout, viewer, Kinds()) }

// Serve is Main with other pipes and kinds. It ends the process when in does.
func Serve(in io.Reader, out io.Writer, viewer string, kinds map[string]Draw) int {
	if viewer != version.String() {
		return ExitVersion
	}
	// The garbage is collected more eagerly well before the limit
	debug.SetMemoryLimit(MaxMemory / 4 * 3)
	// Go would let one goroutine have nearly all of it before it calls the
	// recursion endless
	debug.SetMaxStack(MaxMemory / 4)
	go watchMemory()

	type request struct {
		Request
		source []byte
	}
	requests := make(chan request)
	go func() {
		for {
			r, source, err := readRequest(in)
			if err != nil {
				// The viewer is gone or is done with us. Whatever is being
				// drawn may never end, so this does not wait for it.
				os.Exit(0)
			}
			requests <- request{r, source}
		}
	}()
	for r := range requests {
		if _, err := out.Write([]byte{began}); err != nil {
			return 1
		}
		p, failure := serve(kinds, r.Request, r.source)
		if err := writeResult(out, p, failure); err != nil {
			return 1
		}
		if held() > MaxMemory/8 {
			debug.FreeOSMemory()
		}
	}
	return 0
}

// serve draws r. What is wrong with the picture comes back as a reason, and
// so does a bug: it must not take the next pictures with it.
func serve(kinds map[string]Draw, r Request, source []byte) (p Picture, failure string) {
	defer func() {
		if recover() != nil {
			p, failure = Picture{}, string(Halfway)
		}
	}()
	draw, ok := kinds[r.Kind]
	if !ok {
		return Picture{}, "Cannot draw " + r.Kind
	}
	var err error
	if r.Source.File != "" {
		source, err = readFile(r.Source.File)
	}
	if err == nil {
		p, err = draw(r, source)
	}
	if f, ok := errors.AsType[Failure](err); ok {
		return Picture{}, string(f)
	} else if err != nil {
		return Picture{}, string(Halfway)
	}
	if r.Over.A != 0 {
		over(p.Image, r.Over)
	}
	return p, ""
}

func readFile(path string) ([]byte, error) {
	// Opening a named pipe would wait for someone to write to it
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, noFile
	case err != nil:
		return nil, unreadable
	case !info.Mode().IsRegular():
		return nil, notFile
	case info.Size() > MaxSource:
		return nil, fileSize
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, unreadable
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxSource+1))
	if err != nil {
		return nil, unreadable
	}
	if len(data) > MaxSource {
		return nil, fileSize // it grew
	}
	return data, nil
}

// watchMemory ends the process when it holds too much. More can be taken
// between two looks, so this is no exact limit.
func watchMemory() {
	for range time.Tick(10 * time.Millisecond) {
		if held() > MaxMemory {
			os.Exit(ExitMemory)
		}
	}
}

// held is the memory that the process has from the system.
func held() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64() - s[1].Value.Uint64()
}
