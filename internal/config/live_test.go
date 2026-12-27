package config

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/babarot/teletext/internal/tui/theme"
)

func TestLive(t *testing.T) {
	try := func(l *Live, name string, v any) {
		t.Helper()
		d, _ := Find(name)
		if err := l.Try(d, v); err != nil {
			t.Error(err)
		}
	}
	file := Parse([]byte("scrollbar = \"never\"\ntheme.dark = \"mine\"\n[themes.mine]\n[themes.other]\nbase = \"nord\"\n")).Settings
	l := NewLive(file)
	if !reflect.DeepEqual(l.Settings(), file) || l.Unsaved() != nil {
		t.Errorf("at first it is %+v, with %v", l.Settings(), l.Unsaved())
	}

	try(l, "text.width", FullWidth)
	try(l, "scrollbar", "always")
	try(l, "theme.dark", "other")
	try(l, "code.wrap", false)
	try(l, "code.wrap", true) // as in the file again
	if d, _ := Find("code.frame"); l.Try(d, "x") == nil {
		t.Error("a value that is none can be tried")
	}
	if s := l.Settings(); s.Text.Width != FullWidth || s.Scrollbar != "always" || s.Theme.Dark != "other" || !s.Code.Wrap || file.Scrollbar != "never" {
		t.Errorf("it is %+v", s)
	}
	if got := fmt.Sprint(l.Unsaved()); got != "[{scrollbar always} {theme.dark other} {text.width 0}]" {
		t.Errorf("not saved are %s", got)
	}

	// Only what changed in the file is taken from it.
	file.Scrollbar, file.Code.Frame = "auto", "box"
	l.Update(File{Settings: file})
	if s := l.Settings(); s.Scrollbar != "auto" || s.Code.Frame != "box" || s.Text.Width != FullWidth || s.Theme.Dark != "other" {
		t.Errorf("after the file changed it is %+v", s)
	}
	// The theme on the screen stays while it is being written, also when an
	// editor has it out of the file for a moment.
	without := file
	without.Themes = map[string]theme.Custom{"mine": {}}
	for range 2 {
		l.Update(File{Settings: without})
		if s := l.Settings(); s.Theme.Dark != "other" || s.Themes["other"].Base != "nord" || len(without.Themes) != 1 {
			t.Errorf("without its theme it is %+v", s)
		}
	}
	file.Themes = map[string]theme.Custom{"mine": {}, "other": {Base: "tokyonight"}}
	l.Update(File{Settings: file})
	if s := l.Settings(); s.Theme.Dark != "other" || s.Themes["other"].Base != "tokyonight" {
		t.Errorf("with its theme again it is %+v", s)
	}
	file.Theme.Dark, file.Text.Width = "other", FullWidth // as a save has them
	l.Update(File{Settings: file})
	if s := l.Settings(); s.Text.Width != FullWidth || l.Unsaved() != nil {
		t.Errorf("it is %+v, with %v", s, l.Unsaved())
	}

	try(l, "end_space", false)
	l.Revert()
	if !l.Settings().EndSpace || l.Unsaved() != nil {
		t.Errorf("reverted, it is %+v", l.Settings())
	}
}

// TestLiveWhileSaving has other things happen between the start of a save and
// its end. The file begins with a width of 100, and 80 is saved.
func TestLiveWhileSaving(t *testing.T) {
	at := func(src string, reading int) File {
		f := Parse([]byte(src))
		f.Reading = reading
		return f
	}
	width, _ := Find("text.width")
	try := func(v int) func(*Live) { return func(l *Live) { _ = l.Try(width, v) } }
	hears := func(src string, n int) func(*Live) { return func(l *Live) { l.Update(at(src, n)) } }
	saved := func(src string, n int) func(*Live) { return func(l *Live) { l.Saved(at(src, n)) } }
	fails := (*Live).NotSaved
	revert := (*Live).Revert
	const w80, w60, w100 = "text.width = 80", "text.width = 60", "text.width = 100"
	for name, tt := range map[string]struct {
		then    []func(*Live)
		width   int
		unsaved string
	}{
		"nothing":                              {[]func(*Live){saved(w80, 2)}, 80, "[]"},
		"it fails":                             {[]func(*Live){fails}, 80, "[{text.width 80}]"},
		"another value":                        {[]func(*Live){try(120), saved(w80, 2)}, 120, "[{text.width 120}]"},
		"another value, and it fails":          {[]func(*Live){try(120), fails}, 120, "[{text.width 120}]"},
		"the value of before":                  {[]func(*Live){try(100), saved(w80, 2)}, 100, "[{text.width 100}]"},
		"the value of before, and it fails":    {[]func(*Live){try(100), fails}, 100, "[]"},
		"there and back":                       {[]func(*Live){try(120), try(80), saved(w80, 2)}, 80, "[]"},
		"revert":                               {[]func(*Live){try(120), revert, saved(w80, 2)}, 80, "[]"},
		"revert, and it fails":                 {[]func(*Live){try(120), revert, fails}, 80, "[{text.width 80}]"},
		"one read before it comes late":        {[]func(*Live){try(120), hears(w60, 2), saved(w80, 3)}, 120, "[{text.width 120}]"},
		"one read before it comes after":       {[]func(*Live){try(120), saved(w80, 3), hears(w60, 2)}, 120, "[{text.width 120}]"},
		"someone else, and it fails":           {[]func(*Live){try(120), hears(w60, 2), fails}, 60, "[]"},
		"someone else before, and it fails":    {[]func(*Live){hears(w60, 2), try(120), fails}, 120, "[{text.width 120}]"},
		"someone else before, back, and fails": {[]func(*Live){hears(w60, 2), try(100), fails}, 100, "[{text.width 100}]"},
		"someone else before, 80, and fails":   {[]func(*Live){hears(w60, 2), try(80), fails}, 80, "[{text.width 80}]"},
		"someone else saves over it":           {[]func(*Live){try(120), hears(w60, 3), saved(w80, 2)}, 60, "[]"},
		"someone else puts it back":            {[]func(*Live){try(120), hears(w100, 3), saved(w80, 2)}, 100, "[]"},
		"someone else puts it back, later":     {[]func(*Live){try(120), saved(w80, 2), hears(w100, 3)}, 100, "[]"},
		"a try after someone else did":         {[]func(*Live){hears(w60, 3), try(120), saved(w80, 2)}, 120, "[{text.width 120}]"},
		"two others, and a try between":        {[]func(*Live){hears(w60, 2), try(120), hears(w60+"\ncode.wrap = false", 3), fails}, 120, "[{text.width 120}]"},
	} {
		t.Run(name, func(t *testing.T) {
			l := NewLive(Default())
			try(80)(l)
			if got := fmt.Sprint(l.Save()); got != "[{text.width 80}]" {
				t.Fatalf("to save are %s", got)
			}
			for _, do := range tt.then {
				do(l)
			}
			if got := l.Settings().Text.Width; got != tt.width {
				t.Errorf("the width is %d, not %d", got, tt.width)
			}
			if got := fmt.Sprint(l.Unsaved()); got != tt.unsaved {
				t.Errorf("not saved are %s, not %s", got, tt.unsaved)
			}
		})
	}

	// One that is not being saved, but tried meanwhile
	l := NewLive(Default())
	wrap, _ := Find("code.wrap")
	_ = l.Try(wrap, false)
	l.Save()
	hears(w60, 2)(l)
	try(120)(l)
	saved(w60+"\ncode.wrap = false", 3)(l)
	if l.Settings().Text.Width != 120 || l.Settings().Code.Wrap {
		t.Errorf("it is %+v", l.Settings())
	}
}

// TestLiveAnyOrder saves while values are chosen at random and others write to the
// file. What was chosen after all of that was heard of stays, and when nobody does,
// the screen stays as it is.
func TestLiveAnyOrder(t *testing.T) {
	names := []string{"text.width", "code.wrap", "scrollbar", "table.frame"}
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // it is to be the same each time
		var did []string
		file, reading := File{Settings: Default(), Reading: 1}, 1
		l := NewLive(Default())
		last := map[string]any{} // what was chosen since the last news
		change := func(s *Settings) (Setting, any) {
			d, _ := Find(names[r.IntN(len(names))])
			c := d.Choices(*s)
			return d, c[r.IntN(len(c))]
		}
		choose := func() {
			s := l.Settings()
			d, v := change(&s)
			if err := l.Try(d, v); err != nil {
				t.Fatal(err)
			}
			last[d.Name] = v
			did = append(did, fmt.Sprint("try ", d.Name, " ", v))
		}
		for range r.IntN(4) {
			choose()
		}
		changes := l.Save()
		alone, news := true, []File{}
		write := func() {
			d, v := change(&file.Settings)
			_ = d.Set(&file.Settings, v)
			reading++
			file.Reading = reading
			news, alone = append(news, file), false
			did = append(did, fmt.Sprint("other ", d.Name, " ", v))
		}
		fails, others := r.IntN(3) == 0, r.IntN(2) == 0
		var result File
		at := r.IntN(6)
		for i := range 6 {
			if i == at && !fails {
				for _, c := range changes {
					d, _ := Find(c.Name)
					_ = d.Set(&file.Settings, c.Value)
				}
				reading++
				file.Reading = reading
				result = file
				did = append(did, "written")
			}
			switch r.IntN(4) {
			case 0:
				if others {
					write()
				}
			case 1:
				if len(news) > 0 {
					l.Update(news[0])
					news = news[1:]
					clear(last)
					did = append(did, "news")
				}
			default:
				choose()
			}
		}
		screen := l.Settings()
		if fails {
			l.NotSaved()
		} else {
			l.Saved(result)
		}
		if alone && !reflect.DeepEqual(l.Settings(), screen) {
			t.Fatalf("seed %d: the end of the save changes the screen\n%s", seed, strings.Join(did, "\n"))
		}
		if len(news) == 0 { // else the end brings some
			for name, v := range last {
				if d, _ := Find(name); d.Get(l.Settings()) != v {
					t.Fatalf("seed %d: %s is %v and not %v\n%s", seed, name, d.Get(l.Settings()), v, strings.Join(did, "\n"))
				}
			}
		}
		for _, f := range news {
			l.Update(f)
		}
		unsaved := l.Unsaved()
		for _, name := range names {
			d, _ := Find(name)
			tried := slices.ContainsFunc(unsaved, func(c Change) bool { return c.Name == name })
			if !tried && d.Get(l.Settings()) != d.Get(file.Settings) {
				t.Fatalf("seed %d: %s is not that of the file\n%s", seed, name, strings.Join(did, "\n"))
			}
		}
	}
}
