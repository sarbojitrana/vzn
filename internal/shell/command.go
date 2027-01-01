package shell

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/sarbojitrana/vzn/internal/vfs"
)

var resolve = vfs.Resolve

type command struct {
	usage   string // arguments only; the name comes from the table
	summary string
	run     func(*call) int
}

// commands is filled in by init because `help` reads it, and Go rejects a
// variable whose initial value depends on itself.
var commands map[string]command

func init() {
	commands = map[string]command{}
	for _, g := range allGroups() {
		for name, c := range g.commands {
			commands[name] = c
		}
	}
}

// call is one run of a command.
type call struct {
	context.Context
	*Session
	name     string
	args     []string
	in       io.Reader
	out      *bufio.Writer
	err      io.Writer
	terminal bool // out is the visitor's screen
}

func (c *call) printf(format string, a ...any) { fmt.Fprintf(c.out, format, a...) }

// fail reports err and returns status 1.
func (c *call) fail(format string, a ...any) int {
	fmt.Fprintf(c.err, c.name+": "+format+"\n", a...)
	return 1
}

func (c *call) usage(err error) int {
	fmt.Fprintf(c.err, "%s: %v\nusage: %s %s\n", c.name, err, c.name, commands[c.name].usage)
	return 2
}

const (
	bold  = "\x1b[1m"
	red   = "\x1b[1;31m"
	blue  = "\x1b[1;34m"
	reset = "\x1b[0m"
)

func (c *call) colour(code, text string) string {
	if !c.terminal {
		return text
	}
	return code + text + reset
}

// flags holds parsed options: value is "" for those that take none.
type flags map[byte]string

func (f flags) has(b byte) bool { _, ok := f[b]; return ok }

// parse splits args into options and operands. plain lists the options without
// a value and valued the ones with. Options may follow operands, as in GNU tools.
func (c *call) parse(plain, valued string) (flags, []string, error) {
	f := flags{}
	var rest []string
	for i := 0; i < len(c.args); i++ {
		a := c.args[i]
		if a == "--" {
			return f, append(rest, c.args[i+1:]...), nil
		}
		if len(a) < 2 || a[0] != '-' {
			rest = append(rest, a)
			continue
		}
		for j := 1; j < len(a); j++ {
			if strings.IndexByte(plain, a[j]) >= 0 {
				f[a[j]] = ""
				continue
			}
			if strings.IndexByte(valued, a[j]) < 0 {
				return nil, nil, fmt.Errorf("unknown option '%s'", a)
			}
			value := a[j+1:]
			if value == "" {
				if i++; i == len(c.args) {
					return nil, nil, fmt.Errorf("option '-%c' needs a value", a[j])
				}
				value = c.args[i]
			}
			f[a[j]] = value
			break
		}
	}
	return f, rest, nil
}

var errInputLimit = errors.New("input too large")

// read returns everything in a file, or standard input for "-".
func (c *call) read(name string) ([]byte, error) {
	if name != "-" {
		return c.FS.ReadFile(c.abs(name))
	}
	data, err := io.ReadAll(io.LimitReader(c.in, maxInput+1))
	if err == nil && len(data) > maxInput {
		err = errInputLimit
	}
	return data, err
}

// eachInput calls fn with each named file, or with standard input if there are
// none. It reports files it can't read, carries on, and returns the status.
func (c *call) eachInput(names []string, fn func(name string, data []byte)) int {
	if len(names) == 0 {
		names = []string{"-"}
	}
	status := 0
	for _, name := range names {
		if c.Err() != nil {
			return 1
		}
		data, err := c.read(name)
		if err != nil {
			status = c.fail("%s: %v", name, err)
			continue
		}
		fn(name, data)
	}
	return status
}

// allLines gathers the lines of every input, for commands that need them all.
func (c *call) allLines(names []string) ([]string, int) {
	var out []string
	size := 0
	status := c.eachInput(names, func(name string, data []byte) {
		if size += len(data); size <= maxInput {
			out = append(out, lines(data)...)
		}
	})
	if size > maxInput {
		return nil, c.fail("%v", errInputLimit)
	}
	return out, status
}

// lines splits text, without an empty last line for the final newline.
func lines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}
