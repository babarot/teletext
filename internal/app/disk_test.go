package app

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
)

func TestDiskSource(t *testing.T) {
	root := t.TempDir()
	d := disk{root}
	for path, want := range map[string]string{
		filepath.Join(root, "a.md"):         "a.md",
		filepath.Join(root, "sub", "b.md"):  filepath.Join("sub", "b.md"),
		filepath.Join(root, "..", "c.md"):   filepath.Join(filepath.Dir(root), "c.md"),
		filepath.Join(root, "odd\x1b[m.md"): `"odd\x1b[m.md"`,
	} {
		s := d.Source(path)
		if s.Path != path || s.Name.String() != want {
			t.Errorf("%s is called %s, want %s", s.Path, s.Name, want)
		}
		if _, _, err := s.Read(t.Context()); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %v", path, err)
		}
	}
}
