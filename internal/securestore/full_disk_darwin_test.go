package securestore

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/papito/deerdairy/internal/disk/disktest"
)

func TestFileOnAReallyFullDisk(t *testing.T) {
	paths := newJournal(t)
	paths.Attachments = filepath.Join(disktest.SmallDisk(t, "3m"), "attachments")
	store := openJournal(t, paths, sampleKey)
	addFile(t, store, otherPhoto, sampleContent(pieceSize))
	checkFullDisk(t, paths, store)
	checkContent(t, store, otherPhoto, sampleContent(pieceSize))
}

func TestReallyFullDiskStopsAChangeThatNeedsAsMuchSpaceAsTheDatabase(t *testing.T) {
	for name, test := range map[string]struct {
		prepare string
		change  func(*Store) error
	}{
		"repairing a broken database": {losing("records", 1), func(store *Store) error { return store.Repair(t.Context(), func(*Tx) error { return nil }) }},
		"replacing the recovery key":  {"", func(store *Store) error { return replaceRecoveryKey(t.Context(), store, otherKey) }},
	} {
		t.Run(name, func(t *testing.T) {
			large, _ := largeJournal(t)
			changeDatabase(t, large, test.prepare)
			paths := pathsIn(disktest.SmallDisk(t, "5m"))
			if err := errors.Join(os.MkdirAll(paths.Attachments, 0o700), os.WriteFile(paths.Database, readFile(t, large.Database), 0o600)); err != nil {
				t.Fatal(err)
			}
			store := openJournal(t, paths, sampleKey)
			before := everything(t, store)
			if err := test.change(store); !errors.Is(err, ErrDiskFull) {
				t.Errorf("got %v", err)
			}
			checkFolder(t, paths)
			if string(readFile(t, paths.Database)) != string(readFile(t, large.Database)) {
				t.Error("the database was changed")
			}
			checkReadable(t, store, before)
		})
	}
}
