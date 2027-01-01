package shell

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sarbojitrana/vzn/internal/vfs"
)

func runCat(c *call) int {
	f, names, err := c.parse("n", "")
	if err != nil {
		return c.usage(err)
	}
	n := 0
	return c.eachInput(names, func(_ string, data []byte) {
		if !f.has('n') {
			c.out.Write(data)
			return
		}
		for _, line := range lines(data) {
			n++
			c.printf("%6d  %s\n", n, line)
		}
	})
}

// countFlag reads the line count for head and tail, including the old `-5` form.
func (c *call) countFlag() (int, []string, error) {
	for i, a := range c.args {
		if len(a) > 1 && a[0] == '-' && a[1] >= '0' && a[1] <= '9' {
			c.args = slices.Concat(c.args[:i], []string{"-n", a[1:]}, c.args[i+1:])
			break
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
	if len(names) == 0 {
		// Reads only what it needs, so the stage before it can stop early.
		r := bufio.NewReader(io.LimitReader(c.in, maxInput))
		for range n {
			line, err := r.ReadString('\n')
			c.printf("%s", line)
			if err != nil {
				break
			}
		}
		return 0
	}
	return c.headTail(names, func(all []string) []string { return all[:min(n, len(all))] })
}

func runTail(c *call) int {
	n, names, err := c.countFlag()
	if err != nil {
		return c.usage(err)
	}
	return c.headTail(names, func(all []string) []string { return all[max(0, len(all)-n):] })
}

func (c *call) headTail(names []string, pick func([]string) []string) int {
	first := true
	return c.eachInput(names, func(name string, data []byte) {
		if len(names) > 1 {
			if !first {
				c.printf("\n")
			}
			c.printf("==> %s <==\n", name)
			first = false
		}
		for _, line := range pick(lines(data)) {
			c.printf("%s\n", line)
		}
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
	// Go's regexp runs in linear time, so a hostile pattern can't hang the server.
	re, err := regexp.Compile(pattern)
	if err != nil {
		c.fail("not a valid pattern: %v", err)
		return 2
	}

	status := 0
	names := args
	if f.has('r') || f.has('R') {
		if len(args) == 0 {
			args = []string{"."}
		}
		names = nil
		for _, root := range args {
			err := c.walk(root, func(name string, info vfs.Info) {
				if !info.Dir {
					names = append(names, name)
				}
			})
			if err != nil {
				c.fail("%s: %v", root, err)
				status = 2
			}
		}
		if len(names) == 0 {
			return max(status, 1)
		}
	}
	showName := len(names) > 1 || f.has('r') || f.has('R') || f.has('H')

	found := false
	if c.eachInput(names, func(name string, data []byte) {
		prefix := ""
		if showName {
			prefix = c.colour(blue, name) + ":"
		}
		count := 0
		for i, line := range lines(data) {
			if re.MatchString(line) == f.has('v') {
				continue
			}
			count++
			found = true
			if f.has('l') {
				c.printf("%s\n", name)
				return
			}
			if f.has('c') {
				continue
			}
			if c.terminal && !f.has('v') {
				line = re.ReplaceAllStringFunc(line, func(m string) string {
					if m == "" {
						return m
					}
					return red + m + reset
				})
			}
			if f.has('n') {
				c.printf("%s%d:%s\n", prefix, i+1, line)
			} else {
				c.printf("%s%s\n", prefix, line)
			}
		}
		if f.has('c') && !f.has('l') {
			c.printf("%s%d\n", prefix, count)
		}
	}) != 0 {
		status = 2
	}
	if status == 0 && !found {
		return 1
	}
	return status
}

func runWc(c *call) int {
	f, names, err := c.parse("lwc", "")
	if err != nil {
		return c.usage(err)
	}
	if len(f) == 0 {
		f = flags{'l': "", 'w': "", 'c': ""}
	}
	show := func(l, w, b int, name string) {
		var cols []string
		for _, col := range []struct {
			flag byte
			n    int
		}{{'l', l}, {'w', w}, {'c', b}} {
			if !f.has(col.flag) {
				continue
			}
			if len(f) == 1 {
				cols = append(cols, strconv.Itoa(col.n))
			} else {
				cols = append(cols, fmt.Sprintf("%6d", col.n))
			}
		}
		if name != "-" {
			cols = append(cols, name)
		}
		c.printf("%s\n", strings.Join(cols, " "))
	}
	var tl, tw, tb int
	status := c.eachInput(names, func(name string, data []byte) {
		l, w, b := strings.Count(string(data), "\n"), len(strings.Fields(string(data))), len(data)
		tl, tw, tb = tl+l, tw+w, tb+b
		show(l, w, b, name)
	})
	if len(names) > 1 {
		show(tl, tw, tb, "total")
	}
	return status
}

func runSort(c *call) int {
	f, names, err := c.parse("fnru", "")
	if err != nil {
		return c.usage(err)
	}
	all, status := c.allLines(names)
	key := func(s string) string { return s }
	if f.has('f') {
		key = strings.ToLower
	}
	cmp := func(a, b string) int { return strings.Compare(key(a), key(b)) }
	if f.has('n') {
		text := cmp
		cmp = func(a, b string) int {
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
	slices.SortStableFunc(all, cmp)
	if f.has('u') {
		all = slices.CompactFunc(all, func(a, b string) bool { return cmp(a, b) == 0 })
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
	all, status := c.allLines(names)
	for i := 0; i < len(all); {
		n := 1
		for i+n < len(all) && all[i+n] == all[i] {
			n++
		}
		if !f.has('d') || n > 1 {
			if f.has('c') {
				c.printf("%7d ", n)
			}
			c.printf("%s\n", all[i])
		}
		i += n
	}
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
	return c.eachInput(names, func(_ string, data []byte) {
		for _, line := range lines(data) {
			fields := strings.Split(line, delim)
			if len(fields) == 1 { // no delimiter: printed whole, as in GNU cut
				c.printf("%s\n", line)
				continue
			}
			var keep []string
			for i, field := range fields {
				if slices.ContainsFunc(spans, func(s span) bool { return i+1 >= s.from && i+1 <= s.to }) {
					keep = append(keep, field)
				}
			}
			c.printf("%s\n", strings.Join(keep, delim))
		}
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
			if len(out) >= 4096 {
				return nil, errors.New("set is too large")
			}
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
	mapping := map[rune]rune{}
	if f.has('d') {
		for _, r := range from {
			mapping[r] = -1 // strings.Map drops negative runes
		}
	} else {
		to, err := charSet(args[1])
		if err == nil && len(to) == 0 {
			err = errors.New("the second set is empty")
		}
		if err != nil {
			return c.usage(err)
		}
		for i, r := range from {
			mapping[r] = to[min(i, len(to)-1)]
		}
	}
	return c.eachInput(nil, func(_ string, data []byte) {
		c.out.WriteString(strings.Map(func(r rune) rune {
			if to, ok := mapping[r]; ok {
				return to
			}
			return r
		}, string(data)))
	})
}

func runTee(c *call) int {
	f, names, err := c.parse("a", "")
	if err != nil {
		return c.usage(err)
	}
	status := 0
	writers := map[string]io.Writer{}
	for _, name := range names {
		w, err := c.FS.Create(c.abs(name), f.has('a'))
		if err != nil {
			status = c.fail("%s: %v", name, err)
			continue
		}
		writers[name] = w
	}
	return max(status, c.eachInput(nil, func(_ string, data []byte) {
		for name, w := range writers {
			if _, err := w.Write(data); err != nil {
				status = c.fail("%s: %v", name, err)
			}
		}
		c.out.Write(data)
	}), status)
}
