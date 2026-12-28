package state

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/babarot/teletext/internal/doc"
	"github.com/babarot/teletext/internal/flock"
)

func save(t testing.TB, s *Store, path string, c Change) bool {
	t.Helper()
	made, err := s.Save(t.Context(), path, c)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func load(t testing.TB, s *Store, path string) Record {
	t.Helper()
	r, err := s.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func at(line int) doc.Trace { return doc.Trace{Line: line} }

func mark(id string, line int) Bookmark { return Bookmark{ID: id, Sum: "s", Trace: at(line)} }

func ids(r Record) string {
	var out []string
	for _, b := range r.Bookmarks {
		out = append(out, fmt.Sprint(b.ID, b.Trace.Line))
	}
	return strings.Join(out, " ")
}

func TestStore(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "a", "documents"))
	if r := load(t, s, "/k/a.md"); r.Version != 0 {
		t.Errorf("before anything was written there is %+v", r)
	}
	if all, err := s.Marked(t.Context()); len(all) != 0 || err != nil {
		t.Errorf("before anything was written there are %+v, %v", all, err)
	}
	reading := &Reading{Sum: Sum("text"), Trace: at(3), Below: -1, Code: 4}
	folds := &Folds{Sum: Sum("text"), Blocks: []Fold{{Key: doc.Key{Hash: 1<<64 - 1, Kind: doc.Details}, Open: true}}}
	if !save(t, s, "/k/a.md", Change{Reading: reading, Folds: folds}) {
		t.Error("the first one is no new one")
	}
	if save(t, s, "/k/a.md", Change{Add: []Bookmark{mark("a", 1)}}) {
		t.Error("the second one is a new one")
	}
	r := load(t, s, "/k/a.md")
	if *r.Reading != *reading || !r.Folds.equal(folds) || ids(r) != "a1" || r.Path != "/k/a.md" {
		t.Errorf("it is %+v", r)
	}
	if r := load(t, s, "/k/b.md"); r.Version != 0 {
		t.Errorf("of another document there is %+v", r)
	}
	save(t, s, "/k/b.md", Change{Reading: reading})
	if all, err := s.Marked(t.Context()); len(all) != 1 || all[0].Path != "/k/a.md" || err != nil {
		t.Errorf("those with bookmarks are %+v, %v", all, err)
	}
	for path, mode := range map[string]os.FileMode{s.dir: 0o700 | os.ModeDir, s.file("/k/a.md"): 0o600} {
		if i, err := os.Stat(path); err != nil || i.Mode() != mode {
			t.Errorf("%s: %v, %v", path, i.Mode(), err)
		}
	}
}

// TestNoWrite leaves the file alone when nothing is new, but for a note now and
// then that it was read.
func TestNoWrite(t *testing.T) {
	s := New(t.TempDir())
	now := time.Unix(1e9, 0)
	s.now = func() time.Time { return now }
	c := Change{Reading: &Reading{Trace: at(3)}}
	save(t, s, "a", c)
	before, err := os.Stat(s.file("a"))
	if err != nil {
		t.Fatal(err)
	}
	same := func() bool {
		after, err := os.Stat(s.file("a"))
		if err != nil {
			t.Fatal(err)
		}
		return os.SameFile(before, after)
	}
	now = now.Add(time.Hour)
	if save(t, s, "a", c); !same() {
		t.Error("it was written though nothing is new")
	}
	now = now.Add(fresh)
	if save(t, s, "a", c); same() || load(t, s, "a").Seen != now.Unix() {
		t.Error("it is not known to have been read a day later")
	}
}

func TestDamaged(t *testing.T) {
	for name, tt := range map[string]struct {
		is     string
		unsure bool // it may be right, and is to stay as it is
	}{
		"empty":           {"", false},
		"no JSON":         {`{"version":1,"path":"a","se`, false},
		"another form":    {`{"version":1,"path":"a","seen":"x"}`, false},
		"without version": {`{"path":"a"}`, false},
		"another path":    {`{"version":1,"path":"b","seen":1}`, false},
		"newer":           {`{"version":2,"path":["a"]}`, true},
		"large":           {`{"version":1,"path":"a","seen":1}` + strings.Repeat(" ", limit), true},
	} {
		t.Run(name, func(t *testing.T) {
			s := New(t.TempDir())
			file := s.file("a")
			if err := os.WriteFile(file, []byte(tt.is), 0o600); err != nil {
				t.Fatal(err)
			}
			r, err := s.Load("a")
			if r.Version != 0 || (err != nil) != tt.unsure {
				t.Errorf("it is %+v, %v", r, err)
			}
			if _, err := s.Marked(t.Context()); err == nil {
				t.Error("nobody is told that there may be more bookmarks")
			}
			_, err = s.Save(t.Context(), "a", Change{Add: []Bookmark{mark("a", 1)}})
			if (err != nil) != tt.unsure {
				t.Errorf("to write it: %v", err)
			}
			aside := file + ".broken"
			if tt.unsure {
				aside = file
			}
			if b, err := os.ReadFile(aside); string(b) != tt.is || err != nil {
				t.Errorf("what was there is %.80q, %v", b, err)
			}
			if tt.unsure {
				return
			}
			if r := load(t, s, "a"); ids(r) != "a1" {
				t.Errorf("then there is %+v", r)
			}
			// The first damage is kept, and not the next
			if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			save(t, s, "a", Change{})
			if b, _ := os.ReadFile(aside); string(b) != tt.is {
				t.Errorf("it was replaced by %q", b)
			}
		})
	}
}

// TestNoFile has something else be where a file is to be.
func TestNoFile(t *testing.T) {
	s := New(t.TempDir())
	if err := syscall.Mkfifo(s.file("pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.file("dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"pipe", "dir"} {
		if _, err := s.Load(path); err == nil {
			t.Errorf("%s: it is read", path)
		}
		if _, err := s.Save(t.Context(), path, Change{Reading: &Reading{}}); err == nil {
			t.Errorf("%s: it is written", path)
		}
	}
	// And no directory
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s = New(filepath.Join(file, "documents"))
	if _, err := s.Load("a"); err == nil {
		t.Error("one below a file is read")
	}
	if _, err := s.Save(t.Context(), "a", Change{Reading: &Reading{}}); err == nil {
		t.Error("one below a file is written")
	}
}

func TestTooMany(t *testing.T) {
	s := New(t.TempDir())
	save(t, s, "a", Change{Add: []Bookmark{mark("a", 1)}})
	var many []Bookmark
	for i := range 50_000 {
		many = append(many, mark(fmt.Sprintf("%032d", i), i))
	}
	if _, err := s.Save(t.Context(), "a", Change{Add: many}); !errors.Is(err, errTooLarge) {
		t.Errorf("more than can be read is written: %v", err)
	}
	if r := load(t, s, "a"); ids(r) != "a1" {
		t.Errorf("then there are %d", len(r.Bookmarks))
	}
}

func TestLocked(t *testing.T) {
	s := New(t.TempDir())
	unlock, err := s.lock(t.Context(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, end := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer end()
	if _, err := s.Save(ctx, "a", Change{}); err == nil {
		t.Error("it is written while another writes")
	}
	load(t, s, "a") // does not wait
}

func TestWith(t *testing.T) {
	r := Record{Reading: &Reading{Below: 1}, Folds: &Folds{Sum: "x"}, Bookmarks: []Bookmark{mark("a", 1), mark("b", 2), mark("c", 3)}}
	for _, tt := range []struct {
		name string
		c    Change
		want string
	}{
		{"nothing", Change{}, "a1 b2 c3"},
		{"add", Change{Add: []Bookmark{mark("d", 4)}}, "a1 b2 c3 d4"},
		{"add one that is there", Change{Add: []Bookmark{mark("a", 4)}}, "a1 b2 c3"},
		{"remove", Change{Remove: []string{"b", "z"}}, "a1 c3"},
		{"move", Change{Move: []Move{{mark("b", 2), mark("b", 9)}}}, "a1 b9 c3"},
		{"move one that another has moved", Change{Move: []Move{{mark("b", 1), mark("b", 9)}}}, "a1 b2 c3"},
		{"move one that another took away", Change{Move: []Move{{mark("z", 1), mark("z", 9)}}}, "a1 b2 c3"},
	} {
		is := r.With(tt.c)
		if ids(is) != tt.want {
			t.Errorf("%s: %s, want %s", tt.name, ids(is), tt.want)
		}
		if is.Reading != r.Reading || is.Folds != r.Folds || ids(r) != "a1 b2 c3" {
			t.Errorf("%s: something else changed", tt.name)
		}
	}
	reading, folds := &Reading{Below: 2}, &Folds{}
	if is := r.With(Change{Reading: reading, Folds: folds}); is.Reading != reading || is.Folds != folds {
		t.Errorf("it is %+v", is)
	}
}

// TestThen holds two changes made as one against the one after the other.
func TestThen(t *testing.T) {
	r := Record{Bookmarks: []Bookmark{mark("a", 1), mark("b", 2)}}
	steps := []Change{
		{}, {Add: []Bookmark{mark("c", 3)}}, {Move: []Move{{mark("c", 3), mark("c", 4)}}}, {Move: []Move{{mark("c", 4), mark("c", 5)}}},
		{Remove: []string{"c"}}, {Move: []Move{{mark("a", 1), mark("a", 2)}}}, {Move: []Move{{mark("a", 2), mark("a", 3)}, {mark("b", 2), mark("b", 7)}}},
		{Remove: []string{"a"}}, {Reading: &Reading{Below: 1}}, {Reading: &Reading{Below: 2}, Folds: &Folds{Sum: "x"}}, {Folds: &Folds{Sum: "y"}},
	}
	for i, a := range steps {
		for j, b := range steps {
			for k, c := range steps {
				one, all := r.With(a).With(b).With(c), r.With(a.Then(b).Then(c))
				// One that was never written need not be taken away again
				if !one.equal(all) {
					t.Errorf("%d %d %d: %s %+v, want %s %+v", i, j, k, ids(all), all, ids(one), one)
				}
			}
		}
	}
	if !(Change{}).Then(Change{}).Empty() || (Change{Remove: []string{"a"}}).Empty() {
		t.Error("it is not told what is empty")
	}
}

func TestTidy(t *testing.T) {
	s := New(t.TempDir())
	now := time.Now()
	s.now = func() time.Time { return now }
	put := func(name, is string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(s.dir, name), []byte(is), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path string, seen int64, marks ...Bookmark) {
		t.Helper()
		b, err := json.Marshal(Record{Version: version, Path: path, Seen: seen, Bookmarks: marks})
		if err != nil {
			t.Fatal(err)
		}
		put(filepath.Base(s.file(path)), string(b))
	}
	there := func(name string) bool {
		_, err := os.Stat(filepath.Join(s.dir, name))
		return err == nil
	}
	for i := range most + slack {
		write(fmt.Sprint("f", i), int64(1000+i))
	}
	put("0000.json", "damaged")
	put("0001.json", `{"version":2}`)
	put(".x.json-1", "being written")
	put(".x.json-2", "left")
	if err := os.Chtimes(filepath.Join(s.dir, ".x.json-2"), now, now.Add(-2*left)); err != nil {
		t.Fatal(err)
	}
	write("marked", 1, mark("a", 1))
	tidy := func() {
		t.Helper()
		if err := s.Tidy(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	tidy()
	if !there(filepath.Base(s.file("f0"))) {
		t.Error("one is forgotten before there are too many")
	}
	if there(".x.json-2") || !there(".x.json-1") {
		t.Error("what a crash has left is not told from what is being written")
	}
	write("last", 5000)
	tidy()
	var forgotten int
	for i := range most + slack {
		if !there(filepath.Base(s.file(fmt.Sprint("f", i)))) {
			if forgotten++; i > slack {
				t.Errorf("f%d is forgotten before an older one", i)
			}
		}
	}
	if forgotten != slack+1 {
		t.Errorf("%d are forgotten", forgotten)
	}
	for _, name := range []string{"0000.json", "0001.json", filepath.Base(s.file("marked")), filepath.Base(s.file("last"))} {
		if !there(name) {
			t.Errorf("%s is gone", name)
		}
	}
	// One that was read meanwhile stays
	if err := s.forget(t.Context(), "last", 4000); err != nil || !there(filepath.Base(s.file("last"))) {
		t.Errorf("one that was read just now is forgotten: %v", err)
	}
	unlock, err := flock.Lock(t.Context(), filepath.Join(s.dir, ".lock"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := s.forget(t.Context(), "last", 5000); err == nil {
		t.Error("it does not mind that another writes")
	}
}

const (
	writerEnv = "TELETEXT_TEST_WRITER"
	rounds    = 60
)

func TestMain(m *testing.M) {
	if who := os.Getenv(writerEnv); who != "" {
		if err := writes(who); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// writes is what one of several teletext does.
func writes(who string) error {
	name, dir, _ := strings.Cut(who, " ")
	s := New(dir)
	save := func(c Change) error {
		for {
			// The two write without a pause, so that one can miss the lock each time that
			// it looks. The change is made later then, as the viewer does.
			if _, err := s.Save(context.Background(), "a", c); err == nil || !strings.Contains(err.Error(), "another teletext has held it") {
				return err
			}
		}
	}
	for i := range rounds {
		b := mark(fmt.Sprint(name, "-", i, "-"), i)
		c := Change{Reading: &Reading{Sum: name, Trace: at(i)}, Add: []Bookmark{b}}
		if i%3 == 0 { // and one that goes again
			c.Add = append(c.Add, mark(name+"-gone-", 0))
		}
		if err := save(c); err != nil {
			return err
		}
		moved := b
		moved.Trace.Line += 1000
		if err := save(Change{Move: []Move{{b, moved}}, Remove: []string{name + "-gone-"}}); err != nil {
			return err
		}
	}
	return nil
}

// TestSaveWithoutTheLock has a change that could not be written leave all as it
// was, and be there once when it is written later.
func TestSaveWithoutTheLock(t *testing.T) {
	for _, first := range []bool{true, false} { // with no file yet, and with one
		s := New(t.TempDir())
		want := "b2"
		if !first {
			save(t, s, "a", Change{Reading: &Reading{Sum: "old", Trace: at(1)}, Add: []Bookmark{mark("a", 1), mark("gone", 1)}})
			want = "a1 b2"
		}
		files := func() string {
			var out strings.Builder
			all, err := os.ReadDir(s.dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range all {
				b, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
				if err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(&out, "%s: %s\n", e.Name(), b)
			}
			return out.String()
		}
		unlock, err := s.lock(t.Context(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		was := files()
		c := Change{Reading: &Reading{Sum: "new", Trace: at(2)}, Add: []Bookmark{mark("b", 2)}, Remove: []string{"gone"}}
		for range 2 {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
			if made, err := s.Save(ctx, "a", c); made || err == nil {
				t.Errorf("it is written while another has the lock: %v, %v", made, err)
			}
			cancel()
		}
		if is := files(); is != was {
			t.Errorf("there is\n%s\nand was\n%s", is, was)
		}
		unlock()
		save(t, s, "a", c)
		if r := load(t, s, "a"); ids(r) != want || r.Reading.Sum != "new" {
			t.Errorf("later it is %+v, want %s", r, want)
		}
	}
}

// TestProcesses has two programs write to one file, and looks at it all the time.
func TestProcesses(t *testing.T) {
	s := New(t.TempDir())
	var all sync.WaitGroup
	for _, name := range []string{"one", "two"} {
		all.Go(func() {
			cmd := exec.Command(os.Args[0]) //nolint:gosec // this very test
			cmd.Env = append(os.Environ(), writerEnv+"="+name+" "+s.dir)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%s: %v\n%s", name, err, out)
			}
		})
	}
	done := make(chan struct{})
	go func() { all.Wait(); close(done) }()
	for looks := 0; ; looks++ {
		select {
		case <-done:
			r := load(t, s, "a")
			var got []string
			for _, b := range r.Bookmarks {
				if b.Trace.Line < 1000 {
					t.Errorf("%s was not moved", b.ID)
				}
				got = append(got, b.ID)
			}
			slices.Sort(got)
			if got = slices.Compact(got); len(got) != 2*rounds {
				t.Errorf("of %d bookmarks there are %d: %v", 2*rounds, len(got), got)
			}
			if r.Reading.Trace.Line != rounds-1 {
				t.Errorf("the place is not the last one: %+v", r.Reading)
			}
			if left, _ := filepath.Glob(filepath.Join(s.dir, "*.broken")); len(left) > 0 || looks == 0 {
				t.Errorf("after %d looks there are %v", looks, left)
			}
			return
		default:
			if _, damaged, err := s.read("a"); damaged || err != nil {
				t.Errorf("the file is damaged %v, %v", damaged, err)
			}
		}
	}
}

// TestOddPath has a name that is no UTF-8, which a file can have.
func TestOddPath(t *testing.T) {
	s, path := New(t.TempDir()), "/k/\xff\xfe.md"
	save(t, s, path, Change{Add: []Bookmark{mark("a", 1)}})
	save(t, s, path, Change{Add: []Bookmark{mark("b", 2)}})
	if r := load(t, s, path); ids(r) != "a1 b2" || r.Path != path {
		t.Errorf("it is %+v", r)
	}
	if all, err := s.Marked(t.Context()); len(all) != 1 || all[0].Path != path || err != nil {
		t.Errorf("those with bookmarks are %+v, %v", all, err)
	}
}
