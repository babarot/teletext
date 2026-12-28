package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/teletext/internal/config"
	"github.com/babarot/teletext/internal/picture/render"
)

// releaseEnv has the test binary be a teletext of a release: the version, then
// what stands in for GitHub. The teletext that is built for the other tests is
// none, and looks for nothing.
const releaseEnv = "TELETEXT_TEST_RELEASE"

// asRelease does not return when the test binary is to be a release.
func asRelease() {
	version, site, ok := strings.Cut(os.Getenv(releaseEnv), " ")
	if !ok {
		return
	}
	if viewer := os.Getenv(render.Env); viewer != "" {
		os.Exit(render.Main(viewer))
	}
	b := Build{Changelog: changelog, as: &released{version: version, site: site + "/babarot/teletext", files: site + "/files"}}
	os.Exit(b.Run(os.Args[1:], os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}

const changelog = `# Changelog

## [v0.3.0](https://github.com/babarot/teletext/compare/v0.2.0...v0.3.0) - 2027-02-14
### New Features
- Open a file in a viewer that is already running by @someone in https://github.com/babarot/teletext/pull/31
- Follow links between files and go back by @someone in https://github.com/babarot/teletext/pull/33
### Bug fixes
- Keep the place in the text when an image above it is drawn later by @someone in https://github.com/babarot/teletext/pull/35

## [v0.2.0](https://github.com/babarot/teletext/compare/v0.1.0...v0.2.0) - 2027-01-28
### New Features
- Add bookmarks by @someone in https://github.com/babarot/teletext/pull/12

## [v0.1.0](https://github.com/babarot/teletext/commits/v0.1.0) - 2027-01-10

The first release of teletext: read Markdown in the terminal.

### Reading

- GitHub's Markdown, with alerts, details and tables
  - Read again when a file changes
`

// hub stands in for GitHub. Whatever goes elsewhere gets nowhere and fails the
// test.
type hub struct {
	*httptest.Server
	self, proxy string

	mu     sync.Mutex
	latest string // empty when there is no answer but an error
	asked  []string
}

func newHub(t testing.TB, latest string) *hub {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("teletext asked for %s %s", r.Method, r.Host)
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	h := &hub{self: self, proxy: proxy.URL, latest: latest}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.asked = append(h.asked, r.Method+" "+r.URL.Path)
		latest := h.latest
		h.mu.Unlock()
		switch {
		case latest == "":
			w.WriteHeader(http.StatusServiceUnavailable)
		case r.URL.Path == "/babarot/teletext/releases/latest":
			w.Header().Set("Location", "/babarot/teletext/releases/tag/"+latest)
			w.WriteHeader(http.StatusFound)
		case r.URL.Path == "/files/"+latest+"/CHANGELOG.md":
			_, _ = w.Write([]byte(changelog))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *hub) requests() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.asked, ", ")
}

func (h *hub) turns(latest string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.latest = latest
}

const (
	looked    = "HEAD /babarot/teletext/releases/latest"
	readNotes = "GET /files/v0.3.0/CHANGELOG.md"
)

const stateFiles = ".local/state/teletext/"

// ranBefore has a version have run here, at some time, that had all the settings
// but one.
func ranBefore(version string) map[string]string {
	return map[string]string{"letter.md": letter, stateFiles + "last_version": version + "\n", stateFiles + "known_settings": knownBefore()}
}

func knownBefore() string {
	var b strings.Builder
	for _, d := range config.All() {
		if d.Name != "release.check" {
			b.WriteString(d.Name + "\n")
		}
	}
	return b.String()
}

// shoot keeps the screen in the folder of SHOTS, for people to look at.
func (p *program) shoot(name string) {
	p.t.Helper()
	dir := os.Getenv("SHOTS")
	if dir == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(p.screen()+"\n"), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

func (p *program) gone(s string) {
	p.t.Helper()
	p.until("no "+s, func() bool { return !strings.Contains(p.screen(), s) })
}

// TestProgramRelease finds a new version, reads its notes, and updates to it.
func TestProgramRelease(t *testing.T) {
	t.Parallel()
	h := newHub(t, "v0.3.0")
	p := open(t, opening{args: []string{"letter.md"}, files: ranBefore("0.2.0"), hub: h, version: "0.2.0"})
	p.wants("Greetings", "teletext v0.3.0 is out · ? w what's new")
	p.types("?")
	p.wants("teletext v0.2.0", "v0.3.0 is out · github.com/babarot/teletext/releases")
	p.types("w")
	p.wants("What's new", "v0.3.0  2027-02-14", "not installed · github.com", "Follow links between files and go back #33", "v0.2.0  2027-01-28  installed")
	p.types("\x1b")
	p.wants("Keys", "z unfold all")
	p.types("qq")
	p.ends(0)
	if got := h.requests(); got != looked+", "+readNotes {
		t.Errorf("asked were %s", got)
	}

	// The next one neither asks nor tells it again, though it knows it
	p = open(t, opening{args: []string{"letter.md"}, home: p.home, hub: h, version: "0.2.0"})
	p.wants("Greetings")
	p.types("?")
	p.wants("v0.3.0 is out")
	p.types("qq")
	p.ends(0)

	// After the update there is nothing to ask for
	home := p.home
	put(t, home, stateFiles+"known_settings", knownBefore())
	for i := range 2 {
		p = open(t, opening{args: []string{"letter.md"}, home: home, hub: h, version: "0.3.0"})
		p.wants("Greetings")
		if i == 0 {
			p.wants("Updated to v0.3.0 · 1 new setting · ? w what's new")
		} else {
			time.Sleep(time.Second)
			if s := p.screen(); strings.Contains(s, "Updated to") {
				t.Errorf("it is told twice:\n%s", s)
			}
		}
		p.types("?w")
		p.wants("v0.3.0  2027-02-14  installed")
		p.types("qq")
		p.ends(0)
	}
	if got := h.requests(); got != looked+", "+readNotes {
		t.Errorf("asked were %s", got)
	}
	if log := p.log(); strings.Contains(log, "Follow links") || strings.Contains(log, `"level":"WARN"`) {
		t.Errorf("the log says\n%s", log)
	}
}

// TestProgramReleaseOff has nobody ask, by the setting and by a mistake in it, and
// neither in a build that is no release.
func TestProgramReleaseOff(t *testing.T) {
	t.Parallel()
	for name, conf := range map[string]string{"off": "[release]\ncheck = false\n", "a mistake": "[release]\ncheck = \"false\"\n"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHub(t, "v0.3.0")
			files := ranBefore("0.2.0")
			files[".config/teletext/config.toml"] = conf
			files[stateFiles+"release.json"] = `{"checked_at":"2026-01-01T00:00:00Z","latest":"0.3.0"}`
			p := open(t, opening{args: []string{"letter.md"}, files: files, hub: h, version: "0.2.0"})
			p.wants("Greetings")
			time.Sleep(time.Second)
			p.types("?w")
			p.wants("v0.2.0  2027-01-28  installed")
			if s := p.screen(); strings.Contains(s, "v0.3.0") {
				t.Errorf("it tells of a newer version:\n%s", s)
			}
			p.types("qq")
			p.ends(0)
			if got := h.requests(); got != "" {
				t.Errorf("asked were %s", got)
			}
		})
	}
}

// TestProgramReleaseOpens has all that leads to GitHub be opened with the command
// of the settings: the key, the number of a change, and the address that is there
// when the notes cannot be read.
func TestProgramReleaseOpens(t *testing.T) {
	t.Parallel()
	h := newHub(t, "v0.3.0")
	home := t.TempDir()
	files := ranBefore("0.2.0")
	files["browser"] = "#!/bin/sh\necho \"$1\" >>\"$HOME/opened\"\n"
	files[".config/teletext/config.toml"] = "open.url = \"" + filepath.Join(home, "browser") + "\"\n"
	for name, s := range files {
		put(t, home, name, s)
	}
	if err := os.Chmod(filepath.Join(home, "browser"), 0o700); err != nil { //nolint:gosec // it is a program
		t.Fatal(err)
	}
	want := ""
	opens := func(p *program, url string) {
		t.Helper()
		want += url + "\n"
		p.until("opened is "+want, func() bool {
			b, _ := os.ReadFile(filepath.Join(home, "opened")) //nolint:gosec // it is in a folder of the test
			return string(b) == want
		})
		p.wants("Opened in the browser: " + url)
	}
	const page = "https://github.com/babarot/teletext/releases"
	p := open(t, opening{args: []string{"letter.md"}, home: home, hub: h, version: "0.2.0"})
	p.wants("is out")
	p.types("?w")
	p.wants("running #31")
	p.types("o")
	opens(p, page)
	p.clicks("#31")
	opens(p, "https://github.com/babarot/teletext/pull/31")
	p.types("qq")
	p.ends(0)

	h.turns("")
	p = open(t, opening{args: []string{"letter.md"}, home: home, hub: h, version: "0.2.0"})
	p.wants("Greetings")
	p.types("?")
	p.wants("is out")
	p.types("w")
	p.wants("Could not read the notes")
	p.clicks("github.com/babarot/teletext/releases")
	opens(p, page)
	p.types("qq")
	p.ends(0)
}

// clicks presses the first of a text that is on the screen.
func (p *program) clicks(s string) {
	p.t.Helper()
	p.wants(s)
	for y, l := range strings.Split(p.screen(), "\n") {
		if before, _, ok := strings.Cut(l, s); ok {
			x := ansi.StringWidth(before) + 1
			p.types(fmt.Sprintf("\x1b[<0;%d;%dM\x1b[<0;%d;%dm", x, y+1, x, y+1))
			return
		}
	}
	p.t.Fatalf("no %q to press", s)
}

// TestProgramReleaseMany starts ten at the same moment. One of them asks, and one
// tells.
func TestProgramReleaseMany(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ version, tells, asked string }{
		{"0.2.0", "teletext v0.3.0 is out", looked}, {"0.3.0", "Updated to v0.3.0", looked},
	} {
		h := newHub(t, "v0.3.0")
		home := t.TempDir()
		for name, s := range ranBefore("0.2.0") {
			put(t, home, name, s)
		}
		var all []*program
		for range 10 {
			all = append(all, open(t, opening{args: []string{"letter.md"}, home: home, hub: h, version: tt.version}))
		}
		telling := func() (n int) {
			for _, p := range all {
				if strings.Contains(p.screen(), tt.tells) {
					n++
				}
			}
			return n
		}
		for _, p := range all {
			p.wants("Greetings")
		}
		all[0].until("one tells", func() bool { return telling() > 0 })
		time.Sleep(2 * time.Second)
		if n := telling(); n != 1 {
			t.Errorf("%s: %d tell of it", tt.tells, n)
		}
		if got := h.requests(); got != tt.asked {
			t.Errorf("%s: asked were %s", tt.tells, got)
		}
		for _, p := range all {
			p.types("q")
			p.ends(0)
		}
	}
}

// TestProgramReleaseStates has each state of the releases on screens of three
// widths. SHOTS=<folder> keeps what they show.
func TestProgramReleaseStates(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, runs, before string
		tells, keys, notes string
	}{
		{"out", "0.2.0", "0.2.0", "teletext v0.3.0 is out", "v0.3.0 is out · ", "v0.3.0  2027-02-14"},
		{"updated", "0.3.0", "0.2.0", "Updated to v0.3.0", "teletext v0.3.0", "v0.3.0  2027-02-14  installed"},
		{"offline", "0.2.0", "0.2.0", "teletext v0.3.0 is out", "v0.3.0 is out · ", "Could not read the notes of v0.3.0"},
		{"source", "", "", "", "built from source", "This teletext was built from source"},
	} {
		for _, w := range []int{48, 76, 150} {
			t.Run(tt.name+"-"+map[int]string{48: "48", 76: "76", 150: "150"}[w], func(t *testing.T) {
				t.Parallel()
				o := opening{args: []string{"letter.md"}, files: ranBefore(tt.before), w: w, h: 30}
				h := newHub(t, "v0.3.0")
				if tt.runs != "" {
					o.hub, o.version = h, tt.runs
				}
				if tt.name == "offline" { // it was known before
					h.turns("")
					o.files[stateFiles+"release.json"] = `{"checked_at":"` + time.Now().Format(time.RFC3339) + `","latest":"0.3.0"}`
				}
				p := open(t, o)
				p.wants("Greetings")
				if tt.tells != "" {
					p.wants(tt.tells)
				} else {
					time.Sleep(time.Second)
				}
				p.shoot(t.Name()[strings.IndexByte(t.Name(), '/')+1:] + "-1-news")
				p.types("?")
				p.wants(tt.keys)
				p.shoot(t.Name()[strings.IndexByte(t.Name(), '/')+1:] + "-2-keys")
				p.types("w")
				p.wants("What's new", tt.notes)
				p.gone("Reading the notes")
				p.shoot(t.Name()[strings.IndexByte(t.Name(), '/')+1:] + "-3-notes")
				p.types("qq")
				p.ends(0)
			})
		}
	}
}
