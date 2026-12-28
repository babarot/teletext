package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/state"
)

func many(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "Paragraph %d of many.\n\n", i)
	}
	return b.String()
}

// records are the files of what is known of the documents.
func records(t testing.TB, home string) []string {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(home, ".local", "state", "teletext", "documents", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// TestProgramReadsOn ends the program in every way, and starts it again.
func TestProgramReadsOn(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(p *program){
		"q":       func(p *program) { p.types("q"); p.ends(0) },
		"ctrl+c":  func(p *program) { p.types("\x03"); p.ends(0) },
		"SIGTERM": func(p *program) { _ = p.cmd.Process.Signal(syscall.SIGTERM); p.code() },
		"SIGHUP":  func(p *program) { _ = p.cmd.Process.Signal(syscall.SIGHUP); p.code() },
		"SIGKILL": func(p *program) { // which leaves what was written before
			p.until("it is written", func() bool { return len(records(p.t, p.home)) > 0 })
			_ = p.cmd.Process.Kill()
			p.code()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := open(t, opening{args: []string{"letter.md"}, files: map[string]string{"letter.md": many(200)}})
			p.wants("Paragraph 0 ")
			p.types("jjjjjjjjjj  ")
			p.wants("Paragraph 33 ")
			end(p)
			p = open(t, opening{args: []string{"letter.md"}, home: p.home})
			p.wants("Paragraph 33 ")
			if strings.Contains(p.written(), "Paragraph 0 ") {
				t.Error("the start was on the screen before")
			}
			p.types("q")
			p.ends(0)
		})
	}
}

// TestTwoPrograms has one document open in two teletext. Nothing is lost of the
// file, and the place is that of the one that ends last.
func TestTwoPrograms(t *testing.T) {
	t.Parallel()
	first := open(t, opening{args: []string{"letter.md"}, files: map[string]string{"letter.md": many(200)}})
	first.wants("Paragraph 0 ")
	first.types("    ")
	first.wants("Paragraph 60 ")
	second := open(t, opening{args: []string{"letter.md"}, home: first.home})
	second.wants("Paragraph ")
	second.types("G")
	second.wants("Paragraph 199 ")
	second.types("q")
	second.ends(0)
	first.types("q")
	first.ends(0)
	if all := records(t, first.home); len(all) != 1 {
		t.Errorf("there are %v", all)
	}
	p := open(t, opening{args: []string{"letter.md"}, home: first.home})
	p.wants("Paragraph 60 ")
	p.types("q")
	p.ends(0)
}

// TestProgramNotWritable reads where nothing can be kept.
func TestProgramNotWritable(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	put(t, home, ".local/state/teletext", "a file")
	p := open(t, opening{args: []string{"letter.md"}, home: home, files: map[string]string{"letter.md": many(200)}})
	p.wants("Paragraph 0 ")
	p.types("  ")
	p.wants("Paragraph 30 ")
	time.Sleep(4 * time.Second)
	if s := p.screen(); strings.Contains(s, "not a directory") {
		t.Errorf("it is told, and nobody asked for anything:\n%s", s)
	}
	p.types("q")
	p.ends(0)
}

// TestProgramForgets only looks at a document for a moment, with too many others
// remembered.
func TestProgramForgets(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	for i := range 1200 {
		path := fmt.Sprintf("/old/%d.md", i)
		is, err := json.Marshal(state.Record{Version: 1, Path: path, Seen: int64(i)})
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256([]byte(path))
		put(t, home, ".local/state/teletext/documents/"+hex.EncodeToString(h[:16])+".json", string(is))
	}
	p := open(t, opening{args: []string{"letter.md"}, home: home, files: map[string]string{"letter.md": many(200)}})
	p.wants("Paragraph 0 ")
	p.until("they are forgotten", func() bool { return len(records(t, home)) <= 1000 })
	p.types("q")
	p.ends(0)
	if n := len(records(t, home)); n != 1001 {
		t.Errorf("%d are remembered", n)
	}
}

// TestProgramKeepsNoBookmark adds one where nothing can be kept, and quits.
func TestProgramKeepsNoBookmark(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	put(t, home, ".local/state/teletext", "a file")
	p := open(t, opening{args: []string{"letter.md"}, home: home, files: map[string]string{"letter.md": many(200)}})
	p.wants("Paragraph 0 ")
	p.types("mq")
	p.ends(1)
	if s := p.written(); !strings.Contains(s, "teletext: Bookmark not kept: not a directory") {
		t.Errorf("it is not told: %q", s[max(len(s)-300, 0):])
	}
}

// TestVague does not keep anything by a path that may be of another document.
func TestVague(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for path, want := range map[string]bool{"a.md": false, "gone/../a.md": true} {
		docs, err := documents([]string{path})
		if err != nil || docs[0].vague != want {
			t.Errorf("%s: %+v, %v", path, docs, err)
		}
	}
	if err := os.Mkdir("gone", 0o700); err != nil {
		t.Fatal(err)
	}
	if docs, err := documents([]string{"gone/../a.md"}); err != nil || docs[0].vague {
		t.Errorf("with the directory: %+v, %v", docs, err)
	}
}

// TestTwoProgramsBookmark adds bookmarks to one document in two teletext, and
// goes to them in a third.
func TestTwoProgramsBookmark(t *testing.T) {
	t.Parallel()
	first := open(t, opening{args: []string{"letter.md"}, files: map[string]string{"letter.md": "# One\n\n" + many(100) + "# Two\n\n" + many(100)}})
	first.wants("Paragraph 0 ")
	second := open(t, opening{args: []string{"letter.md"}, home: first.home})
	second.wants("Paragraph 0 ")
	first.types("m")
	second.types("]]m")
	first.wants("Bookmarked (' lists them)")
	second.wants("Bookmarked (' lists them)")
	second.until("both are written", func() bool {
		all := records(t, first.home)
		if len(all) == 0 {
			return false
		}
		b, err := os.ReadFile(all[0])
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "Paragraph") || strings.Contains(string(b), "One") {
			t.Errorf("the text is in the file: %s", b)
		}
		return strings.Count(string(b), `"made"`) == 2
	})
	for _, p := range []*program{first, second} {
		p.types("q")
		p.ends(0)
	}
	put(t, first.home, "other.md", "Words\n")
	p := open(t, opening{args: []string{"other.md"}, home: first.home})
	p.wants("Words")
	p.types("'")
	p.wants("letter.md             One", "letter.md             Two")
	p.until("the newest is chosen", func() bool { return strings.Contains(p.screen(), "Bookmarks") })
	p.types("jk\r")
	p.wants("Paragraph 0 ")
	p.types("q")
	p.ends(0)
	if log := p.log(); strings.Contains(log, "Paragraph") {
		t.Errorf("the text is in the log:\n%s", log)
	}
}
