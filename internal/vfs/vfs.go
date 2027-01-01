// Package vfs is the file tree visitors see. It is entirely in memory: a
// read-only Tree shared by every session, plus a small private /tmp per session.
//
// Nothing here opens a real file, so there is no path that leads out of it.
package vfs

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

// Messages match the ones a Linux user already knows.
var (
	ErrNotExist = errors.New("No such file or directory")
	ErrExist    = errors.New("File exists")
	ErrIsDir    = errors.New("Is a directory")
	ErrNotDir   = errors.New("Not a directory")
	ErrReadOnly = errors.New("Read-only file system")
	ErrNoSpace  = errors.New("No space left on device")
)

const (
	tmpDir  = "/tmp"
	devNull = "/dev/null"

	// Each session holds its /tmp in server memory, so both limits matter: bytes
	// alone would still allow unlimited empty files.
	MaxTmpBytes = 256 << 10
	MaxTmpNodes = 128
)

type node struct {
	dir  bool
	data []byte
	kids map[string]*node
	mod  time.Time
	gone bool // removed while a writer still holds it
}

func newDir(mod time.Time) *node {
	return &node{dir: true, kids: map[string]*node{}, mod: mod}
}

// Tree is the read-only part. It is never modified after Load, which is what
// makes it safe to share between sessions without a lock.
type Tree struct{ root *node }

// Load copies fsys into memory. embed.FS reports no modification times, so the
// caller supplies one.
func Load(fsys fs.FS, mod time.Time) (*Tree, error) {
	root := newDir(mod)
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return err
		}
		n := newDir(mod)
		if !d.IsDir() {
			data, err := fs.ReadFile(fsys, p)
			if err != nil {
				return err
			}
			n = &node{data: data, mod: mod}
		}
		parent, err := walk(root, path.Dir(p))
		if err != nil {
			return err
		}
		parent.kids[path.Base(p)] = n
		return nil
	})
	if err != nil {
		return nil, err
	}
	root.kids["tmp"] = newDir(mod) // placeholder so that `ls /` lists it
	dev := newDir(mod)
	dev.kids["null"] = &node{mod: mod}
	root.kids["dev"] = dev
	return &Tree{root: root}, nil
}

func walk(n *node, p string) (*node, error) {
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." {
			continue
		}
		if !n.dir {
			return nil, ErrNotDir
		}
		next, ok := n.kids[part]
		if !ok {
			return nil, ErrNotExist
		}
		n = next
	}
	return n, nil
}

// FS is one visitor's view: the shared Tree with their own /tmp on top. It is
// locked because the stages of a pipeline run concurrently.
type FS struct {
	mu    sync.RWMutex
	base  *Tree
	tmp   *node
	bytes int
	nodes int
}

func New(base *Tree) *FS {
	return &FS{base: base, tmp: newDir(time.Now())}
}

// Resolve turns p into a clean absolute path. ".." stops at "/", and since the
// tree has no symlinks, resolving it textually is exact.
func Resolve(cwd, p string) string {
	if !path.IsAbs(p) {
		p = cwd + "/" + p
	}
	return path.Clean("/" + p)
}

func inTmp(p string) bool { return strings.HasPrefix(p, tmpDir+"/") }

func (f *FS) find(p string) (*node, error) {
	if p == tmpDir || inTmp(p) {
		return walk(f.tmp, strings.TrimPrefix(p, tmpDir))
	}
	return walk(f.base.root, p)
}

type Info struct {
	Name     string
	Dir      bool
	Size     int
	Mod      time.Time
	Writable bool
}

func info(p string, n *node) Info {
	return Info{
		Name: path.Base(p), Dir: n.dir, Size: len(n.data), Mod: n.mod,
		Writable: p == tmpDir || inTmp(p) || p == devNull,
	}
}

// Every method below takes an absolute path from Resolve.

func (f *FS) Stat(p string) (Info, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	n, err := f.find(p)
	if err != nil {
		return Info{}, err
	}
	return info(p, n), nil
}

// ReadDir lists a directory in name order.
func (f *FS) ReadDir(p string) ([]Info, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	n, err := f.find(p)
	if err != nil {
		return nil, err
	}
	if !n.dir {
		return nil, ErrNotDir
	}
	out := make([]Info, 0, len(n.kids))
	for name, kid := range n.kids {
		out = append(out, info(path.Join(p, name), kid))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ReadFile returns the file as it is now. Later writes don't change the result,
// so `cat /tmp/a >> /tmp/a` finishes. Callers must not modify it.
func (f *FS) ReadFile(p string) ([]byte, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	n, err := f.find(p)
	if err != nil {
		return nil, err
	}
	if n.dir {
		return nil, ErrIsDir
	}
	return n.data, nil
}

// Create opens p for writing, creating it if needed and truncating it unless
// appending.
func (f *FS) Create(p string, appending bool) (io.Writer, error) {
	if p == devNull {
		return io.Discard, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.find(p)
	switch {
	case err == nil && n.dir:
		return nil, ErrIsDir
	case err == nil && !inTmp(p):
		return nil, ErrReadOnly
	case err == nil:
		if !appending {
			f.bytes -= len(n.data)
			n.data = nil
		}
		n.mod = time.Now()
	case errors.Is(err, ErrNotExist):
		n = &node{mod: time.Now()}
		if err := f.add(p, n); err != nil {
			return nil, err
		}
	default:
		return nil, err
	}
	return &writer{fs: f, n: n}, nil
}

func (f *FS) Mkdir(p string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, err := f.find(p); err == nil {
		return ErrExist
	}
	return f.add(p, newDir(time.Now()))
}

// add links n at p, which must not exist yet.
func (f *FS) add(p string, n *node) error {
	parent, err := f.find(path.Dir(p))
	if err != nil {
		return err
	}
	if !parent.dir {
		return ErrNotDir
	}
	if !inTmp(p) {
		return ErrReadOnly
	}
	if f.nodes >= MaxTmpNodes {
		return ErrNoSpace
	}
	parent.kids[path.Base(p)] = n
	f.nodes++
	return nil
}

// Remove deletes a file, or with recursive a whole directory.
func (f *FS) Remove(p string, recursive bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.find(p)
	if err != nil {
		return err
	}
	if n.dir && !recursive {
		return ErrIsDir
	}
	if !inTmp(p) {
		return ErrReadOnly
	}
	parent, err := f.find(path.Dir(p))
	if err != nil {
		return err
	}
	delete(parent.kids, path.Base(p))
	f.release(n)
	return nil
}

func (f *FS) release(n *node) {
	f.nodes--
	f.bytes -= len(n.data)
	n.gone = true
	for _, kid := range n.kids {
		f.release(kid)
	}
}

type writer struct {
	fs *FS
	n  *node
}

func (w *writer) Write(b []byte) (int, error) {
	w.fs.mu.Lock()
	defer w.fs.mu.Unlock()
	if w.n.gone {
		return len(b), nil // as on Linux: writing to an unlinked file succeeds
	}
	if w.fs.bytes+len(b) > MaxTmpBytes {
		return 0, ErrNoSpace
	}
	w.n.data = append(w.n.data, b...)
	w.fs.bytes += len(b)
	return len(b), nil
}
