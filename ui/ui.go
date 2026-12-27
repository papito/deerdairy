// Package ui holds the built files of the page.
package ui

import (
	"embed"
	"encoding/json/v2"
	"io/fs"
	"strings"
)

//go:embed dist project.inlang/settings.json messages/en.json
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

var texts = readTexts()

// Text returns one of the few texts that the app writes without the page. They exist only in English. Each pair of values is
// the name of a placeholder and what replaces it.
func Text(key string, values ...string) string {
	text, found := texts[key].(string)
	if !found {
		panic("there is no text " + key)
	}
	for i := 0; i < len(values); i += 2 {
		text = strings.ReplaceAll(text, "{"+values[i]+"}", values[i+1])
	}
	return text
}

func readTexts() (texts map[string]any) {
	content, err := files.ReadFile("messages/en.json")
	if err == nil {
		err = json.Unmarshal(content, &texts)
	}
	if err != nil {
		panic(err)
	}
	return texts
}
