// Package reason turns Go's file errors into the wording Linux users know.
package reason

import (
	"errors"
	"syscall"
)

// Of returns only the cause, such as "No such file or directory", because the
// caller has already said which file it was.
func Of(err error) string {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return err.Error()
	}
	s := errno.Error()
	if s[0] >= 'a' && s[0] <= 'z' {
		s = string(s[0]-'a'+'A') + s[1:]
	}
	return s
}
