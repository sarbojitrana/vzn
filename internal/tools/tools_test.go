package tools

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

// start moves the test into an empty temporary folder, which is also HOME.
func start(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
}

func write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// run returns stdout and then stderr.
func run(width int, in, name string, args ...string) (string, int) {
	var out, errOut bytes.Buffer
	c := &call{name: name, args: args, in: strings.NewReader(in), out: bufio.NewWriter(&out), err: &errOut, terminal: width > 0, width: width}
	status := c.finish(table[name].run(c))
	return out.String() + errOut.String(), status
}

func TestText(t *testing.T) {
	start(t)
	write(t, "f", "Go developer\nlikes Linux\n")
	write(t, "g", "no newline")
	write(t, "bin", "a\x00Go\n")
	for _, tt := range []struct {
		cmd, in, want string
		status        int
	}{
		{"cat f g", "", "Go developer\nlikes Linux\nno newline", 0},
		{"cat - g", "in\n", "in\nno newline", 0},
		{"cat -n f", "", "     1  Go developer\n     2  likes Linux\n", 0},
		{"cat nope f", "", "Go developer\nlikes Linux\ncat: nope: No such file or directory\n", 1},
		{"cat .", "", "cat: .: Is a directory\n", 1},
		{"head -1 f", "", "Go developer\n", 0},
		{"head -n 0 f", "", "", 0},
		{"head -n 1 f g", "", "==> f <==\nGo developer\n\n==> g <==\nno newline\n", 0},
		{"tail -n 1 f", "", "likes Linux\n", 0},
		{"tail -n 0 f", "", "", 0},
		{"tail -2", "1\n2\n3\n", "2\n3\n", 0},
		{"grep -in linux f", "", "2:likes Linux\n", 0},
		{"grep -rl Go .", "", "./bin\n./f\n", 0},
		{"grep Go bin", "", "bin: binary file matches\n", 0},
		{"grep zzz f", "", "", 1},
		{"grep Go nope", "", "grep: nope: No such file or directory\n", 2},
		{"grep -c Go f g", "", "f:1\ng:0\n", 0},
		{"grep -vF .", "a.b\nab\n", "ab\n", 0},
		{"grep -w Go", "Go\nGolang\n", "Go\n", 0},
		{"wc -l f", "", "2 f\n", 0},
		{"wc", "a b\nc", "      1       3       5\n", 0},
		{"sort", "10\n9\n2\n", "10\n2\n9\n", 0},
		{"sort -nr", "10\n9\n2\n", "10\n9\n2\n", 0},
		{"sort -nu", "10\n9\n2\n9\n", "2\n9\n10\n", 0},
		{"sort -fu", "b\nA\na\n", "A\nb\n", 0},
		{"uniq -c", "a\na\nb\n", "      2 a\n      1 b\n", 0},
		{"uniq -d", "a\na\nb\n", "a\n", 0},
		{"uniq", "\n\na\n", "\na\n", 0},
		{"cut -d: -f1,3-", "a:b:c:d\nplain\n", "a:c:d\nplain\n", 0},
		{"cut -d: -f0", "", "cut: '0': not a valid field list\nusage: cut -d delimiter -f list [file...]\n", 2},
		{"tr a-z A-Z", "héllo\xff\n", "HéLLO\xff\n", 0},
		{"tr -d l", "hello\n", "heo\n", 0},
		{"seq 2 4", "", "2\n3\n4\n", 0},
		{"seq 9223372036854775807 9223372036854775807", "", "9223372036854775807\n", 0},
	} {
		args := strings.Fields(tt.cmd)
		if got, status := run(0, tt.in, args[0], args[1:]...); got != tt.want || status != tt.status {
			t.Errorf("%s\n got %q (%d)\nwant %q (%d)", tt.cmd, got, status, tt.want, tt.status)
		}
	}
}

func TestTailOfALongInput(t *testing.T) {
	var in strings.Builder
	for range 5000 {
		in.WriteString("x\n")
	}
	in.WriteString("a\nb\n")
	if got, _ := run(0, in.String(), "tail", "-3"); got != "x\na\nb\n" {
		t.Errorf("got %q", got)
	}
}

func TestListing(t *testing.T) {
	start(t)
	os.MkdirAll("dir/sub", 0o755)
	write(t, "dir/f", "")
	write(t, ".hid", "")
	write(t, "bad\x1b[2Jname", "")
	os.Symlink("dir", "link")
	os.Symlink("gone", "broken")
	os.Symlink("..", "dir/up") // would loop forever if followed
	for cmd, want := range map[string]string{
		"ls":               "bad\x1b[2Jname\nbroken@\ndir/\nlink@\n",
		"ls -a dir":        "f\nsub/\nup@\n",
		"ls broken":        "broken@\n",
		"ls link":          "f\nsub/\nup@\n",
		"tree dir":         "dir/\n├── f\n├── sub/\n└── up@\n",
		"find dir -type d": "dir\ndir/sub\n",
		"find -name F":     "",
		"find -iname F":    "./dir/f\n",
		"find -type l":     "./broken\n./dir/up\n./link\n",
	} {
		args := strings.Fields(cmd)
		if got, _ := run(0, "", args[0], args[1:]...); got != want {
			t.Errorf("%s\n got %q\nwant %q", cmd, got, want)
		}
	}
	// On a screen: columns that fit, and no escape codes from file names.
	got, _ := run(40, "", "ls")
	if want := "bad?[2Jname  " + blue + "dir" + reset + "/\nbroken@      link@\n"; got != want {
		t.Errorf("on a screen\n got %q\nwant %q", got, want)
	}
}

func TestFiles(t *testing.T) {
	start(t)
	write(t, "a", "text")
	os.Mkdir("d", 0o755)
	step := func(want string, name string, args ...string) {
		t.Helper()
		if got, _ := run(0, "", name, args...); got != want {
			t.Errorf("%s %v: got %q, want %q", name, args, got, want)
		}
	}
	read := func(name, want string) {
		t.Helper()
		if got, err := os.ReadFile(name); string(got) != want || err != nil {
			t.Errorf("%s holds %q, %v", name, got, err)
		}
	}
	step("", "cp", "a", "d")
	read("d/a", "text")
	step("cp: a: source and target are the same file\n", "cp", "a", "./a")
	read("a", "text")
	step("cp: d: copying directories isn't supported\n", "cp", "d", "e")
	step("cp: b: Not a directory\n", "cp", "a", "d/a", "b")
	step("", "mv", "a", "b")
	read("b", "text")
	step("mv: a: No such file or directory\n", "mv", "a", "c")
	step("", "mkdir", "-p", "x/y")
	step("mkdir: cannot create 'x': File exists\n", "mkdir", "x")
	step("", "touch", "new", "b")
	read("b", "text")
	step("", "rm", "-f", "nope")
	step("", "rm", "new")
}

// Everything here stays inside the temporary folders even if remove is broken: "/"
// is only ever passed to protected, which deletes nothing.
func TestRmIsCareful(t *testing.T) {
	start(t)
	os.MkdirAll("d/sub", 0o755)
	write(t, "keep", "")
	os.Symlink("../keep", "d/link")
	home := os.Getenv("HOME")
	write(t, home+"/precious", "")
	os.Symlink(home, "homelink")

	if got, _ := run(0, "", "rm", "d"); got != "rm: cannot remove 'd': Is a directory\n" {
		t.Errorf("without -r: %q", got)
	}
	t.Chdir("d/sub")
	for _, p := range []string{".", "..", home, home + "/", home + "/./"} {
		if got, status := run(0, "", "rm", "-rf", p); status != 1 || !strings.Contains(got, "refusing") {
			t.Errorf("rm -rf %s: %q (%d)", p, got, status)
		}
	}
	if _, err := os.Stat(home + "/precious"); err != nil {
		t.Error("home was emptied")
	}
	if root, _ := os.Stat("/"); !protected(root) {
		t.Error("/ is not protected")
	}

	t.Chdir("../..")
	run(0, "", "rm", "-r", "d", "homelink")
	if _, err := os.Lstat("d"); err == nil {
		t.Error("d is still there")
	}
	for _, p := range []string{"keep", home + "/precious"} { // only links to these were deleted
		if _, err := os.Stat(p); err != nil {
			t.Errorf("deleting a link deleted its target: %v", err)
		}
	}
}

func TestTee(t *testing.T) {
	start(t)
	write(t, "b", "old\n")
	if got, _ := run(0, "hi\n", "tee", "a"); got != "hi\n" {
		t.Errorf("got %q", got)
	}
	run(0, "hi\n", "tee", "-a", "b")
	a, _ := os.ReadFile("a")
	b, _ := os.ReadFile("b")
	if string(a) != "hi\n" || string(b) != "old\nhi\n" {
		t.Errorf("files hold %q and %q", a, b)
	}
}

// cat must pass input on at once, or `slow-program | cat` looks stuck.
func TestCatDoesNotWait(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go runCat(&call{name: "cat", in: inR, out: bufio.NewWriter(outW), err: io.Discard})
	go inW.Write([]byte("now\n"))
	buf := make([]byte, 10)
	if n, _ := outR.Read(buf); string(buf[:n]) != "now\n" {
		t.Errorf("got %q", buf[:n])
	}
	inW.Close()
}

func TestMemoryLimit(t *testing.T) {
	old := maxHeld
	maxHeld = 1000
	t.Cleanup(func() { maxHeld = old })
	for name, in := range map[string]string{"one long line": strings.Repeat("x", 5000), "many lines": strings.Repeat("x\n", 500), "both": "a\n" + strings.Repeat("x", 5000)} {
		if got, status := run(0, in, "sort"); got != "sort: -: not enough memory for this input\n" || status != 1 {
			t.Errorf("%s: %.80q (%d)", name, got, status)
		}
	}
	if got, _ := run(0, strings.Repeat("x\n", 5000), "uniq"); got != "x\n" { // needs no memory
		t.Errorf("uniq: %.80q", got)
	}
}
