// Package syntax turns a command line into a tree. It only describes what was
// typed; expanding variables and running commands is the shell package's job.
//
//	list     = pipeline { ("&&" | "||" | ";") pipeline }
//	pipeline = command { "|" command }
//	command  = { NAME=word } { word | redirect }
package syntax

import (
	"fmt"
	"strings"
)

// Part is a piece of a word. Quoting is recorded per part because `"$HOME"/*.md`
// mixes text that must not be expanded as a pattern with text that must.
type Part struct {
	Text   string // literal text, or the variable's name
	Var    bool
	Quoted bool
}

type Word []Part

type Assign struct {
	Name  string
	Value Word
}

type Redirect struct {
	Op     string // "<", ">", ">>", "2>", "2>>" or "2>&1"
	Target Word   // empty for "2>&1"
}

type Command struct {
	Assigns   []Assign
	Args      []Word
	Redirects []Redirect
}

type Pipeline []Command

// Item is a pipeline and the operator that came before it. Op is ";" for the first.
type Item struct {
	Op       string
	Pipeline Pipeline
}

type token struct {
	op   string // empty for a word
	word Word
}

// Parse returns the items in src, or none if it is blank or only a comment.
func Parse(src string) ([]Item, error) {
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	var items []Item
	op := ";"
	for {
		p.skipNewlines()
		if p.done() {
			if op == "&&" || op == "||" {
				return nil, fmt.Errorf("syntax error: nothing after '%s'", op)
			}
			return items, nil
		}
		pl, err := p.pipeline()
		if err != nil {
			return nil, err
		}
		items = append(items, Item{Op: op, Pipeline: pl})
		if p.done() {
			return items, nil
		}
		op = p.next().op
		if op == "\n" {
			op = ";"
		}
	}
}

type parser struct {
	toks []token
	pos  int
}

func (p *parser) done() bool  { return p.pos >= len(p.toks) }
func (p *parser) next() token { t := p.toks[p.pos]; p.pos++; return t }

func (p *parser) skipNewlines() {
	for !p.done() && p.toks[p.pos].op == "\n" {
		p.pos++
	}
}

func (p *parser) pipeline() (Pipeline, error) {
	var pl Pipeline
	for {
		cmd, err := p.command()
		if err != nil {
			return nil, err
		}
		pl = append(pl, cmd)
		if p.done() || p.toks[p.pos].op != "|" {
			return pl, nil
		}
		p.pos++
		p.skipNewlines()
	}
}

func (p *parser) command() (Command, error) {
	var c Command
	start := p.pos
loop:
	for !p.done() {
		t := p.toks[p.pos]
		switch t.op {
		case "":
			p.pos++
			if name, value, ok := assignment(t.word); ok && len(c.Args) == 0 {
				c.Assigns = append(c.Assigns, Assign{name, value})
			} else {
				c.Args = append(c.Args, t.word)
			}
		case "2>&1":
			p.pos++
			c.Redirects = append(c.Redirects, Redirect{Op: t.op})
		case "<", ">", ">>", "2>", "2>>":
			p.pos++
			if p.done() || p.toks[p.pos].op != "" {
				return c, fmt.Errorf("syntax error: expected a file name after '%s'", t.op)
			}
			c.Redirects = append(c.Redirects, Redirect{Op: t.op, Target: p.next().word})
		default:
			break loop
		}
	}
	if p.pos == start {
		if p.done() {
			return c, fmt.Errorf("syntax error: nothing after '|'")
		}
		op := p.toks[p.pos].op
		if op == "\n" {
			op = "newline"
		}
		return c, fmt.Errorf("syntax error near '%s'", op)
	}
	return c, nil
}

// assignment splits NAME=value. The name and "=" must be unquoted, as in bash.
func assignment(w Word) (string, Word, bool) {
	if len(w) == 0 || w[0].Var || w[0].Quoted {
		return "", nil, false
	}
	name, rest, ok := strings.Cut(w[0].Text, "=")
	if !ok || name == "" || nameLen(name) != len(name) {
		return "", nil, false
	}
	value := Word{}
	if rest != "" {
		value = append(value, Part{Text: rest})
	}
	return name, append(value, w[1:]...), true
}

// nameLen is the length of the variable name at the start of s.
func nameLen(s string) int {
	for i := 0; i < len(s); i++ {
		c := s[i]
		letter := c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !letter && (i == 0 || c < '0' || c > '9') {
			return i
		}
	}
	return len(s)
}

// Longest first, so that ">>" isn't read as two ">".
var operators = []string{"2>&1", "2>>", "&&", "||", ">>", "2>", "|", ";", "<", ">", "\n"}

func lex(src string) ([]token, error) {
	var toks []token
	l := &lexer{src: src}
next:
	for l.pos < len(src) {
		rest := src[l.pos:]
		switch {
		case strings.ContainsRune(" \t\r", rune(rest[0])):
			l.pos++
			continue
		case rest[0] == '#':
			if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
				l.pos += nl
				continue
			}
			return toks, nil
		case strings.HasPrefix(rest, "<<"):
			return nil, unsupported("here-documents (<<)")
		}
		for _, op := range operators {
			if strings.HasPrefix(rest, op) {
				toks = append(toks, token{op: op})
				l.pos += len(op)
				continue next
			}
		}
		switch rest[0] {
		case '&':
			return nil, unsupported("background jobs (&)")
		case '(', ')':
			return nil, unsupported("subshells ( )")
		}
		w, err := l.word()
		if err != nil {
			return nil, err
		}
		toks = append(toks, token{word: w})
	}
	return toks, nil
}

func unsupported(what string) error { return fmt.Errorf("vzn doesn't support %s", what) }

type lexer struct {
	src string
	pos int
	cur Word
}

func (l *lexer) add(text string, quoted bool) {
	if n := len(l.cur); n > 0 && !l.cur[n-1].Var && l.cur[n-1].Quoted == quoted {
		l.cur[n-1].Text += text
		return
	}
	l.cur = append(l.cur, Part{Text: text, Quoted: quoted})
}

func (l *lexer) word() (Word, error) {
	l.cur = Word{}
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch {
		case strings.IndexByte(" \t\r\n|&;<>()", c) >= 0:
			return l.cur, nil
		case c == '\\':
			if l.pos+1 == len(l.src) {
				return nil, fmt.Errorf("syntax error: nothing after '\\'")
			}
			l.add(l.src[l.pos+1:l.pos+2], true)
			l.pos += 2
		case c == '\'':
			end := strings.IndexByte(l.src[l.pos+1:], '\'')
			if end < 0 {
				return nil, fmt.Errorf("syntax error: missing closing '")
			}
			l.add(l.src[l.pos+1:l.pos+1+end], true)
			l.pos += end + 2
		case c == '"':
			if err := l.doubleQuoted(); err != nil {
				return nil, err
			}
		case c == '$':
			if err := l.variable(false); err != nil {
				return nil, err
			}
		case c == '`':
			return nil, unsupported("command substitution")
		default:
			l.add(l.src[l.pos:l.pos+1], false)
			l.pos++
		}
	}
	return l.cur, nil
}

func (l *lexer) doubleQuoted() error {
	l.pos++
	l.add("", true) // so that "" is an empty argument, not a missing one
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch {
		case c == '"':
			l.pos++
			return nil
		case c == '\\' && l.pos+1 < len(l.src) && strings.IndexByte("\"\\$`", l.src[l.pos+1]) >= 0:
			l.add(l.src[l.pos+1:l.pos+2], true)
			l.pos += 2
		case c == '$':
			if err := l.variable(true); err != nil {
				return err
			}
		case c == '`':
			return unsupported("command substitution")
		default:
			l.add(l.src[l.pos:l.pos+1], true)
			l.pos++
		}
	}
	return fmt.Errorf("syntax error: missing closing \"")
}

func (l *lexer) variable(quoted bool) error {
	rest := l.src[l.pos+1:]
	var name string
	switch {
	case strings.HasPrefix(rest, "("):
		return unsupported("command substitution")
	case strings.HasPrefix(rest, "?"):
		name = "?"
		l.pos += 2
	case strings.HasPrefix(rest, "{"):
		end := strings.IndexByte(rest, '}')
		if end < 0 {
			return fmt.Errorf("syntax error: missing closing }")
		}
		name = rest[1:end]
		if name != "?" && (name == "" || nameLen(name) != len(name)) {
			return fmt.Errorf("${%s}: bad substitution", name)
		}
		l.pos += end + 2
	default:
		n := nameLen(rest)
		if n == 0 { // a lone "$" is just text
			l.add("$", true)
			l.pos++
			return nil
		}
		name = rest[:n]
		l.pos += n + 1
	}
	l.cur = append(l.cur, Part{Text: name, Var: true, Quoted: quoted})
	return nil
}
