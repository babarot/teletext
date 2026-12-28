# Architecture

teletext is split into layers. A package imports only packages of lower layers, and only the outside modules listed for it. The parts of the standard library that reach outside the process (running programs, the network, system calls) are listed for each package that uses them.

`arch_test.go` holds the list and fails when a package imports what it may not, when a package has no place in it, or when it allows an import that is not made. The sections below are written from it: run `go test -run TestArchitectureDoc -update .` after changing it.

## Packages

<!-- packages:start -->

### `internal/editor`

Layer 0. The command that opens a file at a line in the editor of the user, whatever the file is called.

### `internal/flock`

Layer 0. The lock of a file, for what several teletext must not do at the same moment.

- Reaches outside the process with: `syscall`

### `internal/formula`

Layer 0. How a formula in a sentence is shown: as text, as a picture or as its TeX.

### `internal/highlight`

Layer 0. What the parts of source code are: keywords, comments and so on, whatever their colors.

- Outside modules: `github.com/alecthomas/chroma`

### `internal/logging`

Layer 0. The slog logger, the log file and the attribute keys.

### `internal/match`

Layer 0. Where the words one searches for are in a text, by one rule for every search.

### `internal/migemo`

Layer 0. Finding Japanese text by how it is written in Latin letters.

### `internal/near`

Layer 0. The name closest to a mistyped one, for did-you-mean.

### `internal/text`

Layer 0. Text that others wrote made fit to draw or to copy, as types only it can make.

### `internal/tui/theme`

Layer 0. The built-in themes, and every color of the screen by what it means.

- Outside modules: `github.com/charmbracelet/x/ansi`

### `internal/version`

Layer 0. The release version, which the release tooling updates.

### `internal/whole`

Layer 0. Reading and writing the small files that teletext keeps for itself, each of them whole.

- Reaches outside the process with: `syscall`

### `internal/xdg`

Layer 0. Where teletext keeps its files, from the environment it is given.

### `internal/doc`

Layer 1. Markdown as a tree of blocks that know their place in the source, and which block is which after the file changed.

- Imports: `internal/text`
- Outside modules: `github.com/yuin/goldmark`

### `internal/remote`

Layer 1. The socket another process opens files in a running viewer through, on both ends.

- Imports: `internal/flock`
- Reaches outside the process with: `net`, `syscall`

### `internal/run`

Layer 1. Running other programs, the editor in the terminal among them.

- Imports: `internal/xdg`
- Reaches outside the process with: `os/exec`, `syscall`

### `internal/tui/draw`

Layer 1. What every part of the screen draws with: styled rows, frames, the scrollbar and the places to press.

- Imports: `internal/text`, `internal/tui/theme`
- Outside modules: `github.com/charmbracelet/x/ansi`

### `internal/tui/keymap`

Layer 1. The actions and their keys.

- Imports: `internal/near`

### `internal/config`

Layer 2. The settings: their table, and the config file: its mistakes, saving to it and reading it again when it changed.

- Imports: `internal/editor`, `internal/flock`, `internal/near`, `internal/tui/keymap`, `internal/tui/theme`
- Outside modules: `github.com/pelletier/go-toml/v2`

### `internal/files`

Layer 2. The files: reading them, telling when they changed, their order by name, and what is in a directory.

- Reaches outside the process with: `syscall`

### `internal/layout`

Layer 2. The rows of a document at a width, as text that says what it is, with no colors and no terminal.

- Imports: `internal/doc`, `internal/highlight`, `internal/text`

### `internal/picture/fetch`

Layer 2. Getting images from the web, from public addresses only.

- Reaches outside the process with: `net`, `net/http`, `syscall`

### `internal/picture/render`

Layer 2. What the drawing process does: images, SVG, diagrams and formulas made into pixels.

- Imports: `internal/version`
- Outside modules: `github.com/dop251/goja`, `github.com/xo/okage`, `golang.org/x/image`

### `internal/release`

Layer 2. Whether a newer teletext is out, what changed in each release, and what to tell after an update.

- Imports: `internal/flock`, `internal/text`, `internal/whole`
- Reaches outside the process with: `net/http`

### `internal/picture`

Layer 3. The drawing process seen from the viewer: starting it, talking to it, its limits of time and memory, and which image is which.

- Imports: `internal/logging`, `internal/picture/fetch`, `internal/picture/render`, `internal/text`, `internal/version`
- Reaches outside the process with: `os/exec`

### `internal/state`

Layer 2. The places read up to, what was folded and the bookmarks, kept for the next time.

- Imports: `internal/doc`, `internal/flock`, `internal/whole`

### `internal/tui/field`

Layer 2. A place to write a line of text in.

- Imports: `internal/text`, `internal/tui/draw`

### `internal/tui/keyhelp`

Layer 3. The list of every key.

- Imports: `internal/text`, `internal/tui/draw`, `internal/tui/keymap`, `internal/tui/theme`

### `internal/tui/pick`

Layer 3. The text that a drag of the mouse chooses, and what of it is copied.

- Imports: `internal/doc`, `internal/layout`, `internal/text`

### `internal/tui/popup`

Layer 3. What is laid over the document: where it goes and how large it is, its keys and the mouse, and how it is closed.

- Imports: `internal/text`, `internal/tui/draw`, `internal/tui/field`, `internal/tui/keymap`, `internal/tui/theme`
- Outside modules: `charm.land/bubbletea/v2`

### `internal/tui/whatsnew`

Layer 3. The release notes on the screen.

- Imports: `internal/release`, `internal/text`, `internal/tui/draw`, `internal/tui/theme`

### `internal/tui`

Layer 4. The program on the screen: the tabs, the lists of files, the keys and the mouse.

- Imports: `internal/config`, `internal/doc`, `internal/editor`, `internal/files`, `internal/formula`, `internal/highlight`, `internal/layout`, `internal/logging`, `internal/match`, `internal/migemo`, `internal/picture`, `internal/picture/render`, `internal/release`, `internal/remote`, `internal/state`, `internal/text`, `internal/tui/draw`, `internal/tui/field`, `internal/tui/keyhelp`, `internal/tui/keymap`, `internal/tui/pick`, `internal/tui/popup`, `internal/tui/theme`, `internal/tui/whatsnew`
- Outside modules: `charm.land/bubbletea/v2`, `github.com/charmbracelet/ultraviolet`, `github.com/charmbracelet/x/ansi`

### `internal/app`

Layer 5. Putting it together: the command line, and what each part is given.

- Imports: `internal/config`, `internal/editor`, `internal/files`, `internal/highlight`, `internal/logging`, `internal/migemo`, `internal/near`, `internal/picture`, `internal/picture/render`, `internal/release`, `internal/remote`, `internal/run`, `internal/state`, `internal/text`, `internal/tui`, `internal/tui/theme`, `internal/version`, `internal/xdg`
- Outside modules: `github.com/charmbracelet/x/term`, `github.com/spf13/cobra`
- Reaches outside the process with: `syscall`

### `main`

Layer 6. Calls app.Run, or draws the pictures when it is the drawing process.

- Imports: `internal/app`, `internal/picture/render`

### What belongs to a few packages

| | Only in |
|---|---|
| `net` | `internal/picture/fetch`, `internal/remote` |
| `net/http` | `internal/picture/fetch`, `internal/release` |
| `os/exec` | `internal/picture`, `internal/run` |
| `charm.land/bubbletea` | `internal/tui/...` |
| `github.com/dop251/goja` | `internal/picture/render` |
| `github.com/xo/okage` | `internal/picture/render` |
| `github.com/yuin/goldmark` | `internal/doc` |

<!-- packages:end -->

## Rules

- State is passed down, never kept in a package variable. The environment is read once, where the program starts, and `internal/app` gives each package what it needs. `slog.SetDefault` and `os.Getenv` are not used.
- An interface is defined where it is used, so a test can give a made-up one.
- What only the screen needs is below `internal/tui`. What works without a terminal is not.
- Text that others wrote reaches the screen as a type of `internal/text`, which takes out what a terminal would obey.
