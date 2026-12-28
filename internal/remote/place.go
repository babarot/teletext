package remote

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"regexp"
	"syscall"
	"time"

	"github.com/babarot/teletext/internal/flock"
)

const (
	// lockSuffix is what the lock beside a socket is called after it.
	lockSuffix = ".lock"
	// lockText is what one begins with, so that no file of someone else is taken for
	// it. After it comes which socket was made, once that is there.
	lockText = "This file is the lock of a teletext that listens at the socket beside it.\n"
	mostLock = 200 // bytes, and more than there are in one
	// placeTries is how often one looks again when something changed meanwhile.
	placeTries = 10
	// knockTime is how long something that listens gets to let one in.
	knockTime = 2 * time.Second
)

// lockForm is all that a lock can have in it, and shorter than mostLock, so that
// one of which not all was read does not match.
var lockForm = regexp.MustCompile(`^` + regexp.QuoteMeta(lockText) + `(Its number is [0-9]{1,20}\.\n)?$`)

// ErrNoPath is for a socket without a path.
var ErrNoPath = errors.New("no path is given")

// place is a socket and its lock, which are there as long as a viewer listens.
// That it is alive is told by the lock: the system lets go of that when the
// process ends, however that happens. What a connection tells is not enough, as
// some systems refuse one in the same way when nobody is there and when too many
// wait.
//
// The directory is to be one where nobody else can take files away. Between a look
// at what is there and its removal another file could come, and there is no way
// to remove a file only if it is a certain one.
type place struct {
	name   string // the path as it was given, to tell of it
	path   string
	lock   *os.File
	owned  bool   // the lock was made by a teletext, and is to go with it
	made   string // which socket the teletext before had made, or empty
	socket fs.FileInfo
}

// take has a socket be at a path that nobody but the user can connect to.
func take(path string) (*place, *net.UnixListener, error) {
	if path == "" {
		return nil, nil, ErrNoPath
	}
	p := &place{name: path, path: address(path)}
	if n := len(p.path); n > mostPath {
		return nil, nil, fmt.Errorf("the path has %d bytes, and %d is the most that a socket can have", n, mostPath)
	}
	if err := p.takeLock(); err != nil {
		return nil, nil, err
	}
	l, err := p.listen()
	if err != nil {
		p.leaveLock()
		return nil, nil, err
	}
	return p, l, nil
}

func (p *place) taken() error { return fmt.Errorf("a viewer listens at %s already", p.name) }

func (p *place) cannot(err error) error {
	return fmt.Errorf("cannot listen at %s: %w", p.name, reason(err))
}

func (p *place) takeLock() error {
	path := p.path + lockSuffix
	const how = os.O_RDWR | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	for range placeTries {
		made := true
		f, err := os.OpenFile(path, how|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			made = false
			if f, err = os.OpenFile(path, how, 0); errors.Is(err, fs.ErrNotExist) {
				continue // its owner has just ended
			}
		}
		if err != nil {
			return p.cannot(err)
		}
		is, err := p.lockWith(f, made)
		if is {
			return nil
		}
		_ = f.Close()
		if err != nil {
			return err
		}
	}
	return p.taken()
}

// lockWith takes the lock of f. Without an error and without the lock, f is no
// longer the file that is there.
func (p *place) lockWith(f *os.File, made bool) (bool, error) {
	info, err := f.Stat()
	if err != nil {
		return false, p.cannot(err)
	}
	other := fmt.Errorf("%s is there, and is not a lock of teletext", p.name+lockSuffix)
	if !info.Mode().IsRegular() {
		return false, other
	}
	if ok, err := flock.Try(f); err != nil {
		return false, p.cannot(err)
	} else if !ok {
		return false, p.taken()
	}
	if now, err := os.Lstat(f.Name()); err != nil || !os.SameFile(now, info) {
		return false, nil //nolint:nilerr // it is looked at again
	}
	b, err := io.ReadAll(io.LimitReader(f, mostLock))
	switch {
	case err != nil:
		return false, p.cannot(err)
	case made && len(b) == 0:
		if _, err := f.WriteString(lockText); err != nil {
			_ = os.Remove(f.Name())
			return false, p.cannot(err)
		}
		p.owned = true
	case lockForm.Match(b): // all of it: what someone has added is not to go
		p.owned, p.made = true, string(b[len(lockText):])
	case len(b) > 0:
		return false, other
	}
	p.lock = f
	return true, nil
}

func (p *place) leaveLock() {
	if p.owned {
		removeOnly(p.lock.Name(), p.lock.Stat)
	}
	_ = p.lock.Close()
}

// removeOnly removes the file at a path when it is a certain one.
func removeOnly(path string, one func() (fs.FileInfo, error)) {
	is, err := one()
	if err != nil {
		return
	}
	if now, err := os.Lstat(path); err == nil && os.SameFile(now, is) {
		_ = os.Remove(path)
	}
}

// listen makes the socket, once one is out of the way that nobody listens at.
func (p *place) listen() (*net.UnixListener, error) {
	info, err := os.Lstat(p.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, p.cannot(err)
	case info.Mode().Type() != fs.ModeSocket:
		return nil, fmt.Errorf("%s is there, and is not a socket", p.name)
	default:
		// Another program may listen, that knows nothing of the lock
		c, err := net.DialTimeout("unix", p.path, knockTime)
		if err == nil {
			_ = c.Close()
			return nil, p.taken()
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, p.cannot(err)
		}
		if p.made != which(info) { // it may be alive, and only have too many waiting
			return nil, fmt.Errorf("%s is there, and no teletext has left it", p.name)
		}
	}
	if p.owned {
		if err := p.lock.Truncate(int64(len(lockText))); err != nil {
			return nil, p.cannot(err)
		}
	}
	if err == nil {
		removeOnly(p.path, func() (fs.FileInfo, error) { return info, nil })
	}
	// The umask has the socket be closed to others from the moment it is there: to
	// change its mode afterwards would leave a gap. It is that of the whole process,
	// so nothing else may be making files now.
	was := syscall.Umask(0o177)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: p.path, Net: "unix"})
	syscall.Umask(was)
	if err != nil {
		return nil, p.cannot(err)
	}
	l.SetUnlinkOnClose(false) // whatever is there by then
	if p.socket, err = os.Lstat(p.path); err == nil && p.owned {
		_, err = p.lock.WriteAt([]byte(which(p.socket)), int64(len(lockText)))
	}
	if err != nil {
		if p.socket != nil {
			p.leave()
		}
		_ = l.Close()
		return nil, p.cannot(err)
	}
	return l, nil
}

// which tells a socket from another in the text of a lock.
func which(socket fs.FileInfo) string {
	if s, ok := socket.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("Its number is %d.\n", s.Ino)
	}
	return ""
}

// leave removes the socket, if it is still the one that was made. That has to be
// before the listener is closed, since its number can be that of another file
// after.
func (p *place) leave() {
	removeOnly(p.path, func() (fs.FileInfo, error) { return p.socket, nil })
}
