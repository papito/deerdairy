package securestore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk/disktest"
)

func openCopyOf(t *testing.T, paths Paths, secret CopySecret) *Store {
	t.Helper()
	store, err := OpenCopy(t.Context(), paths, secret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeStore(t, store) })
	return store
}

type savedCopy struct {
	paths Paths
	want  map[ID]string
}

// journalWithCopies has a copy from before each of two changes of its recovery key, and one from after them.
func journalWithCopies(t *testing.T) (*Store, Paths, []savedCopy) {
	t.Helper()
	paths := journalWithFiles(t)
	store := openJournal(t, paths, sampleKey)
	var copies []savedCopy
	for number, next := range []*RecoveryKey{&otherKey, &sampleKey, nil} {
		save(t, store, intactRecord, fmt.Sprint("copy ", number))
		copies = append(copies, savedCopy{copyOf(t, paths), everything(t, store)})
		if next != nil {
			if err := replaceRecoveryKey(t.Context(), store, *next); err != nil {
				t.Fatal(err)
			}
		}
	}
	save(t, store, intactRecord, "written after all copies")
	return store, paths, copies
}

func checkCopy(t *testing.T, saved savedCopy, secret CopySecret) {
	t.Helper()
	store := openCopyOf(t, saved.paths, secret)
	if got := everything(t, store); !maps.Equal(got, saved.want) || store.Damage() != nil {
		t.Errorf("got %v, want %v, damage %q", got, saved.want, damageOf(store))
	}
	for _, id := range []ID{photo, otherPhoto, thumbnail} {
		checkContent(t, store, id, contentOfFile(id))
	}
}

func TestCopiesFromBeforeAChangeOfPassphraseCanBeRead(t *testing.T) {
	paths := journalWithFiles(t)
	store := openJournal(t, paths, sampleKey)
	var copies []savedCopy
	current := Secret(sampleKey)
	for number := range 3 {
		save(t, store, intactRecord, fmt.Sprint("copy ", number))
		copies = append(copies, savedCopy{copyOf(t, paths), everything(t, store)})
		if number < 2 {
			next := newPassphrase(t, fmt.Sprint("the passphrase number ", number))
			if err := store.ChangePassphrase(t.Context(), current, next); err != nil {
				t.Fatal(err)
			}
			current = next
		}
	}
	for range 2 {
		for _, saved := range copies {
			checkCopy(t, saved, store)
		}
		closeStore(t, store)
		store = openJournal(t, paths, current)
	}
	for number, want := range []error{ErrWrongSecret, ErrWrongSecret, nil} {
		copied, err := OpenCopy(t.Context(), copies[number].paths, current)
		if !errors.Is(err, want) {
			t.Errorf("copy %d with the current passphrase: got %v, want %v", number, err, want)
		}
		if err == nil {
			closeStore(t, copied)
		}
	}
}

func TestStoreOpensOnlyCopiesWhoseKeyItHas(t *testing.T) {
	store, _, copies := journalWithCopies(t)
	for _, saved := range copies {
		checkCopy(t, saved, store)
	}
	other := pathsIn(t.TempDir())
	if err := createSample(other); err != nil {
		t.Fatal(err)
	}
	middle := openCopyOf(t, copies[1].paths, store)
	checkCopy(t, copies[0], middle)
	for name, test := range map[string]struct {
		paths  Paths
		secret CopySecret
	}{
		"a later copy":              {copies[2].paths, middle},
		"another journal":           {other, store},
		"with another journal":      {copies[0].paths, openJournal(t, other, sampleKey)},
		"with another recovery key": {copies[0].paths, NewRecoveryKey()},
	} {
		if _, err := OpenCopy(t.Context(), test.paths, test.secret); !errors.Is(err, ErrWrongSecret) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestKeysOfOlderCopiesCanBeForgotten(t *testing.T) {
	store, paths, copies := journalWithCopies(t)
	var ids []ID
	for _, saved := range copies {
		ids = append(ids, openCopyOf(t, saved.paths, store).KeyID())
	}
	rows := len(recordRows(t, paths))
	forget := func(id ID) error {
		return store.Update(t.Context(), time.Time{}, func(tx *Tx) error { return tx.ForgetKey(id) })
	}
	check := func(state string, kept ...ID) {
		t.Helper()
		for range 2 {
			if got, err := store.OlderKeyIDs(); err != nil || !slices.Equal(got, kept) || store.KeyID() != ids[2] {
				t.Errorf("%s: keys %v and %v, want %v and %v, %v", state, got, store.KeyID(), kept, ids[2], err)
			}
			for number, saved := range copies {
				if number == 2 || slices.Contains(kept, ids[number]) {
					checkCopy(t, saved, store)
				} else if _, err := OpenCopy(t.Context(), saved.paths, store); !errors.Is(err, ErrWrongSecret) {
					t.Errorf("%s: copy %d: %v", state, number, err)
				}
			}
			closeStore(t, store)
			store = openJournal(t, paths, sampleKey)
		}
	}

	check("at first", ids[0], ids[1])
	for name, id := range map[string]ID{"the current key": ids[2], "an unknown key": NewID()} {
		if err := forget(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("forgot %s: %v", name, err)
		}
	}
	if err := forget(ids[0]); err != nil {
		t.Fatal(err)
	}
	check("after forgetting one", ids[1])
	if err := forget(ids[1]); err != nil {
		t.Fatal(err)
	}
	check("after forgetting both")
	if got := len(recordRows(t, paths)); got != rows-1 {
		t.Errorf("%d records left, want %d", got, rows-1)
	}
	if err := forget(ids[1]); !errors.Is(err, ErrNotFound) {
		t.Errorf("forgot a key twice: %v", err)
	}
}

func olderKeysRecord(t *testing.T, store *Store) ID {
	t.Helper()
	id, _, err := store.reader().olderKeys(t.Context())
	if err != nil || id == (ID{}) {
		t.Fatalf("no keys of older copies: %v", err)
	}
	return id
}

func TestKeysOfOlderCopiesAreNotARecordOfTheCaller(t *testing.T) {
	log := captureLog(t)
	store, paths, _ := journalWithCopies(t)
	id := olderKeysRecord(t, store)
	if _, found := everything(t, store)[id]; found {
		t.Error("listed as a record")
	}
	for file, err := range store.Files() {
		if err != nil || file.ID() == id {
			t.Errorf("listed as a file, %v", err)
		}
	}
	_, recordErr := store.Record(id)
	_, fileErr := store.OpenFile(id)
	if !errors.Is(recordErr, ErrNotFound) || !errors.Is(fileErr, ErrNotFound) {
		t.Errorf("read as a record: %v, as a file: %v", recordErr, fileErr)
	}
	log.Reset()
	openJournal(t, paths, sampleKey)
	checkLog(t, log, []string{"records=2 files=3"}, []string{id.String(), store.KeyID().String()})
}

func TestDamagedKeysOfOlderCopies(t *testing.T) {
	for name, test := range map[string]struct {
		change string
		want   Problem
	}{
		"changed": {`UPDATE records SET data = x'00' WHERE id = ?1`, Changed},
		"missing": {`DELETE FROM records WHERE id = ?1`, Missing},
		"older":   {`UPDATE records SET data = (SELECT data FROM old.records WHERE id = ?1) WHERE id = ?1`, Older},
	} {
		t.Run(name, func(t *testing.T) {
			store, paths, copies := journalWithCopies(t)
			id := olderKeysRecord(t, store)
			before := copyOf(t, paths)
			forgotten := openCopyOf(t, copies[0].paths, store).KeyID()
			if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error { return tx.ForgetKey(forgotten) }); err != nil {
				t.Fatal(err)
			}
			readable := everything(t, store)
			closeStore(t, store)
			changeDatabase(t, paths, `ATTACH ?2 AS old; `+test.change, id[:], before.Database)

			log := captureLog(t)
			store = openJournal(t, paths, sampleKey)
			checkLog(t, log, []string{`"older keys"=1`}, []string{id.String()})
			damage := store.Damage()
			if len(damage) != 1 || damage[0].Part != PartOlderKeys || damage[0].Problem != test.want || damage[0].ID != id {
				t.Fatalf("damage %q", damageOf(store))
			}
			if _, err := store.OlderKeyIDs(); !errors.Is(err, ErrDamaged) {
				t.Errorf("listing the keys: %v", err)
			}
			if err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.Delete(intactRecord) }); !errors.Is(err, ErrDamaged) {
				t.Errorf("saving: %v", err)
			}
			checkCopy(t, copies[2], store)
			if _, err := OpenCopy(t.Context(), copies[1].paths, store); !errors.Is(err, ErrWrongSecret) {
				t.Errorf("opening an older copy: %v", err)
			}

			if err := store.Repair(t.Context(), func(tx *Tx) error { return tx.Delete(id) }); err != nil {
				t.Fatal(err)
			}
			if got, err := store.OlderKeyIDs(); err != nil || got != nil || !maps.Equal(everything(t, store), readable) {
				t.Errorf("after the repair: keys %v, %v, records %v, want %v", got, err, everything(t, store), readable)
			}
			if err := replaceRecoveryKey(t.Context(), store, otherKey); err != nil {
				t.Fatal(err)
			}
			checkCopy(t, copies[2], store)
			closeStore(t, store)
			checkWorkingKey(t, paths, "new", readable)
		})
	}
}

func TestKeysOfOlderCopiesThatAreNoKeys(t *testing.T) {
	for _, content := range []string{`{"masterKeys":["00"]}`, `{"masterKeys":[1]}`} {
		store := openJournal(t, newJournal(t), sampleKey)
		if err := store.save(t.Context(), time.Time{}, false, func(tx *Tx) error { return tx.put(NewID(), typeOlderKeys, "", []byte(content)) }); err != nil {
			t.Fatal(err)
		}
		if _, err := store.OlderKeyIDs(); !errors.Is(err, ErrDamaged) {
			t.Errorf("%s: %v", content, err)
		}
	}
}

// contentOfFolder returns everything about a folder that a program could change by accident.
func contentOfFolder(t *testing.T, folder string) map[string]string {
	t.Helper()
	found := make(map[string]string)
	if err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		found[path] = fmt.Sprint(info.Mode(), info.ModTime())
		if !entry.IsDir() {
			found[path] += string(readFile(t, path))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return found
}

func TestReadingACopyChangesNothing(t *testing.T) {
	for name, change := range map[string]string{
		"intact":                   ``,
		"with a damaged key slot":  `UPDATE keys_a SET body = x'00'`,
		"with a missing record":    `DELETE FROM records WHERE substr(id, 1, 2) = x'0901'`,
		"without its top":          `DELETE FROM top`,
		"with a damaged thumbnail": `UPDATE records SET data = x'00' WHERE substr(id, 1, 2) = x'0801'`,
		"with a stray row":         `INSERT INTO records VALUES (x'00', x'00')`,
		"with a broken database":   `PRAGMA secure_delete = ON; DELETE FROM records WHERE substr(id, 1, 2) = x'0901';` + losing("records", 1),
	} {
		for _, rights := range []disktest.Rights{disktest.AllRights, disktest.ReadingOnly} {
			t.Run(fmt.Sprint(name, ", rights ", rights), func(t *testing.T) {
				paths := journalWithFiles(t)
				changeDatabase(t, paths, change)
				for _, name := range []string{NewID().String(), NewID().String() + temporarySuffix} { // as other copies could use
					if err := os.WriteFile(filepath.Join(paths.Attachments, name), []byte("content"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				folder := filepath.Dir(paths.Database)
				for _, path := range []string{folder, paths.Attachments} {
					disktest.SetRights(t, path, rights)
					t.Cleanup(func() { disktest.SetRights(t, path, disktest.AllRights) })
				}
				before := contentOfFolder(t, folder)

				store := openCopyOf(t, paths, sampleKey)
				_, writeErr := store.WriteFile(t.Context(), NewID(), "", "", 1, strings.NewReader("1"))
				for name, err := range map[string]error{
					"Update":            store.Update(t.Context(), testTime, func(*Tx) error { t.Error("ran a change"); return nil }),
					"Repair":            store.Repair(t.Context(), func(*Tx) error { t.Error("ran a repair"); return nil }),
					"WriteFile":         writeErr,
					"RemoveUnusedFiles": store.RemoveUnusedFiles(t.Context()),
					"ChangePassphrase":  store.ChangePassphrase(t.Context(), sampleKey, newPassphrase(t, "a new passphrase")),
					"SetRecoveryKey":    store.SetRecoveryKey(t.Context(), newPassphrase(t, "a passphrase"), otherKey),
					"RemoveRecoveryKey": store.RemoveRecoveryKey(t.Context(), newPassphrase(t, "a passphrase")),
				} {
					if !errors.Is(err, ErrReadOnly) {
						t.Errorf("%s: %v", name, err)
					}
				}
				damage, replaceable, content, checked := damageOf(store), describe(store.ReplaceableDamage()), everything(t, store), fullCheck(t, store)
				restored := store.KeySlotRestored()
				closeStore(t, store)
				if !maps.Equal(contentOfFolder(t, folder), before) || restored {
					t.Error("something was changed")
				}

				for _, path := range []string{folder, paths.Attachments} {
					disktest.SetRights(t, path, disktest.AllRights)
				}
				original := openJournal(t, paths, sampleKey)
				want := damageOf(original)
				if original.KeySlotRestored() {
					want = []string{`key slot changed`}
				}
				if !slices.Equal(damage, want) || !slices.Equal(replaceable, describe(original.ReplaceableDamage())) ||
					!maps.Equal(content, everything(t, original)) || !slices.Equal(checked, fullCheck(t, original)) {
					t.Errorf("read %v, damage %q, want %v, damage %q", content, damage, everything(t, original), want)
				}
			})
		}
	}
}

// interruptedSave returns a database in the middle of a save, and the file that SQLite needs to undo that save. The
// save replaces so much that SQLite changes the database before the commit.
func interruptedSave(t *testing.T) (database, rollbackJournal []byte) {
	t.Helper()
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	for range 2 {
		if err := store.Update(t.Context(), testTime, func(tx *Tx) error {
			for number := range 5 {
				if err := tx.Put(largeRecord(number), "", largeContent(number)); err != nil {
					return err
				}
			}
			database, rollbackJournal = readFile(t, paths.Database), readFile(t, paths.Database+"-journal")
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	return database, rollbackJournal
}

func TestCopyThatCannotBeOpenedIsLeftAsItIs(t *testing.T) {
	for name, test := range map[string]struct {
		change func(t *testing.T, paths Paths)
		want   error
	}{
		"missing": {func(t *testing.T, paths Paths) { _ = os.Remove(paths.Database) }, ErrNotFound},
		"empty":   {func(t *testing.T, paths Paths) { changeFile(t, paths.Database, func([]byte) []byte { return nil }) }, ErrNotFound},
		"shortened": {func(t *testing.T, paths Paths) {
			changeFile(t, paths.Database, func(content []byte) []byte { return content[:19] })
		}, ErrUnreadable},
		// SQLite would make more files next to it.
		"marked as using a write-ahead log": {func(t *testing.T, paths Paths) {
			changeFile(t, paths.Database, func(content []byte) []byte { content[18], content[19] = 2, 2; return content })
		}, ErrUnreadable},
		"both key slots damaged": {func(t *testing.T, paths Paths) {
			changeDatabase(t, paths, `UPDATE keys_a SET body = x''; UPDATE keys_b SET body = x''`)
		}, ErrKeySlotsDamaged},
		"taken in the middle of a save": {func(t *testing.T, paths Paths) {
			database, rollbackJournal := interruptedSave(t)
			if err := errors.Join(os.WriteFile(paths.Database, database, 0o600), os.WriteFile(paths.Database+"-journal", rollbackJournal, 0o600)); err != nil {
				t.Fatal(err)
			}
		}, ErrUnreadable},
	} {
		t.Run(name, func(t *testing.T) {
			paths := journalWithFiles(t)
			test.change(t, paths)
			before := contentOfFolder(t, filepath.Dir(paths.Database))
			if _, err := OpenCopy(t.Context(), paths, sampleKey); !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if !maps.Equal(contentOfFolder(t, filepath.Dir(paths.Database)), before) {
				t.Error("something was changed")
			}
		})
	}
}

func TestSeveralCopiesShareAnAttachmentsFolder(t *testing.T) {
	store, paths, copies := journalWithCopies(t)
	folder := t.TempDir()
	for number, saved := range copies {
		database := filepath.Join(folder, fmt.Sprint(number, ".db"))
		if err := os.WriteFile(database, readFile(t, saved.paths.Database), 0o600); err != nil {
			t.Fatal(err)
		}
		copies[number].paths = Paths{Database: database, Attachments: paths.Attachments}
	}
	before := contentOfFolder(t, folder)
	for _, saved := range copies {
		checkCopy(t, saved, store)
	}
	if !maps.Equal(contentOfFolder(t, folder), before) {
		t.Error("something was changed")
	}
}

func TestCopyMadeDuringSavesHoldsTheJournalAsItWasAtOneMoment(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	folder, stopped := t.TempDir(), make(chan struct{})
	writing, stop := context.WithCancel(t.Context())
	defer stop()
	var copies []Paths
	var copyErr error
	go func() {
		defer close(stopped)
		for copyErr == nil && writing.Err() == nil {
			copied := Paths{Database: filepath.Join(folder, fmt.Sprint(len(copies), ".db")), Attachments: paths.Attachments}
			copyErr = store.CopyTo(t.Context(), copied.Database)
			copies = append(copies, copied)
		}
	}()
	for number := 1; number <= 8; number++ {
		saveNumber(t, store, number)
	}
	stop()
	<-stopped
	if copyErr != nil {
		t.Fatal(copyErr)
	}
	for _, copied := range copies {
		for _, secret := range []CopySecret{sampleKey, store} {
			found := openCopyOf(t, copied, secret)
			lastNumber(t, found)
			if damage := slices.Concat(found.Damage(), found.ReplaceableDamage()); damage != nil {
				t.Errorf("damage %q", describe(damage))
			}
		}
	}
}

func TestCopyToASlowDriveDelaysNothingElse(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	saveNumber(t, store, 1)
	copyIn := func(folder string) Paths {
		return Paths{Database: filepath.Join(folder, "copy.db"), Attachments: paths.Attachments}
	}
	slow, other := copyIn(t.TempDir()), copyIn(t.TempDir())
	reached, connected, copied := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	doAtSteps(t, func(step int) {
		if step != 3 { // the file on the drive is made, but empty
			return
		}
		close(reached)
		select {
		case <-connected:
		case <-time.After(5 * time.Second):
			t.Error("something had to wait for the drive")
		}
	})
	go func() { copied <- store.CopyTo(t.Context(), slow.Database) }()
	<-reached
	saveNumber(t, store, 2)
	if number := lastNumber(t, store); number != 2 {
		t.Errorf("read save %d", number)
	}
	if err := store.CopyTo(t.Context(), other.Database); err != nil {
		t.Error(err)
	}
	closeStore(t, store)
	close(connected)
	if err := <-copied; err != nil {
		t.Fatal(err)
	}
	for want, made := range map[int]Paths{1: slow, 2: other} {
		if number := lastNumber(t, openCopyOf(t, made, sampleKey)); number != want {
			t.Errorf("copied save %d, want %d", number, want)
		}
	}
	checkFolder(t, paths)
}

func TestCopyThatIsRefusedLeavesEverythingAsItWas(t *testing.T) {
	for name, test := range map[string]struct {
		change string // of the database beforehand
		target string // in the folder of the journal
		want   error
	}{
		"of a damaged journal":        {`DELETE FROM top`, "copy.db", ErrDamaged},
		"to a name that is taken":     {``, "journal.db", fs.ErrExist},
		"to a folder that is missing": {``, filepath.Join("missing", "copy.db"), ErrNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			paths := journalWithFiles(t)
			changeDatabase(t, paths, test.change)
			folder := filepath.Dir(paths.Database)
			store := openJournal(t, paths, sampleKey)
			content := func() map[string]string {
				found := contentOfFolder(t, folder)
				delete(found, folder) // the temporary file changes the time of the folder
				return found
			}
			before := content()
			if err := store.CopyTo(t.Context(), filepath.Join(folder, test.target)); !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if !maps.Equal(content(), before) {
				t.Error("something was changed")
			}
		})
	}
}
