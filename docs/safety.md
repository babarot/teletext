# Documents of others, and what teletext keeps

A README can come from anyone. This page tells what a document can and cannot do when you open it, what teletext writes to your disk, and what it sends over the network.

## What a document cannot do

- Run anything. There is no script in a document that runs, and `<script>` is left out. A Mermaid diagram is drawn by a program of its own, built into teletext.
- Write to the terminal. Control characters are replaced by symbols that you can see, and so are the characters that turn the direction of the text to hide what it says. This holds for the text, the names of files and the addresses of links.
- Open what you did not ask for. Only a link that you open yourself goes to the browser, only with `http`, `https` or `mailto`, and no shell reads its address.
- Hold up the viewer. Pictures are drawn in a process apart. When one takes too long or too much memory, that process is ended, and the text goes on.

## What a document can do

- Have images be fetched from the web, which are on by default. The server then sees your IP address, as with a page in a browser. `images.remote = false` in the [settings](settings.md#all-settings), or `--no-remote-images` for one run, stops that. The flag holds until you change `images.remote`, or drop the changes with `r` in the settings. Both stop nothing but the images: a released build still asks for new versions, unless `release.check = false` is set too.
- Show an image from your disk, when it names one. It is shown to you and sent to nobody.

An image from the web is only fetched from the public internet. An address of your own machine or a private one, as those in a home network, is refused, also when a name or a redirect leads there. Because of that check, no proxy is used for images. The request says that it is from teletext and which formats it can draw, and has no cookies and no page it came from. An SVG cannot load anything else.

## Limits

| What | Limit | Beyond it |
|---|---|---|
| A file | 8 MB or 50,000 lines | shown as it is written |
| | 64 MB | not opened |
| One block, such as a paragraph or a table | 64 KB | shown as it is written |
| Quotes and lists in each other | 12 levels | shown as they are written |
| A table | about 40,000 cells, and 400,000 in all tables | shown as it is written |
| An image | 100 MB, and 50 million pixels if it is not an SVG | not drawn |
| An image from the web | 10 MB and 10 seconds | not drawn |
| Drawing one picture | 10 seconds | its source is shown |

## What teletext keeps

These files are in `~/.local/state/teletext`, or in `$XDG_STATE_HOME/teletext`. Only your user can read them. You can delete any of them while teletext is not running; what is lost is told here.

| File | What is in it |
|---|---|
| `documents/` | a file for each document you read: its path, when you last read it, the place you were at, what you folded, and your bookmarks. The text is not in it, only checksums of it. |
| `logs/teletext.log` | when teletext started and ended, and what went wrong, with the paths of files. What a document says and what you search for are never in it. |
| `release.json`, `last_version` | which version is the latest, when teletext last asked, and which ones you were told of |
| `known_settings` | the names of the settings there were, to tell which are new |
| `*.lock` | nothing, they are for several teletext at once |
| `documents/*.broken` | one of those files that could not be read, put aside |

The place is kept for the last 1,000 documents or a few more. One with a bookmark is not forgotten. When the log is over 10 MB at the start of teletext, a new one is begun, and three old ones are kept.

The settings are in `~/.config/teletext/config.toml`, in `$XDG_CONFIG_HOME/teletext/config.toml`, or in the file that `--config` names. It is only written when you save in the settings, and made when you open it in your editor from there or with `teletext config edit`. With `--socket`, there are a socket and a `.lock` file at that path while teletext runs.

## What goes over the network

- The images from the web in the documents you open, as told above. `images.remote = false` or `--no-remote-images` stops them.
- Once a day, the question whether there is a new version: a released build asks `github.com` which release is the latest. When you open "What's new" while there is a newer one, its notes are fetched from GitHub. The requests say nothing about you or your documents. `release.check = false` stops both.

A build from the source, `go install` among them, does not ask. teletext never replaces itself: it tells you once that a new version came out, and `?` tells how to get it.
