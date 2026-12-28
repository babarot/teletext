package remote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The tests here do not run beside each other: the umask is that of the whole
// process while a socket is made.

// stuckAfter is how long a thing gets before it counts as stuck.
const stuckAfter = time.Minute

// starter is the variable that has the tests be a process that listens.
const starter = "TELETEXT_TEST_LISTENS"

func TestMain(m *testing.M) {
	if path := os.Getenv(starter); path != "" {
		s, err := Listen(path, Options{Check: anything})
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Println("listens")
		_, _ = io.Copy(io.Discard, os.Stdin) // until that is closed
		s.Close()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func anything(string) error { return nil }

// folder is a short one: that of the test can be too long for a socket.
func folder(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "tt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func listen(t *testing.T, path string, o Options) *Server {
	t.Helper()
	if o.Check == nil {
		o.Check = anything
	}
	if o.Patience == 0 {
		o.Patience = stuckAfter
	}
	s, err := Listen(path, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func next(t *testing.T, s *Server) []Ask {
	t.Helper()
	ctx, end := context.WithTimeout(t.Context(), stuckAfter)
	defer end()
	asks, err := s.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return asks
}

func call(t *testing.T, socket, path, heading string) error {
	t.Helper()
	ctx, end := context.WithTimeout(t.Context(), stuckAfter)
	defer end()
	return Open(ctx, socket, path, heading)
}

// callNext is call, once the server is done with one before. That has its answer
// a moment earlier, and who asks too much in between is told that it is busy.
func callNext(t *testing.T, s *Server, at, path string) error {
	t.Helper()
	until(t, "it hears another", func() bool { return len(s.talks) < mostTalks })
	return call(t, at, path, "")
}

func until(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(stuckAfter); !is(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not so: %s", what)
		}
	}
}

func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// leftover has a socket be there that nobody listens at.
func leftover(t *testing.T, path string) {
	t.Helper()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	_ = l.Close()
}

func TestOpen(t *testing.T) {
	dir := folder(t)
	at := filepath.Join(dir, "s")
	before := syscall.Umask(0o022)
	defer syscall.Umask(before)
	s := listen(t, at, Options{})
	if is := syscall.Umask(0o022); is != 0o022 {
		t.Errorf("the umask was left at %o", is)
	}
	for _, path := range []string{at, at + lockSuffix} {
		if fi, err := os.Lstat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v", path, fi, err)
		}
	}
	odd := "/k/a\xff\n\x1b.md" // no UTF-8
	for i, want := range []Ask{{Path: "/k/a.md"}, {Path: odd, Heading: "日本 語"}} {
		if err := call(t, at, want.Path, want.Heading); err != nil {
			t.Fatal(err)
		}
		got := next(t, s)
		if len(got) != 1 || got[0].Path != want.Path || got[0].Heading != want.Heading {
			t.Errorf("%d: got %+v", i, got)
		}
	}
	s.Close()
	s.Close()
	for _, path := range []string{at, at + lockSuffix} {
		if there(path) {
			t.Errorf("%s is left", path)
		}
	}
	if err := call(t, at, "/k/a.md", ""); !errors.Is(err, ErrNone) {
		t.Errorf("without a viewer: %v", err)
	}
	if _, err := s.Next(t.Context()); err == nil {
		t.Error("one that is closed has a next one")
	}
}

// TestInOrder has what was asked one after the other come in that order.
func TestInOrder(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	s := listen(t, at, Options{})
	var want, got []string
	for i := range 50 {
		want = append(want, fmt.Sprintf("/k/%d.md", i))
		if err := callNext(t, s, at, want[i]); err != nil {
			t.Fatal(err)
		}
	}
	for len(got) < len(want) {
		for _, a := range next(t, s) {
			got = append(got, a.Path)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestListenWhere(t *testing.T) {
	for _, tt := range []struct {
		name  string
		there func(t *testing.T, at string)
		wrong string // or empty
	}{
		{"one that nobody knows", leftover, "is there, and no teletext has left it"},
		{"one with an empty file beside it", func(t *testing.T, at string) {
			leftover(t, at)
			put(t, at+lockSuffix, "")
		}, "is there, and no teletext has left it"},
		{"one that is left", func(t *testing.T, at string) {
			leftover(t, at)
			fi, err := os.Lstat(at)
			must(t, err)
			put(t, at+lockSuffix, lockText+which(fi))
		}, ""},
		{"one of another program, beside a lock that is left", func(t *testing.T, at string) {
			leftover(t, at)
			put(t, at+lockSuffix, lockText+"Its number is 1.\n")
		}, "is there, and no teletext has left it"},
		{"one beside a lock that had none", func(t *testing.T, at string) {
			leftover(t, at)
			put(t, at+lockSuffix, lockText)
		}, "is there, and no teletext has left it"},
		{"a lock alone", func(t *testing.T, at string) { put(t, at+lockSuffix, lockText+"Its number is 1.\n") }, ""},
		{"one that is alive", func(t *testing.T, at string) { listen(t, at, Options{}) }, "a viewer listens at"},
		{"another program", func(t *testing.T, at string) {
			l, err := net.Listen("unix", at)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = l.Close() })
		}, "a viewer listens at"},
		{"a file", func(t *testing.T, at string) { put(t, at, "") }, "is not a socket"},
		{"a directory", func(t *testing.T, at string) { must(t, os.Mkdir(at, 0o700)) }, "is not a socket"},
		{"a link to nowhere", func(t *testing.T, at string) { must(t, os.Symlink("nowhere", at)) }, "is not a socket"},
		{"a link to a socket", func(t *testing.T, at string) {
			leftover(t, at+"2")
			must(t, os.Symlink(at+"2", at))
		}, "is not a socket"},
		{"a file where the lock is to be", func(t *testing.T, at string) { put(t, at+lockSuffix, "mine") }, "is not a lock of teletext"},
		{"a lock that someone wrote to", func(t *testing.T, at string) {
			put(t, at+lockSuffix, lockText+"Its number is 1.\nmine\n")
		}, "is not a lock of teletext"},
		{"a file that is a lock as far as it is read", func(t *testing.T, at string) {
			start := lockText + "Its number is "
			put(t, at+lockSuffix, start+strings.Repeat("1", mostLock-len(start)-2)+".\nmine\n")
		}, "is not a lock of teletext"},
		{"a long file that begins as a lock", func(t *testing.T, at string) {
			put(t, at+lockSuffix, lockText+strings.Repeat("a", 2*mostLock))
		}, "is not a lock of teletext"},
		{"a link where the lock is to be", func(t *testing.T, at string) { must(t, os.Symlink("nowhere", at+lockSuffix)) }, "cannot listen at"},
		{"a pipe where the lock is to be", func(t *testing.T, at string) { must(t, syscall.Mkfifo(at+lockSuffix, 0o600)) }, "is not a lock of teletext"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := folder(t)
			at := filepath.Join(dir, "s")
			tt.there(t, at)
			before := names(t, dir)
			if strings.Contains(tt.name, "beside a lock") { // that may go: it is one of teletext
				before = slices.DeleteFunc(before, func(name string) bool { return name == "s"+lockSuffix })
			}
			s, err := Listen(at, Options{Check: anything})
			if tt.wrong != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wrong) {
					t.Errorf("the error is %v", err)
				}
				for _, name := range before {
					if !there(filepath.Join(dir, name)) {
						t.Errorf("%s is gone", name)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := call(t, at, "/k/a.md", ""); err != nil {
				t.Error(err)
			}
			s.Close()
			if left := names(t, dir); len(left) > 0 {
				t.Errorf("it leaves %q", left)
			}
		})
	}
}

func put(t *testing.T, path, s string) {
	t.Helper()
	must(t, os.WriteFile(path, []byte(s), 0o600))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, dir string) (out []string) {
	t.Helper()
	all, err := os.ReadDir(dir)
	must(t, err)
	for _, e := range all {
		out = append(out, e.Name())
	}
	return out
}

func TestListenPath(t *testing.T) {
	dir := folder(t)
	if _, err := Listen("", Options{}); !errors.Is(err, ErrNoPath) {
		t.Errorf("without a path: %v", err)
	}
	long := filepath.Join(dir, strings.Repeat("a", mostPath))
	if _, err := Listen(long, Options{}); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%d is the most", mostPath)) {
		t.Errorf("a long path: %v", err)
	}
	if left := names(t, dir); len(left) > 0 {
		t.Errorf("it leaves %q", left)
	}
	if _, err := Listen(filepath.Join(dir, "no", "s"), Options{}); err == nil || !strings.Contains(err.Error(), "no such file or directory") {
		t.Errorf("a directory that is not there: %v", err)
	}

	fits := filepath.Join(dir, strings.Repeat("a", mostPath-len(dir)-1))
	listen(t, fits, Options{})
	if err := call(t, fits, "/k/a.md", ""); err != nil {
		t.Errorf("one that just fits: %v", err)
	}

	// On Linux this would be no file, and nothing would keep others out
	t.Chdir(dir)
	listen(t, "@s", Options{})
	if !there(filepath.Join(dir, "@s")) {
		t.Error("@s is no file")
	}
	if err := call(t, "@s", "/k/a.md", ""); err != nil {
		t.Error(err)
	}
}

// TestLockOfAnother leaves an empty file that was there before.
func TestLockOfAnother(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	put(t, at+lockSuffix, "")
	listen(t, at, Options{}).Close()
	if b, err := os.ReadFile(at + lockSuffix); err != nil || len(b) > 0 {
		t.Errorf("it has %q, %v", b, err)
	}
}

// TestCloseAfterAnother leaves the socket that took the place of its own.
func TestCloseAfterAnother(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	s := listen(t, at, Options{})
	must(t, os.Remove(at))
	must(t, os.Remove(at+lockSuffix))
	s2 := listen(t, at, Options{})
	s.Close()
	if err := call(t, at, "/k/a.md", ""); err != nil {
		t.Errorf("the other one is gone: %v", err)
	}
	if !there(at + lockSuffix) {
		t.Error("its lock is gone")
	}
	s2.Close()
}

type viewer struct {
	cmd   *exec.Cmd
	stdin io.Closer
	says  string
}

func start(t *testing.T, at string) *viewer {
	t.Helper()
	self, err := os.Executable()
	must(t, err)
	v := &viewer{cmd: exec.Command(self)}
	// With coverage each writes a file at its end, and two at the same moment would
	// take the same name for it
	v.cmd.Env = append(os.Environ(), starter+"="+at, "GOCOVERDIR="+t.TempDir())
	v.stdin, err = v.cmd.StdinPipe()
	must(t, err)
	out, err := v.cmd.StdoutPipe()
	must(t, err)
	must(t, v.cmd.Start())
	t.Cleanup(func() {
		_ = v.cmd.Process.Kill()
		_ = v.cmd.Wait()
	})
	v.says, _ = bufio.NewReader(out).ReadString('\n')
	return v
}

// TestTogether has several processes begin at one moment, where one that was
// killed has left its socket. One of them listens in the end.
func TestTogether(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	killed := start(t, at)
	if killed.says != "listens\n" {
		t.Fatal(killed.says)
	}
	for range 5 {
		_ = killed.cmd.Process.Kill()
		_ = killed.cmd.Wait()
		if !there(at) || !there(at+lockSuffix) {
			t.Fatal("nothing is left of it")
		}
		all := make([]*viewer, 8)
		var wait sync.WaitGroup
		for i := range all {
			wait.Go(func() { all[i] = start(t, at) })
		}
		wait.Wait()
		killed = nil
		for _, v := range all {
			switch {
			case v.says == "listens\n" && killed == nil:
				killed = v
			case !strings.Contains(v.says, "a viewer listens at"):
				t.Errorf("one says %q", v.says)
			}
		}
		if killed == nil {
			t.Fatal("nobody listens")
		}
		if err := call(t, at, "/k/a.md", ""); err != nil {
			t.Errorf("the one that listens: %v", err)
		}
	}
}

// TestStopped does not take the place of a viewer that is alive and takes
// nothing: with its queue full, it looks as one that is gone on some systems.
func TestStopped(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	v := start(t, at)
	must(t, v.cmd.Process.Signal(syscall.SIGSTOP))
	for range 200 {
		c, err := net.DialTimeout("unix", at, 10*time.Millisecond)
		if err != nil {
			break
		}
		defer func() { _ = c.Close() }()
	}
	if _, err := Listen(at, Options{Check: anything}); err == nil || !strings.Contains(err.Error(), "a viewer listens at") {
		t.Errorf("the error is %v", err)
	}
	if !there(at) {
		t.Error("its socket is gone")
	}
}

// TestStop has nobody be told that it is opened once the screen is to go, while
// the socket is still there.
func TestStop(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	s := listen(t, at, Options{})
	must(t, call(t, at, "/k/a.md", ""))
	s.Stop()
	for range 3 {
		if err := call(t, at, "/k/a.md", ""); !errors.Is(err, ErrSilent) {
			t.Errorf("it says %v", err)
		}
	}
	if !there(at) {
		t.Error("the socket is gone")
	}
	s.Close()
	if there(at) {
		t.Error("the socket is left")
	}
}

// says sends a line, or a part of one, and gives the answer.
func says(t *testing.T, at, line string, ends bool) string {
	t.Helper()
	c, err := net.Dial("unix", at)
	must(t, err)
	defer func() { _ = c.Close() }()
	must(t, c.SetDeadline(time.Now().Add(stuckAfter)))
	_, _ = io.WriteString(c, line)
	if ends {
		_ = c.(*net.UnixConn).CloseWrite() //nolint:errcheck // it is one
	}
	b, _ := io.ReadAll(c)
	return string(b)
}

// TestRefuses has all that is no request be told so, and the next one go on.
func TestRefuses(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	s := listen(t, at, Options{Check: func(path string) error {
		if path == "/gone" {
			return errors.New("File not found: /gone")
		}
		return nil
	}})
	open := func(path string) string {
		b, err := json.Marshal(request{Version: version, Open: &target{Path: []byte(path)}})
		must(t, err)
		return string(b) + "\n"
	}
	long := func(n int) string { // a line of n bytes
		line := strings.TrimSuffix(open("/k/a.md"), "\n")
		return line + strings.Repeat(" ", n-len(line)-1) + "\n"
	}
	const unclear = "it does not understand the request"
	for _, tt := range []struct {
		name, line string
		ends       bool
		want       string
	}{
		{"cut", `{"version":1,"op`, true, unclear},
		{"without an end", strings.TrimSuffix(open("/k/a.md"), "\n"), true, unclear},
		{"empty", "\n", false, unclear},
		{"no JSON", "open /k/a.md\n", false, unclear},
		{"two on a line", strings.TrimSuffix(open("/k/a.md"), "\n") + open("/k/a.md"), false, unclear},
		{"too long", long(mostLine + 1), false, unclear},
		{"far too long", strings.Repeat("a", 4*mostLine), true, unclear},
		{"deep", `{"version":1,"open":` + strings.Repeat("[", 30_000) + "\n", false, unclear},
		{"another version", `{"version":2,"close":{}}` + "\n", false, "it is another version of teletext"},
		{"no version", `{"open":{"path":"L2E="}}` + "\n", false, "it is another version of teletext"},
		{"nothing to do", `{"version":1}` + "\n", false, unclear},
		{"something else to do", `{"version":1,"open":{"path":"L2E="},"run":"ls"}` + "\n", false, unclear},
		{"a relative path", open("k/a.md"), false, unclear},
		{"an empty path", open(""), false, unclear},
		{"a path with ..", open("/k/../a.md"), false, unclear},
		{"an address", open("https://example.com/a.md"), false, unclear},
		{"a path with NUL", open("/k/a\x00.md"), false, unclear},
		{"a long path", open("/" + strings.Repeat("a", 5000)), false, unclear},
		{"a file that is not there", open("/gone"), false, "File not found: /gone"},
	} {
		var got reply
		if s := says(t, at, tt.line, tt.ends); json.Unmarshal([]byte(s), &got) != nil || got.Refused != tt.want || !strings.HasSuffix(s, "\n") {
			t.Errorf("%s: %q", tt.name, s)
		}
	}
	if got := says(t, at, long(mostLine), false); got != `{"version":1}`+"\n" {
		t.Errorf("one that just fits: %q", got)
	}
	if got := next(t, s); len(got) != 1 {
		t.Errorf("%d are to be opened", len(got))
	}
}

// TestSilent has more connect than are heard, and say nothing.
func TestSilent(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	s := listen(t, at, Options{Patience: 200 * time.Millisecond})
	before := runtime.NumGoroutine()
	var held []net.Conn
	for range 3 * mostTalks {
		c, err := net.Dial("unix", at)
		must(t, err)
		held = append(held, c)
	}
	until(t, "they are given up", func() bool { return len(s.talks) == 0 && call(t, at, "/k/a.md", "") == nil })
	until(t, "nothing is left of them", func() bool { return runtime.NumGoroutine() <= before })
	// The last one is let go only after its answer
	until(t, "none is held", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.conns) == 0
	})
	for _, c := range held {
		_ = c.Close()
	}
}

func TestBusy(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	s := listen(t, at, Options{})
	for range mostTalks {
		c, err := net.Dial("unix", at)
		must(t, err)
		defer func() { _ = c.Close() }()
	}
	until(t, "all are heard", func() bool { return len(s.talks) == mostTalks })
	if err := call(t, at, "/k/a.md", ""); err == nil || err.Error() != "it is busy" {
		t.Errorf("one more: %v", err)
	}
}

// TestHungDisk refuses what the disk does not tell of, and leaves no more behind
// than it talks to at once.
func TestHungDisk(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	hangs := make(chan struct{})
	s := listen(t, at, Options{Look: time.Millisecond, Check: func(string) error { <-hangs; return nil }})
	for range mostTalks {
		if err := call(t, at, "/k/a.md", ""); err == nil || err.Error() != "the disk does not answer" {
			t.Fatalf("it says %v", err)
		}
	}
	if err := call(t, at, "/k/a.md", ""); err == nil || err.Error() != "it is busy" {
		t.Errorf("one more: %v", err)
	}
	close(hangs)
	until(t, "it hears again", func() bool { return len(s.talks) == 0 })
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) > 0 || s.waits > 0 {
		t.Error("what was refused is opened")
	}
}

// TestGaveUp does not open what someone asked for who is gone.
func TestGaveUp(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	begun, goOn := make(chan struct{}), make(chan struct{})
	s := listen(t, at, Options{Look: stuckAfter, Check: func(path string) error {
		if path == "/slow" {
			close(begun)
			<-goOn
		}
		return nil
	}})
	ctx, end := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Open(ctx, at, "/slow", "") }()
	<-begun
	end()
	if err := <-done; !errors.Is(err, ErrSilent) {
		t.Errorf("it says %v", err)
	}
	close(goOn)
	if err := call(t, at, "/k/a.md", ""); err != nil {
		t.Fatal(err)
	}
	until(t, "both are over", func() bool { return len(s.talks) == 0 })
	if got := next(t, s); len(got) != 1 || got[0].Path != "/k/a.md" {
		t.Errorf("got %+v", got)
	}
}

func TestMostWaiting(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	s := listen(t, at, Options{})
	for range mostWaiting {
		if err := callNext(t, s, at, "/k/a.md"); err != nil {
			t.Fatal(err)
		}
	}
	const full = "100 files are waiting to be opened"
	if err := callNext(t, s, at, "/k/a.md"); err == nil || err.Error() != full {
		t.Errorf("one more: %v", err)
	}
	asks := next(t, s) // to have been taken is not to be open
	if err := callNext(t, s, at, "/k/a.md"); err == nil || err.Error() != full {
		t.Errorf("one more: %v", err)
	}
	for i, a := range asks {
		a.Opened(i == 0)
	}
	if err := callNext(t, s, at, "/k/a.md"); err != nil {
		t.Errorf("once they are open: %v", err)
	}
}

func TestMostTabs(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	s := listen(t, at, Options{})
	ask := func(i int) error { return callNext(t, s, at, fmt.Sprintf("/k/%d.md", i)) }
	var tabs []Ask
	for i := range mostTabs {
		must(t, ask(i))
		a := next(t, s)[0]
		a.Opened(true)
		tabs = append(tabs, a)
	}
	const full = "100 files opened this way are open (close some)"
	if err := ask(mostTabs); err == nil || err.Error() != full {
		t.Errorf("one more: %v", err)
	}
	must(t, ask(3)) // which has a tab
	next(t, s)[0].Opened(false)
	if err := ask(mostTabs); err == nil || err.Error() != full {
		t.Errorf("one more: %v", err)
	}
	s.Shows([]string{"/k/mine.md"}) // which the user has opened
	must(t, callNext(t, s, at, "/k/mine.md"))
	next(t, s)[0].Opened(false)
	tabs[3].Closed()
	must(t, ask(mostTabs))
	next(t, s)[0].Opened(false) // the user has it open already
	must(t, ask(mostTabs+1))
	next(t, s)[0].Opened(true)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.tabs) != mostTabs || s.waits != 0 {
		t.Errorf("%d tabs, %d wait", len(s.tabs), s.waits)
	}
}

// TestCloseMeanwhile has nobody be told that it is opened by one that ends.
func TestCloseMeanwhile(t *testing.T) {
	at := filepath.Join(folder(t), "s")
	begun, goOn := make(chan struct{}), make(chan struct{})
	s := listen(t, at, Options{Look: stuckAfter, Check: func(string) error { close(begun); <-goOn; return nil }})
	done := make(chan error, 1)
	go func() { done <- call(t, at, "/k/a.md", "") }()
	<-begun
	s.Close()
	if err := <-done; !errors.Is(err, ErrSilent) {
		t.Errorf("it says %v", err)
	}
	close(goOn)
	until(t, "it is over", func() bool { return len(s.talks) == 0 })
}

// TestOpenWithoutViewer calls what is no viewer.
func TestOpenWithoutViewer(t *testing.T) {
	dir := folder(t)
	at := func(name string) string { return filepath.Join(dir, name) }
	leftover(t, at("left"))
	put(t, at("file"), "")
	// answers has something listen that says that, and then waits or not.
	answers := func(name, s string, waits bool) {
		l, err := net.Listen("unix", at(name))
		must(t, err)
		t.Cleanup(func() { _ = l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				_, _ = bufio.NewReader(c).ReadString('\n')
				_, _ = io.WriteString(c, s)
				if !waits {
					_ = c.Close()
				}
			}
		}()
	}
	answers("closes", "", false)
	answers("silent", "", true)
	answers("cut", `{"version":1`, false)
	answers("long", strings.Repeat("a", 2*mostLine), true)
	answers("odd", "HTTP/1.1 400\n", false)
	answers("nothing", "{}\n", false)
	answers("echo", `{"version":1,"open":{"path":"L2svYS5tZA=="}}`+"\n", false)
	answers("null", "null\n", false)
	answers("other", `{"version":999}`+"\n", false)
	for name, want := range map[string]error{
		"gone": ErrNone, "left": ErrNone, "file": ErrNone, "": ErrNone, strings.Repeat("a", 200): ErrNone,
		"closes": ErrSilent, "silent": ErrSilent, "cut": ErrSilent, "long": ErrSilent, "odd": ErrSilent,
		"echo": ErrSilent, "nothing": ErrSilent, "null": ErrSilent, "other": ErrSilent,
	} {
		wait := stuckAfter
		if name == "silent" {
			wait = 50 * time.Millisecond
		}
		ctx, end := context.WithTimeout(t.Context(), wait)
		if err := Open(ctx, at(name), "/k/a.md", ""); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
		end()
	}
	if err := call(t, at("gone"), "/k/a.md", strings.Repeat("a", mostLine)); err == nil || errors.Is(err, ErrNone) {
		t.Errorf("a heading that is too long: %v", err)
	}
}

// TestRequest keeps the shape of what is sent: the two ends can be of two
// versions.
func TestRequest(t *testing.T) {
	line, err := encode(request{Version: version, Open: &target{Path: []byte("/k/a.md"), Heading: "b"}})
	if want := `{"version":1,"open":{"path":"L2svYS5tZA==","heading":"b"}}` + "\n"; err != nil || !bytes.Equal(line, []byte(want)) {
		t.Errorf("got %s, %v", line, err)
	}
}
