// Package ui holds the files of the page.
package ui

import (
	"embed"
	"io/fs"
)

//go:embed dist
var files embed.FS

// Files returns the files, named by their path in the address. The page itself is index.html.
func Files() fs.FS {
	dist, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	return dist
}
