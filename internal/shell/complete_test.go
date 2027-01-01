package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sarbojitrana/vzn/internal/syntax"
)

// tab returns the line after Tab, or the list of names if there are several.
func tab(s *Session, line string) string {
	c := s.Complete(line, len(line))
	switch len(c.Items) {
	case 0:
		return line
	case 1:
		return line[:c.Start] + c.Items[0].Text + c.Items[0].End
	}
	var names []string
	for _, it := range c.Items {
		names = append(names, it.Show)
	}
	return strings.Join(names, " ")
}

func TestComplete(t *testing.T) {
	s := newShell(t)
	os.Mkdir(s.cwd+"/a b", 0o755)
	os.WriteFile(s.cwd+"/a b/x y", nil, 0o644)
	os.Mkdir(s.cwd+"/bin", 0o755)
	os.WriteFile(s.cwd+"/bin/myprog", nil, 0o755)
	os.WriteFile(s.cwd+"/bin/mydata", nil, 0o644)
	s.vars["PATH"] = s.cwd + "/bin"
	s.vars["MY_VAR"] = "1"

	for line, want := range map[string]string{
		// Commands.
		"histo":       "history ",
		"myp":         "myprog ",
		"myd":         "myd", // in PATH, but not a program
		"ls | gre":    "ls | grep ",
		"true && gre": "true && grep ",
		"A=1 gre":     "A=1 grep ",
		"> f gre":     "> f grep ",
		"which gre":   "which grep ",
		"./bin/my":    "./bin/myprog ",
		"w":           "wc which whoami",
		"grep gre":    "grep gre", // an argument, not a command
		// Files.
		"cat ab":         "cat about.md ",
		"cat pro":        "cat projects/",
		"cat projects/":  "a.md b.md c.txt",
		"cat projects/c": "cat projects/c.txt ",
		"cat ~/ab":       "cat ~/about.md ",
		"cat .h":         "cat .hidden ",
		"cat nope/":      "cat nope/",
		"wc<ab":          "wc<about.md ",
		"echo x >>ab":    "echo x >>about.md ",
		"ls 2>ab":        "ls 2>about.md ",
		"cd ab":          "cd ab", // not a folder
		"cd pro":         "cd projects/",
		// Quotes and special characters.
		"cat my":      `cat my\ file `,
		`cat my\ f`:   `cat my\ file `,
		`cat "my`:     `cat "my file" `,
		`cat "my f`:   `cat "my file" `,
		`cat 'my f`:   `cat 'my file' `,
		`cat "a b/`:   `cat "a b/x y" `,
		`cat a\ b/x`:  `cat a\ b/x\ y `,
		`cat "a b"/x`: `cat "a b"/x\ y `,
		`cat "a b/"x`: `cat "a b/x y" `,
		`cat "a `:     `cat "a b/`,
		// Variables.
		"echo $MY":  "echo $MY_VAR",
		`echo "$MY`: `echo "$MY_VAR`,
		`echo '$MY`: `echo '$MY`,
		"export MY": "export MY_VAR ",
	} {
		if got := tab(s, line); got != want {
			t.Errorf("%s⇥\n got %q\nwant %q", line, got, want)
		}
	}
}

// Whatever a file is called, the completed word must mean exactly that file.
func TestCompletedNamesParseBack(t *testing.T) {
	s := newShell(t)
	dir := s.cwd + "/odd"
	os.Mkdir(dir, 0o755)
	var names []string
	for i, r := range " \t\n\\'\"$`*?[]|&;<>()#~{}!=-é日" {
		names = append(names, fmt.Sprintf("%c%dz", r, i), fmt.Sprintf("q%d%cz", i, r))
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s.cwd = dir
	for _, before := range []string{"", `"`, "'", "./", `"./`, "'./", `"."/`} {
		for _, c := range s.Complete("cat "+before, len("cat "+before)).Items {
			line := "cat " + before
			line = line[:s.Complete(line, len(line)).Start] + c.Text + c.End
			items, err := syntax.Parse(line)
			if err != nil {
				t.Errorf("%s: %v", line, err)
				continue
			}
			args, err := s.expandArgs(items[0].Pipeline[0].Args)
			if err != nil || len(args) != 2 || strings.TrimPrefix(args[1], "./") != c.Show {
				t.Errorf("%s\nmeans %q, want %q", line, args, c.Show)
			}
		}
	}
	if n := len(s.Complete("cat ", 4).Items); n != len(names) {
		t.Errorf("%d names offered, want %d", n, len(names))
	}
}

func TestHistoryFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	s := newShell(t)
	s.LoadHistory(path)
	for _, line := range []string{"one", "two", "two", " secret", "", "three"} {
		s.Remember(line)
	}
	s = newShell(t)
	s.LoadHistory(path)
	if got := strings.Join(s.History(), ","); got != "one,two,three" {
		t.Errorf("got %s", got)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("others can read the history: %v", info.Mode())
	}

	os.WriteFile(path, []byte(strings.Repeat("old\n", 2*maxHistory)+"new\n"), 0o600)
	s.LoadHistory(path)
	data, _ := os.ReadFile(path)
	if n := strings.Count(string(data), "\n"); n != maxHistory || len(s.History()) != maxHistory || !strings.HasSuffix(string(data), "old\nnew\n") {
		t.Errorf("trimmed to %d lines", n)
	}

	s = newShell(t)
	s.LoadHistory("/nonexistent/history") // as in a read-only home
	s.Remember("one")
	if len(s.History()) != 1 {
		t.Error("no history without a file")
	}
}
