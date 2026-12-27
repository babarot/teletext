package config

import (
	"image/color"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/babarot/teletext/internal/near"
	"github.com/babarot/teletext/internal/tui/theme"
)

// themesTable is the table with the themes of the user's own, each a table in
// it.
const themesTable = "themes"

// baseKey is the key for the theme that one is made from. The others are those
// of theme.ColorKeys.
const baseKey = "base"

func themeNames(s Settings) []string { return slices.Sorted(maps.Keys(s.Themes)) }

// themes reads [themes]. A mistake in a color leaves out that color, and one
// in base leaves the theme with the terminal's colors below its own. Only a
// theme that cannot have its name is not there at all.
func (r *reader) themes(v any) {
	all, ok := v.(map[string]any)
	if !ok {
		r.report(Problem{Setting: themesTable, Reason: "must be a table of themes, not " + show(v)}, r.at.value(themesTable))
		return
	}
	for _, called := range slices.Sorted(maps.Keys(all)) {
		full := name(themesTable, called)
		t, ok := all[called].(map[string]any)
		switch {
		case !ok:
			r.report(Problem{Setting: full, Reason: "must be a table of colors, not " + show(all[called])}, r.at.value(themesTable, called))
			continue
		case !bare.MatchString(called):
			r.report(Problem{Setting: full, Reason: "the name of a theme has only the letters A to Z, digits, _ and -"}, r.at.key(themesTable, called))
			continue
		case slices.Contains(theme.Names(), called):
			r.report(Problem{Setting: full, Reason: "a built-in theme has this name"}, r.at.key(themesTable, called))
			continue
		}
		c := theme.Custom{Colors: map[string]color.RGBA{}}
		for _, key := range slices.Sorted(maps.Keys(t)) {
			reason, mean, atName := setColor(&c, key, t[key])
			if reason == "" {
				continue
			}
			if at := r.at.value(themesTable, called, key); !atName {
				r.report(Problem{Setting: name(themesTable, called, key), Reason: reason, DidYouMean: mean}, at)
				continue
			}
			if mean != "" {
				mean = name(themesTable, called, mean)
			}
			r.report(Problem{Setting: name(themesTable, called, key), Reason: reason, DidYouMean: mean}, r.at.key(themesTable, called, key))
		}
		if r.f.Settings.Themes == nil {
			r.f.Settings.Themes = map[string]theme.Custom{}
		}
		r.f.Settings.Themes[called] = c
	}
}

// setColor puts one key of a theme into c, or tells what is wrong with it.
func setColor(c *theme.Custom, key string, v any) (reason, didYouMean string, atName bool) {
	if key != baseKey && !slices.Contains(theme.ColorKeys(), key) {
		mean, _ := near.Closest(key, append(theme.ColorKeys(), baseKey))
		return "not a color of a theme", mean, true
	}
	t, ok := v.(string)
	if key == baseKey {
		if !ok || !slices.Contains(theme.Names(), t) {
			if n, ok := near.Closest(t, theme.Names()); ok {
				didYouMean = strconv.Quote(n)
			}
			return "must be a built-in theme, one of " + strings.Join(theme.Names(), ", ") + ", not " + show(v), didYouMean, false
		}
		c.Base = t
		return "", "", false
	}
	rgb, ok := theme.ParseColor(t)
	if !ok {
		if _, ok := theme.ParseColor("#" + t); ok {
			didYouMean = strconv.Quote("#" + t)
		}
		return `must be a color such as "#1e1e2e", not ` + show(v), didYouMean, false
	}
	c.Colors[key] = rgb
	return "", "", false
}

// keepThemes gives file what the known themes had where its own have a mistake,
// so that the screen keeps its colors while a theme is written.
func keepThemes(file *Settings, good Settings, known map[string]theme.Custom, wrong func(setting string) bool) {
	was := file.Themes
	file.Themes = maps.Clone(was)
	put := func(called string, c theme.Custom) {
		if file.Themes == nil {
			file.Themes = map[string]theme.Custom{}
		}
		file.Themes[called] = c
	}
	for called, old := range known {
		full := name(themesTable, called)
		now, there := was[called]
		if !there {
			// Taken out, but still what a setting names that is now wrong
			used := wrong("theme.dark") && good.Theme.Dark == called || wrong("theme.light") && good.Theme.Light == called
			if used || wrong(full) {
				put(called, old)
			}
			continue
		}
		c := theme.Custom{Base: now.Base, Colors: maps.Clone(now.Colors)}
		if wrong(full + "." + baseKey) {
			c.Base = old.Base
		}
		for key, v := range old.Colors {
			if _, ok := c.Colors[key]; !ok && wrong(full+"."+key) {
				c.Colors[key] = v
			}
		}
		put(called, c)
	}
}

// showThemes are the themes as tables of a config file.
func showThemes(b *strings.Builder, s Settings) {
	for _, called := range themeNames(s) {
		c := s.Themes[called]
		var lines []string
		if c.Base != "" {
			lines = append(lines, baseKey+" = "+quoted(c.Base))
		}
		for _, key := range theme.ColorKeys() {
			if v, ok := c.Colors[key]; ok {
				lines = append(lines, key+" = "+quoted("#"+hex(v)))
			}
		}
		if len(lines) == 0 { // it is there all the same, with the terminal's colors
			lines = []string{baseKey + ` = "terminal"`}
		}
		writeTable(b, name(themesTable, called), "", lines)
	}
}

func hex(c color.RGBA) string {
	n := uint64(c.R)<<16 | uint64(c.G)<<8 | uint64(c.B)
	return strconv.FormatUint(1<<24|n, 16)[1:]
}

// themesReference tells how to write a theme, all of it as comments: a theme
// that is there would be offered.
func themesReference() string {
	return "\n" + comment("A theme of your own, for theme.dark and theme.light to name. It is a built-in one, which base names, with other colors. "+
		"The colors are "+strings.Join(theme.ColorKeys(), ", ")+". Those left out follow from the others.") +
		"# [themes.mine]\n# base = \"tokyonight\"\n# heading = \"#ff9e64\"\n"
}
