package shell

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sarbojitrana/vzn/internal/editor"
	"github.com/sarbojitrana/vzn/internal/tools"
)

// Complete works out what Tab could fill in at pos, a byte offset in line.
func (s *Session) Complete(line string, pos int) editor.Completion {
	w := lastWord(line[:pos])

	if w.variable >= 0 {
		var items []editor.Item
		prefix := line[w.variable:pos]
		for _, name := range slices.Sorted(maps.Keys(s.vars)) {
			if strings.HasPrefix(name, prefix) {
				items = append(items, editor.Item{Text: name, Show: name})
			}
		}
		return editor.Completion{Start: w.variable, Items: items}
	}

	var names []string
	if !strings.Contains(w.text, "/") {
		switch {
		case w.command == "":
			names = s.commandNames(w.text)
		case w.command == "which" || w.command == "help" || w.command == "builtin":
			names = s.commandNames(w.text)
		case w.command == "export" || w.command == "unset":
			names = slices.Sorted(maps.Keys(s.vars))
		}
	}
	if names != nil {
		var items []editor.Item
		for _, name := range names {
			if strings.HasPrefix(name, w.text) {
				items = append(items, w.item(name, false))
			}
		}
		return editor.Completion{Start: w.name, Items: items}
	}
	return editor.Completion{Start: w.name, Items: s.files(w)}
}

func (s *Session) files(w word) []editor.Item {
	dir, prefix := filepath.Split(w.text)
	if w.tilde {
		home := s.vars["HOME"]
		if home == "" || dir == "" { // "~" by itself, or another user's "~name"
			return nil
		}
		dir = home + strings.TrimPrefix(dir, "~")
	}
	list := dir
	if list == "" {
		list = "."
	}
	entries, _ := os.ReadDir(s.abs(list)) // if it can't be read, there is nothing to offer
	var items []editor.Item
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, prefix) || name[0] == '.' && !strings.HasPrefix(prefix, ".") {
			continue
		}
		path := s.abs(dir + name)
		info, err := os.Stat(path) // follows links, so a link to a folder counts
		isDir := err == nil && info.IsDir()
		if w.command == "cd" && !isDir || w.command == "" && !isDir && executable(path) != nil {
			continue
		}
		items = append(items, w.item(name, isDir))
	}
	return items
}

// commandNames is every command that starts with prefix.
func (s *Session) commandNames(prefix string) []string {
	found := map[string]bool{}
	for name := range builtins {
		found[name] = true
	}
	for _, name := range tools.Names() {
		found[name] = true
	}
	for _, dir := range filepath.SplitList(s.vars["PATH"]) {
		if !filepath.IsAbs(dir) {
			continue
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, prefix) && !found[name] && executable(filepath.Join(dir, name)) == nil {
				found[name] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// word is the unfinished word that a line ends with.
type word struct {
	text     string // without quotes and backslashes
	command  string // the command it is an argument of; empty if it is the command
	tilde    bool   // starts with an unquoted "~"
	name     int    // where the part after the last "/" starts in the line
	outer    byte   // the quote that was open there, or 0
	quote    byte   // the quote that is open at the end, or 0
	variable int    // where a variable's name starts, if the line ends with one, or -1
}

// lastWord reads a line that may be unfinished, which is why it can't use the parser.
func lastWord(line string) word {
	w := word{variable: -1}
	started, redirect := false, false
	end := func() {
		// A file after ">" isn't the command, and neither is A=1 before it.
		if started && !redirect && w.command == "" && !isAssignment(w.text) {
			w.command = w.text
		}
		if started {
			redirect = false
		}
		started, w.text, w.tilde = false, "", false
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		if w.variable >= 0 && !validName(line[w.variable:i+1]) {
			w.variable = -1
		}
		if w.quote == 0 {
			switch {
			case c == ' ' || c == '\t':
				end()
				w.name = i + 1
				continue
			case strings.IndexByte("|&;\n", c) >= 0:
				end()
				w.command, redirect, w.name = "", false, i+1
				continue
			case c == '<' || c == '>':
				if w.text == "2" {
					started = false // part of "2>"
				}
				end()
				redirect, w.name = true, i+1
				continue
			case c == '~' && !started:
				w.tilde = true
			}
		}
		if !started {
			started, w.outer = true, 0
		}
		switch {
		case w.quote == 0 && (c == '"' || c == '\''):
			w.quote = c
			continue
		case c == w.quote:
			w.quote = 0
			continue
		case c == '$' && w.quote != '\'':
			w.variable = i + 1
		case c == '\\' && i+1 < len(line) && (w.quote == 0 || w.quote == '"' && strings.IndexByte("\"\\$`", line[i+1]) >= 0):
			i++
			c = line[i]
		}
		w.text += string([]byte{c})
		if c == '/' {
			w.name, w.outer = i+1, w.quote
		}
	}
	if !started {
		w.outer = 0
	}
	if redirect && w.command == "" {
		w.command = ">" // not a command, so that files are offered
	}
	return w
}

func isAssignment(s string) bool {
	name, _, ok := strings.Cut(s, "=")
	return ok && validName(name)
}

var (
	plainEscape  = escaper(" \t\n\\'\"$`*?[]|&;<>()#~{}!")
	doubleEscape = escaper("\"\\$`")
	singleEscape = strings.NewReplacer(`'`, `'\''`)
)

func escaper(special string) *strings.Replacer {
	var pairs []string
	for _, r := range special {
		pairs = append(pairs, string(r), `\`+string(r))
	}
	return strings.NewReplacer(pairs...)
}

// item writes a name so that it fits the quotes already typed around it.
func (w word) item(name string, isDir bool) editor.Item {
	quote, text := w.outer, ""
	if quote == 0 && w.quote != 0 {
		quote = w.quote
		text = string([]byte{quote})
	}
	closing := ""
	switch quote {
	case '"':
		text += doubleEscape.Replace(name)
		closing = `"`
	case '\'':
		text += singleEscape.Replace(name)
		closing = `'`
	default:
		text += plainEscape.Replace(name)
	}
	if isDir { // leave the quote open, to carry on into the folder
		return editor.Item{Text: text, End: "/", Show: name + "/"}
	}
	return editor.Item{Text: text, End: closing + " ", Show: name}
}
