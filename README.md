# teletext

A Markdown viewer for the terminal, with tabs, Mermaid diagrams, math and images.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/read-light.gif">
  <img src="docs/demo/read-dark.gif" alt="A document about tides in teletext: a diagram and a formula are drawn between the paragraphs, a section unfolds, and a link leads to another file and back">
</picture>

teletext is made for reading, for a long time and in Japanese as much as in English. It runs on macOS and Linux.

## Features

- **Mermaid diagrams, math and images** drawn in place, without Node.js or a browser ([supported terminals](#supported-terminals))
- **GitHub Flavored Markdown**: tables, task lists, alerts, footnotes, and HTML such as `<details>` ([full list](docs/usage.md#supported-markdown))
- **Live reload** that keeps your place and marks what changed
- **Tabs, a file finder and a file tree** for reading many files
- **Search and outline**, and links between files with back and forward
- **Bookmarks and reading position** saved for each file
- **Themes and settings** with a live preview, and [themes of your own](docs/settings.md#custom-themes)
- **Editor integration**: open the file at the line you are reading
- **Mouse support**, and a [layout for narrow screens](docs/usage.md#narrow-screens) such as phones
- **Japanese line breaking**, and search by romaji with a [Migemo dictionary](docs/usage.md#japanese-search-by-romaji)
- **Scriptable**: open files in a running viewer with [`teletext open`](docs/usage.md#opening-files-from-scripts)

## Install

> [!NOTE]
> There is no release yet, so teletext is not available from Homebrew, Nix or the releases page. For now, `go install` gives you the latest development version.

With [Homebrew](https://brew.sh/):

```sh
brew install babarot/tap/teletext
```

With [Nix](https://nixos.org/):

```sh
nix profile install github:babarot/nur-packages#teletext
```

With [Go](https://go.dev/), 1.27.5 or later:

```sh
go install github.com/babarot/teletext@latest
```

This installs `teletext` into `$GOBIN`, or `$(go env GOPATH)/bin` if that is not set. Make sure the directory is in your `PATH`.

Prebuilt archives for macOS and Linux (amd64 and arm64) are on the [releases page](https://github.com/babarot/teletext/releases). Verify with the GitHub CLI that the archive was built by this repository's release workflow, then unpack it and move `teletext` to a directory in your `PATH`:

```sh
gh attestation verify teletext_darwin_arm64.tar.gz --repo babarot/teletext \
  --signer-workflow babarot/teletext/.github/workflows/release.yaml --source-ref refs/heads/main
tar xzf teletext_darwin_arm64.tar.gz teletext
```

The command is `teletext`. If you prefer something shorter, add an alias to your shell's config file, such as `~/.zshrc` or `~/.bashrc`:

```sh
alias tt=teletext
```

## Usage

Open a file:

```sh
teletext README.md
```

Scroll by line with `j` and `k`, or by page with `space` and `b`. Press `?` for the list of keys and `q` to quit. Next time, the file opens where you left off.

Open several files in tabs, or jump to a heading:

```sh
teletext README.md docs/*.md
teletext README.md#install
```

Or read from standard input:

```sh
gh pr view 12 --json body -q .body | teletext
```

You can also open files from inside teletext. `P` lists the Markdown files in the same directory, where `/` filters them by name or first heading, and `f` opens a file tree of the directory you started in.

See [docs/usage.md](docs/usage.md) for the full guide.

## Key bindings

| Key | Action |
|---|---|
| `j` `k` | down and up one line |
| `space` `b` | down and up one page |
| `g` `G` | top and end |
| `]` `[` | next and previous heading |
| `tab` `shift+tab` | next and previous tab |
| `x` | close the tab, unless it is the only one |
| `P` `f` | list the files; open the file tree |
| `o` | outline (list of headings) |
| `/` | search, then `n` and `p` for the next and previous match |
| `n` `p` | select the next and previous link or `<details>` |
| `enter` | open the selected link, or toggle the selected `<details>` |
| `H` `L` | back and forward |
| `m` `'` | add a bookmark; list the bookmarks |
| `e` | open the file in your editor at the current line |
| `,` | settings |
| `:` | find a command by its name |
| `?` | show the current key bindings |
| `q` | quit |

The mouse works too: click links, tabs and `<details>`, and drag over text to copy it.

## Settings

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/settings-light.gif">
  <img src="docs/demo/settings-dark.gif" alt="The settings of teletext are open over a document: the theme and the headings change while the text stays in sight, and the values are saved">
</picture>

Press `,` to open the settings. Changes apply immediately, and `s` saves them to `~/.config/teletext/config.toml` (or under `$XDG_CONFIG_HOME` if set). The config file is optional, and edits to it are picked up without a restart.

```toml
[theme]
dark = "tokyonight"

[text]
width = 80

[keys]
quit = ["q", "ctrl+q"]
```

See [docs/settings.md](docs/settings.md) for all settings and key bindings, and for how to create your own theme.

## Supported terminals

Text works in any terminal and looks best with 24-bit color. Diagrams, math and images need a terminal that supports one of these graphics protocols:

- Kitty graphics protocol: [kitty](https://sw.kovidgoyal.net/kitty/), [Ghostty](https://ghostty.org/) and [Rex](https://www.superlogical.com/rex)
- iTerm2 inline images: [iTerm2](https://iterm2.com/), [WezTerm](https://wezterm.org/) and [mintty](https://mintty.github.io/), but not inside tmux
- Sixel: any terminal that reports support for it, such as [foot](https://codeberg.org/dnkl/foot)

In other terminals, and inside GNU Screen, teletext shows the source instead, or the alt text for inline images. Simple inline math such as `$x^2$` is rendered as text everywhere.

Inside tmux, the Kitty graphics protocol and Sixel need `set -g allow-passthrough on` in your tmux config. Sixel also needs a tmux built with Sixel support.

Limitations:

- teletext is a viewer. Editing is left to your editor.
- HTML `<table>` elements are shown as source. Markdown tables are rendered.
- Animated GIFs show only the first frame, and animated WebP is not supported.
- Files over 8 MB or 50,000 lines are shown as plain source, and files over 64 MB are not opened.

teletext is designed to open untrusted documents safely. See [docs/safety.md](docs/safety.md) for what a document can and cannot do, and for what teletext stores on your disk.

## Development

Tasks are run with [mise](https://mise.jdx.dev/): `mise run test`, `mise run lint` and `mise run build`. `mise run demo` records the demos. See [docs/architecture.md](docs/architecture.md) for how the code is organized.

## Acknowledgements

- [Pele](https://github.com/obsidianmd/pele) by kepano renders the Mermaid diagrams.
- [okage](https://github.com/xo/okage) renders SVG and math, [goldmark](https://github.com/yuin/goldmark) parses the Markdown, and [Bubble Tea](https://github.com/charmbracelet/bubbletea) powers the interface.

The licenses of all bundled dependencies are in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).

## License

[MIT](LICENSE)
