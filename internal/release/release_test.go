package release

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestMain runs the test binary as another teletext when it is asked to: what
// processes do to each other cannot be seen within one.
func TestMain(m *testing.M) {
	if len(os.Args) == 5 && os.Args[1] == "child" {
		child(os.Args[2], os.Args[3], os.Args[4])
		return
	}
	os.Exit(m.Run())
}

var settings = []string{"scrollbar", "code.wrap"}

// child does one thing as a teletext v0.5.0, and prints whether it told.
func child(what, dir, site string) {
	c := New(Options{Dir: dir, Running: "0.5.0", Released: true, Site: site + sitePath, Files: site})
	var cl *Claim
	var err error
	switch what {
	case "update":
		cl, err = c.ClaimUpdate(context.Background(), settings)
	case "newer":
		cl, err = c.ClaimNewer(context.Background())
	case "look":
		_, err = c.Look(context.Background())
	case "first run":
		if _, err = c.Started(context.Background(), settings, true); err == nil {
			_, err = c.Look(context.Background())
		}
	case "dies":
		if cl, _ = c.ClaimNewer(context.Background()); cl != nil {
			os.Exit(3) // with the right to tell, and nothing told
		}
	}
	if cl != nil {
		err = errors.Join(err, cl.Told())
	}
	fmt.Print(cl != nil, " ", err)
}

// v is the version 0.n.0.
func v(n int) Version { return Version{0, n, 0} }

// hub stands in for GitHub.
type hub struct {
	*httptest.Server
	asked  atomic.Int32
	mu     sync.Mutex
	answer http.HandlerFunc
	last   *http.Request
}

func newHub(t *testing.T, answer http.HandlerFunc) *hub {
	t.Helper()
	h := &hub{answer: answer}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.asked.Add(1)
		h.mu.Lock()
		h.last = r
		answer := h.answer
		h.mu.Unlock()
		answer(w, r)
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *hub) say(answer http.HandlerFunc) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.answer = answer
}

// leads answers with a redirect.
func leads(to string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header()["Location"] = []string{to}
		w.WriteHeader(http.StatusFound)
	}
}

const (
	sitePath = "/babarot/teletext"
	tagPage  = sitePath + "/releases/tag/"
)

// viewer is a teletext with a clock of its own.
type viewer struct {
	*Client
	at time.Time
}

var noon = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func open(dir string, h *hub, running string, edit ...func(*Options)) *viewer {
	p := &viewer{at: noon}
	o := Options{Dir: dir, Running: running, Released: true, Now: func() time.Time { return p.at },
		Site: h.URL + sitePath, Files: h.URL + "/files"}
	for _, e := range edit {
		e(&o)
	}
	p.Client = New(o)
	p.lockWait = 2 * time.Second
	return p
}

func own(o *Options) { o.Released = false }

func (p *viewer) look(t *testing.T) Version {
	t.Helper()
	got, err := p.Look(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// start is Started, for one that must not fail.
func (p *viewer) start(t *testing.T, looks bool) Updated {
	t.Helper()
	u, err := p.Started(t.Context(), settings, looks)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// tells reports whether there was a newer version to tell, and tells it.
func (p *viewer) tells(t *testing.T) bool {
	t.Helper()
	cl, err := p.ClaimNewer(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if cl == nil {
		return false
	}
	if err := cl.Told(); err != nil {
		t.Fatal(err)
	}
	return true
}

func write(t *testing.T, dir, name, s string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func contents(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseVersion(t *testing.T) {
	for s, want := range map[string]Version{"0.5.0": {0, 5, 0}, "v1.20.3": {1, 20, 3}, "999999.0.0": {999999, 0, 0}} {
		if got, err := ParseVersion(s); err != nil || got != want {
			t.Errorf("%q is %v, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "v", "1.2", "1.2.3.4", "v0.6.0-rc.1", "0.6.0+1", "1.-2.3", "1.+2.3", "1. 2.3", "vv1.2.3",
		"0.0.0", "v01.2.3", "1.02.3", "1000000.0.0", "latest", "1.2.３", "1.2.3\n", "1.2.3/"} {
		if got, err := ParseVersion(s); err == nil {
			t.Errorf("%q is %v", s, got)
		}
	}
	in := []Version{{0, 9, 9}, {0, 10, 0}, {1, 0, 0}, {1, 0, 1}}
	if !slices.IsSortedFunc(in, Version.Compare) || v(5).Compare(v(5)) != 0 {
		t.Error("the versions are not in their order")
	}
	if v(5).URL() != "https://github.com/babarot/teletext/releases/tag/v0.5.0" || (Version{}).URL() != Page {
		t.Errorf("their pages are %s and %s", v(5).URL(), Version{}.URL())
	}
}

func TestLook(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	h := newHub(t, leads(tagPage+"v0.6.0"))
	p := open(dir, h, "0.5.0")
	if got, err := p.Known(); err != nil || !got.IsZero() {
		t.Fatalf("before the first look: %v, %v", got, err)
	}
	if got := p.look(t); got != v(6) {
		t.Fatalf("got %v", got)
	}
	// Others hear of it without a look, until a day has gone
	other := open(dir, h, "0.5.0")
	other.at = noon.Add(23 * time.Hour)
	if got := other.look(t); got != v(6) || h.asked.Load() != 1 {
		t.Fatalf("another teletext: %v after %d looks", got, h.asked.Load())
	}
	h.say(leads(h.URL + tagPage + "v0.7.0")) // GitHub gives the whole address
	other.at = noon.Add(24 * time.Hour)
	if got := other.look(t); got != v(7) || h.asked.Load() != 2 {
		t.Fatalf("a day later: %v after %d looks", got, h.asked.Load())
	}
	// One that runs it has nothing newer
	if got := open(dir, h, "0.7.0").look(t); !got.IsZero() {
		t.Errorf("v0.7.0 is told of %v", got)
	}
}

// Whoever watches the requests learns that someone has a teletext, and no more.
func TestWhatIsSent(t *testing.T) {
	h := newHub(t, leads(tagPage+"v0.6.0"))
	p := open(t.TempDir(), h, "0.5.0")
	check := func(method, path string) {
		t.Helper()
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.last.Method != method || h.last.URL.String() != path || h.last.ContentLength > 0 {
			t.Errorf("asked %s %s", h.last.Method, h.last.URL)
		}
		if len(h.last.Header) != 1 || h.last.Header.Get("User-Agent") != "teletext" || h.last.Close {
			t.Errorf("sent %v, close %v", h.last.Header, h.last.Close)
		}
	}
	p.look(t)
	check("HEAD", sitePath+"/releases/latest")
	h.say(notes(changelog))
	if _, err := p.Newer(t.Context(), v(6)); err != nil {
		t.Fatal(err)
	}
	check("GET", "/files/v0.6.0/CHANGELOG.md")
}

// A build that is no release asks nobody and leaves nothing behind: it may have
// settings that no release has.
func TestTakesNoPart(t *testing.T) {
	for name, tt := range map[string]struct {
		running string
		edit    func(*Options)
	}{
		"not a release build":  {"0.5.0", own},
		"no version":           {"(devel)", func(*Options) {}},
		"a pre-release runs":   {"0.5.0-rc.1", func(*Options) {}},
		"before the first one": {"0.0.0", func(*Options) {}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			h := newHub(t, leads(tagPage+"v0.6.0"))
			p := open(dir, h, tt.running, tt.edit, func(o *Options) { o.Changelog = changelog })
			if u := p.start(t, true); !u.IsZero() {
				t.Errorf("told of the update %v", u)
			}
			if got := p.look(t); !got.IsZero() {
				t.Errorf("knows of %v", got)
			}
			for _, claim := range []func() (*Claim, error){
				func() (*Claim, error) { return p.ClaimNewer(t.Context()) },
				func() (*Claim, error) { return p.ClaimUpdate(t.Context(), settings) },
			} {
				if cl, err := claim(); cl != nil || err != nil {
					t.Errorf("claims %v, %v", cl, err)
				}
			}
			if rs, err := p.Newer(t.Context(), v(6)); len(rs) != 0 || err != nil {
				t.Errorf("reads %v, %v", rs, err)
			}
			if len(p.Notes()) != 4 || !p.Running().IsZero() {
				t.Errorf("it has %d releases and runs %v", len(p.Notes()), p.Running())
			}
			if e, err := os.ReadDir(dir); err != nil || len(e) != 0 || h.asked.Load() != 0 {
				t.Errorf("it left %v, %v after %d requests", e, err, h.asked.Load())
			}
		})
	}
}

func TestLookFails(t *testing.T) {
	elsewhere := newHub(t, func(http.ResponseWriter, *http.Request) {})
	for name, answer := range map[string]http.HandlerFunc{
		"no redirect":           func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
		"an error":              func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"nowhere":               func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusFound) },
		"another host":          leads(elsewhere.URL + tagPage + "v0.9.0"),
		"another host, alike":   leads("//127.0.0.1.example.com" + tagPage + "v0.9.0"),
		"another scheme":        leads("ftp://127.0.0.1" + tagPage + "v0.9.0"),
		"another repository":    leads("/babarot/other/releases/tag/v0.9.0"),
		"no release yet":        leads(sitePath + "/releases"),
		"a pre-release":         leads(tagPage + "v0.9.0-rc.1"),
		"another kind of tag":   leads(tagPage + "nightly"),
		"a tag without the v":   leads(tagPage + "0.9.0"),
		"a zero before":         leads(tagPage + "v0.09.0"),
		"below a tag":           leads(tagPage + "v0.9.0/v0.9.0"),
		"up from a tag":         leads(tagPage + "x/../v0.9.0?a=b"),
		"an escaped slash":      leads(sitePath + "/releases/tag%2fv0.9.0"),
		"a query":               leads(tagPage + "v0.9.0?x"),
		"a fragment":            leads(tagPage + "v0.9.0#x"),
		"no address":            leads("http://[::1"),
		"too large":             leads(tagPage + strings.Repeat("9", 2*maxHeader)),
		"slow":                  func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		"the connection breaks": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		"a user in the address": func(w http.ResponseWriter, r *http.Request) {
			leads("http://someone@"+r.Host+tagPage+"v0.9.0")(w, r)
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, recordFile, `{"checked_at":"2026-12-01T00:00:00Z","latest":"0.6.0","told":"0.6.0"}`)
			h := newHub(t, answer)
			p := open(dir, h, "0.5.0")
			if name == "slow" {
				p.lookTime = time.Second // less can be over before the request is there
			}
			if got, err := p.Look(t.Context()); err == nil || got != v(6) {
				t.Errorf("%v, %v; want an error and what was known", got, err)
			}
			// The next try is a day away
			p.at = noon.Add(time.Hour)
			if got := p.look(t); got != v(6) || h.asked.Load() != 1 {
				t.Errorf("an hour later: %v after %d looks", got, h.asked.Load())
			}
			if p.tells(t) {
				t.Error("told of it again")
			}
		})
	}
	if n := elsewhere.asked.Load(); n != 0 {
		t.Errorf("the other host was asked %d times", n)
	}
}

// When it may no longer use the network, a look stops wherever it is.
func TestLookStops(t *testing.T) {
	t.Run("while it waits for the lock", func(t *testing.T) {
		dir := t.TempDir()
		h := newHub(t, leads(tagPage+"v0.6.0"))
		a, b := open(dir, h, "0.5.0"), open(dir, h, "0.5.0")
		unlock, err := a.lock(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, err := b.Look(ctx)
			done <- err
		}()
		time.Sleep(20 * time.Millisecond)
		cancel()
		unlock()
		if err := <-done; !errors.Is(err, context.Canceled) || h.asked.Load() != 0 {
			t.Errorf("%v after %d requests", err, h.asked.Load())
		}
	})
	t.Run("while it is asked", func(t *testing.T) {
		there := make(chan struct{})
		h := newHub(t, func(_ http.ResponseWriter, r *http.Request) {
			close(there)
			<-r.Context().Done()
		})
		p := open(t.TempDir(), h, "0.5.0")
		p.lookTime = time.Minute
		ctx, cancel := context.WithCancel(t.Context())
		go func() { <-there; cancel() }()
		if got, err := p.Look(ctx); !errors.Is(err, context.Canceled) || !got.IsZero() {
			t.Errorf("%v, %v", got, err)
		}
	})
	t.Run("before it begins", func(t *testing.T) {
		h := newHub(t, leads(tagPage+"v0.6.0"))
		p := open(t.TempDir(), h, "0.5.0")
		p.start(t, true) // which claims the first look
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := p.Look(ctx)
		_, nerr := p.Newer(ctx, v(6))
		if err == nil || nerr == nil || h.asked.Load() != 0 {
			t.Errorf("%v, %v after %d requests", err, nerr, h.asked.Load())
		}
	})
}

func TestClockSetBack(t *testing.T) {
	h := newHub(t, leads(tagPage+"v0.6.0"))
	p := open(t.TempDir(), h, "0.5.0")
	p.look(t)
	p.at = noon.Add(-5 * time.Second) // corrected
	p.look(t)
	if n := h.asked.Load(); n != 1 {
		t.Errorf("%d looks after some seconds back", n)
	}
	p.at = noon.AddDate(-1, 0, 0)
	p.look(t)
	p.at = p.at.Add(time.Hour)
	p.look(t)
	if n := h.asked.Load(); n != 2 {
		t.Errorf("%d looks after a year back, want 2", n)
	}
}

func TestBrokenFiles(t *testing.T) {
	for name, s := range map[string]string{
		"empty": "", "not JSON": "<html>", "null": "null", "a list": "[1]", "half": `{"checked_at":"2026-`,
		"other types": `{"checked_at":5,"latest":{}}`, "no versions": `{"checked_at":"2026-12-01T00:00:00Z","latest":"new","told":"0.6.0-rc.1"}`,
		"huge": strings.Repeat(" ", maxFile+1),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range []string{recordFile, lastFile, knownFile} {
				write(t, dir, f, s)
			}
			h := newHub(t, leads(tagPage+"v0.6.0"))
			p := open(dir, h, "0.5.0")
			if got, _ := p.Known(); !got.IsZero() {
				t.Errorf("it knows of %v", got)
			}
			if u, _ := p.Started(t.Context(), settings, true); !u.IsZero() {
				t.Errorf("told of the update %+v", u)
			}
			if got := p.look(t); got != v(6) || h.asked.Load() != 1 {
				t.Errorf("%v after %d looks", got, h.asked.Load())
			}
			// It ran here before, so this is news
			if !p.tells(t) {
				t.Error("not told of it")
			}
			if got := contents(t, dir, lastFile); got != "0.5.0\n" {
				t.Errorf("last_version is %q", got)
			}
			if got := contents(t, dir, knownFile); !strings.HasSuffix(got, "scrollbar\ncode.wrap\n") {
				t.Errorf("known_settings is %q", got)
			}
		})
	}
}

// When nothing can be written every teletext would look and tell each time, so
// none does.
func TestReadOnly(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	dir := t.TempDir()
	h := newHub(t, leads(tagPage+"v0.7.0"))
	write(t, dir, recordFile, `{"checked_at":"2026-12-01T00:00:00Z","latest":"0.6.0"}`)
	write(t, dir, lastFile, "0.4.0\n")
	write(t, dir, knownFile, "scrollbar\n")
	mode := func(path string, m os.FileMode) {
		t.Helper()
		if err := os.Chmod(path, m); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { mode(dir, 0o700) })
	for _, withLocks := range []bool{false, true} {
		if withLocks { // an earlier run left them, so that only writing fails
			write(t, dir, lockFile, "")
			write(t, dir, noticeLock, "")
		}
		mode(dir, 0o500)
		p := open(dir, h, "0.5.0")
		if got, err := p.Look(t.Context()); err == nil || got != v(6) || h.asked.Load() != 0 {
			t.Errorf("%v, %v after %d looks", got, err, h.asked.Load())
		}
		if cl, err := p.ClaimNewer(t.Context()); cl != nil || err == nil {
			t.Errorf("claimed: %v, %v", cl, err)
		}
		if cl, err := p.ClaimUpdate(t.Context(), settings); cl != nil || err == nil {
			t.Errorf("claimed the update: %v, %v", cl, err)
		}
		mode(dir, 0o700)
	}

	// One that is told stays told, though the names of the settings cannot be kept
	odd := t.TempDir()
	write(t, odd, lastFile, "0.4.0\n")
	if err := os.Mkdir(filepath.Join(odd, knownFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if cl, err := open(odd, h, "0.5.0").ClaimUpdate(t.Context(), settings); err != nil || cl == nil || cl.Told() == nil {
		t.Errorf("got %v, %v", cl, err)
	}
	if cl, _ := open(odd, h, "0.5.0").ClaimUpdate(t.Context(), settings); cl != nil {
		t.Error("the update is told again")
	}

	// Files that cannot be written, in a folder that can, are replaced
	for _, f := range []string{recordFile, lastFile, knownFile} {
		mode(filepath.Join(dir, f), 0o400)
	}
	p := open(dir, h, "0.5.0")
	cl, err := p.ClaimUpdate(t.Context(), settings)
	if err != nil || cl == nil || cl.Told() != nil {
		t.Errorf("got %v, %v", cl, err)
	}
	if got := p.look(t); got != v(7) {
		t.Errorf("got %v", got)
	}
}

func TestStarted(t *testing.T) {
	for _, tt := range []struct {
		name, last, known string
		settings          []string // nil when no update is told
		updated           bool
		keepsLast, keeps  string // after it was told
	}{
		{name: "the first run", keepsLast: "0.5.0\n", keeps: "scrollbar\ncode.wrap\n"},
		{name: "the same version", last: "0.5.0\n", known: "scrollbar\ncode.wrap\n", keepsLast: "0.5.0\n", keeps: "scrollbar\ncode.wrap\n"},
		{name: "an update", last: "0.4.0\n", known: "scrollbar\ncode.wrap\n", updated: true, keepsLast: "0.5.0\n", keeps: "scrollbar\ncode.wrap\n"},
		{name: "with a new setting", last: "v0.4.0", known: "scrollbar\nold.gone\n", updated: true, settings: []string{"code.wrap"}, keepsLast: "0.5.0\n", keeps: "scrollbar\nold.gone\ncode.wrap\n"},
		{name: "with no settings known", last: "0.4.0\n", updated: true, keepsLast: "0.5.0\n", keeps: "scrollbar\ncode.wrap\n"},
		{name: "a step back", last: "0.6.0\n", known: "scrollbar\n", keepsLast: "0.6.0\n", keeps: "scrollbar\ncode.wrap\n"},
		{name: "the version is not known", known: "scrollbar\n", keepsLast: "0.5.0\n", keeps: "scrollbar\ncode.wrap\n"},
		{name: "lines that are no names", last: "0.4.0\n", known: "scrollbar\r\n\x00\x1b[2J\n\n", updated: true, settings: []string{"code.wrap"}, keepsLast: "0.5.0\n", keeps: "scrollbar\ncode.wrap\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, s := range map[string]string{lastFile: tt.last, knownFile: tt.known} {
				if s != "" {
					write(t, dir, name, s)
				}
			}
			h := newHub(t, leads(tagPage+"v0.6.0"))
			// Until it is told, each start has it to tell
			for range 2 {
				u := open(dir, h, "0.5.0").start(t, false)
				if u.IsZero() == tt.updated || !slices.Equal(u.Settings, tt.settings) || tt.updated && u.To != v(5) {
					t.Errorf("got %+v", u)
				}
			}
			p := open(dir, h, "0.5.0")
			cl, err := p.ClaimUpdate(t.Context(), settings)
			if err != nil || (cl != nil) != tt.updated {
				t.Fatalf("claimed %v, %v", cl, err)
			}
			if cl != nil {
				if err := cl.Told(); err != nil {
					t.Fatal(err)
				}
			}
			if last, known := contents(t, dir, lastFile), contents(t, dir, knownFile); last != tt.keepsLast || known != tt.keeps {
				t.Errorf("kept %q and %q", last, known)
			}
			if u := p.start(t, false); !u.IsZero() {
				t.Errorf("told twice: %+v", u)
			}
			if cl, err := p.ClaimUpdate(t.Context(), settings); cl != nil || err != nil {
				t.Errorf("claimed twice: %v, %v", cl, err)
			}
			if h.asked.Load() != 0 {
				t.Error("it went to the network")
			}
		})
	}
}

// What was out when teletext was installed is no news, and what comes out later
// is, whenever the first look was.
func TestFirstRun(t *testing.T) {
	for _, tt := range []struct {
		name string
		run  func(t *testing.T, dir string, h *hub)
		want bool
	}{
		{"it looks at once", func(t *testing.T, dir string, h *hub) {
			p := open(dir, h, "0.5.0")
			p.start(t, true)
			if got := p.look(t); got != v(6) {
				t.Errorf("knows of %v", got)
			}
		}, false},
		{"it is not to look", func(t *testing.T, dir string, h *hub) {
			open(dir, h, "0.5.0").start(t, false)
			p := open(dir, h, "0.5.0")
			p.start(t, true)
			p.look(t)
		}, true},
		{"it is to look later on", func(t *testing.T, dir string, h *hub) {
			p := open(dir, h, "0.5.0")
			p.start(t, false)
			p.look(t)
		}, true},
		{"it is told not to look for days", func(t *testing.T, dir string, h *hub) {
			p := open(dir, h, "0.5.0")
			p.start(t, true)
			p.at = noon.Add(2 * between)
			p.look(t)
		}, true},
		{"it ends before it looks", func(t *testing.T, dir string, h *hub) {
			open(dir, h, "0.5.0").start(t, true)
			p := open(dir, h, "0.5.0")
			p.start(t, true)
			if p.look(t); h.asked.Load() != 0 {
				t.Error("it looked again")
			}
			p.at = noon.Add(between)
			p.look(t)
		}, true},
		{"the look fails", func(t *testing.T, dir string, h *hub) {
			h.say(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
			p := open(dir, h, "0.5.0")
			p.start(t, true)
			if _, err := p.Look(t.Context()); err == nil {
				t.Error("no error")
			}
			h.say(leads(tagPage + "v0.6.0"))
			p.at = noon.Add(between)
			p.look(t)
		}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "state")
			h := newHub(t, leads(tagPage+"v0.6.0"))
			tt.run(t, dir, h)
			p := open(dir, h, "0.5.0")
			if got, err := p.Known(); got != v(6) || err != nil {
				t.Errorf("known is %v, %v", got, err)
			}
			if got := p.tells(t); got != tt.want {
				t.Errorf("told: %v, want %v", got, tt.want)
			}
			// The one after it is news to all
			h.say(leads(tagPage + "v0.7.0"))
			p.at = noon.Add(3 * between)
			p.look(t)
			if !p.tells(t) || p.tells(t) {
				t.Error("the next version is not told once")
			}
		})
	}
}

// Whoever has the right to tell keeps the others waiting. When it leaves, the
// next one has it.
func TestClaim(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, lastFile, "0.4.0\n")
	write(t, dir, recordFile, `{"checked_at":"2026-12-23T11:00:00Z","latest":"0.6.0"}`)
	h := newHub(t, leads(tagPage+"v0.6.0"))
	a, b := open(dir, h, "0.5.0"), open(dir, h, "0.5.0")
	b.lockWait = 50 * time.Millisecond
	for name, claim := range map[string]func(p *viewer) (*Claim, error){
		"newer":  func(p *viewer) (*Claim, error) { return p.ClaimNewer(t.Context()) },
		"update": func(p *viewer) (*Claim, error) { return p.ClaimUpdate(t.Context(), settings) },
	} {
		first, err := claim(a)
		if err != nil || first == nil {
			t.Fatalf("%s: %v, %v", name, first, err)
		}
		if cl, err := claim(b); cl != nil || err == nil {
			t.Errorf("%s: two have it: %v, %v", name, cl, err)
		}
		first.Leave()
		first.Leave()
		if err := first.Told(); err != nil { // too late, and does nothing
			t.Error(err)
		}
		second, err := claim(b)
		if err != nil || second == nil {
			t.Fatalf("%s: nobody has it after it was left: %v, %v", name, second, err)
		}
		if err := second.Told(); err != nil {
			t.Fatal(err)
		}
		if cl, err := claim(a); cl != nil || err != nil {
			t.Errorf("%s: told twice: %v, %v", name, cl, err)
		}
	}
	if got, err := a.Known(); err != nil || got != v(6) || h.asked.Load() != 0 {
		t.Errorf("what was found is lost: %v, %v", got, err)
	}
}

// run starts this many children at the same moment, and tells how many told.
func run(t *testing.T, n int, what, dir, site string) (told int) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out := make([][]byte, n)
	errs := make([]error, n)
	var all sync.WaitGroup
	for i := range n {
		cmd := exec.CommandContext(t.Context(), exe, "child", what, dir, site) //nolint:gosec // it is this test
		// With coverage each writes a file at its end, and two at the same moment would
		// take the same name for it
		cmd.Env = append(os.Environ(), "GOCOVERDIR="+t.TempDir())
		all.Go(func() { out[i], errs[i] = cmd.CombinedOutput() })
	}
	all.Wait()
	for i := range out {
		switch s := string(out[i]); {
		case what == "dies":
		case errs[i] != nil:
			t.Errorf("%s: %v: %s", what, errs[i], s)
		case s == "true <nil>":
			told++
		case s != "false <nil>":
			t.Errorf("%s: %s", what, s)
		}
	}
	return told
}

func TestManyAtOnce(t *testing.T) {
	const many = 10
	h := newHub(t, leads(tagPage+"v0.6.0"))
	for what, want := range map[string]struct {
		told  int
		asked int32
	}{"update": {1, 0}, "newer": {1, 0}, "look": {0, 1}} {
		dir := t.TempDir()
		write(t, dir, lastFile, "0.4.0\n")
		write(t, dir, knownFile, "scrollbar\n")
		if what == "newer" {
			write(t, dir, recordFile, `{"checked_at":"2026-12-01T00:00:00Z","latest":"0.6.0"}`)
		}
		h.asked.Store(0)
		if got := run(t, many, what, dir, h.URL); got != want.told || h.asked.Load() != want.asked {
			t.Errorf("%s: %d told and %d asked", what, got, h.asked.Load())
		}
	}

	// On the first run of all, one looks and nobody tells
	dir := filepath.Join(t.TempDir(), "state")
	h.asked.Store(0)
	run(t, many, "first run", dir, h.URL)
	if n := h.asked.Load(); n != 1 {
		t.Errorf("%d looks on the first run", n)
	}
	if got := run(t, 1, "newer", dir, h.URL); got != 0 {
		t.Error("told of what was out before")
	}
}

// One that ends with the right to tell leaves it to the others.
func TestTellerDies(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, recordFile, `{"checked_at":"2026-12-01T00:00:00Z","latest":"0.6.0"}`)
	h := newHub(t, leads(tagPage+"v0.6.0"))
	run(t, 3, "dies", dir, h.URL)
	if got := run(t, 3, "newer", dir, h.URL); got != 1 {
		t.Errorf("%d told", got)
	}
}

func TestUpdateHint(t *testing.T) {
	dir := t.TempDir()
	cellar := filepath.Join(dir, "Cellar", "teletext", "0.5.0", "bin")
	if err := os.MkdirAll(cellar, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, cellar, "teletext", "")
	link := filepath.Join(dir, "teletext")
	if err := os.Symlink(filepath.Join(cellar, "teletext"), link); err != nil {
		t.Fatal(err)
	}
	for exe, want := range map[string]string{
		"/nix/store/abc-teletext-0.5.0/bin/teletext": "update with Nix",
		link:                         "brew upgrade teletext",
		"/usr/local/bin/teletext":    "github.com/babarot/teletext/releases",
		"/home/x/nix/store/teletext": "github.com/babarot/teletext/releases",
		"/opt/Cellar/other/teletext": "github.com/babarot/teletext/releases",
		"":                           "github.com/babarot/teletext/releases",
	} {
		if got := UpdateHint(exe).String(); got != want {
			t.Errorf("%q: %q, want %q", exe, got, want)
		}
	}
}
