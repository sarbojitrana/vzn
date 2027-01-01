package tools

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sarbojitrana/vzn/internal/reason"
)

func runClear(c *call) int { c.printf("\x1b[H\x1b[2J\x1b[3J"); return 0 }

func runDate(c *call) int { c.printf("%s\n", time.Now().Format(time.UnixDate)); return 0 }

func runEnv(c *call) int {
	env := os.Environ()
	slices.Sort(env)
	for _, kv := range env {
		c.printf("%s\n", kv)
	}
	return 0
}

func runWhoami(c *call) int {
	u, err := user.Current()
	if err != nil {
		return c.fail("%v", err)
	}
	c.printf("%s\n", u.Username)
	return 0
}

func runSeq(c *call) int {
	if len(c.args) < 1 || len(c.args) > 2 {
		return c.usage(errors.New("expected one or two numbers"))
	}
	nums := []int{1}
	for _, a := range c.args {
		n, err := strconv.Atoi(a)
		if err != nil {
			return c.fail("'%s': not a whole number", a)
		}
		nums = append(nums, n)
	}
	first, last := nums[len(nums)-2], nums[len(nums)-1]
	for i := first; i <= last; i++ {
		if _, err := fmt.Fprintln(c.out, i); err != nil || i == last { // stop before i++ can overflow
			break
		}
	}
	return 0
}

// stream passes input on as it arrives, rather than when a buffer fills up.
func (c *call) stream(r io.Reader, fn func([]byte) error) error {
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if err := fn(buf[:n]); err != nil {
				return err
			}
			c.out.Write(buf[:n])
			if err := c.out.Flush(); err != nil {
				return err
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func runCat(c *call) int {
	f, names, err := c.parse("n", "")
	if err != nil {
		return c.usage(err)
	}
	n := 0
	return c.eachInput(names, func(_ string, r io.Reader) error {
		if !f.has('n') {
			return c.stream(r, func([]byte) error { return nil })
		}
		return eachLine(r, func(line string) bool {
			n++
			c.printf("%6d  %s\n", n, line)
			return true
		})
	})
}

func runTee(c *call) int {
	f, names, err := c.parse("a", "")
	if err != nil {
		return c.usage(err)
	}
	mode := os.O_TRUNC
	if f.has('a') {
		mode = os.O_APPEND
	}
	status := 0
	files := map[string]*os.File{}
	for _, name := range names {
		file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|mode, 0o666)
		if err != nil {
			status = c.fail("%s: %s", name, reason.Of(err))
			continue
		}
		defer file.Close()
		files[name] = file
	}
	err = c.stream(c.in, func(data []byte) error {
		for name, file := range files {
			if _, err := file.Write(data); err != nil {
				status = c.fail("%s: %s", name, reason.Of(err))
				delete(files, name) // keep going with the others
			}
		}
		return nil
	})
	if err != nil {
		return c.fail("%s", reason.Of(err))
	}
	return status
}

// countFlag reads the line count for head and tail, including the old `-5` form.
func (c *call) countFlag() (int, []string, error) {
	if len(c.args) > 0 {
		if a := c.args[0]; len(a) > 1 && a[0] == '-' && a[1] >= '0' && a[1] <= '9' {
			c.args = append([]string{"-n", a[1:]}, c.args[1:]...)
		}
	}
	f, names, err := c.parse("", "n")
	if err != nil || !f.has('n') {
		return 10, names, err
	}
	n, err := strconv.Atoi(f['n'])
	if err != nil || n < 0 {
		return 0, nil, fmt.Errorf("'%s': not a valid count", f['n'])
	}
	return n, names, nil
}

func runHead(c *call) int {
	n, names, err := c.countFlag()
	if err != nil {
		return c.usage(err)
	}
	return c.withTitles(names, func(r io.Reader) error {
		left := n
		if left == 0 {
			return nil
		}
		return eachLine(r, func(line string) bool {
			c.printf("%s\n", line)
			left--
			return left > 0
		})
	})
}

func runTail(c *call) int {
	n, names, err := c.countFlag()
	if err != nil {
		return c.usage(err)
	}
	return c.withTitles(names, func(r io.Reader) error {
		var last []string
		err := eachLine(r, func(line string) bool {
			last = append(last, line)
			if len(last) >= 2*n+1024 { // trimmed in batches, so it isn't copied for every line
				last = slices.Clone(last[len(last)-n:])
			}
			return true
		})
		for _, line := range last[max(0, len(last)-n):] {
			c.printf("%s\n", line)
		}
		return err
	})
}

func (c *call) withTitles(names []string, fn func(io.Reader) error) int {
	first := true
	return c.eachInput(names, func(name string, r io.Reader) error {
		if len(names) > 1 {
			if !first {
				c.printf("\n")
			}
			c.printf("==> %s <==\n", name)
			first = false
		}
		return fn(r)
	})
}

func runGrep(c *call) int {
	f, args, err := c.parse("cEFilnrRvwH", "e")
	if err != nil {
		return c.usage(err)
	}
	pattern, ok := f['e']
	if !ok {
		if len(args) == 0 {
			return c.usage(errors.New("missing pattern"))
		}
		pattern, args = args[0], args[1:]
	}
	if f.has('F') {
		pattern = regexp.QuoteMeta(pattern)
	}
	if f.has('w') {
		pattern = `\b(?:` + pattern + `)\b`
	}
	if f.has('i') {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		c.fail("not a valid pattern: %v", err)
		return 2
	}

	g := &grep{call: c, flags: f, re: re}
	recursive := f.has('r') || f.has('R')
	g.showName = len(args) > 1 || recursive || f.has('H')
	failed := 0
	if !recursive {
		failed = c.eachInput(args, g.search)
	} else {
		if len(args) == 0 {
			args = []string{"."}
		}
		for _, root := range args {
			failed = max(failed, c.walk(root, func(path string, d fs.DirEntry) {
				if d.Type().IsRegular() && c.eachInput([]string{path}, g.search) != 0 {
					failed = 1
				}
			}))
		}
	}
	switch {
	case failed != 0:
		return 2
	case !g.found:
		return 1
	}
	return 0
}

type grep struct {
	*call
	flags    flags
	re       *regexp.Regexp
	showName bool
	found    bool
}

func (g *grep) search(name string, r io.Reader) error {
	br := bufio.NewReader(r)
	start, _ := br.Peek(1024)
	binary := bytes.IndexByte(start, 0) >= 0
	prefix := ""
	if g.showName {
		prefix = g.colour(blue, g.shown(name)) + ":"
	}
	count, number := 0, 0
	err := eachLine(br, func(line string) bool {
		number++
		if g.re.MatchString(line) == g.flags.has('v') {
			return true
		}
		count++
		g.found = true
		switch {
		case g.flags.has('l'):
			g.printf("%s\n", g.shown(name))
			return false
		case g.flags.has('c'):
			return true
		case binary:
			g.printf("%s: binary file matches\n", g.shown(name))
			return false
		}
		if g.terminal && !g.flags.has('v') {
			line = g.re.ReplaceAllStringFunc(line, func(m string) string {
				if m == "" {
					return m
				}
				return red + m + reset
			})
		}
		if g.flags.has('n') {
			g.printf("%s%d:%s\n", prefix, number, line)
		} else {
			g.printf("%s%s\n", prefix, line)
		}
		return true
	})
	if err == nil && g.flags.has('c') && !g.flags.has('l') {
		g.printf("%s%d\n", prefix, count)
	}
	return err
}

func runWc(c *call) int {
	f, names, err := c.parse("lwc", "")
	if err != nil {
		return c.usage(err)
	}
	if len(f) == 0 {
		f = flags{'l': "", 'w': "", 'c': ""}
	}
	show := func(counts [3]int, name string) {
		var cols []string
		for i, flag := range []byte("lwc") {
			if !f.has(flag) {
				continue
			}
			if len(f) == 1 {
				cols = append(cols, strconv.Itoa(counts[i]))
			} else {
				cols = append(cols, fmt.Sprintf("%7d", counts[i]))
			}
		}
		if name != "-" {
			cols = append(cols, c.shown(name))
		}
		c.printf("%s\n", strings.Join(cols, " "))
	}
	var total [3]int
	status := c.eachInput(names, func(name string, r io.Reader) error {
		var n [3]int
		br := bufio.NewReader(r)
		inWord := false
		for {
			b, err := br.ReadByte()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			n[2]++
			space := b == ' ' || b >= '\t' && b <= '\r'
			if b == '\n' {
				n[0]++
			}
			if !space && !inWord {
				n[1]++
			}
			inWord = !space
		}
		for i := range total {
			total[i] += n[i]
		}
		show(n, name)
		return nil
	})
	if len(names) > 1 {
		show(total, "total")
	}
	return status
}

func runSort(c *call) int {
	f, names, err := c.parse("fnru", "")
	if err != nil {
		return c.usage(err)
	}
	all, status := c.allLines(names)
	compare := strings.Compare
	if f.has('f') {
		compare = func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) }
	}
	if f.has('n') {
		text := compare
		compare = func(a, b string) int {
			x, y := leadingNumber(a), leadingNumber(b)
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			case f.has('u'):
				return 0
			}
			return text(a, b)
		}
	}
	slices.SortStableFunc(all, compare)
	if f.has('u') {
		all = slices.CompactFunc(all, func(a, b string) bool { return compare(a, b) == 0 })
	}
	if f.has('r') {
		slices.Reverse(all)
	}
	for _, line := range all {
		c.printf("%s\n", line)
	}
	return status
}

var numberPrefix = regexp.MustCompile(`^\s*-?[0-9]*\.?[0-9]+`)

func leadingNumber(s string) float64 {
	n, _ := strconv.ParseFloat(strings.TrimSpace(numberPrefix.FindString(s)), 64)
	return n
}

func runUniq(c *call) int {
	f, names, err := c.parse("cd", "")
	if err == nil && len(names) > 1 {
		err = errors.New("expected at most one file")
	}
	if err != nil {
		return c.usage(err)
	}
	previous, n := "", 0
	flush := func() {
		if n == 0 || f.has('d') && n == 1 {
			return
		}
		if f.has('c') {
			c.printf("%7d ", n)
		}
		c.printf("%s\n", previous)
	}
	status := c.eachInput(names, func(_ string, r io.Reader) error {
		return eachLine(r, func(line string) bool {
			if n > 0 && line == previous {
				n++
				return true
			}
			flush()
			previous, n = line, 1
			return true
		})
	})
	flush()
	return status
}

func runCut(c *call) int {
	f, names, err := c.parse("", "df")
	if err == nil && !f.has('f') {
		err = errors.New("missing -f")
	}
	if err != nil {
		return c.usage(err)
	}
	delim := "\t"
	if f.has('d') {
		if delim = f['d']; utf8.RuneCountInString(delim) != 1 {
			return c.usage(errors.New("the delimiter must be one character"))
		}
	}
	type span struct{ from, to int }
	var spans []span
	for _, part := range strings.Split(f['f'], ",") {
		from, to, isRange := strings.Cut(part, "-")
		if !isRange {
			to = from
		}
		s := span{1, 1 << 30}
		var err1, err2 error
		if from != "" {
			s.from, err1 = strconv.Atoi(from)
		}
		if to != "" {
			s.to, err2 = strconv.Atoi(to)
		}
		if err1 != nil || err2 != nil || s.from < 1 || from == "" && to == "" {
			return c.usage(fmt.Errorf("'%s': not a valid field list", f['f']))
		}
		spans = append(spans, s)
	}
	return c.eachInput(names, func(_ string, r io.Reader) error {
		return eachLine(r, func(line string) bool {
			fields := strings.Split(line, delim)
			if len(fields) == 1 { // no delimiter: printed whole, as in GNU cut
				c.printf("%s\n", line)
				return true
			}
			var keep []string
			for i, field := range fields {
				if slices.ContainsFunc(spans, func(s span) bool { return i+1 >= s.from && i+1 <= s.to }) {
					keep = append(keep, field)
				}
			}
			c.printf("%s\n", strings.Join(keep, delim))
			return true
		})
	})
}

// charSet expands ranges and \n, \t in a tr argument.
func charSet(s string) ([]rune, error) {
	in := []rune(strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\\`, `\`).Replace(s))
	var out []rune
	for i := 0; i < len(in); i++ {
		if i+2 >= len(in) || in[i+1] != '-' {
			out = append(out, in[i])
			continue
		}
		if in[i+2] < in[i] {
			return nil, fmt.Errorf("'%s': range is backwards", string(in[i:i+3]))
		}
		for r := in[i]; r <= in[i+2]; r++ {
			out = append(out, r)
		}
		i += 2
	}
	return out, nil
}

func runTr(c *call) int {
	f, args, err := c.parse("d", "")
	want := 2
	if f.has('d') {
		want = 1
	}
	if err == nil && len(args) != want {
		err = fmt.Errorf("expected %d set(s)", want)
	}
	if err != nil {
		return c.usage(err)
	}
	from, err := charSet(args[0])
	if err != nil {
		return c.usage(err)
	}
	var to []rune
	if !f.has('d') {
		if to, err = charSet(args[1]); err == nil && len(to) == 0 {
			err = errors.New("the second set is empty")
		}
		if err != nil {
			return c.usage(err)
		}
	}
	mapping := map[rune]rune{}
	for i, r := range from {
		mapping[r] = -1 // deleted
		if to != nil {
			mapping[r] = to[min(i, len(to)-1)]
		}
	}
	in := bufio.NewReader(c.in)
	for {
		r, size, err := in.ReadRune()
		if err == io.EOF {
			return 0
		}
		if err != nil {
			return c.fail("%s", reason.Of(err))
		}
		if r == utf8.RuneError && size == 1 { // not text, so pass the byte on unchanged
			in.UnreadRune()
			b, _ := in.ReadByte()
			c.out.WriteByte(b)
			continue
		}
		if to, ok := mapping[r]; ok {
			r = to
		}
		if r >= 0 {
			c.out.WriteRune(r)
		}
	}
}
