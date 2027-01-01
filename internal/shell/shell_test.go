package shell

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sarbojitrana/vzn/internal/tools"
)

// The shell runs its tools by starting itself under their names. In tests, "itself"
// is the test program.
func TestMain(m *testing.M) {
	name := filepath.Base(os.Args[0])
	if _, ok := tools.Lookup(name); ok {
		os.Exit(tools.Main(name, os.Args[1:]))
	}
	os.Exit(m.Run())
}

// newShell starts in a temporary folder that is also HOME. PATH is empty, so that
// results don't depend on what this computer has installed.
func newShell(t *testing.T) *Session {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"about.md":       "Go developer\nlikes Linux\n",
		".hidden":        "",
		"projects/a.md":  "Nexus uses Go\n",
		"projects/b.md":  "arcshot uses Python\n",
		"projects/c.txt": "x:y:z\n",
		"my file":        "spaces\n",
		"noexec":         "#!/bin/sh\n",
	} {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := New(dir, []string{"HOME=" + dir, "USER=me", "PATH="})
	s.Self, _ = os.Executable()
	s.In, _ = os.Open(os.DevNull)
	t.Cleanup(func() { s.In.Close() })
	return s
}

// capture returns what fn makes s print: stdout and then stderr.
func capture(s *Session, fn func()) string {
	dir, err := os.MkdirTemp("", "vzn")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	s.Out, _ = os.Create(dir + "/out")
	s.Err, _ = os.Create(dir + "/err")
	fn()
	s.Out.Close()
	s.Err.Close()
	out, _ := os.ReadFile(dir + "/out")
	errOut, _ := os.ReadFile(dir + "/err")
	return string(out) + string(errOut)
}

// run returns stdout and then stderr, with the temporary folder shown as HOME.
func run(s *Session, line string) (string, int) {
	home := s.vars["HOME"]
	status := 0
	text := capture(s, func() { status = s.Exec(context.Background(), line) })
	return strings.ReplaceAll(text, home, "HOME"), status
}

func TestExec(t *testing.T) {
	for _, tt := range []struct {
		line, want string
		status     int
	}{
		// Moving around.
		{"cd projects; pwd; cd -; cd; pwd", "HOME/projects\nHOME\nHOME\n", 0},
		{"cd about.md", "cd: about.md: Not a directory\n", 1},
		{"cd nope", "cd: nope: No such file or directory\n", 1},
		{"cd projects | true; pwd", "HOME\n", 0}, // a pipeline can't move the shell
		{"cd projects > /dev/null; pwd", "HOME/projects\n", 0},
		{"cd projects; ls", "a.md\nb.md\nc.txt\n", 0}, // programs start where the shell is

		// Quoting and expansion.
		{`echo "$USER" '$USER' \$USER ${USER}s`, "me $USER $USER mes\n", 0},
		{`echo "*" '*.md' \*`, "* *.md *\n", 0},
		{"echo ~ ~/x '~' a~", "HOME HOME/x ~ a~\n", 0},
		{"echo *", "about.md my file noexec projects\n", 0},
		{"echo .h*", ".hidden\n", 0},
		{"echo *.nope", "*.nope\n", 0},
		{"echo */*.md */", "projects/a.md projects/b.md projects/\n", 0},
		{"echo ~/projects/?.txt", "HOME/projects/c.txt\n", 0},
		{"echo projects/../ab*", "projects/../about.md\n", 0},
		{"cat my*", "spaces\n", 0}, // a match with a space is still one argument
		{"A='x  y'; echo $A", "x  y\n", 0},
		{"A='*'; echo $A", "*\n", 0},
		{`echo a $UNSET b "$UNSET" c`, "a b  c\n", 0},

		// What programs see.
		{"A=1; env | grep ^A=", "", 1},
		{"A=1; export A; env | grep ^A=", "A=1\n", 0},
		{"export A=1; unset A; env | grep ^A=", "", 1},
		{"A=1 env | grep ^A=; echo [$A]", "A=1\n[]\n", 0},

		// Control flow and status.
		{"false && echo a || echo b", "b\n", 0},
		{"true || echo a; echo c", "c\n", 0},
		{"nope", "vzn: nope: command not found\n", 127},
		{"./noexec", "vzn: ./noexec: Permission denied\n", 126},
		{"./projects", "vzn: ./projects: Is a directory\n", 126},
		{"grep zzz about.md; echo $?", "1\n", 0},
		{"/bin/sh -c 'exit 7'", "", 7},
		{"/bin/sh -c 'kill -TERM $$'", "", 143},
		{"exit 3; echo no", "", 3},
		{"echo 'a", "vzn: syntax error: missing closing '\n", 2},

		// Pipes and redirection.
		{"cat projects/*.md | sort | head -1", "Nexus uses Go\n", 0},
		{"seq 999999999999 | head -1", "1\n", 0},
		{"echo a > f; echo b >> f; cat f < /dev/null", "a\nb\n", 0},
		{"wc -l < about.md", "2\n", 0},
		{"/bin/sh -c 'echo out; echo err >&2' > f 2>&1; cat f", "out\nerr\n", 0},
		{"ls nope 2>&1 | wc -l", "1\n", 0},
		{"ls nope 2> e; cat e", "ls: nope: No such file or directory\n", 0},
		{"echo x > projects", "vzn: projects: Is a directory\n", 1},
		{"cat < nope", "vzn: nope: No such file or directory\n", 1},

		// vzn's own tools.
		{"which cd ls sh", "cd: built into the shell\nls: included with vzn\nwhich: sh: command not found\n", 1},
		{"PATH=/bin:/usr/bin; builtin ls projects", "a.md\nb.md\nc.txt\n", 0},
		{"builtin sh", "vzn: sh: not built into vzn\n", 1},
	} {
		t.Run(tt.line, func(t *testing.T) {
			t.Parallel()
			got, status := run(newShell(t), tt.line)
			if got != tt.want || status != tt.status {
				t.Errorf("\n got %q (%d)\nwant %q (%d)", got, status, tt.want, tt.status)
			}
		})
	}
}

func TestSystemProgramsComeFirst(t *testing.T) {
	s := newShell(t)
	dir := filepath.Join(s.cwd, "bin")
	os.Mkdir(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "ls"), []byte("#!/bin/sh\necho mine \"$@\"\n"), 0o755)
	s.vars["PATH"] = ".:" + dir
	if got, _ := run(s, "ls 'a b' c"); got != "mine a b c\n" {
		t.Errorf("got %q", got)
	}
	// "." in PATH is ignored, or a downloaded folder could replace any command.
	s.cwd, s.vars["PATH"] = dir, "."
	if got, _ := run(s, "ls"); got != "ls\n" {
		t.Errorf("with . in PATH: %q", got)
	}
}

func TestSource(t *testing.T) {
	s := newShell(t)
	os.WriteFile(s.cwd+"/rc", []byte("# setup\nexport A=1\n\ncd projects\necho 'oops\nfalse"), 0o644)
	if got, status := run(s, "source rc > log; echo $A"); got != "1\nvzn: syntax error: missing closing '\n" || status != 0 {
		t.Errorf("got %q (%d)", got, status)
	}
	if got, _ := run(s, "pwd"); got != "HOME/projects\n" {
		t.Errorf("source didn't move the shell: %q", got)
	}
	os.WriteFile(s.cwd+"/loop", []byte("source loop\n"), 0o644)
	if got, _ := run(s, "source loop"); !strings.Contains(got, "too deeply") {
		t.Errorf("endless source: %q", got)
	}
}

func TestCancelSkipsTheRest(t *testing.T) {
	s := newShell(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	status := 0
	if got := capture(s, func() { status = s.Exec(ctx, "/bin/sleep 0.3; echo no") }); status != 130 || got != "" {
		t.Errorf("status %d, output %q", status, got)
	}
	if got, _ := run(s, "/bin/sh -c 'kill -INT $$'; echo no"); got != "" {
		t.Errorf("after a program ended by Ctrl-C: %q", got)
	}
	if got, _ := run(s, "echo ok"); got != "ok\n" {
		t.Errorf("next line: %q", got)
	}
}

func TestPrompt(t *testing.T) {
	s := newShell(t)
	run(s, "cd projects")
	if got := s.Prompt(); !strings.HasPrefix(got, "me@") || !strings.HasSuffix(got, ":~/projects$ ") {
		t.Errorf("prompt %q", got)
	}
}

func TestHelpListsEverything(t *testing.T) {
	got, _ := run(newShell(t), "help")
	for _, name := range tools.Names() {
		if !strings.Contains(got, "  "+name+" ") {
			t.Errorf("no %s", name)
		}
	}
}
