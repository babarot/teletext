package app

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/babarot/teletext/internal/xdg"
)

func TestDictionary(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	at := func(name string) string { return filepath.Join(home, name) }
	write(t, at("dict"), "かんじ\t漢字\n", 0o600)
	write(t, at("other"), "\x82\xa9\t\x8a\xbf\n", 0o600)
	if err := syscall.Mkfifo(at("pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	large, err := os.Create(at("large"))
	if err != nil {
		t.Fatal(err)
	}
	if err := large.Truncate(1 << 40); err != nil { // nothing is on the disk
		t.Fatal(err)
	}
	if err := large.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ path, wrong string }{
		{at("dict"), ""},
		{"~/dict", ""},
		{"~/none", "no such file"},
		{"~/other", "it is not UTF-8"},
		{"~/pipe", "it is not a regular file"},
		{"~/", "it is not a regular file"},
		{"~/large", "it is larger than 32 MB"},
	} {
		d, err := dictionary(xdg.Env{"HOME=" + home})(t.Context(), tt.path)
		switch {
		case tt.wrong != "":
			if err == nil || !strings.Contains(err.Error(), tt.wrong) {
				t.Errorf("%s: %v, want %q", tt.path, err, tt.wrong)
			}
		case err != nil:
			t.Errorf("%s: %v", tt.path, err)
		default:
			if from, _ := d.Matcher("kanji").Next("漢字", 0, 1); from != 0 {
				t.Errorf("%s: it finds nothing", tt.path)
			}
		}
	}
	if _, err := dictionary(nil)(t.Context(), "~/dict"); err == nil {
		t.Error("without a home there is one")
	}
}
