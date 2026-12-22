# rexiew

A TUI in Go (Bubble Tea) that shows a diff in a Rex pane and sends the comments written on it to the coding agent beside it. The worst things it can do are losing a comment and sending one to the wrong agent; when in doubt, keep the comment and ask.

## Language

- Everything in this repository is in English: code, comments, UI text, tests, docs and commit messages. The exception is text a test needs, such as wide characters.

## Checking a change

- `mise run test`, `mise run lint` and `mise run vuln` are what CI runs.

## Packages

- `arch_test.go` holds the table of the packages and what each may import. A new package, outside module, or use of `net`, `net/http`, `os/exec` or `syscall` goes into it first; then run `go test -run TestArchitectureDoc -update` to rewrite `docs/architecture.md`.
- Pass the logger, the environment and the settings down from `internal/app`; no package variables holding state, no `os.Getenv`.

## Code from rexdiff

- rexdiff (MIT) is the reference for behavior. A function may be adapted from it, not a whole file or package. Begin a file that has such code with `// Parts adapted from rexdiff (MIT), Copyright (c) 2026 Redowan Delowar.`
- Never read or copy rexdiff's `internal/diffview`. It comes from crush and is under FSL-1.1-MIT, not MIT.

## Logging

- Log through the `*slog.Logger` passed in, with the attribute keys in `internal/logging`. Never log the text of a comment or a search, or the contents of a file.
