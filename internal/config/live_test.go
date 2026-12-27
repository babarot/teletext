package config

import (
	"fmt"
	"reflect"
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
	l.Update(file)
	if s := l.Settings(); s.Scrollbar != "auto" || s.Code.Frame != "box" || s.Text.Width != FullWidth || s.Theme.Dark != "other" {
		t.Errorf("after the file changed it is %+v", s)
	}
	// The theme on the screen stays while it is being written, also when an
	// editor has it out of the file for a moment.
	without := file
	without.Themes = map[string]theme.Custom{"mine": {}}
	for range 2 {
		l.Update(without)
		if s := l.Settings(); s.Theme.Dark != "other" || s.Themes["other"].Base != "nord" || len(without.Themes) != 1 {
			t.Errorf("without its theme it is %+v", s)
		}
	}
	file.Themes = map[string]theme.Custom{"mine": {}, "other": {Base: "tokyonight"}}
	l.Update(file)
	if s := l.Settings(); s.Theme.Dark != "other" || s.Themes["other"].Base != "tokyonight" {
		t.Errorf("with its theme again it is %+v", s)
	}
	file.Theme.Dark, file.Text.Width = "other", FullWidth // as a save has them
	l.Update(file)
	if s := l.Settings(); s.Text.Width != FullWidth || l.Unsaved() != nil {
		t.Errorf("it is %+v, with %v", s, l.Unsaved())
	}

	try(l, "end_space", false)
	l.Revert()
	if !l.Settings().EndSpace || l.Unsaved() != nil {
		t.Errorf("reverted, it is %+v", l.Settings())
	}
}
