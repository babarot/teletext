// Package run runs other programs. Every run has a time limit, is given its
// environment, and fails with one short line that says why, with all the
// program wrote to stderr kept for the log.
//
// Start is the exception: what it starts belongs to the user, such as a browser,
// and goes on when this process ends.
package run

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/babarot/teletext/internal/xdg"
)

// DefaultTimeout is the time limit of a Cmd that gives none.
const DefaultTimeout = time.Minute

// stopWait is how long a program told to stop has before it is killed. It is
// also how long something it left behind can keep its output open.
const stopWait = time.Second

// ErrNotFound is wrapped by the error of a program that is not in PATH.
var ErrNotFound = exec.ErrNotFound

// Cmd is a program to run.
type Cmd struct {
	Name string
	Args []string
	// Dir is where it runs; the current directory when empty.
	Dir string
	// Env is its whole environment. Name is looked for in the PATH of it.
	Env xdg.Env
	// Stdin is what it reads; nothing when nil.
	Stdin io.Reader
	// What is how an error calls the work, such as "open the link";
	// Name when empty.
	What string
	// Timeout is the time limit; DefaultTimeout when zero.
	Timeout time.Duration
}

// Output runs c and returns what it wrote to stdout. Every error is an
// *Error.
func Output(ctx context.Context, c Cmd) ([]byte, error) {
	ctx, cancel := c.limit(ctx)
	defer cancel()
	cmd, stderr, err := c.command(ctx)
	if err != nil {
		return nil, c.fail(stopOf(ctx), err, nil)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	err = finished(ctx, cmd.Run())
	if err != nil {
		return nil, c.fail(stopOf(ctx), err, stderr)
	}
	return out.Bytes(), nil
}

func (c Cmd) limit(ctx context.Context) (context.Context, context.CancelFunc) {
	d := c.Timeout
	if d <= 0 {
		d = DefaultTimeout
	}
	return context.WithTimeoutCause(ctx, d, timeoutError(d))
}

func (c Cmd) what() string {
	if c.What != "" {
		return c.What
	}
	return filepath.Base(c.Name)
}

// command is c ready to start, and where its stderr goes.
func (c Cmd) command(ctx context.Context) (*exec.Cmd, *tail, error) {
	path, err := LookPath(c.Env, c.Name)
	if err != nil {
		return nil, nil, err
	}
	cmd := exec.CommandContext(ctx, path, c.Args...)
	cmd.Args[0] = c.Name
	cmd.Dir = c.Dir
	// Never nil, which would mean the environment of this process.
	cmd.Env = append([]string{}, c.Env...)
	if path := c.Env.Get("PATH"); path != "" {
		cmd.Env = append(cmd.Env, "PATH="+absolutePath(path))
	}
	if c.Dir != "" {
		cmd.Env = append(cmd.Env, "PWD="+c.Dir)
	}
	cmd.Stdin = c.Stdin
	stderr := &tail{}
	cmd.Stderr = stderr
	// SIGTERM lets it clean up, which SIGKILL would not.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopWait
	return cmd, stderr, nil
}

// finished is err without exec.ErrWaitDelay, which tells that the program
// ended well and only something it left behind kept its output open.
func finished(ctx context.Context, err error) error {
	if errors.Is(err, exec.ErrWaitDelay) && ctx.Err() == nil {
		return nil
	}
	return err
}

// absolutePath is a PATH without its relative entries, for the programs that
// the program runs in turn.
func absolutePath(path string) string {
	dirs := slices.DeleteFunc(filepath.SplitList(path), func(dir string) bool { return !filepath.IsAbs(dir) })
	if len(dirs) == 0 {
		return os.DevNull // an empty PATH means the current directory
	}
	return strings.Join(dirs, string(filepath.ListSeparator))
}

// LookPath is the full path of the program name, looked for only in the
// absolute entries of the PATH in env. A relative one, such as ".", can point
// into the folder of a document, which must not choose what runs. A name
// with a slash is a path already.
func LookPath(env xdg.Env, name string) (string, error) {
	if strings.ContainsRune(name, filepath.Separator) {
		if filepath.IsAbs(name) && executable(name) {
			return name, nil
		}
		return "", &exec.Error{Name: name, Err: ErrNotFound}
	}
	for _, dir := range filepath.SplitList(env.Get("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if path := filepath.Join(dir, name); executable(path) {
			return path, nil
		}
	}
	return "", &exec.Error{Name: name, Err: ErrNotFound}
}

func executable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0
}
