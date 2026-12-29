# teletext

A Markdown viewer for the terminal in Go (Bubble Tea): one tab per file, with images, Mermaid diagrams and math drawn in place. It is for reading, for a long time and in Japanese as much as in English. The reader's place in the text matters most: a reload, a resize or a fold must not move it. A document is not to be trusted: nothing in one may reach the terminal as an escape sequence, stop the viewer or run anything.

## Language

- Everything in this repository is in English: code, comments, UI text, tests, docs and commit messages. The exceptions are text a test needs, such as wide characters, and code whose subject is Japanese characters.
- Text on the screen starts with a capital and has no period at the end. It says what happened first, then what can be done: `No bookmarks yet (m adds one)`.
- Do not name other repositories or their authors in code, comments, tests or commit messages. Give the reason for a choice, not where it came from. `LICENSE`, `THIRD_PARTY_LICENSES` and the acknowledgments of the README are the exceptions.

## Checking a change

- `mise run test`, `mise run lint` and `mise run vuln` are what CI runs.
- `docs_test.go` compares the names and defaults of settings, the keys, the flags, the names of colors and the exit codes in `README.md` and `docs/` with the code. It does not compare what the sentences say about them: change those with the code.
- Before writing or changing a test, read `docs/testing.md`.
- When the screen of a demo changes, record it again with `mise run demo <name>`. It takes minutes, and more on a busy machine.

## Packages

- `arch_test.go` lists the packages and what each may import. A new package, import or outside module goes into it first; then run `go test -run TestArchitectureDoc -update .` to write `docs/architecture.md`, and do not edit its list by hand.
- For a package marked `planned`, take the mark away and fill in that entry. Change no other entry: several packages are written at the same time, and this keeps the branches from conflicting.
- Pass the logger, the environment and the settings down from `internal/app`; no package variables holding state, no `os.Getenv`.

## What others wrote

- After a change of the dependencies, run `mise run licenses`.
- Put the license of anything that is copied in and is not a Go module (a script, a font) in a `LICENSE` file beside it, below `internal/`. The same task finds it there; no test can tell that one is missing.

## Logging

- Log through the `*slog.Logger` passed in, with the attribute keys in `internal/logging`. Never log what a document says or what the user searches for.
