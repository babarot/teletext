# Security and privacy

A Markdown file can come from anyone. This page describes what a document can and cannot do when you open it, what teletext stores on your disk, and what it sends over the network.

- [What a document cannot do](#what-a-document-cannot-do)
- [What a document can do](#what-a-document-can-do)
- [Limits](#limits)
- [Stored files](#stored-files)
- [Network access](#network-access)

## What a document cannot do

- Run code. Scripts in a document are never run, and `<script>` is hidden. Mermaid diagrams are drawn by a renderer that is built into teletext.
- Send escape sequences to the terminal. Control characters are replaced by visible symbols, and so are bidirectional control characters, which can disguise text. This applies to text, file names and link addresses.
- Open anything on its own. Only links that you open yourself are passed to the browser, only with `http`, `https` or `mailto`, and never through a shell.
- Block the viewer. Images are drawn in a separate process. If one takes too long or uses too much memory, that process is stopped, and you can keep reading.

## What a document can do

- Load images from the web. This is on by default, and lets the server see your IP address, as when you visit a web page. To turn it off, set `images.remote = false` in the [settings](settings.md#all-settings), or use `--no-remote-images` for a single run.
- Show an image from your disk if it refers to one. The image is only shown to you and not sent anywhere. If the path is in a place that your system mounts on demand, such as `/net/<host>/` on Linux, looking for the file can contact that host, even with `images.remote = false`.

The flag applies until you change `images.remote` or revert your changes with `r` in the settings. Both the setting and the flag only stop images. Release builds still check for new versions unless you also set `release.check = false`.

Images are only fetched from the public internet. Addresses of your own machine and private addresses, such as those in a home network, are refused, even if a host name or a redirect leads to them. For this reason, proxies are not used for images. Requests identify teletext and the image formats it supports, but contain no cookies and no referrer. SVG images cannot load other resources.

## Limits

| What | Limit | If exceeded |
|---|---|---|
| File | 8 MB or 50,000 lines | shown as source |
| | 64 MB | not opened |
| Single block, such as a paragraph or a table | 64 KB | shown as source |
| Nested quotes and lists | 12 levels | shown as source |
| Table | about 40,000 cells, and 400,000 in all tables | shown as source |
| Image | 100 MB, and 50 million pixels unless it is an SVG | not drawn |
| Image from the web | 10 MB and 10 seconds | not drawn |
| Drawing one image | 10 seconds | source shown instead |
| Images, diagrams and formulas prepared at once | the 2,000 nearest to the screen | the rest is drawn when you get near it |

## Stored files

teletext stores these files in `~/.local/state/teletext`, or `$XDG_STATE_HOME/teletext` if that variable is set to an absolute path. Only your user can read them. You can delete any of them while teletext is not running, but you lose what is described here.

| File | Contents |
|---|---|
| `documents/` | one file per document: its path, when you last read it, your position, folded sections and bookmarks. It contains checksums of the text, but not the text itself. |
| `logs/teletext.log` | when teletext started and exited, and errors, including file paths. It never contains document text or search terms. |
| `release.json`, `last_version` | the latest known version, the time of the last check, and the versions you have been told about |
| `known_settings` | the names of known settings, to detect new ones |
| `*.lock` | empty files that coordinate several running instances |
| `documents/*.broken` | backups of files in `documents/` that could not be read |

teletext remembers the 1,000 most recently read documents, or slightly more. Documents with bookmarks are never removed. If the log is over 10 MB when teletext starts, a new one is started, and the three previous logs are kept.

Settings are stored in `~/.config/teletext/config.toml`, in `$XDG_CONFIG_HOME/teletext/config.toml`, or in the file given with `--config`. teletext only writes to this file when you save in the settings. It creates the file if needed when you open it in your editor, from the settings or with `teletext config edit`. With `--socket`, a socket and a `.lock` file exist at that path while teletext is running.

## Network access

- Images from the web in the documents you open, as described above. Turn this off with `images.remote = false` or `--no-remote-images`.
- A check for a new version, once a day. Release builds ask `github.com` for the latest release. If you open "What's new" when there is a newer version, its release notes are fetched from GitHub. These requests contain nothing about you or your documents. Turn both off with `release.check = false`.

Builds from source, including `go install`, do not check for new versions. teletext never updates itself. It tells you once when a new version is out, and `?` shows how to get it.
