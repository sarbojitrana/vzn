package shell

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/sarbojitrana/vzn/internal/reason"
	"github.com/sarbojitrana/vzn/internal/tools"
)

// builtin is a command that has to run inside the shell, usually because it
// changes the shell itself. Everything else is a program.
type builtin struct {
	usage   string // arguments only
	summary string
	run     func(*call) int
}

type call struct {
	context.Context
	*Session
	name string
	args []string
	out  *bufio.Writer
	err  io.Writer
}

func (c *call) printf(format string, a ...any) { fmt.Fprintf(c.out, format, a...) }

func (c *call) fail(format string, a ...any) int {
	fmt.Fprintf(c.err, c.name+": "+format+"\n", a...)
	return 1
}

// builtins is filled in by init because `help` reads it, and Go rejects a
// variable whose initial value depends on itself.
var builtins map[string]builtin

func init() {
	builtins = map[string]builtin{
		"builtin": {"command [argument...]", "use vzn's own version of a command", nil}, // handled by runCommand
		"cd":      {"[dir | -]", "change directory", runCd},
		"echo":    {"[-n] [text...]", "print text", runEcho},
		"exit":    {"[status]", "leave the shell", runExit},
		"export":  {"name[=value]...", "pass variables on to programs", runExport},
		"false":   {"", "fail", func(*call) int { return 1 }},
		"help":    {"[command]", "list commands, or explain one", runHelp},
		"history": {"", "show earlier lines", runHistory},
		"pwd":     {"", "show the current directory", runPwd},
		"source":  {"file", "run the lines of a file in this shell", runSource},
		"true":    {"", "succeed", func(*call) int { return 0 }},
		"unset":   {"name...", "remove variables", runUnset},
		"which":   {"command...", "show what a command runs", runWhich},
	}
}

func runHelp(c *call) int {
	show := func(name, summary, usage string) int {
		c.printf("%s - %s\n\nusage: %s\n", name, summary, strings.TrimSpace(name+" "+usage))
		return 0
	}
	if len(c.args) > 0 {
		name := c.args[0]
		if b, ok := builtins[name]; ok {
			return show(name, b.summary, b.usage)
		}
		if t, ok := tools.Lookup(name); ok {
			return show(name, t.Summary, t.Usage)
		}
		return c.fail("%s isn't part of vzn (try '%s --help')", name, name)
	}
	c.printf("Built into the shell\n")
	for _, name := range slices.Sorted(maps.Keys(builtins)) {
		c.printf("  %-9s%s\n", name, builtins[name].summary)
	}
	c.printf("\nIncluded, for when the system has no program of that name\n")
	for _, name := range tools.Names() {
		t, _ := tools.Lookup(name)
		c.printf("  %-9s%s\n", name, t.Summary)
	}
	c.printf("\nCombine commands with |  >  >>  <  2>  &&  ||  ;\n")
	return 0
}

func runCd(c *call) int {
	var dir string
	switch {
	case len(c.args) > 1:
		return c.fail("too many arguments")
	case len(c.args) == 0:
		if dir = c.vars["HOME"]; dir == "" {
			return c.fail("HOME is not set")
		}
	case c.args[0] == "-":
		if dir = c.vars["OLDPWD"]; dir == "" {
			return c.fail("no previous directory")
		}
		c.printf("%s\n", dir)
	default:
		dir = c.args[0]
	}
	// Resolved as text, so `cd link; cd ..` returns to where you were, as in bash.
	p := filepath.Join(c.cwd, dir)
	if filepath.IsAbs(dir) {
		p = filepath.Clean(dir)
	}
	info, err := os.Stat(p)
	if err == nil && !info.IsDir() {
		err = syscall.ENOTDIR
	}
	if err == nil {
		err = syscall.Access(p, 1) // 1 is "may enter"
	}
	if err != nil {
		return c.fail("%s: %s", dir, reason.Of(err))
	}
	c.vars["OLDPWD"], c.exported["OLDPWD"] = c.cwd, true
	c.vars["PWD"], c.exported["PWD"] = p, true
	c.cwd = p
	return 0
}

func runPwd(c *call) int { c.printf("%s\n", c.cwd); return 0 }

func runEcho(c *call) int {
	args, end := c.args, "\n"
	if len(args) > 0 && args[0] == "-n" {
		args, end = args[1:], ""
	}
	c.printf("%s%s", strings.Join(args, " "), end)
	return 0
}

func runExit(c *call) int {
	status := c.status
	if len(c.args) > 0 {
		n, err := strconv.Atoi(c.args[0])
		if err != nil {
			return c.fail("%s: not a number", c.args[0])
		}
		status = n & 0xff
	}
	c.Exited = true
	return status
}

func runHistory(c *call) int {
	for i, line := range c.history {
		c.printf("%5d  %s\n", i+1, line)
	}
	return 0
}

func runExport(c *call) int {
	for _, a := range c.args {
		name, value, ok := strings.Cut(a, "=")
		if !validName(name) {
			return c.fail("'%s': not a valid name", name)
		}
		if ok {
			c.vars[name] = value
		}
		c.exported[name] = true
	}
	return 0
}

func validName(s string) bool {
	for i, r := range s {
		letter := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !letter && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return s != ""
}

func runUnset(c *call) int {
	for _, name := range c.args {
		delete(c.vars, name)
		delete(c.exported, name)
	}
	return 0
}

func runSource(c *call) int {
	if len(c.args) != 1 {
		return c.fail("expected one file name")
	}
	status, err := c.Source(c.Context, c.args[0])
	if err != nil {
		return c.fail("%s: %s", c.args[0], reason.Of(err))
	}
	return status
}

func runWhich(c *call) int {
	status := 0
	for _, name := range c.args {
		if _, ok := builtins[name]; ok {
			c.printf("%s: built into the shell\n", name)
			continue
		}
		path, err := c.find(name)
		switch {
		case err != nil:
			status = c.fail("%s: %v", name, err)
		case path == c.Self:
			c.printf("%s: included with vzn\n", name)
		default:
			c.printf("%s\n", path)
		}
	}
	return status
}
