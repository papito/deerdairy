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

func isDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}
