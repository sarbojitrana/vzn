# vzn

A small Unix shell, written from scratch in Go.

```
$ vzn
me@laptop:~$ grep -rl TODO src | sort | head -3
```

It runs the programs on your computer, with pipes, redirection, variables, quoting, patterns
and `&&`, `||` and `;`. It also includes its own versions of 23 common commands, such as `ls`,
`grep` and `sort`. They are used only when the system has no program of that name, so a single
vzn file is a usable system by itself.

## Install

```bash
go install github.com/sarbojitrana/vzn/cmd/vzn@latest
```

It works on Linux. macOS is untested.

## Use

| Command | What it does |
|---|---|
| `vzn` | Start an interactive shell |
| `vzn -c 'line'` | Run one line |
| `vzn file` | Run the lines of a file |

Type `help` for the commands. `which ls` tells you whose `ls` you get, and `builtin ls` always
runs vzn's. Lines in `~/.vznrc` run when an interactive shell starts.

Not supported yet: arrow-key history and tab completion, background jobs (`&`, Ctrl-Z),
`$(...)`, `( )`, `<<`, aliases, and `if` or `for`.

## Code

| Path | What it does |
|---|---|
| `internal/syntax` | Turns a line of text into a tree |
| `internal/shell` | Expands and runs that tree; holds the commands that change the shell itself |
| `internal/tools` | The included versions of common commands |
| `cmd/vzn` | The program: prompt, Ctrl-C and startup |

The reasons behind the design are in [docs/decisions.md](docs/decisions.md).
