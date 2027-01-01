package shell

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/sarbojitrana/vzn/internal/syntax"
	"github.com/sarbojitrana/vzn/internal/vfs"
)

// runPipeline runs the stages concurrently, joined by pipes, and returns the
// status of the last one.
func (s *Session) runPipeline(ctx context.Context, pl syntax.Pipeline, out, errOut io.Writer) int {
	if len(pl) == 1 {
		return s.runCommand(ctx, pl[0], strings.NewReader(""), out, errOut, s.Terminal)
	}
	if len(pl) > maxStages {
		fmt.Fprintf(errOut, "vzn: too many commands in one pipeline (limit %d)\n", maxStages)
		return 2
	}

	var wg sync.WaitGroup
	var status int
	var in io.Reader = strings.NewReader("")
	for i, cmd := range pl {
		last := i == len(pl)-1
		stageIn, stageOut := in, out
		var pr *io.PipeReader
		var pw *io.PipeWriter
		if !last {
			pr, pw = io.Pipe()
			stageOut, in = pw, pr
			// A stage blocked on a pipe can't notice that the line was stopped.
			stop := context.AfterFunc(ctx, func() {
				pr.CloseWithError(ctx.Err())
				pw.CloseWithError(ctx.Err())
			})
			defer stop()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := s.fork().runCommand(ctx, cmd, stageIn, stageOut, errOut, last && s.Terminal)
			if last {
				status = st
			}
			// Closing both ends lets the neighbours finish: the next stage sees
			// the end of its input, and the previous one fails its next write.
			// That is how `seq 1000000 | head` stops early.
			if pw != nil {
				pw.Close()
			}
			if r, ok := stageIn.(*io.PipeReader); ok {
				r.Close()
			}
		}()
	}
	wg.Wait()
	return status
}

func (s *Session) runCommand(ctx context.Context, cmd syntax.Command, in io.Reader, out, errOut io.Writer, terminal bool) (status int) {
	// Every visitor shares this process, so a bug in one command must not end
	// everyone's session.
	defer func() {
		if r := recover(); r != nil {
			slog.Error("command panicked", "panic", r, "stack", string(debug.Stack()))
			fmt.Fprintln(errOut, "vzn: internal error")
			status = 1
		}
	}()
	fail := func(err error) int {
		fmt.Fprintf(errOut, "vzn: %v\n", err)
		return 1
	}

	args, err := s.expandArgs(cmd.Args)
	if err != nil {
		return fail(err)
	}
	for _, r := range cmd.Redirects {
		if r.Op == "2>&1" {
			errOut = out
			continue
		}
		target, err := s.expandArgs([]syntax.Word{r.Target})
		if err != nil {
			return fail(err)
		}
		if len(target) != 1 {
			return fail(fmt.Errorf("redirect needs exactly one file name"))
		}
		p := s.abs(target[0])
		if r.Op == "<" {
			data, err := s.FS.ReadFile(p)
			if err != nil {
				return fail(fmt.Errorf("%s: %w", target[0], err))
			}
			in = strings.NewReader(string(data))
			continue
		}
		w, err := s.FS.Create(p, strings.HasSuffix(r.Op, ">>"))
		if err != nil {
			return fail(fmt.Errorf("%s: %w", target[0], err))
		}
		if r.Op[0] == '2' {
			errOut = w
		} else {
			out, terminal = w, false
		}
	}

	target := s
	if len(args) > 0 && len(cmd.Assigns) > 0 {
		target = s.fork() // in `A=1 cmd`, A is only set for cmd
	}
	for _, a := range cmd.Assigns {
		value, err := s.expandText(a.Value)
		if err == nil {
			err = target.setVar(a.Name, value)
		}
		if err != nil {
			return fail(err)
		}
	}
	if len(args) == 0 {
		return 0
	}

	c, ok := target.lookup(args[0])
	if !ok {
		fmt.Fprintf(errOut, "vzn: %s: command not found (try 'help')\n", args[0])
		return 127
	}
	buf := bufio.NewWriter(out)
	status = c.run(&call{
		Context: ctx, Session: target, name: args[0], args: args[1:],
		in: in, out: buf, err: errOut, terminal: terminal,
	})
	if err := buf.Flush(); err == vfs.ErrNoSpace {
		fmt.Fprintf(errOut, "%s: write error: %v\n", args[0], err)
		return 1
	}
	return status
}
