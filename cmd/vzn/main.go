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
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"golang.org/x/term"

	"github.com/sarbojitrana/vzn/internal/editor"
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
		return readLines(s, func(line string) int { return s.Exec(ctx, line) }, func() (string, error) { return readLine(os.Stdin) })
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
	var stop context.CancelFunc // nil between lines
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGQUIT)
	go func() {
		for sig := range signals {
			mu.Lock()
			if stop != nil && sig == syscall.SIGINT {
				stop()
			}
			mu.Unlock()
		}
	}()
	tty := int(os.Stdin.Fd())
	normal, err := term.GetState(tty)
	if err != nil {
		return 1, err
	}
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
		status := s.Exec(ctx, line)
		if status > 128 { // a program that was killed may have left the terminal unusable
			term.Restore(tty, normal)
		}
		return status
	}

	if home := os.Getenv("HOME"); home != "" {
		s.LoadHistory(filepath.Join(home, ".vzn_history"))
		_, err := s.Source(ctx, filepath.Join(home, ".vznrc"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "vzn: .vznrc: %s\n", reason.Of(err))
		}
	}
	read := func() (string, error) { // for terminals that can't move the cursor
		fmt.Print(s.Prompt())
		return readLine(os.Stdin)
	}
	if t := os.Getenv("TERM"); t != "" && t != "dumb" && term.IsTerminal(int(os.Stdout.Fd())) {
		ed := editor.New(os.Stdin, os.Stdout)
		ed.History, ed.Complete = s.History, s.Complete
		// Tell the terminal which folder this is, and where output starts and ends.
		// Many use that, such as to open a new tab in the same folder.
		host, _ := os.Hostname()
		read = func() (string, error) {
			fmt.Printf("\x1b]7;%s\a", &url.URL{Scheme: "file", Host: host, Path: s.Dir()})
			return ed.ReadLine(s.Prompt())
		}
		quiet := exec
		exec = func(line string) int {
			fmt.Print("\x1b]133;C\a")
			status := quiet(line)
			fmt.Printf("\x1b]133;D;%d\a", status)
			return status
		}
	}
	return readLines(s, exec, read)
}

// readLines runs lines until there are no more or the shell exits.
func readLines(s *shell.Session, exec func(string) int, read func() (string, error)) (int, error) {
	status := 0
	for !s.Exited {
		line, err := read()
		if errors.Is(err, editor.ErrInterrupted) {
			continue
		}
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
