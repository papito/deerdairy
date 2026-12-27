package leaktest

import (
	"os"
	"path/filepath"
)

// temporaryFiles returns the content of the files in the temporary folder. Windows keeps those of SQLite there until they are closed.
func temporaryFiles() (contents [][]byte) {
	paths, _ := filepath.Glob(filepath.Join(os.TempDir(), "*"))
	for _, path := range paths {
		content, _ := os.ReadFile(path)
		contents = append(contents, content)
	}
	return contents
}
