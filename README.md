# teletext

Read Markdown in the terminal, one tab per file, with Mermaid diagrams, math and images drawn in place.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/read-light.gif">
  <img src="docs/demo/read-dark.gif" alt="A document about tides in teletext: a diagram and a formula are drawn between the paragraphs, a section unfolds, and a link leads to another file and back">
</picture>

teletext is made for reading. The text has a comfortable width, `<details>` fold, links lead from file to file and back, and what you read stays where it is when the file changes, when the window gets another size, or when something above it folds. Lines of Japanese wrap by the rules of Japanese, and with a dictionary a search finds Japanese words by their reading in Latin letters.

It runs on macOS and Linux. Nothing else has to be installed for the diagrams: no Node.js and no browser.

## Install

> [!NOTE]
> No version is released yet, so Homebrew, Nix and the page of the releases do not have teletext. Until then `go install` works, and gives you the state of the development.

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

This puts `teletext` into `$(go env GOPATH)/bin`, or into `$GOBIN` if you have set it. That directory has to be in your `PATH`.

There are also archives on the [page of the releases](https://github.com/babarot/teletext/releases), for macOS and Linux on amd64 and arm64. The GitHub CLI checks that one was built by the release workflow of this repository. Then unpack it, and move `teletext` to a directory in your `PATH`:

```sh
gh attestation verify teletext_darwin_arm64.tar.gz --repo babarot/teletext \
  --signer-workflow babarot/teletext/.github/workflows/release.yaml --source-ref refs/heads/main
tar xzf teletext_darwin_arm64.tar.gz teletext
```

The command is `teletext`. For a shorter one, put an alias into the config file of your shell, such as `~/.zshrc` or `~/.bashrc`:

```sh
alias tt=teletext
```

## First steps

Open a file:

```sh
teletext README.md
```

`j` and `k` scroll by a line, `space` and `b` by a page. `?` lists the keys, and `q` quits. The next time, the file opens where you left it.

Open several, each in a tab, or one at a heading:

```sh
teletext README.md docs/*.md
teletext README.md#install
```

Or read what another command prints:

```sh
gh pr view 12 --json body -q .body | teletext
```

You do not have to name every file. `P` lists the Markdown files beside the one you read, by name and by their first heading, and `f` shows those in the directory you started in, and in the ones below it, as a tree.

[docs/usage.md](docs/usage.md) tells the rest.

## What it can do

- Reads CommonMark and what GitHub adds to it: tables, tasks, alerts, footnotes. The HTML that is common in Markdown works too, such as `<details>`, `<kbd>` and `<picture>`.
- Draws Mermaid diagrams, formulas in TeX, and images: PNG, JPEG, GIF, WebP and SVG, from files and from the web.
- Reads a file again when it changes, and marks where it did.
- Follows links to headings and to other files, and goes back.
- Searches the text, and lists the headings.
- Keeps your place and your bookmarks in each file.
- Opens your editor at the line you read, and returns to it.
- Looks as you like: change the theme, the width and the frames with `,` while you look at the text.
- Fits a phone. In less than 72 columns there are buttons to press, and no key is needed.
- Opens files that a script sends to it, with `teletext open`.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/settings-light.gif">
  <img src="docs/demo/settings-dark.gif" alt="The settings of teletext are open over a document: the theme and the headings change while the text stays in sight, and the values are saved">
</picture>

## Keys

| Key | What it does |
|---|---|
| `j` `k` | down and up one line |
| `space` `b` | down and up one page |
| `g` `G` | the top and the end |
| `]` `[` | next and previous heading |
| `tab` `shift+tab` | next and previous tab |
| `x` | close the tab, unless it is the only one |
| `P` `f` | find a file by name; browse the files in a tree |
| `o` | the outline, which is the list of headings |
| `/` | search; then `n` and `p` go to the next and the previous match |
| `n` `p` | choose the next and the previous link or `<details>` |
| `enter` | open the chosen link, or fold the chosen `<details>` |
| `H` `L` | back and forward |
| `m` `'` | add a bookmark; list the bookmarks |
| `e` | open the file in your editor, at this line |
| `,` | settings |
| `:` | find a command by its name |
| `?` | the keys, as they are set now |
| `q` | quit |

The mouse works as well: click a link, a tab or the line of a `<details>`, and drag over text to copy it.

## Settings

`,` opens the settings. A value applies at once, and `s` saves it to the config file, `~/.config/teletext/config.toml` unless `$XDG_CONFIG_HOME` is set. teletext runs without that file, and takes a change of it without a restart.

```toml
[theme]
dark = "tokyonight"

[text]
width = 80

[keys]
quit = ["q", "ctrl+q"]
```

[docs/settings.md](docs/settings.md) lists all settings and keys, and tells how to make a theme of your own.

## Terminals

The text can be read in any terminal, and looks best with 24-bit color. Diagrams, formulas and images need one that can show images:

- [kitty](https://sw.kovidgoyal.net/kitty/), [Ghostty](https://ghostty.org/) and [Rex](https://www.superlogical.com/rex), with the graphics protocol of kitty
- [iTerm2](https://iterm2.com/), [WezTerm](https://wezterm.org/) and [mintty](https://mintty.github.io/), with that of iTerm2, outside of tmux
- any that tells that it has Sixel, such as [foot](https://codeberg.org/dnkl/foot)

In any other terminal, and in GNU Screen, teletext shows the source of a diagram, a formula or an image, and the description of an image that is in a sentence. A simple formula in a sentence, such as `$x^2$`, is text in every terminal.

Inside tmux, the terminals of the first line work when tmux lets the graphics through, with `set -g allow-passthrough on` in its config file. Those with Sixel need that as well, and a tmux that was built with Sixel.

What teletext does not do:

- It does not edit. That is left to your editor.
- A `<table>` in HTML is shown as it is written. Tables in Markdown are drawn.
- A GIF shows its first frame, and an animated WebP is not drawn.
- A file over 8 MB or 50,000 lines is shown as it is written, and one over 64 MB is not opened.

A document of someone else can be opened without worry about the terminal: see [docs/safety.md](docs/safety.md) for what it can and cannot do, and for what teletext keeps on your disk.

## Development

[mise](https://mise.jdx.dev/) runs the tasks: `mise run test`, `mise run lint` and `mise run build`. `mise run demo` records the demos. [docs/architecture.md](docs/architecture.md) tells how the code is laid out.

## Acknowledgements

- [Pele](https://github.com/obsidianmd/pele) by kepano draws the Mermaid diagrams.
- [okage](https://github.com/xo/okage) draws SVG and formulas, [goldmark](https://github.com/yuin/goldmark) reads the Markdown, and [Bubble Tea](https://github.com/charmbracelet/bubbletea) runs the screen.

[THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES) has the licenses of all that is built into teletext.

## License

[MIT](LICENSE)
