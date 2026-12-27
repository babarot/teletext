package theme

import (
	"image/color"
	"slices"
)

// palette is what a built-in theme is written as. Every other color is made
// from these.
type palette struct {
	name string
	// line is for the rules and the frames of tables. Without one, it is mixed.
	bg, fg, dim, line                       color.RGBA
	red, green, yellow, blue, magenta, cyan color.RGBA
	github                                  *github
}

// github is what only the themes of GitHub have: github.com lays these colors
// half transparent over the page, and they are here as they look there. They
// are those of github-markdown-css 5.
type github struct {
	code, block, mark              color.RGBA // grounds
	keyword, str, number, function color.RGBA
}

const terminalName = "terminal"

// darkPalettes and lightPalettes are the built-in themes in the order to offer
// them. terminal is made from the terminal's colors, and what is here stands
// in for those it does not tell.
func darkPalettes() []palette {
	return []palette{
		{
			name: terminalName,
			bg:   rgb("#1d1f21"), fg: rgb("#c5c8c6"), dim: rgb("#7c7f7c"),
			red: rgb("#cc6666"), green: rgb("#b5bd68"), yellow: rgb("#f0c674"),
			blue: rgb("#81a2be"), magenta: rgb("#b294bb"), cyan: rgb("#8abeb7"),
		},
		{
			name: "github-dark",
			bg:   rgb("#0d1117"), fg: rgb("#f0f6fc"), dim: rgb("#9198a1"), line: rgb("#3d444d"),
			red: rgb("#f85149"), green: rgb("#3fb950"), yellow: rgb("#d29922"),
			blue: rgb("#4493f8"), magenta: rgb("#ab7df8"), cyan: rgb("#79c0ff"),
			github: &github{
				code: rgb("#1f242b"), block: rgb("#151b23"), mark: rgb("#272215"),
				keyword: rgb("#ff7b72"), str: rgb("#a5d6ff"), number: rgb("#79c0ff"), function: rgb("#d2a8ff"),
			},
		},
		{
			name: "catppuccin-mocha",
			bg:   rgb("#1e1e2e"), fg: rgb("#cdd6f4"), dim: rgb("#7f849c"),
			red: rgb("#f38ba8"), green: rgb("#a6e3a1"), yellow: rgb("#f9e2af"),
			blue: rgb("#89b4fa"), magenta: rgb("#cba6f7"), cyan: rgb("#94e2d5"),
		},
		{
			name: "tokyonight",
			bg:   rgb("#1a1b26"), fg: rgb("#c0caf5"), dim: rgb("#6b7394"),
			red: rgb("#f7768e"), green: rgb("#9ece6a"), yellow: rgb("#e0af68"),
			blue: rgb("#7aa2f7"), magenta: rgb("#bb9af7"), cyan: rgb("#73daca"),
		},
		{
			name: "gruvbox-dark",
			bg:   rgb("#282828"), fg: rgb("#ebdbb2"), dim: rgb("#928374"),
			red: rgb("#fb4934"), green: rgb("#b8bb26"), yellow: rgb("#fabd2f"),
			blue: rgb("#83a598"), magenta: rgb("#d3869b"), cyan: rgb("#8ec07c"),
		},
		{
			name: "nord",
			bg:   rgb("#2e3440"), fg: rgb("#eceff4"), dim: rgb("#7b88a1"),
			red: rgb("#bf616a"), green: rgb("#a3be8c"), yellow: rgb("#ebcb8b"),
			blue: rgb("#81a1c1"), magenta: rgb("#b48ead"), cyan: rgb("#8fbcbb"),
		},
	}
}

func lightPalettes() []palette {
	return []palette{
		{
			name: terminalName,
			bg:   rgb("#ffffff"), fg: rgb("#4d4d4c"), dim: rgb("#8e908c"),
			red: rgb("#c82829"), green: rgb("#718c00"), yellow: rgb("#a87900"),
			blue: rgb("#4271ae"), magenta: rgb("#8959a8"), cyan: rgb("#3e999f"),
		},
		{
			name: "github-light",
			bg:   rgb("#ffffff"), fg: rgb("#1f2328"), dim: rgb("#59636e"), line: rgb("#d1d9e0"),
			red: rgb("#d1242f"), green: rgb("#1a7f37"), yellow: rgb("#9a6700"),
			blue: rgb("#0969da"), magenta: rgb("#8250df"), cyan: rgb("#0550ae"),
			github: &github{
				code: rgb("#eff1f2"), block: rgb("#f6f8fa"), mark: rgb("#fff8c5"),
				keyword: rgb("#cf222e"), str: rgb("#0a3069"), number: rgb("#0550ae"), function: rgb("#6639ba"),
			},
		},
		{
			name: "catppuccin-latte",
			bg:   rgb("#eff1f5"), fg: rgb("#4c4f69"), dim: rgb("#8c8fa1"),
			red: rgb("#d20f39"), green: rgb("#40a02b"), yellow: rgb("#df8e1d"),
			blue: rgb("#1e66f5"), magenta: rgb("#8839ef"), cyan: rgb("#179299"),
		},
		{
			name: "tokyonight-day",
			bg:   rgb("#e1e2e7"), fg: rgb("#3760bf"), dim: rgb("#7a83ad"),
			red: rgb("#f52a65"), green: rgb("#587539"), yellow: rgb("#8c6c3e"),
			blue: rgb("#2e7de9"), magenta: rgb("#9854f1"), cyan: rgb("#118c74"),
		},
		{
			name: "gruvbox-light",
			bg:   rgb("#fbf1c7"), fg: rgb("#3c3836"), dim: rgb("#928374"),
			red: rgb("#9d0006"), green: rgb("#79740e"), yellow: rgb("#b57614"),
			blue: rgb("#076678"), magenta: rgb("#8f3f71"), cyan: rgb("#427b58"),
		},
	}
}

// DarkNames are the built-in themes for a dark background, in the order to
// offer them.
func DarkNames() []string { return names(darkPalettes()) }

// LightNames are the built-in themes for a light background.
func LightNames() []string { return names(lightPalettes()) }

// Names are all built-in themes. terminal is for both backgrounds, and here
// once.
func Names() []string {
	out := DarkNames()
	for _, n := range LightNames() {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

func names(ps []palette) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.name
	}
	return out
}

func find(ps []palette, name string) (palette, bool) {
	i := slices.IndexFunc(ps, func(p palette) bool { return p.name == name })
	if i < 0 {
		return palette{}, false
	}
	return ps[i], true
}
