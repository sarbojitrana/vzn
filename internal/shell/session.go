// Package shell runs vzn command lines against an in-memory file tree.
//
// Every command is a Go function in this package, except for the Apps its host
// supplies. Nothing here starts a process or touches the host's files or network, and imports_test.go fails the build's
// tests if that changes.
package shell

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/sarbojitrana/vzn/internal/syntax"
	"github.com/sarbojitrana/vzn/internal/vfs"
)

const Home = "/home/guest"

// Visitors are anonymous and share one process, so a single line must not be
// able to use up its memory or CPU.
const (
	maxLine     = 4096
	maxStages   = 16
	maxArgs     = 4096
	maxExpanded = 256 << 10 // bytes of arguments in one command
	maxVars     = 64
	maxVarSize  = 4 << 10
	maxInput    = 4 << 20 // bytes a command may hold in memory
	maxOutput   = 1 << 20 // bytes one line may send to the visitor
	maxHistory  = 500
	maxTime     = 3 * time.Second
)

// Session is one visitor's shell. It is not safe for concurrent use: run one
// line at a time.
type Session struct {
	FS *vfs.FS
	// Terminal turns on colour and columns when output goes to the visitor
	// rather than into a pipe or file.
	Terminal bool
	// Apps are the extra tools on offer, by name. It may be shared by sessions.
	Apps map[string]App
	// Exited is set by `exit`.
	Exited bool

	cwd     string
	env     map[string]string
	status  int
	history []string
}

func NewSession(base *vfs.Tree) *Session {
	return &Session{
		FS:  vfs.New(base),
		cwd: Home,
		env: map[string]string{
			"HOME": Home, "PWD": Home, "USER": "guest", "SHELL": "/bin/vzn",
		},
	}
}

// Prompt is the text to show before reading the next line.
func (s *Session) Prompt() string {
	dir := s.cwd
	if rest, ok := strings.CutPrefix(dir, Home); ok && (rest == "" || rest[0] == '/') {
		dir = "~" + rest
	}
	return "guest@vzn:" + dir + "$ "
}

// Exec runs one line and returns its exit status.
func (s *Session) Exec(ctx context.Context, line string, out, errOut io.Writer) int {
	if len(line) > maxLine {
		fmt.Fprintf(errOut, "vzn: line too long (limit %d characters)\n", maxLine)
		s.status = 2
		return s.status
	}
	if strings.TrimSpace(line) != "" {
		s.history = append(s.history, line)
		if len(s.history) > maxHistory {
			s.history = s.history[1:]
		}
	}
	items, err := syntax.Parse(line)
	if err != nil {
		fmt.Fprintf(errOut, "vzn: %v\n", err)
		s.status = 2
		return s.status
	}

	ctx, cancel := context.WithTimeout(ctx, maxTime)
	defer cancel()
	budget := &budget{left: maxOutput, exceeded: cancel}
	for _, it := range items {
		if it.Op == "&&" && s.status != 0 || it.Op == "||" && s.status == 0 {
			continue
		}
		s.status = s.runPipeline(ctx, it.Pipeline, &limited{out, budget}, &limited{errOut, budget})
		if s.Exited || ctx.Err() != nil {
			break
		}
	}
	switch {
	case budget.left < 0:
		fmt.Fprintln(errOut, "\nvzn: stopped: too much output")
		s.status = 1
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		fmt.Fprintln(errOut, "\nvzn: stopped: took too long")
		s.status = 124
	case ctx.Err() != nil: // the caller cancelled, i.e. Ctrl-C
		s.status = 130
	}
	return s.status
}

// budget is shared by everything a line writes to the visitor. Pipeline stages
// share stderr, so it also serialises their writes.
type budget struct {
	mu       sync.Mutex
	left     int
	exceeded func()
}

type limited struct {
	w io.Writer
	b *budget
}

var errOutputLimit = errors.New("output limit reached")

func (l *limited) Write(p []byte) (int, error) {
	l.b.mu.Lock()
	defer l.b.mu.Unlock()
	if l.b.left < 0 {
		return 0, errOutputLimit
	}
	if len(p) > l.b.left {
		n, _ := l.w.Write(p[:l.b.left])
		l.b.left = -1
		l.b.exceeded()
		return n, errOutputLimit
	}
	l.b.left -= len(p)
	return l.w.Write(p)
}

// fork copies the state a command can change, so that `cd` in a pipeline
// doesn't move the visitor. The files are still shared.
func (s *Session) fork() *Session {
	c := *s
	c.env = maps.Clone(s.env)
	return &c
}

func (s *Session) setVar(name, value string) error {
	if _, ok := s.env[name]; !ok && len(s.env) >= maxVars {
		return errors.New("too many variables")
	}
	if len(value) > maxVarSize {
		return fmt.Errorf("%s: value too long", name)
	}
	s.env[name] = value
	return nil
}
