package shell

import (
	"errors"
	"path"
	"strconv"
	"strings"

	"github.com/sarbojitrana/vzn/internal/syntax"
)

var (
	errTooLong     = errors.New("arguments too long")
	errTooManyArgs = errors.New("too many matching files")
)

func (s *Session) abs(p string) string { return resolve(s.cwd, p) }

func (s *Session) lookupVar(name string) string {
	if name == "?" {
		return strconv.Itoa(s.status)
	}
	return s.env[name]
}

// expandArgs replaces variables, "~" and patterns. As in zsh, a variable's value
// is never split into words or treated as a pattern.
func (s *Session) expandArgs(words []syntax.Word) ([]string, error) {
	var out []string
	size := 0
	for _, w := range words {
		text, err := s.expandText(w)
		if err != nil {
			return nil, err
		}
		fields := []string{text}
		if pattern, ok := s.pattern(w); ok {
			matches, err := s.glob(pattern)
			if err != nil {
				return nil, err
			}
			if len(matches) > 0 { // no match leaves the text as typed, as in bash
				fields = matches
			}
		} else if text == "" && !quoted(w) {
			continue // an unset $VAR is no argument at all
		}
		for _, f := range fields {
			size += len(f)
		}
		out = append(out, fields...)
		if size > maxExpanded {
			return nil, errTooLong
		}
		if len(out) > maxArgs {
			return nil, errTooManyArgs
		}
	}
	return out, nil
}

func quoted(w syntax.Word) bool {
	for _, p := range w {
		if p.Quoted && !p.Var { // the parser adds one for every pair of quotes
			return true
		}
	}
	return false
}

func (s *Session) expandText(w syntax.Word) (string, error) {
	var b strings.Builder
	for i, p := range w {
		b.WriteString(s.partText(w, i, p))
		// Checked as it grows: X=$X$X repeated on one line doubles each time.
		if b.Len() > maxExpanded {
			return "", errTooLong
		}
	}
	return b.String(), nil
}

func (s *Session) partText(w syntax.Word, i int, p syntax.Part) string {
	if p.Var {
		return s.lookupVar(p.Text)
	}
	if i == 0 && !p.Quoted && (p.Text == "~" && len(w) == 1 || strings.HasPrefix(p.Text, "~/")) {
		return s.env["HOME"] + p.Text[1:]
	}
	return p.Text
}

var escapeMeta = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)

// pattern returns w as a path.Match pattern in which only unquoted text is
// special, and whether it has any special characters.
func (s *Session) pattern(w syntax.Word) (string, bool) {
	var b strings.Builder
	special := false
	for i, p := range w {
		text := s.partText(w, i, p)
		if !p.Var && !p.Quoted && strings.ContainsAny(text, "*?[") {
			special = true
			b.WriteString(text)
		} else {
			b.WriteString(escapeMeta.Replace(text))
		}
	}
	return b.String(), special
}

func (s *Session) glob(pattern string) ([]string, error) {
	found := []string{""}
	if strings.HasPrefix(pattern, "/") {
		found[0] = "/"
	}
	for _, part := range strings.Split(strings.Trim(pattern, "/"), "/") {
		if part == "" {
			continue
		}
		var next []string
		for _, dir := range found {
			entries, err := s.FS.ReadDir(s.abs(dir))
			if err != nil {
				continue // a file, so nothing below it can match
			}
			if part == "." || part == ".." {
				next = append(next, dir+part+"/")
				continue
			}
			for _, e := range entries {
				if e.Name[0] == '.' && part[0] != '.' {
					continue
				}
				ok, err := path.Match(part, e.Name)
				if err != nil {
					return nil, nil // not a valid pattern, so plain text
				}
				if ok {
					next = append(next, dir+e.Name+"/")
				}
			}
			// */../*/../* multiplies at every step, so check inside the loop.
			if len(next) > maxArgs {
				return nil, errTooManyArgs
			}
		}
		found = next
	}
	for i := range found {
		if len(found[i]) > 1 {
			found[i] = strings.TrimSuffix(found[i], "/")
		}
	}
	return found, nil
}
