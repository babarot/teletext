# Usage

This guide uses the default keys. Press `?` in the viewer to see the current ones, and see [settings.md](settings.md#key-bindings) for how to change them.

- [Opening files](#opening-files)
- [Supported Markdown](#supported-markdown)
- [Navigation](#navigation)
- [Tabs and files](#tabs-and-files)
- [Search and outline](#search-and-outline)
- [Links](#links)
- [Folding](#folding)
- [Copying text](#copying-text)
- [Reading position and bookmarks](#reading-position-and-bookmarks)
- [Live reload](#live-reload)
- [Editing](#editing)
- [What's new](#whats-new)
- [Narrow screens](#narrow-screens)
- [Opening files from scripts](#opening-files-from-scripts)
- [Exit codes](#exit-codes)

## Opening files

```sh
teletext README.md                   # open a file
teletext README.md docs/*.md         # open several files in tabs, in this order
teletext README.md#install           # open at a heading
git show HEAD:README.md | teletext   # read from standard input
teletext notes.md - < draft.md       # use - for standard input among other files
```

Headings are written as in GitHub links: lowercase, with `-` for spaces. If a file has a `#` in its name, its name takes precedence.

A missing file gets a tab with an error message, and is loaded once it exists. If none of the files can be read, teletext prints the errors and exits without opening the viewer. Directories cannot be opened. To open a file that has the same name as a command, such as `config`, use `./config`.

<!-- flags:start -->
| Flag | Description |
|---|---|
| `-t`, `--theme` | use this built-in or custom theme instead of the configured one |
| `-w`, `--width` | maximum text width in columns, or `full` |
| `--no-remote-images` | do not fetch images from the web, overriding `images.remote`. See [Network access](safety.md#network-access) for other requests. |
| `--config` | use this config file instead of `~/.config/teletext/config.toml` |
| `--socket` | listen on this path for [`teletext open`](#opening-files-from-scripts) |
| `-v`, `--version` | print the version |
| `-h`, `--help` | print the help |
<!-- flags:end -->

The first three apply until teletext exits or the same setting changes, whether in the settings, by reverting with `r` there, or in the config file.

`teletext completion zsh` prints the completion script for zsh. `bash`, `fish` and `powershell` are supported too. Add `--help` for how to load it.

## Supported Markdown

teletext supports all of CommonMark, plus:

| Feature | Syntax |
|---|---|
| Tables, task lists, strikethrough, footnotes and autolinks | same as on GitHub. Footnotes are shown at the end of the document. |
| Alerts | `> [!NOTE]`, `TIP`, `IMPORTANT`, `WARNING` and `CAUTION` |
| Definition lists | a term, followed by a line starting with `: ` |
| Wikilinks | `[[page]]` |
| Diagrams | `mermaid` code blocks |
| Inline math | `$…$`, `\(…\)`, or `` $`…`$ `` |
| Block math | `$$…$$`, `\[…\]`, or `math`, `latex`, `tex` or `katex` code blocks |
| Images | PNG, JPEG, GIF, WebP and SVG. Animated GIFs show only the first frame, and animated WebP is not supported. |
| Code blocks | syntax highlighting by language. `diff go` highlights both the diff and the Go code. |
| Front matter | YAML or TOML at the top of the file, folded to one line |

Inline math is rendered as text where possible, such as x² for `$x^2$`. Otherwise it is drawn at the height of the line. Math that would be unreadable at that height, such as a fraction, is shown as TeX.

An image in its own paragraph is shown large. An image within a sentence stays inline if it is about as tall as the text, as badges are.

These HTML tags are supported:

| Tags | Rendered as |
|---|---|
| `<details>` `<summary>` | a [foldable](#folding) section |
| `<b>` `<strong>` `<i>` `<em>` `<u>` `<ins>` `<s>` `<del>` `<code>` | bold, italic, underline, strikethrough, code |
| `<kbd>` `<mark>` | text with a background color |
| `<sub>` `<sup>` | Unicode subscript and superscript, or `_(…)` and `^(…)` if some characters have none |
| `<br>` `<hr>` | line break, horizontal rule |
| `<a>` | link, or link target with `id` or `name` |
| `<img>` `<picture>` | image, with support for `width`. `<picture>` follows the light or dark theme. |
| `<p>` `<div>` | centered or right-aligned text, with `align` |
| `<h1>` to `<h6>` | headings, also listed in the outline |

For other tags, only the content is shown. `<script>`, `<style>` and comments are hidden, and `<table>` is shown as source.

If a diagram or block math cannot be drawn, its source is shown with the reason above it. See the [README](../README.md#supported-terminals) for terminals that can show images.

## Navigation

| Key | Action |
|---|---|
| `j` `k` `down` `up` | down and up one line |
| `space` `b` `pgdown` `pgup` | down and up one page |
| `g` `G` `home` `end` | top and end |
| `]` `[` | next and previous heading |
| `h` `l` `left` `right` | scroll code horizontally when it is not wrapped (`code.wrap = false`) |
| `<` `>` | narrower and wider text |

The mouse wheel scrolls the text, and with `shift` it scrolls unwrapped code horizontally. The scrollbar appears on the right while you scroll. You can click or drag in its column even while it is hidden, unless `scrollbar` is `"never"`.

## Tabs and files

<picture>
  <source media="(prefers-color-scheme: light)" srcset="demo/files-light.gif">
  <img src="demo/files-dark.gif" alt="A file is found by part of its name and opens in a tab, and another one is opened from the file tree">
</picture>

| Key | Action |
|---|---|
| `tab` `shift+tab` | next and previous tab |
| `{` `}` | move the tab left and right |
| `s` | sort the tabs by name, or restore the previous order |
| `x` | close the tab, unless it is the only one |
| `P` | list the files |
| `ctrl+p` | find a file by name |
| `f` | open the file tree |

If the tabs do not fit, `‹` and `›` tell how many are not fully seen on each side. Click them to see the next ones, scroll with the mouse wheel over the tabs, up and down or sideways, or drag them. Files with the same name are shown with their directory. At startup only the first file is loaded, and the others when you switch to them, so opening many files at once is fine. The number of tabs has no limit of its own. For large documents that you have not looked at for a while, teletext keeps only the text, so going back to one of them can take a moment.

### File finder

Press `P` or click `Files` to list the open files, followed by the other Markdown files (`.md` and `.markdown`) in the directory of the current file. Move with `j` and `k` or the arrow keys, and press `enter` to open a file. Press `/` to filter the list by part of a name or of a first heading, and `esc` to show all files again. `ctrl+p` opens the list ready for typing.

- `ctrl+o` opens all listed files that are not open yet. It asks first if there are more than 20.
- `ctrl+x` closes those files again, or otherwise all files but the current one.

Files and directories starting with a dot are hidden, both here and in the tree, except for files that are already open. With `files.view = "overlay"`, `Files` opens the tree instead.

### File tree

Press `f` to show the directory teletext was started in as a tree. `l` and `h` expand and collapse a directory, and `enter` opens a file. Open files are marked with `•`.

With `files.view = "sidebar"`, the tree stays on the left if the terminal has at least 72 columns. `f` then moves the focus between the text and the tree, and you can drag the edge to resize it. `P find` above the tree opens the file finder, in place of the `Files` button.

Files open in a new tab next to the current one. With `files.open_in = "same_tab"`, they replace the current file, and `H` goes back to it. A file that has been deleted or cannot be read is not replaced, and neither is standard input: the new file then opens in a new tab.

### Menu

Click `≡` at the top left to open the settings, the outline, the search, the bookmarks, all commands, the list of keys or the release notes, or to quit. The menu shows the key of each, which also works while it is open. When a new version is out, its first row is `Update available`. The buttons are part of the row of tabs, so they are hidden along with it by `tabs.show`. On a [narrow screen](#narrow-screens), `⋯` takes their place.

## Search and outline

<picture>
  <source media="(prefers-color-scheme: light)" srcset="demo/search-light.gif">
  <img src="demo/search-dark.gif" alt="A search steps through its matches, and then a heading is selected in the outline">
</picture>

| Key | Action |
|---|---|
| `/` | search in the document |
| `o` | open the outline |
| `:` | find a command by name |

`/` jumps to matches as you type. Press `enter` to finish typing, then `n` and `p` for the next and previous match, and `esc` to end the search. Text inside folded `<details>` is searched too.

`o` lists the headings. Move with `j` and `k`, or press `/` to filter them, and press `enter` to jump to one.

### Japanese search by romaji

With a Migemo dictionary, `/` and all lists with a filter find Japanese words by their reading in Latin letters, without an input method. For example, `kensaku` finds the word for "search". teletext does not include a dictionary. Use the UTF-8 `migemo-dict` file of [C/Migemo](https://github.com/koron/cmigemo):

```toml
[search]
migemo_dict = "~/.local/share/migemo/utf-8/migemo-dict"
```

## Links

| Key | Action |
|---|---|
| `n` `p` | select the next and previous link or `<details>` |
| `enter` | open the selected link |
| `t` `ctrl+enter` | open the selected link in a new tab, if it leads to a file |
| `H` `L` | back and forward |

You can also click a link, or `ctrl`-click it to do the same as `t`. If the file is already open, teletext switches to its tab.

`H` goes back to where you were before a link, a bookmark, a jump to a heading or a search. Each tab has its own history. If you came to a tab by a link, a bookmark or [`teletext open`](#opening-files-from-scripts), `H` returns to the tab and the place you came from, and `L` goes forward again. The current tab stays open. If the tab you came from was closed, its file opens again in a new tab. Switching tabs yourself, with `tab` or from a list, is not part of the history, and neither is moving between headings with `]` and `[`.

| Link | Behavior |
|---|---|
| `#heading` | jumps to the heading, unfolding the section around it if needed |
| Markdown file | opens in the same tab, at the heading if there is one |
| `http`, `https` or `mailto` | opens in the browser |
| anything else | is not opened. The bottom row shows where it leads. |

## Folding

Press `enter` on a `<details>` or click it to fold or unfold it. `O` unfolds all, and `C` folds all. The state is remembered for the next time.

## Copying text

Drag over text to select it. It is copied when you release the button, and `y` copies it again. The copied text is free of screen formatting: wrapped lines are joined, and code keeps its original lines. Control characters are removed.

Text is copied to the clipboard of your terminal, even over SSH, if the terminal supports it (OSC 52). Selections over 700 KB are not copied.

## Reading position and bookmarks

| Key | Action |
|---|---|
| `m` | add a bookmark here |
| `'` | list the bookmarks of all files. `enter` jumps to one, and `x` removes it. |

Files open where you left off. Standard input has no saved position and no bookmarks. See [Stored files](safety.md#stored-files) for where this is saved.

## Live reload

The current file is reloaded as soon as it changes. Other files are reloaded when you switch to them. Until then, `●` marks the tab of a file that has changed since you last viewed it, or since you opened it if you have not viewed it yet.

Your place on the screen does not move, even if something above it was added or removed. At the top of a file you stay at the top, so you see what is added there. If you have scrolled to the end of a file that is longer than the screen, you stay at the end, so you can follow a growing file. For three seconds, marks on the left show the paragraphs, code lines and table rows that changed.

If a file is deleted, its tab and text stay, and `Deleted` is shown at the top. If the file comes back, it is loaded again.

## Editing

Press `e` to open your editor at the current line, or at the selected link or `<details>`. When you close the editor, you return to the same place with your changes loaded. If the editor opens its own window, teletext stays on the screen and reloads the file each time you save. See [settings.md](settings.md#editor-and-browser) for how to choose the editor.

## What's new

Press `?` and then `w`, click the version at the top of that list, or choose `What's new` in the [menu](#menu) to read the release notes. `o` opens the releases page in the browser.

## Narrow screens

<picture>
  <source media="(prefers-color-scheme: light)" srcset="demo/phone-light.gif">
  <img width="310" src="demo/phone-dark.gif" alt="teletext on a narrow screen, with buttons at the bottom, and the file finder and the outline opening from there">
</picture>

Below 72 columns, as in a terminal on a phone, teletext switches to a layout for touch. The top row shows the file name, with `‹` and `›` for the previous and next tab. The buttons at the bottom open the files, the outline and the search, and `⋯` lists the commands, so you do not need a keyboard shortcut for anything. If there is not enough room, some of the other buttons are left out.

Lists open from the bottom. Tap their top edge to resize them, and tap `×` or outside the list to close them. Selecting and copying text is not available in this layout.

## Opening files from scripts

A script can open a file in a running viewer. Start the viewer with a socket path, then use the same path to open files:

```sh
teletext --socket /tmp/notes.sock index.md
teletext open --socket /tmp/notes.sock answer.md
```

- If the file is already open, the viewer switches to its tab and keeps its position, or jumps to the heading if you add `#heading`.
- Otherwise the file opens in a new tab.
- If you open several files in quick succession, each gets a tab, and the last one is shown.
- `H` goes back to what you were reading.
- If you are busy in the viewer, for example typing a search, using a list or editing, the file opens afterwards. The bottom row shows that it is waiting.
- The command returns immediately and does not need a terminal.
- The viewer creates the socket and a `.lock` file next to it, and removes both when it exits. If it was killed, the next viewer with the same path cleans up. This needs the `.lock` file: if you have deleted it, delete the socket as well.
- Without `--socket`, teletext does not listen at all. Only your own user can connect.

## Exit codes

<!-- codes:start -->
| Code | Meaning |
|---|---|
| 0 | success |
| 1 | failure: no file could be read, the `--config` file does not exist, the output is not a terminal, a bookmark or the settings could not be saved before teletext exited, or `teletext config check` found a mistake |
| 2 | invalid usage: an unknown flag or theme, or no file |
| 3 | `teletext open` found no viewer at the path, or got no answer within 2 seconds |
<!-- codes:end -->

Errors are written to standard error, but the mistakes found by `teletext config check` are written to standard output.
