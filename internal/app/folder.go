// Package app starts and stops the app, and takes care of the data folder and the log.
package app

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/papito/deerdairy/internal/disk"
)

// ErrRunning means that another copy of the app uses the data folder.
var ErrRunning = errors.New("the app is already running")

// DefaultFolder is where the data is kept unless the user names another folder.
func DefaultFolder() (string, error) {
	parent, name := os.UserConfigDir, "io.github.papito.deerdairy" // ~/Library/Application Support
	switch runtime.GOOS {
	case "windows":
		parent, name = os.UserCacheDir, "Deer Dairy" // %LocalAppData%
	case "linux":
		parent, name = userDataFolder, "deerdairy"
	}
	folder, err := parent()
	return filepath.Join(folder, name), err
}

func userDataFolder() (string, error) {
	// The XDG specification says to ignore a relative path.
	if folder := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(folder) {
		return folder, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "share"), err
}

// ClaimFolder makes the data folder private, and creates it if necessary. Only one running copy of the app can claim it. The
// others get ErrRunning until the claim is closed or that copy ends, even if it crashes.
func ClaimFolder(folder string) (io.Closer, error) {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	if err := disk.PrivateFolder(folder); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(folder, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	removeRunning(folder) // left behind by a crash
	return file, nil
}
