package securestore

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/papito/deerdairy/internal/disk/disktest"
)

func TestSaveOnAFullDisk(t *testing.T) {
	paths := newJournal(t)
	store, id := openJournal(t, paths, sampleKey), NewID()
	save(t, store, id, "before")
	before := everything(t, store)

	limitPages(t, store, 1) // SQLite uses the current size instead, because the limit cannot be smaller
	if err := store.Update(t.Context(), testTime, func(tx *Tx) error {
		if err := tx.Put(id, "", quoted("after")); err != nil {
			return err
		}
		return tx.Put(NewID(), "", quoted(strings.Repeat("a long text ", 20_000)))
	}); !errors.Is(err, ErrDiskFull) {
		t.Errorf("got %v", err)
	}
	limitPages(t, store, 1_000_000)
	checkUnchanged(t, paths, store, before)
}

func limitPages(t *testing.T, store *Store, count int) {
	t.Helper()
	if _, err := store.db.Exec(fmt.Sprintf(`PRAGMA max_page_count = %d`, count)); err != nil {
		t.Fatal(err)
	}
}

func TestFileOnAFullDisk(t *testing.T) {
	for fullAt := range 3 {
		t.Run(fmt.Sprintf("after %d pieces", fullAt), func(t *testing.T) {
			paths := journalWithFiles(t)
			store := openJournal(t, paths, sampleKey)
			write, left := writePiece, fullAt
			t.Cleanup(func() { writePiece = write })
			writePiece = func(file *os.File, sealed []byte) error {
				if left--; left >= 0 {
					return write(file, sealed)
				}
				return errors.Join(write(file, sealed[:len(sealed)/2]), &os.PathError{Op: "write", Path: file.Name(), Err: disktest.ErrFull})
			}
			checkFullDisk(t, paths, store)
		})
	}
}

// checkFullDisk needs a disk without enough space for photoSize bytes.
func checkFullDisk(t *testing.T, paths Paths, store *Store) {
	t.Helper()
	before := filesOnDisk(t, paths)
	_, err := store.WriteFile(t.Context(), photo, "", "", photoSize, bytes.NewReader(sampleContent(photoSize)))
	if !errors.Is(err, ErrDiskFull) || strings.Contains(err.Error(), paths.Attachments) {
		t.Errorf("got %v", err)
	}
	if got := filesOnDisk(t, paths); !slices.Equal(got, before) {
		t.Errorf("files on disk: %q, want %q", got, before)
	}
	save(t, store, NewID(), "still works")
	if got := fullCheck(t, store); got != nil {
		t.Errorf("a full check found %q", got)
	}
}

func TestSaveWithoutPermission(t *testing.T) {
	for name, forbidAt := range map[string]int{
		"from the start":             0,
		"after a record was changed": 1,
	} {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			store, id := openJournal(t, paths, sampleKey), NewID()
			save(t, store, id, "before")
			before := everything(t, store)

			folder := filepath.Dir(paths.Database)
			doAtSteps(t, func(step int) {
				if step == forbidAt {
					disktest.SetRights(t, folder, disktest.ReadingOnly)
				}
			})
			err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.Put(id, "", quoted("after")) })
			disktest.SetRights(t, folder, disktest.AllRights)
			if !errors.Is(err, ErrNoPermission) {
				t.Errorf("got %v", err)
			}
			checkUnchanged(t, paths, store, before)
		})
	}
}

func TestFilesWithoutPermission(t *testing.T) {
	paths := journalWithFiles(t)
	store := openJournal(t, paths, sampleKey)
	before := filesOnDisk(t, paths)
	disktest.SetRights(t, paths.Attachments, disktest.ReadingOnly)
	_, err := store.WriteFile(t.Context(), NewID(), "", "", 0, bytes.NewReader(nil))
	deleteFile(t, store, photo)
	got := filesOnDisk(t, paths)
	disktest.SetRights(t, paths.Attachments, disktest.AllRights)
	if !errors.Is(err, ErrNoPermission) || !slices.Equal(got, before) {
		t.Errorf("writing: %v, files on disk: %q, want %q", err, got, before)
	}
	if err := store.RemoveUnusedFiles(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := filesOnDisk(t, paths); len(got) != 2 {
		t.Errorf("files on disk after cleaning up: %q", got)
	}
}

func TestOpeningWithoutPermission(t *testing.T) {
	paths := newJournal(t)
	disktest.SetRights(t, paths.Database, disktest.NoRights)
	_, err := Open(t.Context(), paths, sampleKey, newestVersion)
	disktest.SetRights(t, paths.Database, disktest.AllRights)
	if !errors.Is(err, ErrNoPermission) {
		t.Errorf("got %v", err)
	}
	openJournal(t, paths, sampleKey)
}

func TestJournalInAReadOnlyFileCanBeRead(t *testing.T) {
	paths := newJournal(t)
	store, id := openJournal(t, paths, sampleKey), NewID()
	save(t, store, id, "a text")
	closeStore(t, store)
	if err := os.Chmod(paths.Database, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(paths.Database, 0o600) }) // Windows deletes no read-only files

	store = openJournal(t, paths, sampleKey)
	if got := text(t, store, id); got != "a text" || store.Damage() != nil {
		t.Errorf("got %q, damage %q", got, damageOf(store))
	}
	if err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.Delete(id) }); !errors.Is(err, ErrNoPermission) {
		t.Errorf("saving: %v", err)
	}
}

// SQLite can report that a save failed at the end, although the save is in the database.
func TestSaveThatFailsAtTheEnd(t *testing.T) {
	for name, test := range map[string]struct {
		end                        string
		known, wantDone, wantSaved bool
	}{
		"but is saved":                        {"COMMIT", true, true, true},
		"and is not saved":                    {"ROLLBACK", true, false, false},
		"and is found to be saved only later": {"COMMIT", false, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			store, id := openJournal(t, paths, sampleKey), NewID()
			save(t, store, id, "before")
			before := everything(t, store)
			addFile(t, store, photo, sampleContent(1))
			file, content := writeNewFile(t, store, photo, sampleContent(2)), sampleContent(1)

			letRead := func() {}
			err := store.Update(t.Context(), testTime, func(tx *Tx) error {
				doAtSteps(t, func(step int) {
					if step != 4 { // both records, their groups and the top are written
						return
					}
					if _, err := tx.db.Exec(test.end); err != nil {
						t.Error(err)
					}
					if !test.known {
						letRead = keepLocked(t, paths)
					}
				})
				return errors.Join(tx.Put(id, "", quoted("after")), tx.PutFile(file, ""))
			})
			file.Discard()
			letRead()
			file.Discard()
			if done := err == nil; done != test.wantDone || errors.Is(err, ErrUnsure) == test.known {
				t.Errorf("reported as done: %v, error: %v", done, err)
			}
			if test.wantSaved {
				if got := text(t, store, id); got != "after" {
					t.Errorf("got %q", got)
				}
				before, content = everything(t, store), sampleContent(2)
			}
			if err := store.RemoveUnusedFiles(t.Context()); err != nil {
				t.Error(err)
			}
			checkContent(t, store, photo, content)
			if names := filesOnDisk(t, paths); len(names) != 1 {
				t.Errorf("files on disk: %q", names)
			}
			checkUnchanged(t, paths, store, before)
		})
	}
}

func TestRepairThatTurnsOutToHaveBeenSaved(t *testing.T) {
	paths := newJournal(t)
	changeDatabase(t, paths, `DELETE FROM top`)
	store := openJournal(t, paths, sampleKey)
	letRead := func() {}
	err := store.Repair(t.Context(), func(tx *Tx) error {
		doAtSteps(t, func(step int) {
			if step != 4 { // everything is written
				return
			}
			if _, err := tx.db.Exec("COMMIT"); err != nil {
				t.Error(err)
			}
			letRead = keepLocked(t, paths)
		})
		return nil
	})
	if err == nil || len(store.Damage()) != 1 {
		t.Errorf("error %v, damage %q", err, damageOf(store))
	}
	letRead()
	if got := damageOf(store); got != nil {
		t.Errorf("damage %q", got)
	}
	save(t, store, NewID(), "still works")
}

// keepLocked stops the store from reading its database until the returned function is called.
func keepLocked(t *testing.T, paths Paths) func() {
	t.Helper()
	db, err := sql.Open("sqlite", paths.Database)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}
}

// doAtSteps calls a function right away with 0, and then with the number of each step until the test ends.
func doAtSteps(t *testing.T, do func(step int)) {
	t.Helper()
	step := 0
	atStep = func() {
		step++
		do(step)
	}
	t.Cleanup(func() { atStep = func() {} })
	do(0)
}

func TestStoreNoticesThatAnotherProgramChangedTheJournal(t *testing.T) {
	changes := map[string]func(t *testing.T, paths Paths){
		"saved to it": func(t *testing.T, paths Paths) { save(t, openJournal(t, paths, sampleKey), NewID(), "elsewhere") },
	}
	if runtime.GOOS != "windows" { // Windows does not allow it.
		changes["replaced its file"] = func(t *testing.T, paths Paths) {
			replacement := newJournal(t)
			if err := os.Rename(replacement.Database, paths.Database); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			store := openJournal(t, paths, sampleKey)
			save(t, store, NewID(), "here")
			change(t, paths)
			before := everything(t, openJournal(t, paths, sampleKey))

			err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.Put(NewID(), "", quoted("lost")) })
			if !errors.Is(err, ErrChangedElsewhere) {
				t.Errorf("got %v", err)
			}
			if got := everything(t, openJournal(t, paths, sampleKey)); !maps.Equal(got, before) {
				t.Errorf("got %v, want %v", got, before)
			}
		})
	}
}
