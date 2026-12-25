package app

import (
	"errors"
	"math"
	"os"

	"golang.org/x/sys/windows"
)

func lockFile(file *os.File) error {
	// Other programs cannot read what is locked, so this locks a byte that does not exist.
	position := windows.Overlapped{OffsetHigh: math.MaxInt32}
	err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &position)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrRunning
	}
	return err
}
