package disktest

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/papito/deerdairy/internal/disk"
)

// SmallDisk returns the folder of a new disk.
func SmallDisk(t *testing.T, size string) string {
	t.Helper()
	image, folder := filepath.Join(t.TempDir(), "small.dmg"), t.TempDir()
	run(t, "/usr/bin/hdiutil", "create", "-size", size, "-fs", "HFS+", "-volname", "small", image)
	run(t, "/usr/bin/hdiutil", "attach", "-nobrowse", "-mountpoint", folder, image)
	t.Cleanup(func() { run(t, "/usr/bin/hdiutil", "detach", "-force", folder) })
	return folder
}

// Fill uses up all the space of a small disk until the returned function is called.
func Fill(t *testing.T, folder string) (free func()) {
	t.Helper()
	filler, err := os.Create(filepath.Join(folder, "filler"))
	if err != nil {
		t.Fatal(err)
	}
	for size := 1 << 16; size > 0; {
		if _, err := filler.Write(make([]byte, size)); disk.IsFull(err) {
			size /= 2
		} else if err != nil {
			t.Fatal(err)
		}
	}
	return func() {
		t.Helper()
		if err := errors.Join(filler.Close(), os.Remove(filler.Name())); err != nil {
			t.Fatal(err)
		}
	}
}
