# vzn

A portfolio you explore through a shell. vzn is a small Unix-like shell written from
scratch in Go: pipes, redirection, variables, patterns and about 35 commands, all running
against an in-memory file tree. Standalone tools such as
[project-view](https://github.com/sarbojitrana/project-view) are built in.

It will be reachable from a website and over SSH. So far it runs in your own terminal:

```bash
go run ./cmd/vzn
go run ./cmd/vzn -c 'grep -rli redis . | sort'
go test -race ./...
```

For now this needs project-view checked out next to it, at `../project-view`. Locally, vzn
shows the projects you chose with `project-view configure`.

## How it's put together

| Path | What it does |
|---|---|
| `content/root/` | The files visitors see. Add a file here and it appears in the shell |
| `internal/syntax` | Turns a line of text into a tree |
| `internal/vfs` | The read-only file tree, plus a private `/tmp` for each visitor |
| `internal/shell` | Expands and runs that tree; holds every command |
| `internal/apps` | Connects standalone tools, such as project-view |
| `cmd/vzn` | Runs the shell locally |

## Why visitors can't escape

There is nothing to escape to. The shell's own commands are Go functions working on a tree in memory. They
never start a process or open a file on the server, and a test fails if the shell ever
imports a package that could. Built-in tools do run with the server's access, so each one is
connected by hand and takes as little from visitors as possible. Time, memory and output are limited for every line.

The plan is in [docs/plan.md](docs/plan.md) and the reasons behind it in
[docs/decisions.md](docs/decisions.md).
