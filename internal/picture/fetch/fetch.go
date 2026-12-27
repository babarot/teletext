// Package fetch gets images from the web. The addresses come from documents
// that others wrote, so it goes only to the public internet: a document must
// not make teletext ask a machine or a program that only the user can reach.
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"syscall"
	"time"
)

// The limits of one image.
const (
	Limit   = 10 * time.Second
	MaxSize = 10 << 20

	maxRedirects = 5
)

// What can go wrong, besides a StatusError and what the network does.
var (
	ErrNotWeb    = errors.New("not a web address")
	ErrPrivate   = errors.New("the address is not on the public internet")
	ErrTooLarge  = errors.New("larger than 10 MB")
	ErrTimeout   = errors.New("no answer in 10 seconds")
	ErrRedirects = errors.New("too many redirects")
)

// StatusError is an answer other than 200.
type StatusError int

func (e StatusError) Error() string { return fmt.Sprintf("the server answered %d", int(e)) }

// Client gets images.
type Client struct {
	http  *http.Client
	limit time.Duration
}

// New returns a client.
func New() *Client {
	return newClient(Limit, func(address string) error { return check(address, net.InterfaceAddrs) })
}

func newClient(limit time.Duration, check func(address string) error) *Client {
	c := &Client{limit: limit}
	dialer := &net.Dialer{
		// The transport goes on connecting when a request is given up, so
		// connecting has a limit of its own, and so has the handshake
		Timeout: limit,
		// This runs for every connection, after the name was looked up and
		// before anything is sent. A check of the URL would miss a name that
		// leads to a private address, and one that changes between two looks.
		Control: func(_, address string, _ syscall.RawConn) error { return check(address) },
	}
	c.http = &http.Client{
		Transport: &http.Transport{
			// No proxy: it would connect in our place, unchecked
			Proxy:                  nil,
			DialContext:            dialer.DialContext,
			TLSHandshakeTimeout:    limit,
			ForceAttemptHTTP2:      true,
			MaxIdleConns:           8,
			IdleConnTimeout:        30 * time.Second,
			MaxResponseHeaderBytes: 256 << 10,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return ErrRedirects
			}
			// Where it was sent from is nobody's business
			req.Header.Del("Referer")
			return checkURL(req.URL)
		},
	}
	return c
}

// Get returns what is at address, as it came.
func (c *Client) Get(ctx context.Context, address string) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, ErrNotWeb // the error has the address in it
	}
	if err := checkURL(u); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeoutCause(ctx, c.limit, ErrTimeout)
	defer cancel()
	body, err := c.get(ctx, u)
	if err != nil && ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	return body, err
}

func (c *Client) get(ctx context.Context, u *url.URL) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrNotWeb
	}
	req.Header.Set("User-Agent", "teletext")
	// Those that can be drawn, so that a server with several sends one
	req.Header.Set("Accept", "image/svg+xml,image/webp,image/png,image/jpeg,image/gif")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, StatusError(res.StatusCode)
	}
	if res.ContentLength > MaxSize {
		return nil, ErrTooLarge
	}
	// What is read is counted as it is after decompression
	body, err := io.ReadAll(io.LimitReader(res.Body, MaxSize+1))
	if err != nil {
		return nil, err
	}
	if len(body) > MaxSize {
		return nil, ErrTooLarge
	}
	return body, nil
}

func checkURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return ErrNotWeb
	}
	return nil
}

// check refuses an address that is not on the public internet, and those of
// this machine, which can be public. own gives the latter.
func check(address string, own func() ([]net.Addr, error)) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	addr := ap.Addr().Unmap()
	if !public(addr) {
		return ErrPrivate
	}
	addrs, err := own()
	if err != nil {
		return err
	}
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err != nil {
			continue
		}
		if mine := p.Addr().Unmap().WithZone(""); mine == addr || mine == inside(addr) {
			return ErrPrivate
		}
	}
	return nil
}

// Ranges that hold an IPv4 address, and where in them.
var (
	nat64  = netip.MustParsePrefix("64:ff9b::/96") // the last 4 bytes
	sixTo4 = netip.MustParsePrefix("2002::/16")    // the 4 after the prefix
)

// inside is the IPv4 address that addr leads to when it holds one, and addr
// itself otherwise.
func inside(addr netip.Addr) netip.Addr {
	if b := addr.As16(); nat64.Contains(addr) {
		return netip.AddrFrom4([4]byte(b[12:]))
	} else if sixTo4.Contains(addr) {
		return netip.AddrFrom4([4]byte(b[2:6]))
	}
	return addr
}

// global is what of IPv6 is given out for the internet.
var global = netip.MustParsePrefix("2000::/3")

// special are the ranges set aside for other uses than the public internet
// that netip does not know of.
var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // shared address space: carriers, and private networks laid over the internet
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), // documentation
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarks
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),     // protocols, Teredo among them
	netip.MustParsePrefix("2001:db8::/32"), // documentation
	netip.MustParsePrefix("3fff::/20"),     // documentation
}

// public reports whether addr is one of the public internet.
func public(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.Zone() != "" {
		return false
	}
	if in := inside(addr); in != addr {
		return public(in)
	}
	if addr.Is6() && !global.Contains(addr) {
		return false
	}
	return !slices.ContainsFunc(special, func(p netip.Prefix) bool { return p.Contains(addr) })
}
