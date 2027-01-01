// Package tools holds vzn's own versions of common commands. The shell runs them
// as separate processes, by starting vzn again under the tool's name, so pipes,
// Ctrl-C and crashes behave as they do for any other program.
package tools

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/term"

	"github.com/sarbojitrana/vzn/internal/display"
	"github.com/sarbojitrana/vzn/internal/reason"
)

type Tool struct {
	Usage   string // arguments only
	Summary string
	run     func(*call) int
}

var table map[string]Tool

func init() { // not a plain initialiser, because usage() reads the table
	table = map[string]Tool{
		"cat":    {"[-n] [file...]", "print files", runCat},
		"clear":  {"", "clear the screen", runClear},
		"cp":     {"file... target", "copy files", runCp},
		"cut":    {"-d delimiter -f list [file...]", "pick fields from each line", runCut},
		"date":   {"", "show the time", runDate},
		"env":    {"", "show variables", runEnv},
		"find":   {"[path...] [-name pattern] [-iname pattern] [-type f|d|l]", "find files by name", runFind},
		"grep":   {"[-cFHilnrvw] pattern [file...]", "find lines that match a pattern", runGrep},
		"head":   {"[-n count] [file...]", "print the first lines", runHead},
		"ls":     {"[-a] [-l] [-1] [path...]", "list files", runLs},
		"mkdir":  {"[-p] dir...", "create directories", runMkdir},
		"mv":     {"file... target", "move files", runMv},
		"rm":     {"[-r] [-f] path...", "delete files", runRm},
		"seq":    {"[first] last", "print a range of numbers", runSeq},
		"sort":   {"[-f] [-n] [-r] [-u] [file...]", "sort lines", runSort},
		"tail":   {"[-n count] [file...]", "print the last lines", runTail},
		"tee":    {"[-a] [file...]", "copy input to files and output", runTee},
		"touch":  {"file...", "create files, or update their time", runTouch},
		"tr":     {"[-d] set1 [set2]", "replace or delete characters", runTr},
		"tree":   {"[-a] [path]", "show files as a tree", runTree},
		"uniq":   {"[-c] [-d] [file]", "drop repeated lines", runUniq},
		"wc":     {"[-l] [-w] [-c] [file...]", "count lines, words and bytes", runWc},
		"whoami": {"", "show your user name", runWhoami},
	}
}

func Lookup(name string) (Tool, bool) { t, ok := table[name]; return t, ok }

func Names() []string { return slices.Sorted(maps.Keys(table)) }

// Main runs a tool on this process's own input and output.
func Main(name string, args []string) int {
	c := &call{name: name, args: args, in: os.Stdin, out: bufio.NewWriter(os.Stdout), err: os.Stderr}
	if fd := int(os.Stdout.Fd()); term.IsTerminal(fd) {
		c.terminal, c.width = true, 80
		if w, _, err := term.GetSize(fd); err == nil && w > 0 {
			c.width = w
		}
	}
	return c.finish(table[name].run(c))
}

type call struct {
	name     string
	args     []string
	in       io.Reader
	out      *bufio.Writer
	err      io.Writer
	terminal bool // out is a screen
	width    int
}

// finish writes what is still buffered. A full disk shows up here.
func (c *call) finish(status int) int {
	if err := c.out.Flush(); err != nil {
		return c.fail("write error: %s", reason.Of(err))
	}
	return status
}

func (c *call) printf(format string, a ...any) { fmt.Fprintf(c.out, format, a...) }

// fail reports a problem and returns status 1.
func (c *call) fail(format string, a ...any) int {
	fmt.Fprintf(c.err, c.name+": "+format+"\n", a...)
	return 1
}

func (c *call) usage(err error) int {
	fmt.Fprintf(c.err, "%s: %v\nusage: %s %s\n", c.name, err, c.name, table[c.name].Usage)
	return 2
}

// Only the basic colours, which every terminal theme defines for itself.
const (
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

// shown makes a file name safe to print. One can contain codes that take over the
// terminal; into a pipe it must stay exact.
func (c *call) shown(name string) string {
	if !c.terminal {
		return name
	}
	return display.Clean(name)
}

// flags holds parsed options: the value is "" for those that take none.
type flags map[byte]string

func (f flags) has(b byte) bool { _, ok := f[b]; return ok }

// parse splits args into options and operands. plain lists the options without a
// value and valued the ones with. Options may follow operands, as in GNU tools.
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

// operands is parse for commands that need at least min operands.
func (c *call) operands(plain string, min int, missing string) (flags, []string, error) {
	f, rest, err := c.parse(plain, "")
	if err == nil && len(rest) < min {
		err = errors.New(missing)
	}
	return f, rest, err
}

// eachInput calls fn with each named file, or with standard input for "-" or if
// there are none. It reports files it can't read, carries on, and returns the status.
func (c *call) eachInput(names []string, fn func(name string, r io.Reader) error) int {
	if len(names) == 0 {
		names = []string{"-"}
	}
	status := 0
	for _, name := range names {
		if err := c.input(name, fn); err != nil {
			status = c.fail("%s: %s", name, reason.Of(err))
		}
	}
	return status
}

func (c *call) input(name string, fn func(string, io.Reader) error) error {
	if name == "-" {
		return fn(name, c.in)
	}
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	return fn(name, f)
}

// maxHeld is how much input a tool may hold at once. Under a memory limit, such as
// one set with ulimit -d, Go can only crash when it runs out, so stop well before.
var maxHeld = func() uint64 {
	var limit syscall.Rlimit
	err := syscall.Getrlimit(syscall.RLIMIT_DATA, &limit)
	if err != nil || limit.Cur > math.MaxInt64 { // no limit
		return math.MaxUint64
	}
	debug.SetMemoryLimit(int64(limit.Cur / 2)) // clean up sooner
	// Measured: Go takes 41 MB of the limit before reading anything. Input needs up
	// to 4 times its size, for copies and what hasn't been cleaned up yet.
	const fixed, least = 48 << 20, 4 << 20
	return (max(limit.Cur, fixed+least) - fixed) / 6
}()

var errMemory = errors.New("not enough memory for this input")

// readLine returns the next line with its newline, if it has one.
func readLine(br *bufio.Reader) (string, error) {
	var line []byte
	for {
		part, err := br.ReadSlice('\n')
		line = append(line, part...)
		if uint64(len(line)) > maxHeld {
			return "", errMemory
		}
		if err != bufio.ErrBufferFull {
			return string(line), err
		}
	}
}

// eachLine calls fn with every line, without its newline, until fn returns false.
func eachLine(r io.Reader, fn func(string) bool) error {
	br := bufio.NewReader(r)
	for {
		line, err := readLine(br)
		if line != "" && !fn(strings.TrimSuffix(line, "\n")) {
			return nil
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// allLines gathers the lines of every input, for commands that need them all.
func (c *call) allLines(names []string) ([]string, int) {
	var out []string
	held, full := uint64(0), false
	status := c.eachInput(names, func(_ string, r io.Reader) error {
		err := eachLine(r, func(line string) bool {
			held += uint64(len(line)) + 32 // each line also takes some room of its own
			out = append(out, line)
			return held <= maxHeld
		})
		if held > maxHeld {
			err = errMemory
		}
		full = full || err == errMemory
		return err
	})
	if full {
		return nil, status // part of the answer would look like all of it
	}
	return out, status
}
