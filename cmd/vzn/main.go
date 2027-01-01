// Command vzn is a small Unix shell.
//
//	vzn               use it interactively
//	vzn -c 'line'     run one line
//	vzn file          run the lines of a file
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"golang.org/x/term"

	"github.com/sarbojitrana/vzn/internal/reason"
	"github.com/sarbojitrana/vzn/internal/shell"
	"github.com/sarbojitrana/vzn/internal/tools"
)

func main() {
	// The shell starts vzn again under a tool's name to run that tool.
	name := filepath.Base(os.Args[0])
	if _, ok := tools.Lookup(name); ok {
		os.Exit(tools.Main(name, os.Args[1:]))
	}
	status, err := run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "vzn: %v\n", err)
		status = max(status, 1)
	}
	os.Exit(status)
}

func run() (int, error) {
	line := flag.String("c", "", "run one line and exit")
	flag.Parse()

	cwd, err := os.Getwd()
	if err != nil {
		return 1, err
	}
	self, err := os.Executable()
	if err != nil {
		return 1, err
	}
	s := shell.New(cwd, os.Environ())
	s.In, s.Out, s.Err, s.Self = os.Stdin, os.Stdout, os.Stderr, self

	ctx := context.Background()
	switch {
	case *line != "":
		return s.Exec(ctx, *line), nil
	case flag.NArg() > 0:
		status, err := s.Source(ctx, flag.Arg(0))
		if err != nil {
			err = fmt.Errorf("%s: %s", flag.Arg(0), reason.Of(err))
		}
		return status, err
	case !term.IsTerminal(int(os.Stdin.Fd())):
		return readLines(s, func(line string) int { return s.Exec(ctx, line) }, func() {})
	}
	return interactive(ctx, s)
}

func interactive(ctx context.Context, s *shell.Session) (int, error) {
	// vzn has no job control, so a program suspended with Ctrl-Z could never be
	// resumed. Ignoring it here makes programs ignore it too.
	signal.Ignore(syscall.SIGTSTP)

	// Ctrl-C must stop the line that is running, not the shell. Programs get the
	// normal behaviour back when they start.
	var mu sync.Mutex
	var stop context.CancelFunc // nil while waiting at the prompt
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGQUIT)
	go func() {
		for sig := range signals {
			mu.Lock()
			if stop == nil {
				fmt.Print("\n" + s.Prompt()) // the terminal has already dropped the line
			} else if sig == syscall.SIGINT {
				stop()
			}
			mu.Unlock()
		}
	}()
	exec := func(line string) int {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		mu.Lock()
		stop = cancel
		mu.Unlock()
		defer func() {
			mu.Lock()
			stop = nil
			mu.Unlock()
		}()
		return s.Exec(ctx, line)
	}

	if home := os.Getenv("HOME"); home != "" {
		_, err := s.Source(ctx, filepath.Join(home, ".vznrc"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "vzn: .vznrc: %s\n", reason.Of(err))
		}
	}
	status, err := readLines(s, exec, func() { fmt.Print(s.Prompt()) })
	if !s.Exited {
		fmt.Println() // after Ctrl-D
	}
	return status, err
}

// readLines runs each line of standard input until it ends or the shell exits.
func readLines(s *shell.Session, exec func(string) int, prompt func()) (int, error) {
	status := 0
	for !s.Exited {
		prompt()
		line, err := readLine(os.Stdin)
		if line != "" {
			s.Remember(line)
			status = exec(line)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return 1, err
		}
	}
	return status, nil
}

// readLine reads a byte at a time, because anything read past the newline would be
// lost to the programs the line starts, which share this input.
func readLine(r io.Reader) (string, error) {
	var line []byte
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				return string(line), nil
			}
			line = append(line, b[0])
			continue
		}
		if err != nil {
			return string(line), err
		}
	}
}
