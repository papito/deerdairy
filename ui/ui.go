// Package ui holds the built files of the page.
package ui

import (
	"embed"
	"encoding/json/v2"
	"io/fs"
)

//go:embed dist project.inlang/settings.json
var files embed.FS

// Files returns the files, named by their path in the address. The page itself is index.html.
func Files() fs.FS {
	dist, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	return dist
}

var languages = readLanguages()

// Languages returns the languages that the page has texts in.
func Languages() []string { return languages }

func readLanguages() []string {
	content, err := files.ReadFile("project.inlang/settings.json")
	if err != nil {
		panic(err)
	}
	var project struct {
		Locales []string `json:"locales"`
	}
	if err := json.Unmarshal(content, &project); err != nil {
		panic(err)
	}
	return project.Locales
}
