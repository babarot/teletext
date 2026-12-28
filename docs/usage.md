# Using teletext

`?` in the viewer lists the keys as they are set. The keys below are the defaults, and [settings.md](settings.md#keys) tells how to change them.

- [Opening files](#opening-files)
- [What it reads](#what-it-reads)
- [Moving around](#moving-around)
- [Tabs and files](#tabs-and-files)
- [Finding](#finding)
- [Links](#links)
- [Folding](#folding)
- [Copying](#copying)
- [Coming back](#coming-back)
- [When a file changes](#when-a-file-changes)
- [Editing](#editing)
- [On a phone](#on-a-phone)
- [Opening a file from outside](#opening-a-file-from-outside)
- [Exit codes](#exit-codes)

## Opening files

```sh
teletext README.md                # a file
teletext README.md docs/*.md      # several, each in a tab, in this order
teletext README.md#install        # at a heading
git show HEAD:README.md | teletext   # what another command prints
teletext notes.md - < draft.md    # - is the standard input, among others
```

A heading is written as in a link on GitHub: in lower case, with `-` for spaces. A file that has a `#` in its name opens by its name.

One that is not there gets a tab that tells so, and is read once it is there. When none of the files can be read, teletext tells why and ends without opening the screen. A directory cannot be opened. A file with the name of a command, such as `config`, is opened as `./config`.

<!-- flags:start -->
| Flag | What it does |
|---|---|
| `-t`, `--theme` | a built-in theme, or one from the config file, in place of the one in the settings |
| `-w`, `--width` | the widest the text may be, in columns, or `full` |
| `--no-remote-images` | do not fetch images from the web, in place of `images.remote`. [safety.md](safety.md#what-goes-over-the-network) tells what else goes over the network. |
| `--config` | the config file, in place of `~/.config/teletext/config.toml` |
| `--socket` | listen here for [`teletext open`](#opening-a-file-from-outside) |
| `-v`, `--version` | print the version |
| `-h`, `--help` | print how to call teletext |
<!-- flags:end -->

The first three hold until teletext ends, or until the same setting is changed: in the settings, with `r` there, or in the config file.

`teletext completion zsh` prints the completion for zsh, and there are those for `bash`, `fish` and `powershell`. With `--help` after it, it tells how to load it.

## What it reads

All of CommonMark, and:

| What | How it is written |
|---|---|
| Tables, tasks, strikethrough, footnotes and bare links | as on GitHub. The footnotes are at the end of the document. |
| Alerts | `> [!NOTE]`, `TIP`, `IMPORTANT`, `WARNING` and `CAUTION` |
| Definition lists | a term, and below it a line that begins with `: ` |
| Wikilinks | `[[page]]` |
| Diagrams | a code block in `mermaid` |
| Formulas in a sentence | `$…$`, `\(…\)`, or `` $`…`$ `` |
| Formulas by themselves | `$$…$$`, `\[…\]`, or a code block in `math`, `latex`, `tex` or `katex` |
| Images | PNG, JPEG, GIF, WebP and SVG. A GIF shows its first frame, and an animated WebP is not drawn. |
| Code | colored by its language. `diff go` has the colors of both. |
| Front matter | YAML or TOML at the top, folded to one line |

A formula in a sentence becomes text where that is possible, as x² for `$x^2$`. Any other is drawn as high as the line. One that could not be read at that height, such as a fraction, stays as TeX.

An image in a paragraph of its own is large. One in a sentence stays in the line when it is about as high as the text, as badges are.

These tags of HTML do what they do in a browser:

| Tags | Shown as |
|---|---|
| `<details>` `<summary>` | a section that [folds](#folding) |
| `<b>` `<strong>` `<i>` `<em>` `<u>` `<ins>` `<s>` `<del>` `<code>` | bold, italic, underlined, struck, code |
| `<kbd>` `<mark>` | text on a ground |
| `<sub>` `<sup>` | small digits and letters, or `_(…)` and `^(…)` when there are none for all of it |
| `<br>` `<hr>` | a new line, a rule |
| `<a>` | a link, and with `id` or `name` a place to link to |
| `<img>` `<picture>` | an image, with `width`. `<picture>` follows the light or dark theme. |
| `<p>` `<div>` | with `align`, text in the center or at the right |
| `<h1>` to `<h6>` | headings, which are in the outline too |

Of any other tag only the content is shown, and of `<script>`, `<style>` and comments nothing. A `<table>` is shown as it is written.

A diagram that cannot be drawn is shown as its source, with the reason above it. So is a formula by itself. The [README](../README.md#supported-terminals) tells which terminals show images.

## Moving around

| Key | What it does |
|---|---|
| `j` `k` `down` `up` | down and up one line |
| `space` `b` `pgdown` `pgup` | down and up one page |
| `g` `G` `home` `end` | the top and the end |
| `]` `[` | next and previous heading |
| `h` `l` `left` `right` | scroll code sideways, when it is not wrapped (`code.wrap = false`) |
| `<` `>` | narrower and wider text |

The wheel scrolls, and with `shift` it scrolls the code. The scrollbar shows at the right while the text moves. A press or a drag in that column goes to a place in the document, also while the scrollbar is not seen.

## Tabs and files

<picture>
  <source media="(prefers-color-scheme: light)" srcset="demo/files-light.gif">
  <img src="demo/files-dark.gif" alt="A file is found by a part of its name and opens in a tab, and another one is chosen in the tree">
</picture>

| Key | What it does |
|---|---|
| `tab` `shift+tab` | next and previous tab |
| `{` `}` | move the tab to the left and to the right |
| `s` | sort the tabs by name, or have them as they were before |
| `x` | close the tab, unless it is the only one |
| `P` `ctrl+p` | find a file by name |
| `f` | browse the files in a tree |

When there are more tabs than fit, `‹` and `›` at both ends scroll them, and so does the wheel over them. Files of the same name have their directory before it. teletext starts with the first one, and reads the others when you go to them, so you can open many at once.

### Find a file

`P`, or a press on `≡ Files`, lists the open files, and below them the Markdown files (`.md` and `.markdown`) in the directory of the one you read that are not open. Names that begin with a dot are left out, here and in the tree. With `files.view = "overlay"`, `≡ Files` opens the tree instead. Type a part of a name or of the first heading, and `enter` opens the file. `ctrl+o` in the list opens all that it shows and are not open, and asks first when there are more than 20. `ctrl+x` closes those again, or else all but the one you read.

### The tree

`f` shows the directory that teletext was started in, with what is below it. `l` and `h` unfold and fold a directory, and `enter` opens a file. A `•` marks the open files. With `files.view = "sidebar"` the tree stays at the left if there are 72 columns or more, and `f` goes from the text to the tree and back. Its edge can be dragged.

A file opens in a new tab beside the one you read. With `files.open_in = "same_tab"` it takes its place, and `H` goes back. What came from the standard input always keeps its tab, since it cannot be read again.

## Finding

<picture>
  <source media="(prefers-color-scheme: light)" srcset="demo/search-light.gif">
  <img src="demo/search-dark.gif" alt="A word is typed and its matches are gone through, and then a heading is chosen in the outline">
</picture>

| Key | What it does |
|---|---|
| `/` | search in the document |
| `o` | the outline |
| `:` | find a command by its name |

`/` goes to matches while you type. `enter` ends the typing, and then `n` and `p` go to the next and the previous match. `esc` ends the search. What is in folded `<details>` is found too.

`o` lists the headings. Type to filter them, and `enter` goes to one.

### Japanese by Latin letters

With a dictionary, `/` and the lists that you can type into find Japanese words by their reading in Latin letters, without an input method: `kensaku` finds the word for "search". teletext comes without one. It takes the dictionary of [C/Migemo](https://github.com/koron/cmigemo) in UTF-8, the file `migemo-dict`:

```toml
[search]
migemo_dict = "~/.local/share/migemo/utf-8/migemo-dict"
```

## Links

| Key | What it does |
|---|---|
| `n` `p` | choose the next and the previous link or `<details>` |
| `enter` | open the chosen one |
| `t` `ctrl+enter` | open the chosen link in a new tab, if it is to a file |
| `H` `L` | back and forward |

A click opens a link too, and with `ctrl` it does what `t` does. A file that is open already is gone to in its tab.

| Link | What happens |
|---|---|
| `#heading` | goes to the heading, and unfolds what it is in |
| to a Markdown file | opens it in the same tab, at the heading if there is one |
| `http`, `https` or `mailto` | opens in the browser |
| to anything else | is not opened. The last row tells where it leads. |

## Folding

`enter` or a click folds and unfolds a `<details>`. `O` unfolds all, and `C` folds all. What you folded stays so the next time.

## Copying

Drag over text to choose it. It is copied when you let go, and `y` copies it once more. The copy has the text without what the screen adds: wrapped lines are one line, and code has its own lines. Control characters are left out. It goes to the clipboard of the terminal, also over SSH, if the terminal takes it (OSC 52).

A selection over 700 KB is not copied.

## Coming back

| Key | What it does |
|---|---|
| `m` | add a bookmark at this place |
| `'` | list the bookmarks of all files; `enter` goes to one, and `x` in the list removes it |

A file opens where you left it. The standard input has no place to come back to, and no bookmarks. [safety.md](safety.md#what-teletext-keeps) tells where this is kept.

## When a file changes

The file that you look at is read again as soon as it changes, and the others when you go to them. Until then, a `●` marks the tab of a file that you have looked at and that changed since. What you read stays where it is on the screen, also when something above it was added or removed. When you have scrolled to the end of a file you stay at its end, so you can follow a file that grows. For three seconds a mark at the left shows what changed, from the first change to the last.

When a file is deleted, its tab and its text stay, and `Deleted` shows at the top. When the file is back, it is read again.

## Editing

`e` opens your editor at the line you read, or at the link or `<details>` you chose. When you close the editor, you are back at the same place with what you changed. An editor with a window of its own leaves teletext on the screen, which takes in the changes as you save. [settings.md](settings.md#editor-and-browser) tells which editor is used.

## On a phone

<picture>
  <source media="(prefers-color-scheme: light)" srcset="demo/phone-light.gif">
  <img width="310" src="demo/phone-dark.gif" alt="teletext on a narrow screen: the buttons are at the bottom, and the files and the outline come up from there">
</picture>

In less than 72 columns, as in a terminal on a phone, teletext takes another form. The first row has the name of the file, with `‹` and `›` to go to those beside it. The buttons at the bottom open the files, the outline and the search, and `⋯` lists the commands, so no key is needed. Text cannot be chosen there, so there is no copying. Lists come up from the bottom. A press on their upper edge makes them larger or smaller, and one on `×` or outside closes them.

## Opening a file from outside

A script can have a running teletext open a file. Start the viewer with a path to listen at, and then name the same path:

```sh
teletext --socket /tmp/notes.sock index.md
teletext open --socket /tmp/notes.sock answer.md
```

- A file that is open already is gone to, and keeps its place. With `#heading` it goes there.
- Any other opens in a new tab.
- While you are in the middle of something, such as typing a search, a list or the editor, the file comes after that. The last row tells that it waits.
- The command ends at once, and needs no terminal.
- The viewer makes the socket and a `.lock` file beside it, and removes both when it ends.
- Without `--socket`, teletext listens to nobody. Only your own user can connect.

## Exit codes

<!-- codes:start -->
| Code | Meaning |
|---|---|
| 0 | all went well |
| 1 | it could not be done: no file can be read, the file of `--config` is not there, the output is not a terminal, or `teletext config check` found a mistake |
| 2 | teletext was called wrongly: a flag or a theme that is not there, or no file |
| 3 | `teletext open` found no viewer at the path, or it did not answer in 2 seconds |
<!-- codes:end -->

What went wrong is written to the standard error, but the mistakes that `teletext config check` finds are its output.
