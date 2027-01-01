package vfs

import (
	"bytes"
	"testing"
	"testing/fstest"
	"time"
)

func newFS(t *testing.T) (*Tree, *FS) {
	t.Helper()
	tree, err := Load(fstest.MapFS{"home/guest/a.md": {Data: []byte("hello\n")}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return tree, New(tree)
}

func TestResolve(t *testing.T) {
	for _, tt := range []struct{ cwd, p, want string }{
		{"/home/guest", "a", "/home/guest/a"},
		{"/home/guest", "..", "/home"},
		{"/home/guest", "../../../../../etc/passwd", "/etc/passwd"},
		{"/home/guest", "/../..", "/"},
		{"/", "./a//b/", "/a/b"},
		{"/tmp", "../tmp/../home", "/home"},
	} {
		if got := Resolve(tt.cwd, tt.p); got != tt.want {
			t.Errorf("Resolve(%q, %q) = %q, want %q", tt.cwd, tt.p, got, tt.want)
		}
	}
}

func TestOnlyTmpIsWritable(t *testing.T) {
	_, f := newFS(t)
	for _, p := range []string{"/new", "/home/guest/new", "/home/guest/a.md", "/dev/new", "/tmpfoo"} {
		if _, err := f.Create(p, false); err != ErrReadOnly {
			t.Errorf("Create(%s) = %v, want read-only", p, err)
		}
	}
	for _, p := range []string{"/", "/home", "/home/guest/a.md", "/tmp", "/dev/null"} {
		if err := f.Remove(p, true); err != ErrReadOnly {
			t.Errorf("Remove(%s) = %v, want read-only", p, err)
		}
	}
	if err := f.Mkdir("/home/guest/d"); err != ErrReadOnly {
		t.Errorf("Mkdir = %v, want read-only", err)
	}
	if data, _ := f.ReadFile("/home/guest/a.md"); string(data) != "hello\n" {
		t.Errorf("file changed to %q", data)
	}
}

func TestTmpIsPrivate(t *testing.T) {
	tree, a := newFS(t)
	b := New(tree)
	if _, err := a.Create("/tmp/x", false); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Stat("/tmp/x"); err != ErrNotExist {
		t.Errorf("another session sees the file: %v", err)
	}
}

func TestLimitsAreEnforcedAndReleased(t *testing.T) {
	_, f := newFS(t)
	full := bytes.Repeat([]byte("x"), MaxTmpBytes)
	for range 3 { // deleting must give the space back
		w, err := f.Create("/tmp/big", false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(full); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("x")); err != ErrNoSpace {
			t.Fatalf("write past the limit = %v", err)
		}
		if err := f.Remove("/tmp/big", false); err != nil {
			t.Fatal(err)
		}
		w.Write(full) // to a deleted file: must not count
	}

	if err := f.Mkdir("/tmp/d"); err != nil {
		t.Fatal(err)
	}
	var err error
	for i := range MaxTmpNodes {
		_, err = f.Create("/tmp/d/"+string(rune('0'+i)), false)
	}
	if err != ErrNoSpace {
		t.Errorf("creating too many files = %v", err)
	}
	if err := f.Remove("/tmp/d", true); err != nil {
		t.Fatal(err)
	}
	if f.nodes != 0 || f.bytes != 0 {
		t.Errorf("after deleting everything: %d nodes, %d bytes", f.nodes, f.bytes)
	}
}
