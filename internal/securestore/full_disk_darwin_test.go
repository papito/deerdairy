package securestore

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// smallDisk returns the folder of a new disk.
func smallDisk(t *testing.T, size string) string {
	t.Helper()
	image, folder := filepath.Join(t.TempDir(), "small.dmg"), t.TempDir()
	run(t, "/usr/bin/hdiutil", "create", "-size", size, "-fs", "HFS+", "-volname", "small", image)
	run(t, "/usr/bin/hdiutil", "attach", "-nobrowse", "-mountpoint", folder, image)
	t.Cleanup(func() { run(t, "/usr/bin/hdiutil", "detach", "-force", folder) })
	return folder
}

func TestFileOnAReallyFullDisk(t *testing.T) {
	paths := newJournal(t)
	paths.Attachments = filepath.Join(smallDisk(t, "3m"), "attachments")
	store := openJournal(t, paths, sampleKey)
	addFile(t, store, otherPhoto, sampleContent(pieceSize))
	checkFullDisk(t, paths, store)
	checkContent(t, store, otherPhoto, sampleContent(pieceSize))
}

func TestRepairOfABrokenDatabaseOnAReallyFullDisk(t *testing.T) {
	large, _ := largeJournal(t)
	changeDatabase(t, large, losing("records", 1))
	paths := pathsIn(smallDisk(t, "5m"))
	if err := errors.Join(os.MkdirAll(paths.Attachments, 0o700), os.WriteFile(paths.Database, readFile(t, large.Database), 0o600)); err != nil {
		t.Fatal(err)
	}
	store := openJournal(t, paths, sampleKey)
	before := everything(t, store)
	if err := store.Repair(t.Context(), func(*Tx) error { return nil }); !errors.Is(err, ErrDiskFull) {
		t.Errorf("got %v", err)
	}
	checkFolder(t, paths)
	if string(readFile(t, paths.Database)) != string(readFile(t, large.Database)) {
		t.Error("the broken database was changed")
	}
	checkReadable(t, store, before)
}
