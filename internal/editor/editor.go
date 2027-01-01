// Package editor reads a line from a terminal, with editing, history and completion.
package editor

import (
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/sarbojitrana/vzn/internal/display"
)

// ErrInterrupted means that Ctrl-C was pressed.
var ErrInterrupted = errors.New("interrupted")

// Editor reads lines. Set the two functions before using it; either may be nil.
type Editor struct {
	// History returns earlier lines, oldest first.
	History func() []string
	// Complete returns what could go at pos, a byte offset in line.
	Complete func(line string, pos int) Completion

	file *os.File
	in   keyboard
	out  io.Writer
	size func() (width, height int)

	prompt string
	buf    []rune
	pos    int // cursor, as an index into buf
	row    int // the cursor's row on screen, counted from the prompt's first

	lines []string // history for this line
	index int      // the line being shown; len(lines) is the new one
	draft []rune   // the new line, while an older one is shown
}

// Completion is a set of ways to replace line[Start:pos].
type Completion struct {
	Start int
	Items []Item
}

type Item struct {
	Text string // what to insert
	End  string // also inserted if this is the only item, such as a closing quote
	Show string // the name to list
}

func New(in, out *os.File) *Editor {
	return &Editor{
		file: in, in: &terminal{in}, out: out,
		size: func() (int, int) {
			w, h, err := term.GetSize(int(out.Fd()))
			if err != nil || w < 1 || h < 1 {
				return 80, 24
			}
			return w, h
		},
	}
}

const (
	pasteOn  = "\x1b[?2004h" // asks the terminal to mark pasted text
	pasteOff = "\x1b[?2004l"

	promptStart = "\x1b]133;A\a" // tells the terminal that a prompt starts here
)

// ReadLine shows the prompt and returns the line. It returns io.EOF for Ctrl-D on
// an empty line, and ErrInterrupted for Ctrl-C.
func (e *Editor) ReadLine(prompt string) (string, error) {
	old, err := term.MakeRaw(int(e.file.Fd()))
	if err != nil {
		return "", err
	}
	defer term.Restore(int(e.file.Fd()), old)
	io.WriteString(e.out, pasteOn)
	defer io.WriteString(e.out, pasteOff)
	return e.read(prompt)
}

func (e *Editor) read(prompt string) (string, error) {
	e.prompt, e.buf, e.pos, e.row, e.draft = display.Clean(prompt), nil, 0, 0, nil
	e.lines = nil
	if e.History != nil {
		e.lines = e.History()
	}
	e.index = len(e.lines)

	// If the last program's output didn't end with a newline, the cursor isn't at
	// the left. The spaces then run onto a new line, which leaves that output, and a
	// mark, in place. Otherwise they fit exactly, and the prompt covers the mark.
	w, _ := e.size()
	io.WriteString(e.out, "\x1b[7m%\x1b[0m"+strings.Repeat(" ", w-1)+"\r"+promptStart)
	e.draw()

	for {
		k, err := readKey(e.in)
		if err != nil {
			return "", err
		}
		if k.code == keySearch {
			if k, err = e.search(); err != nil {
				return "", err
			}
		}
		switch k.code {
		case keyEnter:
			e.finish("")
			return string(e.buf), nil
		case keyInterrupt:
			e.finish("^C")
			return "", ErrInterrupted
		case keyDelete:
			if k.ctrl && len(e.buf) == 0 {
				e.finish("")
				return "", io.EOF
			}
		}
		e.edit(k)
		if !e.in.waiting(0) { // a paste or a held key is drawn once, at the end
			e.draw()
		}
	}
}

// finish leaves the whole line on screen and moves below it.
func (e *Editor) finish(mark string) {
	e.pos = len(e.buf)
	e.draw()
	io.WriteString(e.out, mark+"\r\n")
}

func (e *Editor) edit(k key) {
	switch k.code {
	case keyText:
		e.insert(k.text)
	case keyLeft:
		e.pos = max(0, e.pos-1)
	case keyRight:
		e.pos = min(len(e.buf), e.pos+1)
	case keyHome:
		e.pos = 0
	case keyEnd:
		e.pos = len(e.buf)
	case keyWordLeft:
		e.pos = e.wordLeft(isWord)
	case keyWordRight:
		e.pos = e.wordRight()
	case keyBackspace:
		e.cut(max(0, e.pos-1), e.pos)
	case keyDelete:
		e.cut(e.pos, min(len(e.buf), e.pos+1))
	case keyCutWord:
		e.cut(e.wordLeft(func(r rune) bool { return !unicode.IsSpace(r) }), e.pos)
	case keyCutWordBack:
		e.cut(e.wordLeft(isWord), e.pos)
	case keyCutWordRight:
		e.cut(e.pos, e.wordRight())
	case keyCutStart:
		e.cut(0, e.pos)
	case keyCutEnd:
		e.cut(e.pos, len(e.buf))
	case keyUp:
		e.recall(e.index - 1)
	case keyDown:
		e.recall(e.index + 1)
	case keyClear:
		io.WriteString(e.out, "\x1b[H\x1b[2J")
		e.row = 0
	case keyTab:
		e.complete()
	}
}

func (e *Editor) insert(text string) {
	added := []rune(text)
	e.buf = append(e.buf[:e.pos:e.pos], append(added, e.buf[e.pos:]...)...)
	e.pos += len(added)
}

func (e *Editor) cut(from, to int) {
	e.buf = append(e.buf[:from:from], e.buf[to:]...)
	e.pos = from
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func (e *Editor) wordLeft(in func(rune) bool) int {
	p := e.pos
	for p > 0 && !in(e.buf[p-1]) {
		p--
	}
	for p > 0 && in(e.buf[p-1]) {
		p--
	}
	return p
}

func (e *Editor) wordRight() int {
	p := e.pos
	for p < len(e.buf) && !isWord(e.buf[p]) {
		p++
	}
	for p < len(e.buf) && isWord(e.buf[p]) {
		p++
	}
	return p
}

// recall shows a line from the history, or the new line again after the last one.
func (e *Editor) recall(index int) {
	if index < 0 || index > len(e.lines) {
		return
	}
	if e.index == len(e.lines) {
		e.draft = e.buf
	}
	if e.index = index; index == len(e.lines) {
		e.buf = e.draft
	} else {
		e.buf = []rune(e.lines[index])
	}
	e.pos = len(e.buf)
}

// search finds older lines as you type, after Ctrl-R. It returns the key that ended
// it, to be handled as usual: Enter runs the line that was found.
func (e *Editor) search() (key, error) {
	prompt, buf, pos := e.prompt, e.buf, e.pos
	defer func() { e.prompt = prompt }()
	query := ""
	at := len(e.lines)
	find := func(from int) {
		for i := min(from, len(e.lines)-1); i >= 0; i-- {
			if j := strings.Index(e.lines[i], query); j >= 0 {
				at, e.buf = i, []rune(e.lines[i])
				e.pos = utf8.RuneCountInString(e.lines[i][:j])
				return
			}
		}
	}
	for {
		e.prompt = "(search) " + display.Clean(query) + ": "
		if query != "" && !strings.Contains(string(e.buf), query) {
			e.prompt = "(not found) " + display.Clean(query) + ": "
		}
		e.draw()
		k, err := readKey(e.in)
		if err != nil {
			return k, err
		}
		switch k.code {
		case keyText:
			query += k.text
			find(at)
		case keyBackspace:
			_, size := utf8.DecodeLastRuneInString(query)
			query = query[:len(query)-size]
			if at = len(e.lines); query == "" {
				e.buf, e.pos = buf, pos
			} else {
				find(at)
			}
		case keySearch:
			if query != "" {
				find(at - 1)
			}
		case keyInterrupt, keyEscape: // back to what was there before
			e.buf, e.pos = buf, pos
			return key{}, nil
		default:
			if at < len(e.lines) && query != "" {
				e.index = at
				e.draft = buf
			}
			return k, nil
		}
	}
}

func (e *Editor) complete() {
	if e.Complete == nil {
		return
	}
	before := string(e.buf[:e.pos])
	c := e.Complete(string(e.buf), len(before))
	if len(c.Items) == 0 {
		return
	}
	text := c.Items[0].Text
	if len(c.Items) == 1 {
		text += c.Items[0].End
	}
	for _, it := range c.Items[1:] {
		text = commonPrefix(text, it.Text)
	}
	typed := before[c.Start:]
	if len(c.Items) == 1 || len(text) > len(typed) {
		e.cut(utf8.RuneCountInString(before[:c.Start]), e.pos)
		e.insert(text)
		return
	}
	e.list(c.Items)
}

func commonPrefix(a, b string) string {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	for n > 0 && n < len(a) && !utf8.RuneStart(a[n]) {
		n--
	}
	a = a[:n]
	// Don't keep half of an escaped character.
	if slashes := len(a) - len(strings.TrimRight(a, `\`)); slashes%2 == 1 {
		a = a[:n-1]
	}
	return a
}

// list shows the possibilities under the line, and the line again below them.
func (e *Editor) list(items []Item) {
	width, height := e.size()
	cells := make([]display.Cell, len(items))
	for i, it := range items {
		show := display.Clean(it.Show)
		cells[i] = display.Cell{Text: show, Width: display.WidthOf(show)}
	}
	rows := display.Columns(cells, width)
	more := ""
	if most := max(1, height-3); len(rows) > most {
		rows = rows[:most]
		more = "... " + strconv.Itoa(len(items)) + " in all, type more to narrow it down\r\n"
	}
	pos := e.pos
	e.finish("")
	io.WriteString(e.out, strings.Join(rows, "\r\n")+"\r\n"+more)
	e.pos, e.row = pos, 0
}

// shown is how one character of the line appears. Pasted text may contain newlines
// and tabs, which would upset the cursor.
func shown(r rune) rune {
	switch {
	case r == '\n':
		return '⏎'
	case r == '\t':
		return ' '
	case unicode.IsControl(r):
		return '?'
	}
	return r
}

// draw shows the prompt and the line, and puts the cursor in its place.
func (e *Editor) draw() {
	width, _ := e.size()
	prompt := []rune(e.prompt)
	text := make([]rune, 0, len(prompt)+len(e.buf))
	text = append(text, prompt...)
	for _, r := range e.buf {
		text = append(text, shown(r))
	}
	row, col := position(text[:len(prompt)+e.pos], width)
	endRow, endCol := position(text, width)

	var b strings.Builder
	move(&b, e.row, 'A')
	b.WriteString("\r\x1b[J") // clear from here down
	b.WriteString(string(text))
	if endCol == 0 && endRow > 0 {
		b.WriteString("\r\n") // terminals wait for another character before wrapping
	}
	move(&b, endRow-row, 'A')
	b.WriteString("\r")
	move(&b, col, 'C')
	io.WriteString(e.out, b.String())
	e.row = row
}

func move(b *strings.Builder, n int, direction byte) {
	if n > 0 {
		b.WriteString("\x1b[" + strconv.Itoa(n) + string(direction))
	}
}

// position is where the cursor ends up after text, given that long lines wrap.
func position(text []rune, width int) (row, col int) {
	for _, r := range text {
		w := display.Width(r)
		if col+w > width { // a wide character that doesn't fit moves down whole
			row, col = row+1, 0
		}
		if col += w; col == width {
			row, col = row+1, 0
		}
	}
	return row, col
}
