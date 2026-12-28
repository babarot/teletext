# Settings

The settings are in `~/.config/teletext/config.toml`, or in `$XDG_CONFIG_HOME/teletext/config.toml`. teletext runs without the file, and what is not in it has its default. `--config` names another file for one run.

A teletext that runs follows the file, so a change is there as soon as you save it. Only what changed in the file takes effect: a value that you try on the screen stays.

- [Changing them on the screen](#changing-them-on-the-screen)
- [On the command line](#on-the-command-line)
- [All settings](#all-settings)
- [Keys](#keys)
- [A theme of your own](#a-theme-of-your-own)
- [Fonts](#fonts)
- [Editor and browser](#editor-and-browser)

## Changing them on the screen

<picture>
  <source media="(prefers-color-scheme: light)" srcset="demo/settings-light.gif">
  <img src="demo/settings-dark.gif" alt="The settings are open over a document: the theme and the headings change while the text stays in sight, and the values are saved">
</picture>

`,` opens the settings that are a choice of a few. The text stays in sight, and changes with them.

| In the settings | What it does |
|---|---|
| `j` `k` | choose a setting |
| `h` `l` or `enter` | change its value |
| `s` | save what you changed |
| `r` | drop what you changed and did not save |
| `p` | show a sample that has one of everything, and return from it |
| `e` | open the file in your editor |
| `esc` | close the settings; what you changed lasts until teletext quits |

A `●` marks a value that is not saved. What the flags `--theme`, `--width` and `--no-remote-images` set counts as such a value too, and so does the width that `<` and `>` change, so `s` can save them.

Saving writes only the values that you changed. Your comments and everything else in the file stay. When the file cannot be written, as one in the Nix store, teletext shows the lines to add by hand, and `y` copies them.

## On the command line

| Command | What it does |
|---|---|
| `teletext config edit` | opens the file in your editor, and checks it afterwards. It makes the file when there is none, except one that `--config` names. |
| `teletext config check` | prints the mistakes in the file, and exits with 1 when there is one |
| `teletext config show` | prints the settings in effect, or with `--diff` those that are not at their default |
| `teletext config reference` | prints what each setting does and its default |
| `teletext config schema` | prints the JSON Schema |

The first line of a file that teletext makes names that schema. An editor with a language server for TOML that reads `#:schema` completes and checks the file by it. The schema comes with each release.

A mistake never keeps teletext from starting. The setting with the mistake has its default, or stays as it was in a teletext that runs, and the others are used. When the file is not TOML at all, as with a quote that is missing, that goes for all of them. The last row of the screen tells how many mistakes there are, `,` tells the first ones, and `teletext config check` all of them.

## All settings

The name of a setting is its table and its key. The first three are in no table, and have to be above all tables of the file:

```toml
scrollbar = "always"

[code]
wrap = false
```

<!-- settings:start -->
| Setting | Default | What it does |
|---|---|---|
| `front_matter` | `"folded"` | the YAML or TOML at the top of a document: `folded` to one line, `shown` or `hidden` |
| `scrollbar` | `"auto"` | `auto` shows it while the text moves, `always` and `never` do what they say. A press on the last column moves the text also while nothing is seen there, but not with `never`. |
| `end_space` | `true` | leave space below the end of a document, so that its last lines can be read higher up |
| `theme.mode` | `"auto"` | `auto` follows the background of the terminal, also when that changes; `dark` and `light` always take the theme for that background |
| `theme.dark` | `"terminal"` | the theme on a dark background: `terminal`, which has the colors of the terminal itself, `github-dark`, `catppuccin-mocha`, `tokyonight`, `gruvbox-dark`, `nord`, or [one of your own](#a-theme-of-your-own) |
| `theme.light` | `"terminal"` | the theme on a light background: `terminal`, `github-light`, `catppuccin-latte`, `tokyonight-day`, `gruvbox-light`, or one of your own |
| `text.width` | `100` | the columns of the text at most: a whole number, 20 or more, or `"full"` for the whole screen |
| `text.align` | `"center"` | where the text is on a wider screen: `left` or `center` |
| `text.spacing` | `"normal"` | the blank lines between blocks: `compact` has them only above headings, `normal` has one, `relaxed` two |
| `text.headings` | `"underline"` | how headings look: `underline` has a line below those of the first two levels, `band` a ground of their own, `hashes` the # before them, and `plain` has them only bold |
| `text.urls` | `false` | show the URL after a link |
| `code.frame` | `"bar"` | what is around code: a `bar` at its left, a `box`, a `fill` of its own, or `none` |
| `code.numbers` | `false` | number the lines of code |
| `code.wrap` | `true` | wrap long lines of code. Without it they are cut, and scroll sideways. |
| `table.frame` | `"grid"` | the lines of a table: `grid` has all, `lines` those at its top, below its head and at its bottom, `none` has none |
| `details.start` | `"auto"` | how `<details>` are at first: `auto` opens those that the document says are open, `open` opens all, `closed` none |
| `images.size` | `"normal"` | the size of diagrams and math, which goes with that of the font of the terminal: `small`, `normal` or `large` |
| `images.remote` | `true` | get images from the web |
| `files.view` | `"tabs"` | how to go from file to file: `tabs` at the top, a `sidebar` with a tree, which stays if there are 72 columns or more, or an `overlay`, where the button of the files opens the tree over the text |
| `files.open_in` | `"new_tab"` | where a file opens that you choose in the tree or a list: `new_tab` or `same_tab` |
| `tabs.show` | `"always"` | `always` shows the tabs, `auto` when there are two or more |
| `tabs.sort` | `"none"` | the order of the tabs at first: `none` has them as they were given, `name` sorts them |
| `release.check` | `true` | ask GitHub once a day whether there is a new version, in a released build, see [safety.md](safety.md#what-goes-over-the-network) |
| `fonts.latin` | `""` | the font of diagrams, see [Fonts](#fonts) |
| `fonts.japanese` | `""` | the font of the Japanese in diagrams and formulas |
| `open.editor` | `""` | the command that opens a file at a line, see [Editor and browser](#editor-and-browser) |
| `open.url` | `""` | the command that opens a URL |
| `search.migemo_dict` | `""` | the dictionary for [finding Japanese by Latin letters](usage.md#japanese-by-latin-letters), as a full path or one from `~/`. Empty, there is no such search. |
<!-- settings:end -->

There are no settings in the environment.

## Keys

Each action has a list of keys, and `[]` leaves it without one:

```toml
[keys]
quit = ["q", "ctrl+q"]
sort_tabs = []
whats_new = ["ctrl+n"]
```

A key is a character, or a name such as `space`, `pgup`, `home` or `f1`, with `ctrl+`, `alt+` or `shift+` before it. A letter with `shift` alone is written as the capital, `A`, and one with more as `ctrl+shift+a`. `?` shows the keys as they are now, with a `●` at those that you changed. When two actions want the same key, `,` tells so, and an action that cannot have its key has its default ones, or those it had before in a teletext that runs.

These are the actions with their default keys. One without a key is found by its name with `:`.

<!-- keys:start -->
| Action | Keys | What it does |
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
| `find_file` | `P` `ctrl+p` | Find a file by name |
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

`enter`, `esc` and `ctrl+c` cannot be given to another action. `ctrl+c` quits at once, wherever you are.

## A theme of your own

A theme is a table below `themes`, with the name you choose. `base` is the built-in theme that it is made from, `terminal` when you leave it out. Then come the colors that are to be different. Name it in `theme.dark`, `theme.light` or both:

```toml
[theme]
dark = "mine"

[themes.mine]
base = "tokyonight"
heading = "#ff9e64"
tab_active_bg = "#7aa2f7"
```

It is then among the choices of `,` as well, and `teletext --theme mine README.md` uses it for one run. Keep teletext open beside your editor: each time you save the file, the colors change.

A color is written as `#` and six digits, in quotes. These can be set:

<!-- colors:start -->
| Color | What it is for | When it is left out |
|---|---|---|
| `text` `background` | the text and the ground of the whole screen | that of `base` |
| `heading` | headings, and what else stands out, such as the chosen tab | that of `base` |
| `link` | links | that of `base` |
| `muted` | what matters less, such as comments in code | that of `base` |
| `code` | code in a sentence | that of `base` |
| `keyword` `string` `number` `function` | the parts of code | that of `base` |
| `tab_active` `tab_active_bg` | the chosen tab: its text and its ground | the background on the color of headings |
| `tab` `tab_bg` | the other tabs | the muted color, on no ground |
| `button` `button_bg` | the button of the files | the text, on a mix of background and text |
| `selected` `selected_bg` | the chosen row of a list | the text, on a mix of background and text |
| `line` | frames, rules and the scrollbar | a mix of background and text |
<!-- colors:end -->

A text color that you leave out is chosen so that it can be read on its ground. One that you set is used as it is.

The `github-dark` and `github-light` themes look like github.com in more than their colors: with a rule across the page below headings, while `text.headings` is `underline`, and with a ground for code, while `code.frame` is `bar`.

## Fonts

The text has the font of your terminal. Only what is inside of diagrams and formulas has fonts of its own:

```toml
[fonts]
latin = "Avenir Next"
japanese = "IBM Plex Sans JP"
```

`fonts.latin` is for diagrams, and for the Japanese in them as well when that font has it. Empty, it is Helvetica or Arial, or else a font that the system has. `fonts.japanese` is for the Japanese that `fonts.latin` does not have, in diagrams and in formulas. Empty, it is IBM Plex Sans JP or Hiragino Kaku Gothic, or else a font that the system has. When there is no font of the name you set, teletext tells so and uses the one it would use without the setting. Formulas have a font of their own, which comes with teletext.

## Editor and browser

`e` opens the file with `open.editor`, or else with `$VISUAL` or `$EDITOR`. teletext knows how to tell the line to the common editors. For another one, say where the file and the line go:

```toml
[open]
editor = "code -g {file}:{line}"
```

The command is run by a shell. In quotes with other words, as in `sh -c '…'`, write `"$TELETEXT_FILE"` and `"$TELETEXT_LINE"`, with the double quotes, in place of `{file}` and `{line}`. For `teletext config edit`, `$VISUAL` and `$EDITOR` come first.

`open.url` opens a web address, with `{url}` where it goes, or at the end when there is no `{url}`. No shell reads this command. Empty, it is `open` on macOS and `xdg-open` on Linux, or `rex open` inside Rex, which opens it on the machine that you look at.

Both are only read from your own config file, and not from one that `--config` names. So nobody can have a command run by giving you a config file.
