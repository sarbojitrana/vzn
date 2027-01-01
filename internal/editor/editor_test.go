package editor

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/sarbojitrana/vzn/internal/display"
)

// screen is a small terminal: enough to check what a person would see.
type screen struct {
	t             *testing.T
	width, height int
	rows          [][]rune // 0 in a cell covered by the wide character before it
	row, col      int
	wrap          bool // the last column was filled; the next character wraps
	scrolled      int
}

func newScreen(t *testing.T, w, h int) *screen {
	s := &screen{t: t, width: w, height: h}
	for range h {
		s.rows = append(s.rows, s.blank())
	}
	return s
}

func (s *screen) blank() []rune { return []rune(strings.Repeat(" ", s.width)) }

func (s *screen) newline() {
	if s.row++; s.row == s.height {
		s.rows = append(s.rows[1:], s.blank())
		s.row--
		s.scrolled++
	}
}

func (s *screen) Write(p []byte) (int, error) {
	in := bufio.NewReader(strings.NewReader(string(p)))
	for {
		r, _, err := in.ReadRune()
		if err != nil {
			return len(p), nil
		}
		switch {
		case r == '\r':
			s.col, s.wrap = 0, false
		case r == '\n':
			s.newline()
			s.wrap = false
		case r == 27:
			s.escape(in)
		case r < ' ':
			s.t.Errorf("control character %q reached the screen", r)
		default:
			w := display.Width(r)
			if w == 0 {
				continue
			}
			if s.wrap || s.col+w > s.width {
				s.newline()
				s.col, s.wrap = 0, false
			}
			s.rows[s.row][s.col] = r
			if w == 2 {
				s.rows[s.row][s.col+1] = 0
			}
			if s.col += w; s.col == s.width {
				s.col, s.wrap = s.width-1, true
			}
		}
	}
}

func (s *screen) escape(in *bufio.Reader) {
	if b, _ := in.ReadByte(); b == ']' { // a message to the terminal, which shows nothing
		if msg, err := in.ReadString('\a'); err != nil {
			s.t.Errorf("message %q has no end", msg)
		}
		return
	}
	arg, n := "", 0
	for {
		b, _ := in.ReadByte()
		if b >= '@' {
			fmt.Sscan(arg, &n)
			switch {
			case b == 'A':
				s.row, s.wrap = max(0, s.row-max(1, n)), false
			case b == 'C':
				s.col, s.wrap = min(s.width-1, s.col+max(1, n)), false
			case b == 'H':
				s.row, s.col, s.wrap = 0, 0, false
			case b == 'J' && n == 2:
				for i := range s.rows {
					s.rows[i] = s.blank()
				}
			case b == 'J':
				copy(s.rows[s.row][s.col:], s.blank())
				for i := s.row + 1; i < s.height; i++ {
					s.rows[i] = s.blank()
				}
			case b == 'm' || b == 'h' || b == 'l':
			default:
				s.t.Errorf("unexpected sequence %s%c", arg, b)
			}
			return
		}
		arg += string(rune(b))
	}
}

func (s *screen) text() string {
	var lines []string
	for _, r := range s.rows {
		lines = append(lines, strings.TrimRight(strings.ReplaceAll(string(r), "\x00", ""), " "))
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// keys is a keyboard with everything already typed.
type keys struct{ *strings.Reader }

func (k keys) waiting(time.Duration) bool { return k.Len() > 0 }

func newEditor(s *screen, typed string) *Editor {
	return &Editor{in: keys{strings.NewReader(typed)}, out: s, size: func() (int, int) { return s.width, s.height }}
}

const (
	up, down, right, left = "\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D"
	home, end, del        = "\x1b[H", "\x1b[F", "\x1b[3~"
)

func TestEditing(t *testing.T) {
	history := []string{"first", "grep one", "ls", "grep two"}
	for name, tt := range map[string]struct{ typed, want string }{
		"typing":                {"héllo 日本\r", "héllo 日本"},
		"insert in the middle":  {"ac" + left + "b\r", "abc"},
		"home and end":          {"b" + home + "a" + end + "c\r", "abc"},
		"backspace and delete":  {"abcd" + left + "\x7f" + del + "\r", "ab"},
		"backspace at start":    {"a" + home + "\x7f\r", "a"},
		"ctrl-d deletes":        {"ab" + home + "\x04\r", "b"},
		"ctrl-w":                {"cp a/b.c d/e.f\x17\r", "cp a/b.c "},
		"alt-backspace":         {"cp a/b.c\x1b\x7f\r", "cp a/b."},
		"ctrl-u":                {"abc def\x1bb\x15\r", "def"},
		"ctrl-k":                {"abc def\x1bb\x0b\r", "abc "},
		"word right":            {"abc def" + home + "\x1b[1;5C!\r", "abc! def"},
		"alt-d":                 {"abc def" + home + "\x1bd\r", " def"},
		"unknown keys":          {"a\x1b[15~\x1bz\x1b[<0;1;1Mb\x00\r", "ab"},
		"invalid bytes":         {"a\xffb\r", "ab"},
		"up":                    {up + up + "\r", "ls"},
		"up past the oldest":    {up + up + up + up + up + up + "\r", "first"},
		"down to what you had":  {"new" + up + up + down + down + down + "!\r", "new!"},
		"edit an older line":    {up + "!\r", "grep two!"},
		"search":                {"\x12gr\r", "grep two"},
		"search again":          {"\x12gr\x12\r", "grep one"},
		"search, then edit":     {"\x12one" + end + "!\r", "grep one!"},
		"search, then move on":  {"\x12one" + down + "\r", "ls"},
		"search, then cancel":   {"new\x12gr\x03!\r", "new!"},
		"search, wrong letter":  {"\x12onx\x7f\r", "grep one"},
		"search finds nothing":  {"new\x12zzz\r", "new"},
		"paste runs nothing":    {"\x1b[200~a\r\nb\x1b[2J\tc\n\x1b[201~d\r", "a\nb[2J\tcd"},
		"ctrl-l keeps the line": {"ab\x0cc\r", "abc"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEditor(newScreen(t, 20, 10), tt.typed)
			e.History = func() []string { return history }
			if got, err := e.read("$ "); got != tt.want || err != nil {
				t.Errorf("got %q, %v, want %q", got, err, tt.want)
			}
		})
	}
	if strings.Join(history, ",") != "first,grep one,ls,grep two" {
		t.Errorf("editing changed the history: %q", history)
	}
}

func TestEndings(t *testing.T) {
	for typed, want := range map[string]error{"\x04": io.EOF, "abc\x03": ErrInterrupted, "abc": io.EOF} {
		if got, err := newEditor(newScreen(t, 20, 5), typed).read("$ "); got != "" || !errors.Is(err, want) {
			t.Errorf("%q: got %q, %v", typed, got, err)
		}
	}
}

func TestWhatIsOnScreen(t *testing.T) {
	files := func(names ...string) func(string, int) Completion {
		return func(line string, pos int) Completion {
			c := Completion{Start: strings.LastIndex(line[:pos], " ") + 1}
			for _, n := range names {
				c.Items = append(c.Items, Item{Text: n, Show: n, End: " "})
			}
			return c
		}
	}
	for name, tt := range map[string]struct {
		before, typed string
		complete      func(string, int) Completion
		want          string
	}{
		"plain":                    {"", "ls\r", nil, "$ ls"},
		"after a full line":        {"out\r\n", "ls\r", nil, "out\n$ ls"},
		"after an unfinished line": {"out", "ls\r", nil, "out%\n$ ls"},
		"wrapped":                  {"", "abcdefghijkl\r", nil, "$ abcdefgh\nijkl"},
		"exactly full":             {"", "abcdefgh\r", nil, "$ abcdefgh"},
		"ctrl-c":                   {"", "abc" + home + "\x03", nil, "$ abc^C"},
		"newline in a paste":       {"", "\x1b[200~a\nb\x1b[201~\r", nil, "$ a⏎b"},
		"one completion":           {"", "x a\t!\r", files("abc"), "$ x abc !"},
		"shared start":             {"", "x a\t!\r", files("abcd", "abce"), "$ x abc!"},
		"list":                     {"", "x ab\t!\r", files("ab1", "ab2", "ab3"), "$ x ab\nab1  ab3\nab2\n$ x ab!"},
		"nothing to complete":      {"", "x\t!\r", files(), "$ x!"},
		"unsafe names": {"", "x\t\r", func(string, int) Completion {
			return Completion{0, []Item{{Text: "x1", Show: "x1\x1b"}, {Text: "x2", Show: "x2"}}[:]}
		}, "$ x\nx1?  x2\n$ x"},
		"half of an escaped letter": {"", "a\t\r", files(`a\ b`, `a\'c`), "$ a\na\\ b\na\\'c\n$ a"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newScreen(t, 10, 12)
			io.WriteString(s, tt.before)
			e := newEditor(s, tt.typed)
			e.Complete = tt.complete
			e.read("$ ")
			if got := s.text(); got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}

	s := newScreen(t, 20, 6)
	e := newEditor(s, "\t\r")
	e.Complete = func(string, int) Completion {
		var c Completion
		for i := range 500 {
			c.Items = append(c.Items, Item{Text: fmt.Sprint(i), Show: fmt.Sprint(i)})
		}
		return c
	}
	e.read("$ ")
	if got := s.text(); !strings.Contains(got, "500 in all") {
		t.Errorf("a long list:\n%s", got)
	}
}

// After any keys at all, the screen must show exactly the prompt and the line, with
// the cursor in the right place, and leave what was above untouched.
func TestRandomKeysDrawCorrectly(t *testing.T) {
	pool := []string{"a", "b", " ", "é", "日", "👍", "e\u0301", left, left, right, up, down, home, end, del, "\x7f", "\x17", "\x15", "\x1bb", "\x1bf", "\x1b[200~x\ny\x1b[201~"}
	for seed := range uint64(300) {
		rng := rand.New(rand.NewPCG(seed, 0))
		width := 5 + rng.IntN(20)
		s := newScreen(t, width, 60)
		io.WriteString(s, "above\r\n")
		e := newEditor(s, "")
		e.lines = []string{"short", strings.Repeat("long 日 ", 8)}
		e.index, e.prompt = 2, "日$ "
		e.draw()
		typed := ""
		for range 60 {
			k := pool[rng.IntN(len(pool))]
			typed += k
			e.in = keys{strings.NewReader(k)}
			for e.in.waiting(0) {
				got, err := readKey(e.in)
				if err != nil {
					t.Fatal(err)
				}
				e.edit(got)
			}
			if len(e.buf) > 300 {
				break // more than this screen holds
			}
			e.draw()

			want := newScreen(t, width, 60)
			io.WriteString(want, "above\r\n"+e.prompt)
			write := func(runes []rune) {
				for _, r := range runes {
					io.WriteString(want, string(shown(r)))
				}
			}
			write(e.buf[:e.pos])
			row, col := want.row, want.col
			if want.wrap {
				row, col = row+1, 0
			}
			write(e.buf[e.pos:])
			if s.text() != want.text() || s.row != row || s.col != col {
				t.Fatalf("seed %d, width %d, after %q\ncursor %d,%d want %d,%d\ngot\n%s\nwant\n%s",
					seed, width, typed, s.row, s.col, row, col, s.text(), want.text())
			}
		}
	}
}

func FuzzKeys(f *testing.F) {
	f.Add("abc" + left + "\x1b[200~x\x1b[201~\t\x12a\r")
	f.Fuzz(func(t *testing.T, typed string) {
		e := newEditor(newScreen(t, 7, 5), typed)
		e.History = func() []string { return []string{"one", "two"} }
		e.Complete = func(_ string, pos int) Completion { return Completion{pos, []Item{{Text: "x"}, {Text: "y"}}} }
		e.read("$ ")
	})
}
