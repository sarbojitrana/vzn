package tools

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/sarbojitrana/vzn/internal/reason"
)

type entry struct {
	name string // as shown
	path string
	info fs.FileInfo
}

func runLs(c *call) int {
	f, paths, err := c.parse("al1", "")
	if err != nil {
		return c.usage(err)
	}
	if len(paths) == 0 {
		paths = []string{"."}
	}
	status := 0
	var files []entry
	var dirs []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil { // a broken link still exists
			info, err = os.Lstat(p)
		}
		if err != nil {
			status = c.fail("%s: %s", p, reason.Of(err))
		} else if info.IsDir() {
			dirs = append(dirs, p)
		} else {
			files = append(files, entry{p, p, info})
		}
	}
	c.list(f, files)
	for i, d := range dirs {
		if len(paths) > 1 {
			if i > 0 || len(files) > 0 {
				c.printf("\n")
			}
			c.printf("%s:\n", c.shown(d))
		}
		entries, err := readDir(d, f.has('a'))
		if err != nil {
			status = c.fail("%s: %s", d, reason.Of(err))
		}
		c.list(f, entries)
	}
	return status
}

func readDir(dir string, all bool) ([]entry, error) {
	found, err := os.ReadDir(dir)
	var out []entry
	for _, e := range found {
		if !all && e.Name()[0] == '.' {
			continue
		}
		if info, err := e.Info(); err == nil { // else deleted since ReadDir
			out = append(out, entry{e.Name(), filepath.Join(dir, e.Name()), info})
		}
	}
	return out, err
}

// label is the name to show, and how wide it is without colour codes.
func (c *call) label(e entry) (string, int) {
	name := c.shown(e.name)
	width := utf8.RuneCountInString(name)
	switch {
	case e.info.IsDir():
		name = strings.TrimSuffix(name, "/")
		return c.colour(blue, name) + "/", utf8.RuneCountInString(name) + 1
	case e.info.Mode()&fs.ModeSymlink != 0:
		return name + "@", width + 1
	}
	return name, width
}

func (c *call) list(f flags, entries []entry) {
	if f.has('l') {
		for _, e := range entries {
			name, _ := c.label(e)
			if target, err := os.Readlink(e.path); err == nil {
				name = c.shown(e.name) + " -> " + c.shown(target)
			}
			c.printf("%-11s %9d %s %s\n", e.info.Mode(), e.info.Size(), e.info.ModTime().Format("2006-01-02 15:04"), name)
		}
		return
	}
	labels, widths, widest := make([]string, len(entries)), make([]int, len(entries)), 0
	for i, e := range entries {
		labels[i], widths[i] = c.label(e)
		widest = max(widest, widths[i])
	}
	columns := 1
	if c.terminal && !f.has('1') {
		columns = max(1, c.width/(widest+2))
	}
	rows := (len(entries) + columns - 1) / columns
	for row := range rows {
		for i := row; i < len(entries); i += rows { // down, then across
			c.printf("%s", labels[i])
			if i+rows < len(entries) {
				c.printf("%*s", widest+2-widths[i], "")
			}
		}
		c.printf("\n")
	}
}

func runTree(c *call) int {
	f, paths, err := c.parse("a", "")
	if err == nil && len(paths) > 1 {
		err = errors.New("expected at most one path")
	}
	if err != nil {
		return c.usage(err)
	}
	root := "."
	if len(paths) > 0 {
		root = paths[0]
	}
	info, err := os.Stat(root)
	if err != nil {
		return c.fail("%s: %s", root, reason.Of(err))
	}
	top, _ := c.label(entry{root, root, info})
	c.printf("%s\n", top)
	status := 0
	var show func(dir, indent string)
	show = func(dir, indent string) {
		entries, err := readDir(dir, f.has('a'))
		if err != nil {
			status = c.fail("%s: %s", dir, reason.Of(err))
		}
		for i, e := range entries {
			branch, below := "├── ", "│   "
			if i == len(entries)-1 {
				branch, below = "└── ", "    "
			}
			name, _ := c.label(e)
			c.printf("%s%s%s\n", indent, branch, name)
			if e.info.IsDir() { // false for links, which could loop
				show(e.path, indent+below)
			}
		}
	}
	if info.IsDir() {
		show(root, "")
	}
	return status
}

// walk calls fn for root and everything under it, without following links.
func (c *call) walk(root string, fn func(path string, d fs.DirEntry)) int {
	status := 0
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			status = c.fail("%s: %s", path, reason.Of(err))
			return nil
		}
		if root == "." && path != "." {
			path = "./" + path // WalkDir drops it, but people expect it
		}
		fn(path, d)
		return nil
	})
	return status
}

func runFind(c *call) int {
	var roots []string
	pattern, kind, fold := "*", "", false
	for i := 0; i < len(c.args); i++ {
		a := c.args[i]
		if !strings.HasPrefix(a, "-") {
			roots = append(roots, a)
			continue
		}
		if a != "-name" && a != "-iname" && a != "-type" {
			return c.usage(fmt.Errorf("unknown option '%s'", a))
		}
		if i++; i == len(c.args) {
			return c.usage(fmt.Errorf("option '%s' needs a value", a))
		}
		if a == "-type" {
			if kind = c.args[i]; kind != "f" && kind != "d" && kind != "l" {
				return c.usage(errors.New("-type must be f, d or l"))
			}
			continue
		}
		pattern, fold = c.args[i], a == "-iname"
	}
	if fold {
		pattern = strings.ToLower(pattern)
	}
	if _, err := filepath.Match(pattern, ""); err != nil {
		return c.fail("'%s': not a valid pattern", pattern)
	}
	if len(roots) == 0 {
		roots = []string{"."}
	}
	status := 0
	for _, root := range roots {
		status = max(status, c.walk(root, func(path string, d fs.DirEntry) {
			name := filepath.Base(path)
			if fold {
				name = strings.ToLower(name)
			}
			matches := kind == "" || kind == "d" && d.IsDir() || kind == "f" && d.Type().IsRegular() ||
				kind == "l" && d.Type()&fs.ModeSymlink != 0
			if ok, _ := filepath.Match(pattern, name); ok && matches {
				c.printf("%s\n", c.shown(path))
			}
		}))
	}
	return status
}

func runTouch(c *call) int {
	_, paths, err := c.operands("", 1, "missing file name")
	if err != nil {
		return c.usage(err)
	}
	status := 0
	for _, p := range paths {
		now := time.Now()
		err := os.Chtimes(p, now, now)
		if errors.Is(err, fs.ErrNotExist) {
			var f *os.File
			if f, err = os.OpenFile(p, os.O_WRONLY|os.O_CREATE, 0o666); err == nil {
				err = f.Close()
			}
		}
		if err != nil {
			status = c.fail("cannot touch '%s': %s", p, reason.Of(err))
		}
	}
	return status
}

func runMkdir(c *call) int {
	f, paths, err := c.operands("p", 1, "missing directory name")
	if err != nil {
		return c.usage(err)
	}
	mkdir := os.Mkdir
	if f.has('p') {
		mkdir = os.MkdirAll
	}
	status := 0
	for _, p := range paths {
		if err := mkdir(p, 0o777); err != nil {
			status = c.fail("cannot create '%s': %s", p, reason.Of(err))
		}
	}
	return status
}

func runRm(c *call) int {
	f, paths, err := c.parse("rRf", "")
	if err == nil && len(paths) == 0 && !f.has('f') {
		err = errors.New("missing file name")
	}
	if err != nil {
		return c.usage(err)
	}
	status := 0
	for _, p := range paths {
		if err := remove(p, f.has('r') || f.has('R')); err != nil && !(f.has('f') && errors.Is(err, fs.ErrNotExist)) {
			status = c.fail("cannot remove '%s': %s", p, reason.Of(err))
		}
	}
	return status
}

var errRefused = errors.New("refusing to delete this folder")

func remove(p string, recursive bool) error {
	info, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return os.Remove(p)
	}
	if !recursive {
		return syscall.EISDIR
	}
	// Nobody means these. "." and ".." often come from a pattern such as `.*`.
	if base := filepath.Base(p); base == "." || base == ".." || protected(info) {
		return errRefused
	}
	return os.RemoveAll(p)
}

// protected reports whether dir is "/" or the user's home, however it was written.
func protected(dir fs.FileInfo) bool {
	for _, p := range []string{"/", os.Getenv("HOME")} {
		if info, err := os.Stat(p); err == nil && os.SameFile(info, dir) {
			return true
		}
	}
	return false
}

func runCp(c *call) int { return c.eachTarget(copyFile) }

func runMv(c *call) int {
	return c.eachTarget(func(src, dst string) error {
		err := os.Rename(src, dst)
		if !errors.Is(err, syscall.EXDEV) {
			return err
		}
		if err := copyFile(src, dst); err != nil { // to another disk
			return err
		}
		return os.Remove(src)
	})
}

// eachTarget works out where each source goes, and calls fn for it.
func (c *call) eachTarget(fn func(src, dst string) error) int {
	_, paths, err := c.operands("", 2, "expected a file and a target")
	if err != nil {
		return c.usage(err)
	}
	sources, target := paths[:len(paths)-1], paths[len(paths)-1]
	info, err := os.Stat(target)
	intoDir := err == nil && info.IsDir()
	if len(sources) > 1 && !intoDir {
		return c.fail("%s: Not a directory", target)
	}
	status := 0
	for _, src := range sources {
		dst := target
		if intoDir {
			dst = filepath.Join(target, filepath.Base(src))
		}
		err := sameFile(src, dst)
		if err == nil {
			err = fn(src, dst)
		}
		if err != nil {
			status = c.fail("%s: %s", src, reason.Of(err))
		}
	}
	return status
}

// sameFile guards against `cp a ./a`, which would empty the file before reading it.
func sameFile(src, dst string) error {
	a, err := os.Stat(src)
	if err != nil {
		_, err = os.Lstat(src) // a broken link can still be moved
		return err
	}
	if b, err := os.Stat(dst); err == nil && os.SameFile(a, b) {
		return errors.New("source and target are the same file")
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errors.New("copying directories isn't supported")
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
