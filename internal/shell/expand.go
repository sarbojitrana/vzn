package shell

import (
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/sarbojitrana/vzn/internal/syntax"
)

func (s *Session) lookupVar(name string) string {
	if name == "?" {
		return strconv.Itoa(s.status)
	}
	return s.vars[name]
}

// expandArgs replaces variables, "~" and patterns. As in zsh, a variable's value
// is never split into words or treated as a pattern.
func (s *Session) expandArgs(words []syntax.Word) ([]string, error) {
	var out []string
	for _, w := range words {
		text := s.expandText(w)
		if strings.ContainsRune(text, 0) {
			return nil, fmt.Errorf("an argument contains a zero byte")
		}
		if pattern, ok := s.pattern(w); ok {
			if matches := s.glob(pattern); len(matches) > 0 {
				out = append(out, matches...)
				continue
			} // no match leaves the text as typed, as in bash
		} else if text == "" && !quoted(w) {
			continue // an unset $VAR is no argument at all
		}
		out = append(out, text)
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

func (s *Session) expandText(w syntax.Word) string {
	var b strings.Builder
	for i, p := range w {
		b.WriteString(s.partText(w, i, p))
	}
	return b.String()
}

func (s *Session) partText(w syntax.Word, i int, p syntax.Part) string {
	if p.Var {
		return s.lookupVar(p.Text)
	}
	if home := s.vars["HOME"]; home != "" && i == 0 && !p.Quoted &&
		(p.Text == "~" && len(w) == 1 || strings.HasPrefix(p.Text, "~/")) {
		return home + p.Text[1:]
	}
	return p.Text
}

var (
	escapeMeta   = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)
	unescapeMeta = strings.NewReplacer(`\\`, `\`, `\*`, `*`, `\?`, `?`, `\[`, `[`)
)

// pattern returns w as a path.Match pattern in which only unquoted text is
// special, and whether it has any special characters.
func (s *Session) pattern(w syntax.Word) (string, bool) {
	var b strings.Builder
	special := false
	for i, p := range w {
		text := s.partText(w, i, p)
		if !p.Var && !p.Quoted && strings.ContainsAny(p.Text, "*?[") {
			special = true
			b.WriteString(text)
		} else {
			b.WriteString(escapeMeta.Replace(text))
		}
	}
	return b.String(), special
}

func (s *Session) glob(pattern string) []string {
	found := []string{""}
	if strings.HasPrefix(pattern, "/") {
		found[0] = "/"
	}
	parts := strings.FieldsFunc(pattern, func(r rune) bool { return r == '/' })
	for i, part := range parts {
		sep := "/"
		if i == len(parts)-1 {
			sep = ""
		}
		var next []string
		for _, dir := range found {
			// Without a pattern, don't list the folder: it may be one that people can
			// pass through but not read.
			if literal := unescapeMeta.Replace(part); escapeMeta.Replace(literal) == part {
				if _, err := os.Lstat(s.abs(dir + literal)); err == nil {
					next = append(next, dir+literal+sep)
				}
				continue
			}
			list := dir
			if list == "" {
				list = "."
			}
			entries, err := os.ReadDir(s.abs(list))
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.Name()[0] == '.' && part[0] != '.' {
					continue
				}
				ok, err := path.Match(part, e.Name())
				if err != nil {
					return nil // not a valid pattern, so plain text
				}
				if ok {
					next = append(next, dir+e.Name()+sep)
				}
			}
		}
		found = next
	}
	if !strings.HasSuffix(pattern, "/") {
		return found
	}
	var dirs []string // `*/` means folders only
	for _, f := range found {
		if info, err := os.Stat(s.abs(f)); err == nil && info.IsDir() {
			dirs = append(dirs, f+"/")
		}
	}
	return dirs
}
