//go:build !windows

package disk

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
)

// PrivateFolder makes a folder that only the current user can use, or makes an existing one private.
func PrivateFolder(path string) error {
	if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := os.Chmod(path, 0o700); err != nil {
		return err
	}
	if runtime.GOOS != "darwin" {
		return nil
	}
	// macOS folders can inherit an access list, which can let others in even if the mode does not.
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if err := exec.Command("/bin/chmod", "-N", path).Run(); err != nil {
		return fmt.Errorf("could not remove the folder's access list: %w", err)
	}
	return nil
}

// Move renames a file. It replaces a file that already has the new name.
func Move(from, to string) error { return os.Rename(from, to) }

func moveFolder(from, to string) error { return Move(from, to) }

// FlushFolder makes sure that a power cut cannot undo what was created, renamed or removed in a folder before. On
// macOS, Sync also empties the drive's own cache.
func FlushFolder(path string) error {
	folder, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(folder.Sync(), folder.Close())
}

// IsFull tells whether an error means that the disk has no space left for this user.
func IsFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}
