package securestore

import (
	"context"
	"crypto/sha256"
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
	store, err := OpenCopy(t.Context(), paths, secret, newestVersion)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeStore(t, store) })
	return store
}

type savedCopy struct {
	paths  Paths
	secret RecoveryKey // from that time
	want   map[ID]string
}

// journalWithCopies has a copy from before each of two changes of its recovery key, and one from after them.
func journalWithCopies(t *testing.T) (*Store, Paths, []savedCopy) {
	t.Helper()
	paths := journalWithFiles(t)
	store := openJournal(t, paths, sampleKey)
	keys := []RecoveryKey{sampleKey, otherKey, sampleKey}
	var copies []savedCopy
	for number, current := range keys {
		save(t, store, intactRecord, fmt.Sprint("copy ", number))
		copies = append(copies, savedCopy{copyOf(t, paths), current, everything(t, store)})
		if number+1 < len(keys) {
			if err := replaceRecoveryKey(t.Context(), store, keys[number+1]); err != nil {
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

func TestCopiesOpenOnlyWithWhatOpenedTheJournalAtThatTime(t *testing.T) {
	store, paths, copies := journalWithCopies(t)
	for _, saved := range copies {
		checkCopy(t, saved, saved.secret)
	}
	secretOf := func(store *Store) CopySecret {
		secret, _, err := store.CopyTo(t.Context(), Paths{filepath.Join(t.TempDir(), "copy.db"), paths.Attachments})
		if err != nil {
			t.Fatal(err)
		}
		return secret
	}
	current := secretOf(store)
	checkCopy(t, copies[2], current)
	other := pathsIn(t.TempDir())
	if err := createSample(other); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		paths  Paths
		secret CopySecret
	}{
		"an older copy, with the current key":                   {copies[0].paths, current},
		"a copy from between the changes, with the current key": {copies[1].paths, current},
		"a copy, with another recovery key":                     {copies[1].paths, sampleKey},
		"another journal, with the current key":                 {other, current},
		"a copy, with the key of another journal":               {copies[2].paths, secretOf(openJournal(t, other, sampleKey))},
	} {
		if _, err := OpenCopy(t.Context(), test.paths, test.secret, newestVersion); !errors.Is(err, ErrWrongSecret) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got, want := len(recordRows(t, paths)), len(recordRows(t, copies[0].paths)); got != want {
		t.Errorf("the changes left %d records, want %d", got, want)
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
		info, err := os.Lstat(path) // on Windows, entry.Info can return an outdated time for a folder
		if err != nil {
			return err
		}
		found[path] = fmt.Sprint(info.Mode(), info.ModTime())
		if !entry.IsDir() {
			found[path] += fmt.Sprintf(", %d bytes, SHA-256 %x", info.Size(), sha256.Sum256(readFile(t, path)))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return found
}

func checkNothingChanged(t *testing.T, before, after map[string]string) {
	t.Helper()
	all := maps.Clone(before)
	maps.Copy(all, after)
	for path := range all {
		if before[path] != after[path] {
			t.Errorf("%s was %q before, and is %q now", path, before[path], after[path])
		}
	}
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
				checkNothingChanged(t, before, contentOfFolder(t, folder))
				if restored {
					t.Error("a key slot was restored")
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
			if _, err := OpenCopy(t.Context(), paths, sampleKey, newestVersion); !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			checkNothingChanged(t, before, contentOfFolder(t, filepath.Dir(paths.Database)))
		})
	}
}

func TestSeveralCopiesShareAnAttachmentsFolder(t *testing.T) {
	_, paths, copies := journalWithCopies(t)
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
		checkCopy(t, saved, saved.secret)
	}
	checkNothingChanged(t, before, contentOfFolder(t, folder))
}

func TestCopyMadeDuringSavesHoldsTheJournalAsItWasAtOneMoment(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	folder, stopped := t.TempDir(), make(chan struct{})
	writing, stop := context.WithCancel(t.Context())
	defer stop()
	type copied struct {
		paths  Paths
		secret CopySecret
	}
	var copies []copied
	var copyErr error
	go func() {
		defer close(stopped)
		for copyErr == nil && writing.Err() == nil {
			next := copied{paths: Paths{Database: filepath.Join(folder, fmt.Sprint(len(copies), ".db")), Attachments: paths.Attachments}}
			next.secret, _, copyErr = store.CopyTo(t.Context(), next.paths)
			copies = append(copies, next)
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
		for _, secret := range []CopySecret{sampleKey, copied.secret} {
			found := openCopyOf(t, copied.paths, secret)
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
	go func() {
		_, _, err := store.CopyTo(t.Context(), slow)
		copied <- err
	}()
	<-reached
	saveNumber(t, store, 2)
	if number := lastNumber(t, store); number != 2 {
		t.Errorf("read save %d", number)
	}
	if _, _, err := store.CopyTo(t.Context(), other); err != nil {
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
			if _, _, err := store.CopyTo(t.Context(), Paths{filepath.Join(folder, test.target), paths.Attachments}); !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			checkNothingChanged(t, before, content())
		})
	}
}
