package disktest

import (
	"path/filepath"
	"testing"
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
