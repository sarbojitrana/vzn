// Package display works out how text looks on a terminal.
package display

import (
	"strings"
	"unicode"
)

// Width is the number of columns r takes up. Terminals disagree about some emoji
// made of several characters, so those may be off.
func Width(r rune) int {
	switch {
	case r < 0x300:
		return 1
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	case r >= 0x1100 && r <= 0x115f, // Hangul
		r >= 0x2e80 && r <= 0x303e, r >= 0x3041 && r <= 0xa4cf, // CJK and kana
		r >= 0xac00 && r <= 0xd7a3, r >= 0xf900 && r <= 0xfaff,
		r >= 0xfe30 && r <= 0xfe6f, r >= 0xff00 && r <= 0xff60, r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1f64f, r >= 0x1f680 && r <= 0x1f6ff, r >= 0x1f900 && r <= 0x1faff, // emoji
		r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}

// WidthOf is the number of columns s takes up. s must not contain escape codes.
func WidthOf(s string) int {
	n := 0
	for _, r := range s {
		n += Width(r)
	}
	return n
}

// Clean makes text such as a file name safe to show. It may contain codes that
// take over the terminal.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '?'
		}
		return r
	}, s)
}

// Cell is a piece of text for Columns. Width is given because Text may have colours.
type Cell struct {
	Text  string
	Width int
}

// Columns lays cells out as `ls` does: in order down each column, as many columns
// as fit. It returns one string for each row.
func Columns(cells []Cell, width int) []string {
	widest := 0
	for _, c := range cells {
		widest = max(widest, c.Width)
	}
	columns := max(1, width/(widest+2))
	rows := make([]string, (len(cells)+columns-1)/columns)
	for i, c := range cells {
		row := i % len(rows)
		rows[row] += c.Text
		if i+len(rows) < len(cells) { // not the last in its row
			rows[row] += strings.Repeat(" ", widest+2-c.Width)
		}
	}
	return rows
}
