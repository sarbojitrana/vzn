package shell

import (
	"context"
	"io"
)

// App is a standalone tool built into vzn. The program hosting the shell supplies
// it, and it runs with the host's access, unlike the commands in this package. So
// it must treat its arguments as untrusted and never open what a visitor names.
type App struct {
	Usage   string
	Summary string
	Run     func(context.Context, AppCall) int
}

type AppCall struct {
	Args     []string
	Out, Err io.Writer
	Terminal bool // Out is the visitor's screen, so colour is welcome
}

// lookup finds a built-in command or an app. Built-ins win.
func (s *Session) lookup(name string) (command, bool) {
	if c, ok := commands[name]; ok {
		return c, true
	}
	a, ok := s.Apps[name]
	if !ok {
		return command{}, false
	}
	return command{a.Usage, a.Summary, func(c *call) int {
		return a.Run(c.Context, AppCall{Args: c.args, Out: c.out, Err: c.err, Terminal: c.terminal})
	}}, true
}
