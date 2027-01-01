// Package content holds the files visitors browse. Everything under root/ appears
// in the shell at the same path, so adding a page means adding a file.
package content

import (
	"embed"
	"io/fs"
)

//go:embed all:root
var files embed.FS

// FS returns the tree with root/ as "/".
func FS() fs.FS {
	sub, err := fs.Sub(files, "root")
	if err != nil {
		panic(err) // only possible if the constant above is malformed
	}
	return sub
}
