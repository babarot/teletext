package picture

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/babarot/teletext/internal/logging"
	"github.com/babarot/teletext/internal/picture/render"
	"github.com/babarot/teletext/internal/version"
)

// What is told of a picture when the drawing process did not answer.
const (
	failTime    = render.Failure("Took longer than 10 seconds")
	failMemory  = render.Failure("Needed more than 1 GB of memory")
	failVersion = render.Failure("teletext was updated (start it again)")
	failStuck   = render.Failure("Earlier drawings have not ended yet")
	failStart   = render.Failure("Could not start drawing")
)

// maxProcesses is how many drawing processes there may be. There is one,
// unless some were killed and cannot end, waiting for a disk that does not
// answer.
const maxProcesses = 3

// process is a running drawing process.
type process struct {
	cmd     *exec.Cmd
	in, out *os.File // our ends of the pipes
	used    bool     // it has drawn before
	exited  chan struct{}
	stderr  *fatalLine
}

// kill stops p, whatever it is doing. The pipes are closed as well: a process
// that cannot end keeps its ends open.
func (p *process) kill() {
	_ = p.cmd.Process.Kill()
	_ = p.in.Close()
	_ = p.out.Close()
}

// ended waits for the end of p for a while, and tells whether it came.
func (p *process) ended(wait time.Duration) bool {
	select {
	case <-p.exited:
		return true
	case <-time.After(wait):
		return false
	}
}

// drawer draws through a drawing process, which it starts when there is none.
// draw and rest are for one goroutine, and close for any.
type drawer struct {
	command func() *exec.Cmd
	limit   time.Duration         // for one picture
	grace   time.Duration         // for a process to end
	wait    func(*exec.Cmd) error // (*exec.Cmd).Wait
	log     *slog.Logger

	mu      sync.Mutex
	current *process
	running int // those that were started and have not ended, current among them
	closed  bool
}

// newCommand makes the command of the drawing process: teletext itself.
// Besides the variable that says so, it is told only where the user's fonts
// are.
func newCommand(program, home string) *exec.Cmd {
	cmd := exec.Command(program)
	cmd.Env = []string{render.Env + "=" + version.String(), "HOME=" + home}
	return cmd
}

// draw draws r from source. Whatever happens to the drawing process, the error
// is one to show to the reader, a render.Failure, unless ctx or d is done.
func (d *drawer) draw(ctx context.Context, r render.Request, source []byte) (render.Picture, error) {
	start := time.Now()
	pic, err := d.try(ctx, r, source)
	if errors.Is(err, errGone) {
		pic, err = d.try(ctx, r, source)
	}
	if err != nil && ctx.Err() != nil {
		return render.Picture{}, ctx.Err()
	}
	// Neither the reason nor the source is logged: both can have text of the
	// document in them
	what := "Drew a picture"
	if err != nil {
		what = "Could not draw a picture"
	}
	d.log.Debug(what, logging.KeyKind, r.Kind, logging.KeyTook, time.Since(start))
	return pic, err
}

// errGone is for a process that ended while it had nothing to do.
var errGone = errors.New("the drawing process is gone")

func (d *drawer) try(ctx context.Context, r render.Request, source []byte) (render.Picture, error) {
	limited, cancel := context.WithTimeout(ctx, d.limit)
	defer cancel()
	p, err := d.process(limited)
	if err != nil {
		return render.Picture{}, err
	}
	used := p.used
	p.used = true
	stop := context.AfterFunc(limited, p.kill)

	err = render.WriteRequest(p.in, r, source)
	if err == nil {
		err = render.ReadBegan(p.out)
	}
	begun := err == nil
	var pic render.Picture
	if begun {
		pic, err = render.ReadResult(p.out, r)
	}
	if !stop() { // it was killed, perhaps just after it had answered
		d.leave(p)
		if err != nil {
			err = failTime
		}
		return pic, err
	}
	if _, ok := errors.AsType[render.Failure](err); ok || err == nil {
		return pic, err
	}

	// It ended by itself, or what it said makes no sense
	ended := p.ended(d.grace)
	d.leave(p)
	exit := "unknown"
	code := 0
	if ended {
		exit, code = p.cmd.ProcessState.String(), p.cmd.ProcessState.ExitCode()
	}
	if !begun && used {
		return render.Picture{}, errGone
	}
	d.log.Warn("The drawing process ended while it drew", logging.KeyKind, r.Kind, logging.KeyExit, exit, logging.KeyStderr, p.stderr.String())
	switch code {
	case render.ExitMemory:
		return render.Picture{}, failMemory
	case render.ExitVersion:
		return render.Picture{}, failVersion
	}
	return render.Picture{}, render.Halfway
}

// process is the one there is, or a new one.
func (d *drawer) process(ctx context.Context) (*process, error) {
	if p, err := d.ready(); p != nil || err != nil {
		return p, err
	}
	// The program can be on a disk that does not answer, so the start has a
	// limit as well, and is not waited for with d.mu held
	type result struct {
		p   *process
		err error
	}
	started := make(chan result, 1)
	go func() {
		p, err := d.start()
		if err != nil {
			d.ends()
		}
		started <- result{p, err}
	}()
	select {
	case r := <-started:
		if r.err != nil {
			d.log.Warn("Cannot start the drawing process", logging.KeyError, r.err)
			return nil, failStart
		}
		d.mu.Lock()
		closed := d.closed
		if !closed {
			d.current = r.p
		}
		d.mu.Unlock()
		if closed {
			d.leave(r.p)
			return nil, context.Canceled
		}
		return r.p, nil
	case <-ctx.Done():
		go func() {
			if r := <-started; r.p != nil {
				r.p.kill()
			}
		}()
		return nil, failTime
	}
}

// ready is the process there is. With none, it counts one more that is to be
// started, unless that may not be.
func (d *drawer) ready() (*process, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, context.Canceled
	}
	if p := d.current; p != nil {
		select {
		case <-p.exited:
			p.kill() // for the pipes
			d.current = nil
		default:
			return p, nil
		}
	}
	if d.running >= maxProcesses {
		return nil, failStuck
	}
	d.running++
	return nil, nil
}

// ends counts one process less.
func (d *drawer) ends() {
	d.mu.Lock()
	d.running--
	d.mu.Unlock()
}

// start starts a process.
func (d *drawer) start() (*process, error) {
	childIn, in, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer childIn.Close()
	out, childOut, err := os.Pipe()
	if err != nil {
		_ = in.Close()
		return nil, err
	}
	defer childOut.Close()

	p := &process{cmd: d.command(), in: in, out: out, exited: make(chan struct{}), stderr: &fatalLine{}}
	p.cmd.Stdin, p.cmd.Stdout, p.cmd.Stderr = childIn, childOut, p.stderr
	p.cmd.WaitDelay = d.grace
	if err := p.cmd.Start(); err != nil {
		_ = in.Close()
		_ = out.Close()
		return nil, err
	}
	go func() {
		// This can take forever, so nobody waits for it without a limit
		_ = d.wait(p.cmd)
		d.ends()
		close(p.exited)
	}()
	return p, nil
}

// leave kills p, and has the next picture drawn by another.
func (d *drawer) leave(p *process) {
	p.kill()
	d.mu.Lock()
	if d.current == p {
		d.current = nil
	}
	d.mu.Unlock()
	p.ended(d.grace)
}

// rest ends the process until the next picture, which frees its memory.
func (d *drawer) rest() {
	d.mu.Lock()
	p := d.current
	d.mu.Unlock()
	if p == nil {
		return
	}
	_ = p.in.Close()
	p.ended(d.grace)
	d.leave(p)
}

// close kills the process, and lets no other start.
func (d *drawer) close() {
	d.mu.Lock()
	d.closed = true
	p := d.current
	d.mu.Unlock()
	if p != nil {
		d.leave(p)
	}
}

// fatalLine keeps the line that Go ends a process with when it can go no
// further, such as one of too deep a stack. The rest is thrown away, since a
// panic can have text of the document in it.
type fatalLine struct {
	mu   sync.Mutex
	rest []byte // of a line that has not ended
	line string
}

func (f *fatalLine) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := len(b)
	for f.line == "" && len(b) > 0 {
		part, after, ended := bytes.Cut(b, []byte("\n"))
		if len(f.rest) < 200 {
			f.rest = append(f.rest, part[:min(len(part), 200)]...)
		}
		b = after
		if !ended {
			break
		}
		if bytes.HasPrefix(f.rest, []byte("fatal error: ")) {
			f.line = string(f.rest)
		}
		f.rest = f.rest[:0]
	}
	return n, nil
}

func (f *fatalLine) String() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.line
}
