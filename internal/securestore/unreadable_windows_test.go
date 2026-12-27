package securestore

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// makeUnreadable locks a byte of a file until the returned function is called. Reading that byte fails, as it would on a
// broken disk.
func makeUnreadable(t *testing.T, path string, position int) (undo func()) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	region := windows.Overlapped{Offset: uint32(position)}
	if err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &region); err != nil {
		t.Fatal(err)
	}
	return func() { _ = file.Close() }
}

func TestUnreadableBlockOfTheDatabase(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	for i := range 20 {
		save(t, store, ID{7, byte(i)}, strings.Repeat("long ", 200))
	}
	want := everything(t, store)
	closeStore(t, store)
	database := readFile(t, paths.Database)
	inBlock := make(map[ID]bool)
	position := bytes.LastIndex(database, storedRow(ID{7, 5}, recordRows(t, paths)[ID{7, 5}])) + 500
	for id, data := range recordRows(t, paths) {
		row := storedRow(id, data)
		start := bytes.LastIndex(database, row)
		inBlock[id] = start/blockSize <= position/blockSize && position/blockSize <= (start+len(row)-1)/blockSize
	}

	undo := makeUnreadable(t, paths.Database, position)
	defer undo()
	store = openJournal(t, paths, sampleKey)
	checkReadable(t, store, want)
	found := everything(t, store)
	for id := range inBlock {
		if _, readable := found[id]; readable == inBlock[id] {
			t.Errorf("%v can be read: %v", id, readable)
		}
	}
	if damage := damageOf(store); len(damage) < 2 || damage[0] != `database unreadable` {
		t.Errorf("damage %q", damage)
	}
	duplicateOf(t, store)

	undo()
	if err := store.Repair(t.Context(), func(*Tx) error { return nil }); !errors.Is(err, ErrChangedElsewhere) {
		t.Errorf("a repair after the disk works again: %v", err)
	}
	closeStore(t, store)
	store = openJournal(t, paths, sampleKey)
	if got := everything(t, store); store.Damage() != nil || !maps.Equal(got, want) {
		t.Errorf("damage %q after the disk works again", damageOf(store))
	}
}

func TestUnreadableKeySlot(t *testing.T) {
	paths := newJournal(t)
	defer makeUnreadable(t, paths.Database, pageSize+100)()
	store := openJournal(t, paths, sampleKey)
	if got := damageOf(store); !slices.Equal(got, []string{`database unreadable`, `key slot changed`}) {
		t.Errorf("damage %q", got)
	}
}

func TestUnreadableFileIsDamage(t *testing.T) {
	paths := journalWithFiles(t)
	photoPath := pathOf(t, paths, photo)
	store := openJournal(t, paths, sampleKey)
	defer makeUnreadable(t, photoPath, pieceSize+pieceOverhead)()
	if got := fullCheck(t, store); !slices.Equal(got, []string{`file unreadable 0701 "a photo"`}) {
		t.Errorf("got %q", got)
	}
}
