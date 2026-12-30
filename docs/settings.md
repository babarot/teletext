# Settings

Settings are stored in `~/.config/teletext/config.toml`, or `$XDG_CONFIG_HOME/teletext/config.toml` if that variable is set to an absolute path. The file is optional, and any setting that is not in it uses its default. Use `--config` to run teletext with another file.

A running teletext picks up changes to the file as soon as you save it. Only the settings that changed in the file are applied, so values you are trying out in the viewer are kept.

- [Changing settings in the viewer](#changing-settings-in-the-viewer)
- [Config commands](#config-commands)
- [All settings](#all-settings)
- [Key bindings](#key-bindings)
- [Custom themes](#custom-themes)
- [Fonts](#fonts)
- [Editor and browser](#editor-and-browser)

## Changing settings in the viewer

<picture>
  <source media="(prefers-color-scheme: light)" srcset="demo/settings-light.gif">
  <img src="demo/settings-dark.gif" alt="The settings are open over a document: the theme and the headings change while the text stays in sight, and the values are saved">
</picture>

Press `,` to open the settings that have a fixed set of choices. The text stays visible and updates as you change them.

| In the settings | Action |
|---|---|
| `j` `k` | select a setting |
| `h` `l` or `enter` | change its value |
| `s` | save your changes |
| `r` | revert unsaved changes |
| `p` | switch between the document and a sample with one of everything |
| `e` | open the config file in your editor |
| `esc` | close the settings. Unsaved changes last until teletext exits. |

Unsaved values are marked with `●`. This includes values set by `--theme`, `--width` and `--no-remote-images`, and the width set with `<` and `>`, so you can save those with `s` as well.

Saving writes only the values you changed. Comments and everything else in the file are kept. If the file is not writable, for example because it is in the Nix store, teletext shows the lines to add yourself, and `y` copies them.

## Config commands

| Command | Description |
|---|---|
| `teletext config edit` | open the config file in your editor and check it afterwards. Creates the file if it does not exist, unless it is given with `--config`. |
| `teletext config check` | print the mistakes in the file, and exit with 1 if there are any |
| `teletext config show` | print the current settings, or only those that differ from the defaults with `--diff` |
| `teletext config reference` | print all settings with their descriptions and defaults |
| `teletext config schema` | print the JSON Schema |

Config files created by teletext start with a `#:schema` line. Editors with a TOML language server that supports it use the schema for completion and validation. The schema is published with each release.

A mistake in the file never keeps teletext from starting. Only the setting with the mistake is ignored: it uses its default, or keeps its previous value if teletext is already running. If the file is not valid TOML, for example because of a missing quote, this applies to all settings. The bottom row shows the number of mistakes, `,` lists the first ones, and `teletext config check` lists them all.

## All settings

A name such as `code.wrap` stands for the key `wrap` in the table `[code]`. The first three settings do not belong to a table and must come before all tables in the file:

```toml
scrollbar = "always"

[code]
wrap = false
```

<!-- settings:start -->
| Setting | Default | Description |
|---|---|---|
| `front_matter` | `"folded"` | how to show YAML or TOML front matter: `folded` to one line, `shown` or `hidden` |
| `scrollbar` | `"auto"` | when to show the scrollbar: `auto` while scrolling, `always` or `never`. With `auto` you can click its column even while it is hidden, but not with `never`. |
| `start_space` | `true` | leave two blank lines above the start of a document, which scroll away with it. Not on a screen of less than 72 columns or 10 lines |
| `end_space` | `true` | leave space after the end of a document, so that the last lines can be scrolled up |
| `theme.mode` | `"auto"` | `auto` follows the terminal background, even when it changes. `dark` and `light` always use the dark or the light theme. |
| `theme.dark` | `"terminal"` | theme for dark backgrounds: `terminal` (uses the terminal's own colors), `github-dark`, `catppuccin-mocha`, `tokyonight`, `gruvbox-dark`, `nord`, or a [custom theme](#custom-themes) |
| `theme.light` | `"terminal"` | theme for light backgrounds: `terminal`, `github-light`, `catppuccin-latte`, `tokyonight-day`, `gruvbox-light`, or a custom theme |
| `text.width` | `100` | maximum text width in columns: a whole number, 20 or more, or `"full"` for the whole screen |
| `text.align` | `"center"` | position of the text on wider screens: `left` or `center` |
| `text.spacing` | `"normal"` | blank lines between blocks: `compact` only above headings, `normal` one, `relaxed` two |
| `text.headings` | `"underline"` | heading style: `underline` below the first two levels, `band` with a background color, `hashes` with the # characters, or `plain` for bold only |
| `text.urls` | `false` | show the URL after a link, unless the link text already shows it |
| `code.frame` | `"bar"` | code block style: a `bar` on the left, a `box`, a `fill` with a background color, or `none` |
| `code.numbers` | `false` | show line numbers in code blocks |
| `code.wrap` | `true` | wrap long lines of code. If off, they are cut off and can be scrolled horizontally. |
| `table.frame` | `"grid"` | table borders: `grid` for all, `lines` for the top, the bottom and below the header, or `none` |
| `details.start` | `"auto"` | initial state of `<details>`: `auto` follows the document, `open` unfolds all, `closed` folds all |
| `images.size` | `"normal"` | size of diagrams and math, relative to the terminal font: `small`, `normal` or `large` |
| `images.remote` | `true` | fetch images from the web |
| `files.view` | `"tabs"` | how to switch files: `tabs` at the top, a permanent `sidebar` with the file tree (needs at least 72 columns), or an `overlay`, where the Files button opens the tree over the text |
| `files.open_in` | `"new_tab"` | where to open files selected in the tree or a list: `new_tab` or `same_tab`. A file that has been deleted or cannot be read is not replaced. |
| `tabs.show` | `"always"` | show the tabs `always`, or with `auto` only if there are two or more |
| `tabs.sort` | `"none"` | initial tab order: `none` as given on the command line, or by `name` |
| `tabs.underline` | `"row"` | the line below the tabs: `none`, only below the `active` one, or across the `row` |
| `tabs.underline_style` | `"detached"` | where that line is: `detached`, with a gap, or `attached` to the tabs, which some fonts do not draw well |
| `tabs.fill` | `false` | fill the active tab with a color. With `false`, only its text and the line below it are colored |
| `release.check` | `true` | check GitHub for a new version once a day. Release builds only, see [Network access](safety.md#network-access). |
| `fonts.latin` | `""` | font for diagrams, see [Fonts](#fonts) |
| `fonts.japanese` | `""` | font for Japanese text in diagrams and math |
| `open.editor` | `""` | command to open a file at a line, see [Editor and browser](#editor-and-browser) |
| `open.url` | `""` | command to open a URL |
| `search.migemo_dict` | `""` | dictionary for [Japanese search by romaji](usage.md#japanese-search-by-romaji), as an absolute path or starting with `~/`. If empty, this search is off. |
<!-- settings:end -->

Settings cannot be set with environment variables.

## Key bindings

Each action takes a list of keys. Use `[]` to remove its keys:

```toml
[keys]
quit = ["q", "ctrl+q"]
sort_tabs = []
whats_new = ["ctrl+n"]
```

A key is a character or a name such as `space`, `pgup`, `home` or `f1`, optionally with `ctrl+`, `alt+` or `shift+` in front. For `shift` with a letter, write the capital letter, such as `A`. With other modifiers, write `ctrl+shift+a`.

Press `?` to see the current key bindings, with `●` marking those you changed. If two actions use the same key, `,` shows the conflict, and an action that cannot have its key falls back to its default keys, or to its previous ones if teletext is already running.

These are all actions with their default keys. Actions without a key can be run by name with `:`.

<!-- keys:start -->
| Action | Keys | Description |
|---|---|---|
| `down` | `j` `down` | Down one line |
| `up` | `k` `up` | Up one line |
| `page_down` | `space` `pgdown` | Down one page |
| `page_up` | `b` `pgup` | Up one page |
| `code_left` | `h` `left` | Scroll code left |
| `code_right` | `l` `right` | Scroll code right |
| `top` | `g` `home` | Go to the top |
| `end` | `G` `end` | Go to the end |
| `next_heading` | `]` | Next heading |
| `prev_heading` | `[` | Previous heading |
| `file_list` | `P` | List the files |
| `find_file` | `ctrl+p` | Find a file by name |
| `file_tree` | `f` | Browse files in a tree |
| `next_tab` | `tab` | Next tab |
| `prev_tab` | `shift+tab` | Previous tab |
| `close_tab` | `x` | Close the tab |
| `sort_tabs` | `s` | Switch the order of tabs |
| `move_tab_left` | `{` | Move the tab left |
| `move_tab_right` | `}` | Move the tab right |
| `open_all` |  | Open all other files |
| `close_others` |  | Close the other tabs |
| `next_link` | `n` | Next link or toggle |
| `prev_link` | `p` | Previous link or toggle |
| `open_in_new_tab` | `t` `ctrl+enter` | Open the link in a new tab |
| `back` | `H` | Back |
| `forward` | `L` | Forward |
| `expand_all` | `O` | Expand all details |
| `collapse_all` | `C` | Collapse all details |
| `search` | `/` | Search in the document |
| `outline` | `o` | Outline |
| `add_bookmark` | `m` | Add a bookmark |
| `bookmarks` | `'` | Bookmarks |
| `copy` | `y` | Copy the selected text |
| `edit` | `e` | Open here in your editor |
| `settings` | `,` | Settings |
| `narrower` | `<` | Narrower text |
| `wider` | `>` | Wider text |
| `commands` | `:` | Find a command by name |
| `keys` | `?` | Keys |
| `whats_new` |  | What's new |
| `quit` | `q` | Quit |
<!-- keys:end -->

`enter`, `esc` and `ctrl+c` cannot be reassigned. `ctrl+c` always quits immediately.

## Custom themes

Define a theme as a table under `themes`, with a name of your choice: letters from A to Z, digits, `_` and `-`, but not the name of a built-in theme. `base` is the built-in theme to start from (`terminal` if omitted), followed by the colors to override. Then use the name in `theme.dark`, `theme.light` or both:

```toml
[theme]
dark = "mine"

[themes.mine]
base = "tokyonight"
heading = "#ff9e64"
selected_bg = "#3d59a1"
```

The theme also appears in the settings (`,`), and you can use it for a single run with `teletext --theme mine README.md`. To see your changes as you work, keep teletext open next to your editor: the colors update each time you save the file.

Colors are written as `#` and six hex digits, in quotes. These colors can be set:

<!-- colors:start -->
| Color | Used for | Default |
|---|---|---|
| `text` `background` | text and background of the whole screen | from `base` |
| `heading` | headings and other accents, such as the active tab | from `base` |
| `link` | links | from `base` |
| `muted` | less important text, such as comments in code | from `base` |
| `code` | inline code | from `base` |
| `keyword` `string` `number` `function` | syntax highlighting | from `base` |
| `tab_active` `tab_active_bg` | text and background of the active tab if `tabs.fill` is `true`. If not, it has the heading color | the background color on the heading color |
| `tab` `tab_bg` | text and background of the other tabs | the muted color, without a background |
| `button` `button_bg` | text and background of the buttons before the tabs | the text color on a mix of background and text |
| `selected` `selected_bg` | text and background of the selected row in a list | the text color on a mix of background and text |
| `line` | borders, rules and the scrollbar | a mix of background and text |
<!-- colors:end -->

If you do not set a text color, teletext picks one that is readable on its background. Colors that you set are used as they are.

The `github-dark` and `github-light` themes also follow the layout of github.com: headings have a rule across the page if `text.headings` is `underline`, and code blocks have a background color if `code.frame` is `bar`.

## Fonts

Text uses the font of your terminal. These settings are only for text inside diagrams and math:

```toml
[fonts]
latin = "Avenir Next"
japanese = "IBM Plex Sans JP"
```

- `fonts.latin` is used for diagrams, including Japanese text if the font has it. The default is Helvetica or Arial, or another system font if neither is installed.
- `fonts.japanese` is used for Japanese text that `fonts.latin` does not cover, in diagrams and math. The default is IBM Plex Sans JP or Hiragino Kaku Gothic, or another system font if neither is installed.

If a font is not found, teletext tells you and uses the default. Math itself uses a font that is built into teletext.

## Editor and browser

`e` opens the file with `open.editor`, or else with `$VISUAL` or `$EDITOR`. teletext knows how to pass the line number to common editors. For other editors, use `{file}` and `{line}` in the command:

```toml
[open]
editor = "code -g {file}:{line}"
```

The command is run by a shell. Inside a quoted script, such as `sh -c '…'`, use `"$TELETEXT_FILE"` and `"$TELETEXT_LINE"`, including the double quotes, instead of `{file}` and `{line}`:

```toml
[open]
editor = '''sh -c 'cd "$(dirname "$TELETEXT_FILE")" && vi "$TELETEXT_FILE"''''
```

The name of a file can contain anything, even code. teletext reports the unsafe commands it recognizes, such as `sh -c {file}`, which would run the name itself, but it cannot find all of them: do not let a shell read the name a second time, as with `eval` or by passing it on to another shell.

`teletext config edit` tries `$VISUAL` and `$EDITOR` before `open.editor`.

`open.url` is the command to open web addresses. `{url}` is replaced by the address, which is added at the end if there is no `{url}`. This command is not run by a shell. The default is `open` on macOS and `xdg-open` on Linux. Inside Rex it is `rex open`, if that command is available, which opens the address on the machine you are using.

For security, both settings are only read from your own config file, never from a file given with `--config`. This way, a config file from someone else cannot run commands.
