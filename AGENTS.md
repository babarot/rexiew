# rexiew

A TUI in Go (Bubble Tea) that shows a diff in a Rex pane and sends the comments written on it to the coding agent beside it. The worst things it can do are losing a comment and sending one to the wrong agent; when in doubt, keep the comment and ask.

## Language

- Everything in this repository is in English: code, comments, UI text, tests, docs and commit messages. The exception is text a test needs, such as wide characters.
- Do not name other repositories or their authors in code, comments, tests or commit messages. Give the reason for a choice, not where it came from.

## Checking a change

- `mise run test`, `mise run lint` and `mise run vuln` are what CI runs. It also builds for Windows and runs the tests of some packages there, which `.github/workflows/test.yaml` lists; `GOOS=windows go build ./...` checks the first here.

## Packages

- `arch_test.go` holds the table of the packages and what each may import. A new package, outside module, or use of `net`, `net/http`, `os/exec` or `syscall` goes into it first; then run `go test -run TestArchitectureDoc -update` to rewrite `docs/architecture.md`.
- Pass the logger, the environment and the settings down from `internal/app`; no package variables holding state, no `os.Getenv`.

## Logging

- Log through the `*slog.Logger` passed in, with the attribute keys in `internal/logging`. Never log the text of a comment or a search, or the contents of a file.
