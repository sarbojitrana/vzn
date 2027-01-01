package syntax

import (
	"fmt"
	"strings"
	"testing"
)

// show prints a parse compactly: 'quoted' parts, $vars, and <op target>.
func show(items []Item) string {
	word := func(w Word) string {
		var b strings.Builder
		for _, p := range w {
			text := p.Text
			if p.Var {
				text = "$" + text
			}
			if p.Quoted {
				text = "'" + text + "'"
			}
			b.WriteString(text)
		}
		return b.String()
	}
	var out []string
	for i, it := range items {
		if i > 0 {
			out = append(out, it.Op)
		}
		for j, c := range it.Pipeline {
			if j > 0 {
				out = append(out, "|")
			}
			for _, a := range c.Assigns {
				out = append(out, a.Name+":="+word(a.Value))
			}
			for _, a := range c.Args {
				out = append(out, word(a))
			}
			for _, r := range c.Redirects {
				out = append(out, fmt.Sprintf("<%s %s>", r.Op, word(r.Target)))
			}
		}
	}
	return strings.Join(out, " ")
}

func TestParse(t *testing.T) {
	for _, tt := range []struct{ src, want string }{
		{"", ""},
		{"  # just a comment", ""},
		{"ls -l  projects", "ls -l projects"},
		{"a|b|c", "a | b | c"},
		{"a && b || c; d", "a && b || c ; d"},
		{"a;", "a"},
		{"a\n\nb\n", "a ; b"},
		{"a |\n b", "a | b"},
		{"echo a#b # c", "echo a#b"},
		{`echo 'a b' "c d" e\ f`, `echo 'a b' 'c d' e' 'f`},
		{`echo '$HOME' "$HOME" $HOME`, `echo '$HOME' '''$HOME' $HOME`},
		{`echo "" x`, `echo '' x`},
		{`echo "a\"b\n"`, `echo 'a"b\n'`},
		{`echo ${A}b $?`, `echo $Ab $?`},
		{`echo $ 5$`, `echo '$' 5'$'`},
		{`"$HOME"/*.md`, `'''$HOME'/*.md`},
		{"a > f 2>&1", "a <> f> <2>&1 >"},
		{"a <in >>out 2>err", "a << in> <>> out> <2> err>"},
		{"echo 2>f", "echo <2> f>"},
		{"echo a2>f", "echo a2 <> f>"}, // as in bash, only a separate 2 is a descriptor
		{"A=1 B='x y' cmd C=3", "A:=1 B:='x y' cmd C=3"},
		{"A=", "A:="},
		{"'A'=1", "'A'=1"},
		{"1A=1", "1A=1"},
	} {
		items, err := Parse(tt.src)
		if err != nil {
			t.Errorf("Parse(%q): %v", tt.src, err)
		} else if got := show(items); got != tt.want {
			t.Errorf("Parse(%q)\n got %s\nwant %s", tt.src, got, tt.want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, tt := range []struct{ src, want string }{
		{"| a", "near '|'"},
		{"a |", "nothing after '|'"},
		{"a | | b", "near '|'"},
		{"a &&", "nothing after '&&'"},
		{"a && && b", "near '&&'"},
		{"; a", "near ';'"},
		{"a >", "file name after '>'"},
		{"a > | b", "file name after '>'"},
		{"echo 'a", "missing closing '"},
		{`echo "a`, `missing closing "`},
		{`echo a\`, `nothing after '\'`},
		{"echo ${A", "missing closing }"},
		{"echo ${A:-b}", "bad substitution"},
		{"echo $(ls)", "command substitution"},
		{"echo \"`ls`\"", "command substitution"},
		{"a &", "background jobs"},
		{"(a)", "subshells"},
		{"cat << EOF", "here-documents"},
	} {
		if _, err := Parse(tt.src); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("Parse(%q) error = %v, want one containing %q", tt.src, err, tt.want)
		}
	}
}

// The parser sees raw input from strangers, so it must never panic or hang.
func FuzzParse(f *testing.F) {
	for _, s := range []string{`a "b$C" | d > e`, "A=1 b && c || d; e", `\`, "${", "2>&1", "a\n|"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { Parse(s) })
}
