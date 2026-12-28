package remote

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

const (
	// mostTalks is how many are heard at once. Each can have a line be kept.
	mostTalks = 32
	// mostWaiting is how many files may wait to be opened, and mostTabs how many
	// that were opened this way may be open. A tab keeps what was read, so to open
	// one file after the other would take all memory.
	mostWaiting = 100
	mostTabs    = 100

	defaultPatience = 2 * time.Second
	defaultLook     = time.Second
	acceptPause     = 50 * time.Millisecond
)

var errClosed = errors.New("closed")

// Options are what a Server is given.
type Options struct {
	// Check tells why a file cannot be opened. It may never return.
	Check func(path string) error
	// Patience is how long one has for its request, and Look how long Check has.
	// They are 2 seconds and 1 when they are not set.
	Patience, Look time.Duration
}

// Ask is a file that someone asks to open.
type Ask struct {
	Path    string // a full one
	Heading string // to go to, or empty
	// Opened is to be called once it is open, and tells whether that made a tab.
	// If so, Closed is to be called when that is closed.
	Opened func(tab bool)
	Closed func()
}

// Server listens for requests.
type Server struct {
	o     Options
	place *place
	l     *net.UnixListener
	talks chan struct{} // one for each connection that is heard
	news  chan struct{} // holds one when there is something in queue
	done  chan struct{} // closed at the end
	over  chan struct{} // closed when nobody accepts any more
	once  sync.Once

	mu     sync.Mutex
	closed bool // and nothing is taken any more
	conns  map[net.Conn]bool
	queue  []Ask
	waits  int             // how many were taken and are not open
	tabs   map[string]int  // of the files that were taken and are not closed, how often
	open   map[string]bool // the files that have a tab, whoever opened them
}

// Listen begins to listen at a path. Only the user can connect there. A socket
// that a viewer has left is replaced, and nothing else that is there. Nothing in
// the process may make files meanwhile, as the umask is changed.
func Listen(path string, o Options) (*Server, error) {
	o.Patience, o.Look = cmp.Or(o.Patience, defaultPatience), cmp.Or(o.Look, defaultLook)
	p, l, err := take(path)
	if err != nil {
		return nil, err
	}
	s := &Server{
		o: o, place: p, l: l, talks: make(chan struct{}, mostTalks), news: make(chan struct{}, 1),
		done: make(chan struct{}), over: make(chan struct{}), conns: map[net.Conn]bool{}, tabs: map[string]int{},
	}
	go s.accept()
	return s, nil
}

// Next waits until there is something to open, and gives all there is, in the
// order that it was asked for.
func (s *Server) Next(ctx context.Context) ([]Ask, error) {
	for {
		s.mu.Lock()
		asks := s.queue
		s.queue = nil
		s.mu.Unlock()
		if len(asks) > 0 {
			return asks, nil
		}
		select {
		case <-s.news:
		case <-s.done:
			return nil, errClosed
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
}

// Shows tells which files have a tab now. One of them can be asked for however
// many there are.
func (s *Server) Shows(paths []string) {
	open := make(map[string]bool, len(paths))
	for _, p := range paths {
		open[p] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open = open
}

// Stop has nobody be told from then on that a file is opened. Whoever asks gets no
// answer.
func (s *Server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.done)
	}
}

// Close ends it, and stops it before. What was made is removed, unless something
// else has come to be there.
func (s *Server) Close() {
	s.Stop()
	s.once.Do(func() {
		s.place.leave()
		_ = s.l.Close()
		<-s.over
		s.mu.Lock()
		for c := range s.conns {
			_ = c.Close()
		}
		s.mu.Unlock()
		s.place.leaveLock()
	})
}

// accept goes on whatever happens: on some systems a queue that is full looks as
// if nobody were there.
func (s *Server) accept() {
	defer close(s.over)
	for {
		c, err := s.l.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(acceptPause) // there may be too many files open
			continue
		}
		_ = c.SetDeadline(time.Now().Add(s.o.Patience))
		select {
		case s.talks <- struct{}{}:
			go s.talk(c)
		default:
			s.answer(c, target{}, busy)
			_ = c.Close()
		}
	}
}

// talk hears one request. Its turn is over only when the look at the disk is: one
// that hangs is not to leave more and more behind.
func (s *Server) talk(c net.Conn) {
	defer func() { <-s.talks }()
	if !s.hold(c) {
		return
	}
	looked := s.hear(c)
	s.drop(c)
	if looked != nil {
		<-looked
	}
}

func (s *Server) hold(c net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		_ = c.Close()
		return false
	}
	s.conns[c] = true
	return true
}

func (s *Server) drop(c net.Conn) {
	_ = c.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.conns, c)
}

// hear reads a request and answers it. looked is closed when the look at the disk
// is over, or nil without one.
func (s *Server) hear(c net.Conn) (looked chan struct{}) {
	line, err := readLine(c)
	if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() || err != nil && len(line) == 0 {
		return nil // it said nothing, or not all
	}
	var t target
	if err == nil {
		t, err = decode(line)
	} else {
		err = unclear
	}
	if err == nil {
		looked = make(chan struct{})
		wrong := make(chan error, 1)
		go func() {
			defer close(looked)
			wrong <- s.o.Check(string(t.Path))
		}()
		late := time.NewTimer(s.o.Look)
		defer late.Stop()
		select {
		case err = <-wrong:
		case <-late.C:
			err = hungDisk
		}
	}
	s.answer(c, t, err)
	return looked
}

// answer tells whether the file is opened, and has it be so. One who is gone has
// given up, and may have done something else: what they asked for is not opened
// then. All of it is one step, so that the order is that of the answers.
func (s *Server) answer(c net.Conn, t target, wrong error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	path := string(t.Path)
	if wrong == nil {
		wrong = s.room(path)
	}
	is := reply{Version: version}
	if wrong != nil {
		is.Refused = wrong.Error()
	}
	line, err := encode(is)
	if err != nil {
		return
	}
	if _, err := c.Write(line); err != nil || wrong != nil {
		return
	}
	s.waits++
	s.tabs[path]++
	s.queue = append(s.queue, Ask{
		Path: path, Heading: t.Heading,
		Opened: func(tab bool) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.waits--; !tab {
				s.forget(path)
			}
		},
		Closed: func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.forget(path)
		},
	})
	select {
	case s.news <- struct{}{}:
	default:
	}
}

// room tells why there is none for one more.
func (s *Server) room(path string) error {
	switch {
	case s.waits >= mostWaiting:
		return Refused(fmt.Sprintf("%d files are waiting to be opened", mostWaiting))
	case s.tabs[path] == 0 && !s.open[path] && len(s.tabs) >= mostTabs:
		return Refused(fmt.Sprintf("%d files opened this way are open (close some)", mostTabs))
	}
	return nil
}

func (s *Server) forget(path string) {
	if s.tabs[path]--; s.tabs[path] <= 0 {
		delete(s.tabs, path)
	}
}
