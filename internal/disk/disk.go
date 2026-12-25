// Package disk keeps files private and writes them safely.
package disk

import (
	"errors"
	"io/fs"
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

// TryWriting fails if no file can be written to the folder. It leaves nothing behind.
func TryWriting(folder string) error {
	file, err := os.CreateTemp(folder, "test-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, err = file.Write(make([]byte, 4096))
	return errors.Join(err, file.Close())
}

// ErrInUse means that Windows refuses to move a file because another program is using it.
var ErrInUse = errors.New("another program uses the files")

// MoveFolder renames a folder, and makes sure that a power cut cannot undo that. The new path must be free. It can have
// another parent, but must be on the same disk.
func MoveFolder(from, to string) error {
	if _, err := os.Lstat(to); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(fs.ErrExist, err)
	}
	if err := moveFolder(from, to); err != nil {
		return err
	}
	return errors.Join(FlushFolder(filepath.Dir(to)), FlushFolder(filepath.Dir(from)))
}
