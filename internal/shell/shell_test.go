package shell

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sarbojitrana/vzn/internal/vfs"
)

func newTestSession(t *testing.T) *Session {
	t.Helper()
	tree, err := vfs.Load(fstest.MapFS{
		"etc/motd":                  {Data: []byte("hi\n")},
		"home/guest/about.md":       {Data: []byte("Go developer\nlikes Linux\n")},
		"home/guest/.vznrc":         {Data: []byte("# rc\n")},
		"home/guest/nums":           {Data: []byte("10\n9\n2\n9\n")},
		"home/guest/projects/a.md":  {Data: []byte("Nexus uses Go\n")},
		"home/guest/projects/b.md":  {Data: []byte("arcshot uses Python\n")},
		"home/guest/projects/c.txt": {Data: []byte("x:y:z\nplain\n")},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return NewSession(tree)
}

// run returns what a terminal would show, with stderr after stdout.
func run(t *testing.T, s *Session, line string) (string, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	status := s.Exec(context.Background(), line, &out, &errOut)
	return out.String() + errOut.String(), status
}

func TestCommands(t *testing.T) {
	for _, tt := range []struct {
		line, want string
		status     int
	}{
		// Listing and moving.
		{"ls", "about.md\nnums\nprojects/\n", 0},
		{"ls -a", ".vznrc\nabout.md\nnums\nprojects/\n", 0},
		{"ls projects/*.md", "projects/a.md\nprojects/b.md\n", 0},
		{"ls nope", "ls: nope: No such file or directory\n", 1},
		{"cd projects; pwd; cd -; cd; pwd", "/home/guest/projects\n/home/guest\n/home/guest\n", 0},
		{"cd about.md", "cd: about.md: Not a directory\n", 1},
		{"tree projects", "projects/\n├── a.md\n├── b.md\n└── c.txt\n", 0},
		{"find . -name '*.md'", "./about.md\n./projects/a.md\n./projects/b.md\n", 0},
		{"find . -type d", ".\n./projects\n", 0},

		// Text.
		{"cat -n about.md", "     1  Go developer\n     2  likes Linux\n", 0},
		{"cat about.md/", "Go developer\nlikes Linux\n", 0},
		{"cat projects", "cat: projects: Is a directory\n", 1},
		{"head -1 about.md", "Go developer\n", 0},
		{"tail -n 1 about.md", "likes Linux\n", 0},
		{"grep -rl Go .", "./about.md\n./projects/a.md\n", 0},
		{"grep -in linux about.md", "2:likes Linux\n", 0},
		{"grep nothing about.md", "", 1},
		{"grep -c Go projects/a.md projects/b.md", "projects/a.md:1\nprojects/b.md:0\n", 0},
		{"grep '(' about.md", "grep: not a valid pattern: error parsing regexp: missing closing ): `(`\n", 2},
		{"wc -l < nums", "4\n", 0},
		{"sort nums", "10\n2\n9\n9\n", 0},
		{"sort -n -u nums", "2\n9\n10\n", 0},
		{"sort -rn nums | head -1", "10\n", 0},
		{"sort nums | uniq -c", "      1 10\n      1 2\n      2 9\n", 0},
		{"cut -d: -f1,3 projects/c.txt", "x:z\nplain\n", 0},
		{"echo Hello | tr a-z A-Z", "HELLO\n", 0},
		{"echo hello | tr -d l", "heo\n", 0},
		{"seq 3 | tail -1", "3\n", 0},

		// Quoting and expansion.
		{`echo "$USER" '$USER' \$USER ${USER}s`, "guest $USER $USER guests\n", 0},
		{`echo "*" '*.md' \*`, "* *.md *\n", 0},
		{"echo ~ ~/x '~' a~", "/home/guest /home/guest/x ~ a~\n", 0},
		{"echo *.nope", "*.nope\n", 0},
		{"echo /home/*/about.md", "/home/guest/about.md\n", 0},
		{"A='x  y'; echo $A", "x  y\n", 0},
		{"A='*'; echo $A", "*\n", 0},
		{`echo a $UNSET b "$UNSET" c`, "a b  c\n", 0},
		{"A=1 env | grep ^A=; echo [$A]", "A=1\n[]\n", 0},

		// Control flow.
		{"false && echo a || echo b", "b\n", 0},
		{"true || echo a; echo c", "c\n", 0},
		{"nope", "vzn: nope: command not found (try 'help')\n", 127},
		{"nope; echo $?", "127\nvzn: nope: command not found (try 'help')\n", 0},
		{"cd projects | true; pwd", "/home/guest\n", 0}, // a pipeline can't move you

		// Redirection.
		{"echo a > /tmp/f; echo b >> /tmp/f; cat /tmp/f", "a\nb\n", 0},
		{"cat /tmp/f", "cat: /tmp/f: No such file or directory\n", 1},
		{"nope 2> /dev/null", "", 127},
		{"ls nope 2>&1 | wc -l", "1\n", 0},
		{"ls nope > /tmp/e 2>&1; cat /tmp/e", "ls: nope: No such file or directory\n", 0},
		{"echo hi | tee /tmp/a /tmp/b; cat /tmp/a /tmp/b", "hi\nhi\nhi\n", 0},
		{"echo a > /tmp/f; cat /tmp/f >> /tmp/f; cat /tmp/f", "a\na\n", 0},

		// Files.
		{"cp about.md /tmp; cat /tmp/about.md | head -1", "Go developer\n", 0},
		{"mkdir -p /tmp/a/b; mv nums /tmp; ls /tmp", "a/\nmv: nums: Read-only file system\n", 0},
		{"touch /tmp/x; mv /tmp/x /tmp/y; ls /tmp", "y\n", 0},
		{"mkdir /tmp/d; rm /tmp/d", "rm: cannot remove '/tmp/d': Is a directory\n", 1},

		{"ls --help", "ls: unknown option '--help'\nusage: ls [-a] [-l] [-1] [path...]\n", 2},
	} {
		got, status := run(t, newTestSession(t), tt.line)
		if got != tt.want || status != tt.status {
			t.Errorf("%s\n got %q (%d)\nwant %q (%d)", tt.line, got, status, tt.want, tt.status)
		}
	}
}

func TestVisitorsCannotChangeFiles(t *testing.T) {
	s := newTestSession(t)
	before, _ := run(t, s, "ls -la . projects; cat about.md nums .vznrc projects/*")
	for _, line := range []string{
		"rm about.md", "rm -rf /", "rm -rf ~ /home /etc", "rm -rf /tmp/../home",
		"echo x > about.md", "echo x >> about.md", "true > about.md", "nope 2> about.md",
		"echo x | tee about.md", "echo x | tee -a /tmp/../home/guest/about.md",
		"touch new", "mkdir new", "cp nums about.md", "mv about.md /tmp", "mv /etc/motd about.md",
		"cp /etc/motd .", "echo x > /etc/passwd", "rm -r /tmp", "rm -r /dev",
	} {
		if _, status := run(t, s, line); status == 0 {
			t.Errorf("%s: succeeded", line)
		}
	}
	if after, _ := run(t, s, "ls -la . projects; cat about.md nums .vznrc projects/*"); after != before {
		t.Errorf("files changed:\n%s", after)
	}
}

func TestVisitorsCannotLeave(t *testing.T) {
	s := newTestSession(t)
	got, _ := run(t, s, "cd ../../../../../..; pwd; ls; cat /etc/passwd /proc/self/environ ../../etc/shadow")
	want := "/\ndev/\netc/\nhome/\ntmp/\n" +
		"cat: /etc/passwd: No such file or directory\n" +
		"cat: /proc/self/environ: No such file or directory\n" +
		"cat: ../../etc/shadow: No such file or directory\n"
	if got != want {
		t.Errorf("got %q", got)
	}
}

// Each of these tries to use up the server. They must end quickly and leave the
// session usable.
func TestHostileInput(t *testing.T) {
	double := "X=aaaaaaaaaaaaaaaa; " + strings.Repeat("X=$X$X; ", 400)
	for name, tt := range map[string]struct {
		line, want string
	}{
		"endless writer with a reader that stops": {"seq 999999999999 | head -1", "1\n"},
		"endless writer, nothing to stop it":      {"seq 999999999999 > /dev/null", "took too long"},
		"endless output":                          {"seq 999999999999", "too much output"},
		"endless input held in memory":            {"seq 999999999999 | sort", "input too large"},
		"filling /tmp":                            {"seq 999999999999 > /tmp/f", "No space left"},
		"doubling a variable":                     {double, "value too long"},
		"many large arguments":                    {"X=" + strings.Repeat("a", 2000) + "; echo " + strings.Repeat("$X", 600), "too long"},
		"multiplying pattern":                     {"echo /*/../*/../*/../*/../*/../*/../*/../*/../*/../*/../*", "too many matching"},
		"long pipeline":                           {"true" + strings.Repeat("|true", 500), "too many commands"},
		"long line":                               {strings.Repeat("a", 5000), "line too long"},
		"expensive regexp":                        {"echo a | grep '((((a{100}){100}){100}){100})'", "not a valid pattern"},
		"wide character range":                    {"echo a | tr '\x01-\U0010ffff' x", "too large"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTestSession(t)
			start := time.Now()
			got, _ := run(t, s, tt.line)
			if d := time.Since(start); d > maxTime+2*time.Second {
				t.Errorf("took %v", d)
			}
			if !strings.Contains(got, tt.want) {
				t.Errorf("got %.200q, want it to contain %q", got, tt.want)
			}
			if got, _ := run(t, s, "echo ok"); got != "ok\n" {
				t.Errorf("session is broken afterwards: %q", got)
			}
		})
	}
}

func TestInterrupt(t *testing.T) {
	s := newTestSession(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	status := s.Exec(ctx, "seq 999999999999 | cat > /dev/null; echo no", io.Discard, io.Discard)
	if status != 130 || time.Since(start) > time.Second {
		t.Errorf("status %d after %v", status, time.Since(start))
	}
}

func TestPanicIsContained(t *testing.T) {
	commands["boom"] = command{run: func(*call) int { panic("bug") }}
	defer delete(commands, "boom")
	s := newTestSession(t)
	for _, line := range []string{"boom", "echo a | boom"} {
		if got, status := run(t, s, line); got != "vzn: internal error\n" || status != 1 {
			t.Errorf("%s: got %q (%d)", line, got, status)
		}
	}
}

func TestPromptAndExit(t *testing.T) {
	s := newTestSession(t)
	if got := s.Prompt(); got != "guest@vzn:~$ " {
		t.Errorf("prompt %q", got)
	}
	run(t, s, "cd projects")
	if got := s.Prompt(); got != "guest@vzn:~/projects$ " {
		t.Errorf("prompt %q", got)
	}
	if got, _ := run(t, s, "exit; echo no"); got != "" || !s.Exited {
		t.Errorf("after exit: %q, exited %v", got, s.Exited)
	}
}

func TestHelpCoversEveryCommand(t *testing.T) {
	s := newTestSession(t)
	all, _ := run(t, s, "help")
	for name := range commands {
		if !strings.Contains(all, "  "+name+" ") {
			t.Errorf("help doesn't list %s", name)
		}
	}
}

func TestApps(t *testing.T) {
	s := newTestSession(t)
	s.Apps = map[string]App{
		"hello": {Summary: "greet", Run: func(_ context.Context, c AppCall) int {
			io.WriteString(c.Out, "hi "+strings.Join(c.Args, ",")+"\n")
			return 3
		}},
		"ls": {Run: func(context.Context, AppCall) int { panic("an app replaced a built-in") }},
	}
	if got, status := run(t, s, "hello a 'b c'"); got != "hi a,b c\n" || status != 3 {
		t.Errorf("got %q (%d)", got, status)
	}
	for line, want := range map[string]string{
		"hello | tr a-z A-Z": "HI \n",
		"help hello":         "hello - greet\n\nusage: hello\n",
		"ls projects/a.md":   "projects/a.md\n",
	} {
		if got, _ := run(t, s, line); got != want {
			t.Errorf("%s: got %q", line, got)
		}
	}
}
