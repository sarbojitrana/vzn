package shell

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/sarbojitrana/vzn/internal/vfs"
)

func runLs(c *call) int {
	f, paths, err := c.parse("al1h", "")
	if err != nil {
		return c.usage(err)
	}
	if len(paths) == 0 {
		paths = []string{"."}
	}
	status := 0
	var files []vfs.Info
	var dirs []string
	for _, p := range paths {
		info, err := c.FS.Stat(c.abs(p))
		if err != nil {
			status = c.fail("%s: %v", p, err)
		} else if info.Dir {
			dirs = append(dirs, p)
		} else {
			info.Name = p
			files = append(files, info)
		}
	}
	c.list(f, files)
	for i, d := range dirs {
		if len(paths) > 1 {
			if i > 0 || len(files) > 0 {
				c.printf("\n")
			}
			c.printf("%s:\n", d)
		}
		entries, err := c.FS.ReadDir(c.abs(d))
		if err != nil {
			status = c.fail("%s: %v", d, err)
			continue
		}
		c.list(f, visible(entries, f.has('a')))
	}
	return status
}

func visible(entries []vfs.Info, all bool) []vfs.Info {
	if all {
		return entries
	}
	var out []vfs.Info
	for _, e := range entries {
		if e.Name[0] != '.' {
			out = append(out, e)
		}
	}
	return out
}

func (c *call) entryName(e vfs.Info) string {
	if e.Dir {
		return c.colour(blue, e.Name) + "/"
	}
	return e.Name
}

func (c *call) list(f flags, entries []vfs.Info) {
	if len(entries) == 0 {
		return
	}
	if f.has('l') {
		for _, e := range entries {
			mode := "-r--r--r--"
			switch {
			case e.Dir && e.Writable:
				mode = "drwxr-xr-x"
			case e.Dir:
				mode = "dr-xr-xr-x"
			case e.Writable:
				mode = "-rw-r--r--"
			}
			c.printf("%s guest %7d %s %s\n", mode, e.Size, e.Mod.UTC().Format("2006-01-02 15:04"), c.entryName(e))
		}
		return
	}
	sep := "\n"
	if c.terminal && !f.has('1') {
		sep = "  "
	}
	for i, e := range entries {
		if i > 0 {
			c.printf("%s", sep)
		}
		c.printf("%s", c.entryName(e))
	}
	c.printf("\n")
}

func runTree(c *call) int {
	f, paths, err := c.parse("a", "")
	if err != nil {
		return c.usage(err)
	}
	root := "."
	if len(paths) > 0 {
		root = paths[0]
	}
	info, err := c.FS.Stat(c.abs(root))
	if err != nil {
		return c.fail("%s: %v", root, err)
	}
	info.Name = root
	c.printf("%s\n", strings.Replace(c.entryName(info), "//", "/", 1))
	var show func(dir, indent string)
	show = func(dir, indent string) {
		entries, err := c.FS.ReadDir(dir)
		if err != nil {
			return
		}
		entries = visible(entries, f.has('a'))
		for i, e := range entries {
			branch, below := "├── ", "│   "
			if i == len(entries)-1 {
				branch, below = "└── ", "    "
			}
			c.printf("%s%s%s\n", indent, branch, c.entryName(e))
			if e.Dir {
				show(path.Join(dir, e.Name), indent+below)
			}
		}
	}
	show(c.abs(root), "")
	return 0
}

// walk calls fn for p and everything under it. name is the path to show.
func (c *call) walk(name string, fn func(name string, info vfs.Info)) error {
	info, err := c.FS.Stat(c.abs(name))
	if err != nil {
		return err
	}
	fn(name, info)
	if !info.Dir || c.Err() != nil {
		return nil
	}
	entries, err := c.FS.ReadDir(c.abs(name))
	if err != nil {
		return nil // removed by another stage of the pipeline since Stat
	}
	for _, e := range entries {
		c.walk(strings.TrimSuffix(name, "/")+"/"+e.Name, fn)
	}
	return nil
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
			if kind = c.args[i]; kind != "f" && kind != "d" {
				return c.usage(fmt.Errorf("-type must be f or d"))
			}
			continue
		}
		pattern, fold = c.args[i], a == "-iname"
	}
	if fold {
		pattern = strings.ToLower(pattern)
	}
	if _, err := path.Match(pattern, ""); err != nil {
		return c.fail("'%s': not a valid pattern", pattern)
	}
	if len(roots) == 0 {
		roots = []string{"."}
	}
	status := 0
	for _, root := range roots {
		err := c.walk(root, func(name string, info vfs.Info) {
			base := info.Name
			if fold {
				base = strings.ToLower(base)
			}
			ok, _ := path.Match(pattern, base)
			if ok && (kind == "" || info.Dir == (kind == "d")) {
				c.printf("%s\n", name)
			}
		})
		if err != nil {
			status = c.fail("%s: %v", root, err)
		}
	}
	return status
}

func runTouch(c *call) int {
	_, paths, err := c.parse("", "")
	if err == nil && len(paths) == 0 {
		err = errors.New("missing file name")
	}
	if err != nil {
		return c.usage(err)
	}
	status := 0
	for _, p := range paths {
		if _, err := c.FS.Create(c.abs(p), true); err != nil && err != vfs.ErrIsDir {
			status = c.fail("cannot touch '%s': %v", p, err)
		}
	}
	return status
}

func runMkdir(c *call) int {
	f, paths, err := c.parse("p", "")
	if err == nil && len(paths) == 0 {
		err = errors.New("missing directory name")
	}
	if err != nil {
		return c.usage(err)
	}
	status := 0
	for _, p := range paths {
		if err := c.mkdir(c.abs(p), f.has('p')); err != nil {
			status = c.fail("cannot create '%s': %v", p, err)
		}
	}
	return status
}

func (c *call) mkdir(p string, parents bool) error {
	if parents {
		if info, err := c.FS.Stat(p); err == nil && info.Dir {
			return nil
		}
		if err := c.mkdir(path.Dir(p), true); err != nil {
			return err
		}
	}
	return c.FS.Mkdir(p)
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
		err := c.FS.Remove(c.abs(p), f.has('r') || f.has('R'))
		if err != nil && !(f.has('f') && err == vfs.ErrNotExist) {
			status = c.fail("cannot remove '%s': %v", p, err)
		}
	}
	return status
}

func runCp(c *call) int { return c.copyAll(false) }
func runMv(c *call) int { return c.copyAll(true) }

func (c *call) copyAll(remove bool) int {
	_, paths, err := c.parse("", "")
	if err == nil && len(paths) < 2 {
		err = errors.New("expected a file and a target")
	}
	if err != nil {
		return c.usage(err)
	}
	sources, target := paths[:len(paths)-1], c.abs(paths[len(paths)-1])
	info, err := c.FS.Stat(target)
	intoDir := err == nil && info.Dir
	if len(sources) > 1 && !intoDir {
		return c.fail("%s: Not a directory", paths[len(paths)-1])
	}
	status := 0
	for _, name := range sources {
		src, dst := c.abs(name), target
		if intoDir {
			dst = path.Join(target, path.Base(src))
		}
		if err := c.copyFile(src, dst, remove); err != nil {
			status = c.fail("%s: %v", name, err)
		}
	}
	return status
}

func (c *call) copyFile(src, dst string, remove bool) error {
	if src == dst {
		return errors.New("source and target are the same file")
	}
	info, err := c.FS.Stat(src)
	if err != nil {
		return err
	}
	if info.Dir {
		return errors.New("copying directories isn't supported")
	}
	if remove && !info.Writable {
		return vfs.ErrReadOnly // before copying, so a failed mv changes nothing
	}
	data, err := c.FS.ReadFile(src)
	if err != nil {
		return err
	}
	w, err := c.FS.Create(dst, false)
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if remove {
		return c.FS.Remove(src, false)
	}
	return nil
}
