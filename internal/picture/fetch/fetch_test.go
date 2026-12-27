package fetch

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPublic(t *testing.T) {
	for _, tt := range []struct {
		addr string
		want bool
	}{
		{"8.8.8.8", true},
		{"1.1.1.1", true},
		{"100.63.255.255", true},
		{"100.128.0.1", true},
		{"172.15.0.1", true},
		{"172.32.0.1", true},
		{"2606:4700:4700::1111", true},
		{"::ffff:8.8.8.8", true},
		{"64:ff9b::808:808", true}, // 8.8.8.8 behind NAT64
		{"2002:808:808::1", true},  // 8.8.8.8 behind 6to4

		{"0.0.0.0", false},
		{"0.1.2.3", false},
		{"10.0.0.1", false},
		{"100.64.0.1", false}, // shared by a provider, or a private network over the internet
		{"100.127.255.255", false},
		{"127.0.0.1", false},
		{"127.9.9.9", false},
		{"169.254.169.254", false}, // what a cloud tells its machines
		{"172.16.0.1", false},
		{"172.31.255.255", false},
		{"192.0.0.1", false},
		{"192.0.2.1", false},
		{"192.88.99.1", false},
		{"192.168.1.1", false},
		{"198.18.0.1", false},
		{"198.19.255.255", false},
		{"198.51.100.1", false},
		{"203.0.113.1", false},
		{"224.0.0.1", false},
		{"240.0.0.1", false},
		{"255.255.255.255", false},
		{"::", false},
		{"::1", false},
		{"::127.0.0.1", false},
		{"::ffff:127.0.0.1", false},
		{"::ffff:10.0.0.1", false},
		{"64:ff9b::7f00:1", false},
		{"64:ff9b::a00:1", false},
		{"64:ff9b:1::1", false},
		{"100::1", false},
		{"2001::1", false},
		{"2001:db8::1", false},
		{"2002:7f00:1::1", false},
		{"2002:c0a8:101::1", false},
		{"3fff::1", false},
		{"fc00::1", false},
		{"fd7a:115c:a1e0::1", false},
		{"fe80::1", false},
		{"fe80::1%en0", false},
		{"fec0::1", false},
		{"ff02::1", false},
	} {
		if got := public(netip.MustParseAddr(tt.addr)); got != tt.want {
			t.Errorf("public(%s) = %v, want %v", tt.addr, got, tt.want)
		}
	}
}

// An address of this machine may be a public one.
func TestOwnAddress(t *testing.T) {
	own := func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("8.8.4.4"), Mask: net.CIDRMask(24, 32)}}, nil
	}
	if err := check("8.8.4.4:80", own); !errors.Is(err, ErrPrivate) {
		t.Errorf("its own address: got %v", err)
	}
	if err := check("[::ffff:8.8.4.4]:80", own); !errors.Is(err, ErrPrivate) {
		t.Errorf("its own address written as IPv6: got %v", err)
	}
	if err := check("8.8.4.5:80", own); err != nil {
		t.Errorf("a neighbor: got %v", err)
	}
	for _, a := range []string{"[64:ff9b::808:404]:80", "[2002:808:404::1]:80"} { // the same inside IPv6
		if err := check(a, own); !errors.Is(err, ErrPrivate) {
			t.Errorf("%s: got %v", a, err)
		}
	}
	unknown := func() ([]net.Addr, error) { return nil, errors.New("no") }
	if err := check("8.8.4.5:80", unknown); err == nil {
		t.Error("the addresses of this machine are not known, and it goes on")
	}
}

// server counts the connections made to it, whether or not they ask anything.
func server(t *testing.T, h http.HandlerFunc) (url string, connections *atomic.Int32) {
	t.Helper()
	connections = new(atomic.Int32)
	s := httptest.NewUnstartedServer(h)
	s.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	s.Start()
	t.Cleanup(s.Close)
	return s.URL, connections
}

func TestLocalServerIsNeverReached(t *testing.T) {
	url, connections := server(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("secret")) })
	port := url[strings.LastIndex(url, ":"):]
	for _, u := range []string{url, "http://localhost" + port, "http://[::ffff:127.0.0.1]" + port, "http://0.0.0.0" + port} {
		if _, err := New().Get(t.Context(), u); !errors.Is(err, ErrPrivate) {
			t.Errorf("%s: got %v", u, err)
		}
	}
	if n := connections.Load(); n != 0 {
		t.Errorf("the server had %d connections", n)
	}
}

// only allows the one server a test made to stand for the internet.
func only(url string) *Client {
	return onlyFor(Limit, url)
}

func onlyFor(limit time.Duration, url string) *Client {
	return newClient(limit, func(addr string) error {
		if "http://"+addr == url {
			return nil
		}
		return ErrPrivate
	})
}

func TestRedirectToLocalServer(t *testing.T) {
	local, connections := server(t, func(http.ResponseWriter, *http.Request) {})
	for _, to := range []string{local, strings.Replace(local, "127.0.0.1", "localhost", 1)} {
		url, _ := server(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, http.StatusFound) })
		if _, err := only(url).Get(t.Context(), url); !errors.Is(err, ErrPrivate) {
			t.Errorf("to %s: got %v", to, err)
		}
	}
	if n := connections.Load(); n != 0 {
		t.Errorf("the local server had %d connections", n)
	}
}

func TestGet(t *testing.T) {
	var asked http.Header
	url, _ := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			http.SetCookie(w, &http.Cookie{Name: "a", Value: "b"})
			http.Redirect(w, r, "/image", http.StatusMovedPermanently)
			return
		}
		asked = r.Header
		_, _ = w.Write([]byte("an image"))
	})
	got, err := only(url).Get(t.Context(), url+"/moved")
	if err != nil || string(got) != "an image" {
		t.Fatalf("got %q, %v", got, err)
	}
	if asked.Get("User-Agent") != "teletext" || asked.Get("Referer") != "" || asked.Get("Cookie") != "" {
		t.Errorf("asked with %v", asked)
	}
}

func TestRefuses(t *testing.T) {
	var bomb bytes.Buffer
	z := gzip.NewWriter(&bomb)
	_, _ = z.Write(make([]byte, MaxSize+1))
	_ = z.Close()
	url, _ := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/large":
			w.Header().Set("Content-Length", "10485761")
		case "/endless":
			b := make([]byte, 1<<20)
			for {
				if _, err := w.Write(b); err != nil {
					return
				}
			}
		case "/bomb":
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(bomb.Bytes())
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/file":
			http.Redirect(w, r, "file:///etc/hosts", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	})
	for _, tt := range []struct {
		url  string
		want error
	}{
		{url + "/large", ErrTooLarge},
		{url + "/endless", ErrTooLarge},
		{url + "/bomb", ErrTooLarge},
		{url + "/loop", ErrRedirects},
		{url + "/file", ErrNotWeb},
		{url + "/nothing", StatusError(404)},
		{"file:///etc/hosts", ErrNotWeb},
		{"ftp://example.com/a.png", ErrNotWeb},
		{"a.png", ErrNotWeb},
		{"http://", ErrNotWeb},
		{"http://a b/", ErrNotWeb},
	} {
		// More time than a reader would wait, since a busy machine needs seconds
		// for the largest ones
		if _, err := onlyFor(time.Minute, url).Get(t.Context(), tt.url); !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.url, err, tt.want)
		}
	}
}

func TestSlowServer(t *testing.T) {
	url, _ := server(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("a start"))
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	})
	c := onlyFor(50*time.Millisecond, url)
	if _, err := c.Get(t.Context(), url); !errors.Is(err, ErrTimeout) {
		t.Errorf("got %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Get(ctx, url); !errors.Is(err, context.Canceled) {
		t.Errorf("when canceled got %v", err)
	}
}

// A server that takes the connection and then says nothing must not keep it:
// the transport goes on connecting after the request was given up.
func TestSilentTLS(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	closed := make(chan error, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			closed <- err
			return
		}
		defer c.Close()
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, err = io.Copy(io.Discard, c)
		closed <- err
	}()
	c := newClient(50*time.Millisecond, func(string) error { return nil })
	if _, err := c.Get(t.Context(), "https://"+l.Addr().String()); err == nil {
		t.Error("got an answer")
	}
	if err := <-closed; err != nil {
		t.Errorf("the connection is still there: %v", err)
	}
}

// A proxy would connect in our place, to where we cannot see.
func TestNoProxy(t *testing.T) {
	url, connections := server(t, func(http.ResponseWriter, *http.Request) {})
	t.Setenv("HTTP_PROXY", url)
	c := only(url)
	if _, err := c.Get(t.Context(), "http://192.0.2.1/a.png"); !errors.Is(err, ErrPrivate) {
		t.Errorf("got %v", err)
	}
	if connections.Load() != 0 {
		t.Error("the proxy was asked")
	}
}
