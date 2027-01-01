package shell

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/sarbojitrana/vzn/internal/reason"
	"github.com/sarbojitrana/vzn/internal/syntax"
	"github.com/sarbojitrana/vzn/internal/tools"
)

// runPipeline runs the stages at the same time, joined by pipes, and returns the
// status of the last one.
func (s *Session) runPipeline(ctx context.Context, pl syntax.Pipeline) int {
	if len(pl) == 1 {
		return s.runCommand(ctx, pl[0])
	}
	var wg sync.WaitGroup
	var status int
	in := s.In
	for i, cmd := range pl {
		stage := s.fork()
		stage.In = in
		var pr, pw *os.File
		if i < len(pl)-1 {
			var err error
			if pr, pw, err = os.Pipe(); err != nil {
				fmt.Fprintf(s.Err, "vzn: %s\n", reason.Of(err))
				if i > 0 {
					in.Close() // so that the stages already running come to an end
				}
				wg.Wait()
				return 1
			}
			stage.Out, in = pw, pr
		}
		wg.Go(func() {
			st := stage.runCommand(ctx, cmd)
			if i == len(pl)-1 {
				status = st
			}
			// Closing both ends lets the neighbours finish: the next stage sees the
			// end of its input, and the previous one fails its next write. That is
			// how `yes | head` ends.
			if pw != nil {
				pw.Close()
			}
			if i > 0 {
				stage.In.Close()
			}
		})
	}
	wg.Wait()
	return status
}

func (s *Session) runCommand(ctx context.Context, cmd syntax.Command) int {
	fail := func(err error) int {
		fmt.Fprintf(s.Err, "vzn: %v\n", err)
		return 1
	}
	args, err := s.expandArgs(cmd.Args)
	if err != nil {
		return fail(err)
	}

	// Redirection and `A=1 cmd` last for this command only, so they go in a copy.
	// Built-ins still act on s itself: `cd /tmp > log` must move the shell.
	std := streams{s.In, s.Out, s.Err}
	for _, r := range cmd.Redirects {
		f, err := s.redirect(&std, r)
		if f != nil {
			defer f.Close()
		}
		if err != nil {
			return fail(err)
		}
	}
	env := s
	if len(args) > 0 && len(cmd.Assigns) > 0 {
		env = s.fork()
	}
	for _, a := range cmd.Assigns {
		env.vars[a.Name] = s.expandText(a.Value)
		if env != s {
			env.exported[a.Name] = true
		}
	}
	if len(args) == 0 {
		return 0
	}

	name := args[0]
	if name == "builtin" {
		if args = args[1:]; len(args) == 0 {
			return fail(errors.New("usage: builtin command [argument...]"))
		}
		name = args[0]
		if _, ok := builtins[name]; !ok {
			if _, ok := tools.Lookup(name); !ok {
				return fail(fmt.Errorf("%s: not built into vzn", name))
			}
			return env.start(std, s.Self, args)
		}
	}
	if b, ok := builtins[name]; ok {
		// Set on the session too, for `source file > log`.
		old := streams{s.In, s.Out, s.Err}
		s.In, s.Out, s.Err = std.in, std.out, std.err
		defer func() { s.In, s.Out, s.Err = old.in, old.out, old.err }()
		out := bufio.NewWriter(std.out)
		defer out.Flush()
		return b.run(&call{Context: ctx, Session: s, args: args[1:], out: out, err: std.err, name: name})
	}
	path, err := env.find(name)
	if err != nil {
		fmt.Fprintf(std.err, "vzn: %s: %v\n", name, err)
		if errors.Is(err, errNotFound) {
			return 127
		}
		return 126
	}
	return env.start(std, path, args)
}

type streams struct{ in, out, err *os.File }

// redirect points one stream at a file, which the caller closes.
func (s *Session) redirect(std *streams, r syntax.Redirect) (*os.File, error) {
	if r.Op == "2>&1" {
		std.err = std.out
		return nil, nil
	}
	target, err := s.expandArgs([]syntax.Word{r.Target})
	if err != nil {
		return nil, err
	}
	if len(target) != 1 {
		return nil, errors.New("redirection needs exactly one file name")
	}
	flag := os.O_RDONLY
	switch r.Op {
	case ">", "2>":
		flag = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	case ">>", "2>>":
		flag = os.O_WRONLY | os.O_CREATE | os.O_APPEND
	}
	f, err := os.OpenFile(s.abs(target[0]), flag, 0o666)
	if err != nil {
		return nil, fmt.Errorf("%s: %s", target[0], reason.Of(err))
	}
	switch {
	case r.Op == "<":
		std.in = f
	case r.Op[0] == '2':
		std.err = f
	default:
		std.out = f
	}
	return f, nil
}

var errNotFound = errors.New("command not found")

// find returns the program to run for a name. vzn's own tools come last, so that
// where the real ones are installed, people get those.
func (s *Session) find(name string) (string, error) {
	if strings.Contains(name, "/") {
		return s.abs(name), executable(s.abs(name))
	}
	if name == "" {
		return "", errNotFound
	}
	for _, dir := range filepath.SplitList(s.vars["PATH"]) {
		// Only absolute entries: "." in PATH runs whatever is in the current folder.
		if path := filepath.Join(dir, name); filepath.IsAbs(path) && executable(path) == nil {
			return path, nil
		}
	}
	if _, ok := tools.Lookup(name); ok {
		return s.Self, nil
	}
	return "", errNotFound
}

func executable(path string) error {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return errors.New(reason.Of(err))
	case info.IsDir():
		return errors.New("Is a directory")
	case info.Mode()&0o111 == 0:
		return errors.New("Permission denied")
	}
	return nil
}

// start runs a program and waits for it. It isn't tied to a context: Ctrl-C goes
// from the terminal to the program directly, and the program decides what to do.
func (s *Session) start(std streams, path string, args []string) int {
	cmd := exec.Cmd{
		Path: path, Args: args, Dir: s.cwd, Env: s.environ(),
		Stdin: std.in, Stdout: std.out, Stderr: std.err,
	}
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			if ws.Signal() == syscall.SIGINT {
				s.stop.Store(true)
			}
			return 128 + int(ws.Signal())
		}
		return exit.ExitCode()
	}
	if err != nil {
		fmt.Fprintf(std.err, "vzn: %s: %s\n", args[0], reason.Of(err))
		return 126
	}
	return 0
}
