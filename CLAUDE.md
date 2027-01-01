# vzn

A general-purpose shell. Read `docs/decisions.md` before proposing a redesign. Anything about the
portfolio, its visitors or sandboxing belongs in the portfolio project, not here.

- `go test -race ./...` must pass. Pipeline stages run at the same time, so always use `-race`.
- Tests touch real files. Use `t.TempDir()`, and never run `rm` in a test on a path outside it.
- A command goes in `internal/shell/builtins.go` only if it must change the shell. Otherwise it
  is a tool in `internal/tools`.
- After changing the editor, signals or how programs start, also run
  `go build -o bin/vzn ./cmd/vzn && python3 test/terminal.py`.
- Commits are GPG-signed, with a one-line subject and no co-author trailer.
