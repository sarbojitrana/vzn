# vzn

Read `docs/plan.md` for the next step and `docs/decisions.md` before proposing a redesign.

- `go test -race ./...` must pass. Pipeline stages are goroutines, so always use `-race`.
- `internal/shell`, `internal/vfs` and `internal/syntax` must not reach the host: no `os`,
  `net` or `os/exec`. `imports_test.go` enforces it. Don't add exceptions.
- All input comes from strangers sharing one process. Anything that loops or grows needs a
  limit (see the constants in `session.go`) and a case in `TestHostileInput`.
- To add a command, write `func runX(c *call) int` and list it in `allGroups`.
- Everything in `content/root/` is public. Don't put a phone number there.
- Commits are GPG-signed, with a one-line subject and no co-author trailer.
