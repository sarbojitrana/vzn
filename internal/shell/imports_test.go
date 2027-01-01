package shell

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The sandbox is that this code cannot reach the host at all. That holds only
// while none of these packages is imported, so check rather than rely on review.
func TestNoHostAccess(t *testing.T) {
	banned := []string{"os", "os/exec", "os/user", "syscall", "unsafe", "net", "net/http", "plugin", "path/filepath", "C"}
	checked := 0
	for _, dir := range []string{".", "../vfs", "../syntax"} {
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			checked++
			f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				for _, b := range banned {
					if p == b {
						t.Errorf("%s imports %s", file, p)
					}
				}
			}
		}
	}
	if checked < 5 {
		t.Fatalf("only found %d files to check", checked)
	}
}
