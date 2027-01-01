package shell

import (
	"os"
	"path/filepath"
	"strings"
)

const maxHistory = 5000

// History returns earlier lines, oldest first.
func (s *Session) History() []string { return s.history }

// LoadHistory reads earlier lines from a file and adds new ones to it. Without a
// usable file, history lasts as long as the session.
func (s *Session) LoadHistory(path string) {
	s.historyFile = path
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return
	}
	s.history = strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if extra := len(s.history) - maxHistory; extra > 0 {
		s.history = s.history[extra:]
		if extra > maxHistory/10 { // not every time, as it rewrites the whole file
			s.trimHistoryFile()
		}
	}
}

func (s *Session) trimHistoryFile() {
	f, err := os.CreateTemp(filepath.Dir(s.historyFile), ".vzn_history-*") // private, like the original
	if err != nil {
		return
	}
	_, err = f.WriteString(strings.Join(s.history, "\n") + "\n")
	if f.Close() != nil || err != nil || os.Rename(f.Name(), s.historyFile) != nil {
		os.Remove(f.Name())
	}
}

// Remember adds a line to the history, unless it repeats the last one or starts
// with a space, which is how people keep a secret out of it.
func (s *Session) Remember(line string) {
	line = strings.TrimRight(line, " \t\n")
	if line == "" || line[0] == ' ' || len(s.history) > 0 && s.history[len(s.history)-1] == line {
		return
	}
	s.history = append(s.history, line)
	if s.historyFile == "" {
		return
	}
	f, err := os.OpenFile(s.historyFile, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(line + "\n") // one write, so that several shells can share the file
}
