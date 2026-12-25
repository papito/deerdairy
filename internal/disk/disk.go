// Package disk keeps files private and writes them safely.
package disk

import (
	"errors"
	"os"
	"path/filepath"
)

// Replace writes a file in one step. After an error or a crash, it has either its old or its new content. The folder must
// be private, because on Windows the file gets its access list from there.
func Replace(path string, content []byte) (err error) {
	temporary := path + ".tmp"
	defer func() {
		if err != nil {
			_ = os.Remove(temporary)
		}
	}()
	file, err := os.OpenFile(temporary, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	if err := Move(temporary, path); err != nil {
		return err
	}
	return FlushFolder(filepath.Dir(path))
}
