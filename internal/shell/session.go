// Package shell runs vzn command lines: it expands words, sets up pipes and
// redirection, and starts programs.
package shell

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/sarbojitrana/vzn/internal/syntax"
)

// Session is one running shell. Run one line at a time.
type Session struct {
	// Real files, not just any io.Writer: programs running at the same time can
	// then share them safely, and get them directly instead of through a copy.
	In, Out, Err *os.File
	// Self is the vzn program, which also contains the tools used when the system
	// has no program of that name.
	Self string
	// Exited is set by `exit`.
	Exited bool

	cwd      string
	vars     map[string]string
	exported map[string]bool
	status   int
	history  []string
	sourcing int          // depth of nested `source`
	stop     *atomic.Bool // Ctrl-C ended a program, so skip the rest of the line
}

// New returns a session that starts in cwd with the given "NAME=value" environment.
func New(cwd string, environ []string) *Session {
	s := &Session{cwd: cwd, vars: map[string]string{}, exported: map[string]bool{}, stop: new(atomic.Bool)}
	for _, kv := range environ {
		if name, value, ok := strings.Cut(kv, "="); ok && name != "" {
			s.vars[name], s.exported[name] = value, true
		}
	}
	s.vars["PWD"], s.exported["PWD"] = cwd, true
	return s
}

// Prompt is the text to show before reading the next line.
func (s *Session) Prompt() string {
	dir := s.cwd
	if home := s.vars["HOME"]; home != "" && home != "/" {
		if rest, ok := strings.CutPrefix(dir, home); ok && (rest == "" || rest[0] == '/') {
			dir = "~" + rest
		}
	}
	host, _ := os.Hostname()
	host, _, _ = strings.Cut(host, ".")
	return s.vars["USER"] + "@" + host + ":" + dir + "$ "
}

// Remember adds a line to the history.
func (s *Session) Remember(line string) {
	if strings.TrimSpace(line) != "" {
		s.history = append(s.history, line)
	}
}

// Exec runs one line and returns its exit status. Cancelling ctx, as Ctrl-C does,
// stops it after the command that is running.
func (s *Session) Exec(ctx context.Context, line string) int {
	items, err := syntax.Parse(line)
	if err != nil {
		fmt.Fprintf(s.Err, "vzn: %v\n", err)
		s.status = 2
		return s.status
	}
	if s.sourcing == 0 {
		s.stop.Store(false)
	}
	for _, it := range items {
		if it.Op == "&&" && s.status != 0 || it.Op == "||" && s.status == 0 {
			continue
		}
		s.status = s.runPipeline(ctx, it.Pipeline)
		if ctx.Err() != nil || s.stop.Load() {
			s.status = 130
			break
		}
		if s.Exited {
			break
		}
	}
	return s.status
}

const maxSourcing = 100

// Source runs a file line by line in this session.
func (s *Session) Source(ctx context.Context, path string) (int, error) {
	if s.sourcing >= maxSourcing {
		return 1, errors.New("files include each other too deeply")
	}
	data, err := os.ReadFile(s.abs(path))
	if err != nil {
		return 1, err
	}
	s.sourcing++
	defer func() { s.sourcing-- }()
	status := 0
	for line := range bytes.Lines(data) {
		status = s.Exec(ctx, string(line))
		if s.Exited || ctx.Err() != nil || s.stop.Load() {
			break
		}
	}
	return status, nil
}

// fork copies what a command can change, so that `cd` inside a pipeline doesn't
// move the shell.
func (s *Session) fork() *Session {
	c := *s
	c.vars = maps.Clone(s.vars)
	c.exported = maps.Clone(s.exported)
	return &c
}

// abs makes p absolute but leaves ".." for the kernel, which resolves it
// correctly when symlinks are involved.
func (s *Session) abs(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return s.cwd + "/" + p
}

func (s *Session) environ() []string {
	var out []string
	for name := range s.exported {
		if value, ok := s.vars[name]; ok {
			out = append(out, name+"="+value)
		}
	}
	return out
}
