package shell

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

type group struct {
	title    string
	commands map[string]command
}

// allGroups is every command, in the order `help` shows them.
func allGroups() []group {
	return []group{
		{"Look around", map[string]command{
			"ls":   {"[-a] [-l] [-1] [path...]", "list files", runLs},
			"cd":   {"[dir | -]", "change directory", runCd},
			"pwd":  {"", "show the current directory", runPwd},
			"tree": {"[-a] [path]", "show files as a tree", runTree},
			"find": {"[path...] [-name pattern] [-iname pattern] [-type f|d]", "find files by name", runFind},
		}},
		{"Read", map[string]command{
			"cat":  {"[-n] [file...]", "print files", runCat},
			"head": {"[-n count] [file...]", "print the first lines", runHead},
			"tail": {"[-n count] [file...]", "print the last lines", runTail},
			"grep": {"[-cFilnrvw] pattern [file...]", "find lines that match a pattern", runGrep},
			"wc":   {"[-l] [-w] [-c] [file...]", "count lines, words and bytes", runWc},
		}},
		{"Transform", map[string]command{
			"sort": {"[-f] [-n] [-r] [-u] [file...]", "sort lines", runSort},
			"uniq": {"[-c] [-d] [file]", "drop repeated lines", runUniq},
			"cut":  {"-d delimiter -f list [file...]", "pick fields from each line", runCut},
			"tr":   {"[-d] set1 [set2]", "replace or delete characters", runTr},
			"tee":  {"[-a] [file...]", "copy input to files and output", runTee},
			"seq":  {"[first] last", "print a range of numbers", runSeq},
			"echo": {"[-n] [text...]", "print text", runEcho},
		}},
		{"Write (only in /tmp)", map[string]command{
			"touch": {"file...", "create empty files", runTouch},
			"mkdir": {"[-p] dir...", "create directories", runMkdir},
			"cp":    {"file... target", "copy files", runCp},
			"mv":    {"file... target", "move files", runMv},
			"rm":    {"[-r] [-f] path...", "delete files", runRm},
		}},
		{"Shell", map[string]command{
			"help":    {"[command]", "list commands, or explain one", runHelp},
			"history": {"", "show earlier commands", runHistory},
			"env":     {"", "show variables", runEnv},
			"export":  {"name=value...", "set variables", runExport},
			"unset":   {"name...", "remove variables", runUnset},
			"which":   {"command...", "check whether a command exists", runWhich},
			"whoami":  {"", "show your user name", runWhoami},
			"date":    {"", "show the time (UTC)", runDate},
			"clear":   {"", "clear the screen", runClear},
			"true":    {"", "succeed", func(*call) int { return 0 }},
			"false":   {"", "fail", func(*call) int { return 1 }},
			"exit":    {"", "leave", runExit},
		}},
	}
}

func runHelp(c *call) int {
	if len(c.args) > 0 {
		cmd, ok := c.lookup(c.args[0])
		if !ok {
			return c.fail("no command named '%s'", c.args[0])
		}
		c.printf("%s - %s\n\nusage: %s\n", c.args[0], cmd.summary, strings.TrimSpace(c.args[0]+" "+cmd.usage))
		return 0
	}
	if len(c.Apps) > 0 {
		c.printf("%s\n", c.colour(bold, "Start here"))
		for _, name := range slices.Sorted(maps.Keys(c.Apps)) {
			c.printf("  %-14s%s\n", name, c.Apps[name].Summary)
		}
		c.printf("\n")
	}
	for _, g := range allGroups() {
		c.printf("%s\n", c.colour(bold, g.title))
		for _, name := range slices.Sorted(maps.Keys(g.commands)) {
			c.printf("  %-14s%s\n", name, g.commands[name].summary)
		}
		c.printf("\n")
	}
	c.printf("Combine them with |  >  >>  <  &&  ||  ;\n")
	return 0
}

func runCd(c *call) int {
	dir := c.env["HOME"]
	switch {
	case len(c.args) > 1:
		return c.fail("too many arguments")
	case len(c.args) == 1 && c.args[0] == "-":
		if dir = c.env["OLDPWD"]; dir == "" {
			return c.fail("no previous directory")
		}
		c.printf("%s\n", dir)
	case len(c.args) == 1:
		dir = c.args[0]
	}
	p := c.abs(dir)
	info, err := c.FS.Stat(p)
	if err != nil {
		return c.fail("%s: %v", dir, err)
	}
	if !info.Dir {
		return c.fail("%s: Not a directory", dir)
	}
	// Written directly: these two are always within the limits setVar enforces.
	c.env["OLDPWD"], c.env["PWD"] = c.cwd, p
	c.cwd = p
	return 0
}

func runPwd(c *call) int    { c.printf("%s\n", c.cwd); return 0 }
func runWhoami(c *call) int { c.printf("guest\n"); return 0 }
func runClear(c *call) int  { c.printf("\x1b[H\x1b[2J\x1b[3J"); return 0 }
func runExit(c *call) int   { c.Exited = true; return 0 }

func runDate(c *call) int {
	c.printf("%s\n", time.Now().UTC().Format("Mon Jan _2 15:04:05 UTC 2006"))
	return 0
}

func runEcho(c *call) int {
	args, end := c.args, "\n"
	if len(args) > 0 && args[0] == "-n" {
		args, end = args[1:], ""
	}
	c.printf("%s%s", strings.Join(args, " "), end)
	return 0
}

func runHistory(c *call) int {
	for i, line := range c.history {
		c.printf("%5d  %s\n", i+1, line)
	}
	return 0
}

func runEnv(c *call) int {
	for _, name := range slices.Sorted(maps.Keys(c.env)) {
		c.printf("%s=%s\n", name, c.env[name])
	}
	return 0
}

func runExport(c *call) int {
	for _, a := range c.args {
		name, value, ok := strings.Cut(a, "=")
		if !validName(name) {
			return c.fail("'%s': not a valid name", name)
		}
		if !ok {
			continue // every variable is already visible to every command
		}
		if err := c.setVar(name, value); err != nil {
			return c.fail("%v", err)
		}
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
		delete(c.env, name)
	}
	return 0
}

func runWhich(c *call) int {
	status := 0
	for _, name := range c.args {
		if _, ok := c.lookup(name); ok {
			c.printf("%s: vzn built-in\n", name)
		} else {
			status = c.fail("%s: not found", name)
		}
	}
	return status
}

func runSeq(c *call) int {
	if len(c.args) < 1 || len(c.args) > 2 {
		return c.usage(fmt.Errorf("expected one or two numbers"))
	}
	first, last := 1, 0
	var err error
	if len(c.args) == 2 {
		if first, err = strconv.Atoi(c.args[0]); err != nil {
			return c.fail("'%s': not a whole number", c.args[0])
		}
	}
	if last, err = strconv.Atoi(c.args[len(c.args)-1]); err != nil {
		return c.fail("'%s': not a whole number", c.args[len(c.args)-1])
	}
	for i := first; i <= last && c.Err() == nil; i++ {
		if _, err := fmt.Fprintln(c.out, i); err != nil {
			return 1 // the reader has gone, as in `seq 1000000 | head`
		}
		if i == last {
			break // i++ would overflow if last is the largest int
		}
	}
	return 0
}
