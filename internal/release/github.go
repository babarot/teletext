package release

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// lookTime is how long a look may take, and notesTime reading the notes,
	// which someone waits to see.
	lookTime  = 3 * time.Second
	notesTime = 10 * time.Second
	// maxHeader is the most a server may send before the text itself.
	maxHeader = 64 << 10
	// maxNotes is how much of the release notes is read.
	maxNotes = 1 << 20

	agent = "teletext"
)

// newHTTP is a client that follows no redirect, keeps no cookie, and adds no
// header of its own to a request.
func newHTTP() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			// The one thing read from the environment of the process and not from
			// what is passed down: the rules for proxies are long, and the
			// standard library has them for the process only.
			Proxy:                  http.ProxyFromEnvironment,
			ProxyConnectHeader:     http.Header{"User-Agent": {agent}},
			DisableCompression:     true,
			ForceAttemptHTTP2:      true,
			MaxResponseHeaderBytes: maxHeader,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// ask sends a request that says nothing but which page is wanted, and that
// teletext wants it. The next one is far away, so end closes the connection.
func (c *Client) ask(ctx context.Context, method, address string) (resp *http.Response, end func(), err error) {
	if err := context.Cause(ctx); err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", agent)
	resp, err = c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	return resp, func() {
		_ = resp.Body.Close()
		c.http.CloseIdleConnections()
	}, nil
}

// latest is the newest release that GitHub tells of. The page of the latest
// release leads to the one of its tag, and that address is all that is read. The
// API would tell it too, but answers an address without a login 60 times an
// hour, which other programs may have used up. No pre-release is ever the latest
// there.
func (c *Client) latest(ctx context.Context) (Version, error) {
	ctx, cancel := context.WithTimeout(ctx, c.lookTime)
	defer cancel()
	from := c.site + "/releases/latest"
	resp, end, err := c.ask(ctx, http.MethodHead, from)
	if err != nil {
		return Version{}, err
	}
	end()
	to := resp.Header.Get("Location")
	if resp.StatusCode/100 != 3 || to == "" {
		return Version{}, fmt.Errorf("%s leads to no release: %s", from, resp.Status)
	}
	// It can be relative. Where it leads to must be this very repository, and
	// the address nothing but that of a tag.
	base, err := url.Parse(from)
	if err != nil {
		return Version{}, err
	}
	u, err := base.Parse(to)
	if err != nil {
		return Version{}, fmt.Errorf("%s leads to %.200q, which is no address", from, to)
	}
	tag := u.Path[strings.LastIndexByte(u.Path, '/')+1:]
	v, err := ParseVersion(tag)
	if err != nil || u.String() != c.site+"/releases/tag/"+v.String() {
		return Version{}, fmt.Errorf("%s leads to %.200q, which is no release of teletext", from, to)
	}
	return v, nil
}

// notesAt is the CHANGELOG.md as it was at v, which has all releases up to it,
// and whether there was more of it than is read.
func (c *Client) notesAt(ctx context.Context, v Version) (src string, cut bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, c.notesTime)
	defer cancel()
	from := c.files + "/" + v.String() + "/CHANGELOG.md"
	resp, end, err := c.ask(ctx, http.MethodGet, from)
	if err != nil {
		return "", false, err
	}
	defer end()
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("%s: %s", from, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxNotes+1))
	if err != nil {
		return "", false, fmt.Errorf("%s: %w", from, errors.Join(err, context.Cause(ctx)))
	}
	if len(b) > maxNotes {
		return string(b[:maxNotes]), true, nil
	}
	return string(b), false, nil
}
