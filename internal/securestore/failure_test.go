package securestore

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSaveOnAFullDisk(t *testing.T) {
	paths := newJournal(t)
	store, id := openJournal(t, paths, sampleKey), NewID()
	save(t, store, id, "before")
	before := everything(t, store)

	limit := func(pages int) {
		if _, err := store.db.Exec(fmt.Sprintf(`PRAGMA max_page_count = %d`, pages)); err != nil {
			t.Fatal(err)
		}
	}
	limit(1) // SQLite uses the current size instead, because the limit cannot be smaller
	if err := store.Update(t.Context(), testTime, func(tx *Tx) error {
		if err := tx.Put(id, "", quoted("after")); err != nil {
			return err
		}
		return tx.Put(NewID(), "", quoted(strings.Repeat("a long text ", 20_000)))
	}); !errors.Is(err, ErrDiskFull) {
		t.Errorf("got %v", err)
	}
	limit(1_000_000)
	checkUnchanged(t, paths, store, before)
}

type rights int

const (
	allRights rights = iota
	readingOnly
	noRights
)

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

			set := func(allowed rights) {
				setRights(t, filepath.Dir(paths.Database), allowed)
				// Windows does not pass new rights on to a file that is open.
				if file := paths.Database + "-journal"; exists(t, file) {
					setRights(t, file, allowed)
				}
			}
			doAtSteps(t, func(step int) {
				if step == forbidAt {
					set(readingOnly)
				}
			})
			err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.Put(id, "", quoted("after")) })
			set(allRights)
			if !errors.Is(err, ErrNoPermission) {
				t.Errorf("got %v", err)
			}
			checkUnchanged(t, paths, store, before)
		})
	}
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

func TestOpeningWithoutPermission(t *testing.T) {
	paths := newJournal(t)
	setRights(t, paths.Database, noRights)
	_, err := Open(t.Context(), paths, sampleKey)
	setRights(t, paths.Database, allRights)
	if !errors.Is(err, ErrNoPermission) {
		t.Errorf("got %v", err)
	}
	openJournal(t, paths, sampleKey)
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

			letRead := func() {}
			err := store.Update(t.Context(), testTime, func(tx *Tx) error {
				doAtSteps(t, func(step int) {
					if step != 3 { // the record, its group and the top are written
						return
					}
					if _, err := tx.db.Exec(test.end); err != nil {
						t.Error(err)
					}
					if !test.known {
						letRead = keepLocked(t, paths)
					}
				})
				return tx.Put(id, "", quoted("after"))
			})
			letRead()
			if done := err == nil; done != test.wantDone {
				t.Errorf("reported as done: %v, error: %v", done, err)
			}
			if test.wantSaved {
				if got := text(t, store, id); got != "after" {
					t.Errorf("got %q", got)
				}
				before = everything(t, store)
			}
			checkUnchanged(t, paths, store, before)
		})
	}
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
