package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/xdg"
)

func TestOpener(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	fakeEditor(t, bin, "rex", "")
	const url = "https://example.com/?a='b';$(c)&d"
	for _, tt := range []struct {
		env             xdg.Env
		system, command string
		want            []string
	}{
		{nil, "darwin", "", []string{"open", url}},
		{nil, "linux", "", []string{"xdg-open", url}},
		{xdg.Env{"REX_BLOCK=1", "PATH=" + bin}, "darwin", "", []string{"rex", "open", url}},
		{xdg.Env{"REX_BLOCK=1", "PATH=/nowhere"}, "darwin", "", []string{"open", url}},
		{xdg.Env{"PATH=" + bin}, "darwin", "", []string{"open", url}},
		{xdg.Env{"REX_BLOCK=1", "PATH=" + bin}, "darwin", "firefox -new-tab", []string{"firefox", "-new-tab", url}},
		{nil, "darwin", `open -a "My Browser" --u={url} x`, []string{"open", "-a", "My Browser", "--u=" + url, "x"}},
	} {
		if got := opener(tt.env, tt.system, tt.command, url); !slices.Equal(got, tt.want) {
			t.Errorf("%q on %s with %q = %q, want %q", tt.command, tt.system, tt.env, got, tt.want)
		}
	}
}

func TestOpenURL(t *testing.T) {
	t.Parallel()
	bin, home := t.TempDir(), t.TempDir()
	fakeEditor(t, bin, "browser", "")
	fakeEditor(t, bin, "broken", `echo "no display" >&2; exit 3`)
	env := xdg.Env{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + home, "XDG_CONFIG_HOME=" + home}
	set := func(command string) {
		t.Helper()
		write(t, filepath.Join(home, "teletext", "config.toml"), "open.url = \""+command+"\"\n", 0o600)
	}
	const url = "https://example.com/$(touch${IFS}x);a&b"
	set("browser {url} -x")
	if err := openURL(env)(t.Context(), url); err != nil {
		t.Fatal(err)
	}
	want := "[" + url + "][-x]"
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(bin, "browser.args"))
		if string(b) == want {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("it was given %q, want %q", b, want)
		}
	}
	for command, want := range map[string]string{"broken": "broken: no display", "nothere": "nothere: nothere is not installed"} {
		set(command)
		if err := openURL(env)(t.Context(), url); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s gives %v, want %q", command, err, want)
		}
	}
}
