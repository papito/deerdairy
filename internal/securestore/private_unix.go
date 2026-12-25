//go:build !windows

package securestore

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

// privateFolder makes a folder that only the current user can use, or makes an existing one private.
func privateFolder(path string) error {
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

// moveFile renames a file. Afterwards, a power cut cannot undo this.
func moveFile(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	atStep()
	return flushFolder(filepath.Dir(to))
}

// flushFolder makes sure that a power cut cannot undo what was created, renamed or removed in a folder before. On
// macOS, Sync also empties the drive's own cache.
func flushFolder(path string) error {
	folder, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(folder.Sync(), folder.Close())
}

func isDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}
