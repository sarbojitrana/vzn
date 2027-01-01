package editor

import (
	"io"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

type code int

const (
	keyNone code = iota
	keyText
	keyEnter
	keyTab
	keyInterrupt
	keyEscape
	keyLeft
	keyRight
	keyUp
	keyDown
	keyHome
	keyEnd
	keyWordLeft
	keyWordRight
	keyBackspace
	keyDelete
	keyCutWord // back to a space, as Ctrl-W does
	keyCutWordBack
	keyCutWordRight
	keyCutStart
	keyCutEnd
	keyClear
	keySearch
)

type key struct {
	code code
	text string // for keyText
	ctrl bool   // keyDelete from Ctrl-D, which can also mean the end of input
}

// keyboard is where keys come from.
type keyboard interface {
	io.ByteReader
	// waiting reports whether there is more to read, waiting up to d for it.
	waiting(d time.Duration) bool
}

// terminal reads one byte at a time. Anything typed early must stay in the
// terminal, for the program that the line starts.
type terminal struct{ file *os.File }

func (t *terminal) ReadByte() (byte, error) {
	var b [1]byte
	_, err := io.ReadFull(t.file, b[:])
	return b[0], err
}

func (t *terminal) waiting(d time.Duration) bool {
	fds := []unix.PollFd{{Fd: int32(t.file.Fd()), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, int(d.Milliseconds()))
	return err == nil && n > 0
}

var controls = map[byte]code{
	1: keyHome, 2: keyLeft, 3: keyInterrupt, 5: keyEnd, 6: keyRight, 8: keyBackspace, 9: keyTab,
	10: keyEnter, 11: keyCutEnd, 12: keyClear, 13: keyEnter, 14: keyDown, 16: keyUp, 18: keySearch,
	21: keyCutStart, 23: keyCutWord, 127: keyBackspace,
}

func readKey(in keyboard) (key, error) {
	b, err := in.ReadByte()
	switch {
	case err != nil:
		return key{}, err
	case b == 4:
		return key{code: keyDelete, ctrl: true}, nil
	case b == 27:
		return readEscape(in)
	case b < ' ' || b == 127:
		return key{code: controls[b]}, nil
	case b < utf8.RuneSelf:
		return key{code: keyText, text: string(rune(b))}, nil
	}
	char := []byte{b}
	for !utf8.FullRune(char) {
		if b, err = in.ReadByte(); err != nil {
			return key{}, err
		}
		char = append(char, b)
	}
	r, _ := utf8.DecodeRune(char)
	if r == utf8.RuneError || unicode.IsControl(r) {
		return key{}, nil
	}
	return key{code: keyText, text: string(r)}, nil
}

// Long enough for the rest of an arrow key to arrive over a network.
const escapeWait = 50 * time.Millisecond

var sequences = map[string]code{
	"A": keyUp, "B": keyDown, "C": keyRight, "D": keyLeft, "H": keyHome, "F": keyEnd,
	"1~": keyHome, "7~": keyHome, "4~": keyEnd, "8~": keyEnd, "3~": keyDelete,
	"1;5C": keyWordRight, "1;5D": keyWordLeft, "1;3C": keyWordRight, "1;3D": keyWordLeft,
	"3;5~": keyCutWordRight,
}

func readEscape(in keyboard) (key, error) {
	if !in.waiting(escapeWait) {
		return key{code: keyEscape}, nil
	}
	b, err := in.ReadByte()
	if err != nil {
		return key{}, err
	}
	switch b { // Alt and a letter
	case 'b':
		return key{code: keyWordLeft}, nil
	case 'f':
		return key{code: keyWordRight}, nil
	case 'd':
		return key{code: keyCutWordRight}, nil
	case 127, 8:
		return key{code: keyCutWordBack}, nil
	case '[', 'O':
	default:
		return key{}, nil
	}
	seq := ""
	for {
		if b, err = in.ReadByte(); err != nil {
			return key{}, err
		}
		seq += string(rune(b))
		if b >= '@' && b <= '~' || len(seq) > 32 { // the last byte of a sequence
			break
		}
	}
	if seq == "200~" {
		return readPaste(in)
	}
	return key{code: sequences[seq]}, nil
}

// readPaste returns pasted text as one piece, so that a newline in it doesn't run
// anything. People should see what they pasted first.
func readPaste(in keyboard) (key, error) {
	const end = "\x1b[201~"
	var text []byte
	for !strings.HasSuffix(string(text[max(0, len(text)-len(end)):]), end) {
		b, err := in.ReadByte()
		if err != nil {
			return key{}, err
		}
		text = append(text, b)
	}
	s := strings.ToValidUTF8(string(text[:len(text)-len(end)]), "")
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
	return key{code: keyText, text: strings.TrimRight(s, "\n")}, nil
}
