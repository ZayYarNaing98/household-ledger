// Package web holds the browser UI: plain HTML, CSS and JavaScript with no
// build step, embedded into the server binary.
package web

import (
	"embed"
	"io/fs"
)

//go:embed static
var files embed.FS

// FS is the UI's files with "static/" stripped, so index.html is at the root.
var FS = mustSub(files, "static")

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}
