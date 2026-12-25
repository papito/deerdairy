package securestore

import (
	"path/filepath"
	"testing"
)

func TestFileOnAReallyFullDisk(t *testing.T) {
	image, folder := filepath.Join(t.TempDir(), "small.dmg"), t.TempDir()
	run(t, "/usr/bin/hdiutil", "create", "-size", "3m", "-fs", "HFS+", "-volname", "small", image)
	run(t, "/usr/bin/hdiutil", "attach", "-nobrowse", "-mountpoint", folder, image)
	t.Cleanup(func() { run(t, "/usr/bin/hdiutil", "detach", "-force", folder) })

	paths := newJournal(t)
	paths.Attachments = filepath.Join(folder, "attachments")
	store := openJournal(t, paths, sampleKey)
	addFile(t, store, otherPhoto, sampleContent(pieceSize))
	checkFullDisk(t, paths, store)
	checkContent(t, store, otherPhoto, sampleContent(pieceSize))
}
