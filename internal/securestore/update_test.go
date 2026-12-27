package securestore

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk"
)

// save puts one record with a text as its content.
func save(t *testing.T, store *Store, id ID, text string) {
	t.Helper()
	if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error { return tx.Put(id, "a text", quoted(text)) }); err != nil {
		t.Fatal(err)
	}
}

func text(t *testing.T, store *Store, id ID) string {
	t.Helper()
	record, err := store.Record(id)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Trim(string(record.Content()), `"`)
}

func versionOf(t *testing.T, store *Store, id ID) int64 {
	t.Helper()
	record, err := store.Record(id)
	if err != nil {
		t.Fatal(err)
	}
	return record.Version()
}

func quoted(text string) []byte { return fmt.Appendf(nil, "%q", text) }

// everything returns everything a journal stores about its records, and when it last changed.
func everything(t *testing.T, store *Store) map[ID]string {
	t.Helper()
	found := map[ID]string{{}: store.LastChange().UTC().String()}
	for record, err := range store.Records() {
		if err != nil {
			t.Fatal(err)
		}
		if _, twice := found[record.ID()]; twice {
			t.Errorf("record %v came twice", record.ID())
		}
		found[record.ID()] = fmt.Sprintf("%d %q %s", record.Version(), record.Description(), record.Content())
	}
	return found
}

func TestChangesOfOneSaveAppearTogether(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	kept, changed, deleted, added := NewID(), NewID(), NewID(), NewID()

	if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error {
		return errors.Join(
			tx.Put(kept, "2026-12-24", []byte(`{"text":"Snow."}`)),
			tx.Put(changed, "2026-12-25", []byte(`{"text":"More snow."}`)),
			tx.Put(deleted, "2026-12-26", []byte(`{"text":"Rain."}`)),
		)
	}); err != nil {
		t.Fatal(err)
	}
	first := store.LastChange()
	if err := store.Update(t.Context(), testTime.Add(time.Hour), func(tx *Tx) error {
		return errors.Join(
			tx.Put(changed, "2026-12-27", []byte(`{"text":"Ice."}`)),
			tx.Delete(deleted),
			tx.Put(added, "", []byte(`null`)),
		)
	}); err != nil {
		t.Fatal(err)
	}
	if !first.Equal(testTime) || !store.LastChange().Equal(testTime.Add(time.Hour)) {
		t.Errorf("last changed at %v, then %v", first, store.LastChange())
	}

	want := map[ID]string{
		{}:      "2026-12-25 03:15:00 +0000 UTC",
		kept:    fmt.Sprintf(`%d "2026-12-24" {"text":"Snow."}`, versionOf(t, store, kept)),
		changed: fmt.Sprintf(`%d "2026-12-27" {"text":"Ice."}`, versionOf(t, store, changed)),
		added:   fmt.Sprintf(`%d "" null`, versionOf(t, store, changed)),
	}
	if got := everything(t, store); !maps.Equal(got, want) {
		t.Errorf("after saving: got %v, want %v", got, want)
	}
	closeStore(t, store)

	store = openJournal(t, paths, sampleKey)
	if got := everything(t, store); !maps.Equal(got, want) {
		t.Errorf("after reopening: got %v, want %v", got, want)
	}
	if record, err := store.Record(changed); err != nil || record.ID() != changed || record.Version() <= versionOf(t, store, kept) {
		t.Errorf("one record: %v, %v", record.Version(), err)
	}
	if _, err := store.Record(deleted); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted record: %v", err)
	}
}

func TestVersionsAreNeverUsedAgain(t *testing.T) {
	store, id := openJournal(t, newJournal(t), sampleKey), NewID()
	save(t, store, id, "first")
	first, err := store.Record(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error { return tx.Delete(id) }); err != nil {
		t.Fatal(err)
	}
	save(t, store, id, "second")
	if second, err := store.Record(id); err != nil || second.Version() <= first.Version() {
		t.Errorf("version %d after %d, %v", second.Version(), first.Version(), err)
	}
}

func TestReadingDuringASaveSeesItsChanges(t *testing.T) {
	store := openJournal(t, newJournal(t), sampleKey)
	kept, changed, deleted, added := NewID(), NewID(), NewID(), NewID()
	for _, id := range []ID{kept, changed, deleted} {
		save(t, store, id, "before")
	}

	if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error {
		if err := errors.Join(tx.Put(changed, "", quoted("after")), tx.Delete(deleted), tx.Put(added, "", quoted("new"))); err != nil {
			return err
		}
		if _, err := tx.Record(deleted); !errors.Is(err, ErrNotFound) {
			t.Errorf("deleted record: %v", err)
		}
		if err := tx.Delete(deleted); !errors.Is(err, ErrNotFound) {
			t.Errorf("deleted twice: %v", err)
		}
		got := make(map[ID]string)
		for record, err := range tx.Records() {
			if err != nil {
				return err
			}
			single, err := tx.Record(record.ID())
			if err != nil || single.Version() != record.Version() {
				t.Errorf("read alone as version %d, %v", single.Version(), err)
			}
			got[record.ID()] = string(record.Content())
		}
		if want := (map[ID]string{kept: `"before"`, changed: `"after"`, added: `"new"`}); !maps.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestContentComesBackWithTheSameMeaning(t *testing.T) {
	store := openJournal(t, newJournal(t), sampleKey)
	for content, want := range map[string]string{
		`{"text":"<b>bold</b> & \"quoted\"\n\n# 日記 🦌\u2028"}`: "",
		`{"b":1.50,"a":12345678901234567890}`:                 "",
		" { \"spaces\" : [ 1 , 2 ] }\n":                       `{"spaces":[1,2]}`,
		`"\u003cp\u003e"`:                                     `"<p>"`,
	} {
		if want == "" {
			want = strings.ReplaceAll(content, `\u2028`, "\u2028")
		}
		id := NewID()
		if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error { return tx.Put(id, "", []byte(content)) }); err != nil {
			t.Fatal(err)
		}
		if record, err := store.Record(id); err != nil || string(record.Content()) != want {
			t.Errorf("%s came back as %s, %v", content, record.Content(), err)
		}
	}
}

func TestFailedSaveLeavesNoTrace(t *testing.T) {
	kept, added := NewID(), NewID()
	errOwn := errors.New("the caller's own error")
	type attempt struct {
		tx     *Tx
		cancel context.CancelFunc
	}
	changes := func(tx *Tx) error {
		return errors.Join(tx.Put(kept, "", quoted("changed")), tx.Put(added, "", quoted("added")))
	}

	for name, test := range map[string]struct {
		change func(attempt) error
		want   error // nil for any error
	}{
		"the caller returns an error": {func(a attempt) error { return errors.Join(changes(a.tx), errOwn) }, errOwn},
		"the context ends":            {func(a attempt) error { a.cancel(); return changes(a.tx) }, context.Canceled},
		"the context ends after the changes": {func(a attempt) error {
			defer a.cancel()
			return changes(a.tx)
		}, context.Canceled},
		"the content is not JSON": {func(a attempt) error { return errors.Join(changes(a.tx), a.tx.Put(kept, "", []byte("{"))) }, nil},
		"the caller ignores a failure": {func(a attempt) error {
			_ = a.tx.Put(kept, "", []byte("{"))
			_ = changes(a.tx)
			return nil
		}, nil},
		"the description is not text": {func(a attempt) error { return a.tx.Put(kept, "\xff", quoted("changed")) }, nil},
		"the caller panics":           {func(a attempt) error { return errors.Join(changes(a.tx), panicWith(errOwn)) }, errOwn},
	} {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			store := openJournal(t, paths, sampleKey)
			save(t, store, kept, "before")
			before := everything(t, store)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			err := func() (err error) {
				defer func() {
					if value := recover(); value != nil {
						err = value.(error)
					}
				}()
				return store.Update(ctx, testTime.Add(time.Hour), func(tx *Tx) error { return test.change(attempt{tx, cancel}) })
			}()
			if err == nil || test.want != nil && !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}

			checkUnchanged(t, paths, store, before)
		})
	}
}

func panicWith(err error) error { panic(err) }

// checkUnchanged also checks that the store still works.
func checkUnchanged(t *testing.T, paths Paths, store *Store, before map[ID]string) {
	t.Helper()
	if got := everything(t, store); !maps.Equal(got, before) {
		t.Errorf("in memory: got %v, want %v", got, before)
	}
	closeStore(t, store)
	store = openJournal(t, paths, sampleKey)
	if got := everything(t, store); !maps.Equal(got, before) {
		t.Errorf("on disk: got %v, want %v", got, before)
	}
	id := NewID()
	save(t, store, id, "still works")
	if got := text(t, store, id); got != "still works" {
		t.Errorf("the next save gave %q", got)
	}
}

// Each transaction waits for the disk several times, which takes most of the time of a save.
func TestSaveIsOneTransaction(t *testing.T) {
	paths := journalWithFiles(t)
	store := openJournal(t, paths, sampleKey)
	file := writeNewFile(t, store, otherPhoto, sampleContent(10))
	// The header of a database counts the transactions that changed it.
	transactions := func() uint32 { return binary.BigEndian.Uint32(readFile(t, paths.Database)[24:]) }
	before := transactions()
	if err := store.Update(t.Context(), testTime, func(tx *Tx) error {
		return errors.Join(tx.Put(NewID(), "", quoted("new")), tx.Put(referringRecord, "", quoted("changed")), tx.PutFile(file, ""), tx.Delete(photo))
	}); err != nil {
		t.Fatal(err)
	}
	if got := transactions() - before; got != 1 {
		t.Errorf("%d transactions", got)
	}
}

func TestSaveWithoutChangesKeepsTheJournalAsItIs(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	before := readFile(t, paths.Database)
	if err := store.Update(t.Context(), testTime.Add(time.Hour), func(*Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if string(readFile(t, paths.Database)) != string(before) || !store.LastChange().Equal(testTime) {
		t.Error("something changed")
	}
}

func TestJournalCanBeUsedWhileReadingAllRecords(t *testing.T) {
	store := openJournal(t, newJournal(t), sampleKey)
	for range 20 {
		save(t, store, NewID(), "before")
	}
	count := 0
	for record, err := range store.Records() {
		if err != nil {
			t.Fatal(err)
		}
		count++
		save(t, store, record.ID(), "after")
		if got := text(t, store, record.ID()); got != "after" {
			t.Errorf("got %q", got)
		}
	}
	if count != 20 {
		t.Errorf("%d records, want 20", count)
	}
}

func TestOpeningDuringASaveShowsTheJournalBeforeIt(t *testing.T) {
	paths := newJournal(t)
	store, id := openJournal(t, paths, sampleKey), NewID()
	save(t, store, id, "before")
	before := everything(t, store)
	if err := store.Update(t.Context(), testTime.Add(time.Hour), func(tx *Tx) error {
		if err := tx.Put(id, "", quoted("after")); err != nil {
			return err
		}
		if got := everything(t, openJournal(t, paths, sampleKey)); !maps.Equal(got, before) {
			t.Errorf("got %v, want %v", got, before)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSeveralGoroutinesCanUseTheStore(t *testing.T) {
	paths := newJournal(t)
	store, id := openJournal(t, paths, sampleKey), NewID()
	save(t, store, id, "0")

	var running sync.WaitGroup
	for range 4 {
		running.Go(func() {
			for range 10 {
				if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error {
					record, err := tx.Record(id)
					if err != nil {
						return err
					}
					var n int
					if _, err := fmt.Sscanf(string(record.Content()), `"%d"`, &n); err != nil {
						return err
					}
					return tx.Put(id, "", quoted(fmt.Sprint(n+1)))
				}); err != nil {
					t.Error(err)
				}
			}
		})
		running.Go(func() {
			for range 10 {
				for _, err := range store.Records() {
					if err != nil {
						t.Error(err)
					}
				}
			}
		})
	}
	running.Wait()
	if got := text(t, store, id); got != "40" {
		t.Errorf("counted to %s, want 40", got)
	}
}

func TestClosedStoreRefusesEverything(t *testing.T) {
	store, id := openJournal(t, newJournal(t), sampleKey), NewID()
	save(t, store, id, "a text")
	all, folder := store.Records(), t.TempDir()
	closeStore(t, store)
	closeStore(t, store)

	_, recordErr := store.Record(id)
	_, openErr := store.OpenFile(id)
	_, _, copyErr := store.CopyTo(t.Context(), Paths{filepath.Join(folder, "copy.db"), folder})
	_, writeErr := store.WriteFile(t.Context(), id, "", "", 0, strings.NewReader(""))
	var filesErr error
	for _, filesErr = range store.Files() {
	}
	var recordsErr error
	for _, recordsErr = range all {
	}
	for name, err := range map[string]error{
		"Update":            store.Update(t.Context(), testTime, func(*Tx) error { t.Error("ran a change"); return nil }),
		"Record":            recordErr,
		"Records":           recordsErr,
		"OpenFile":          openErr,
		"WriteFile":         writeErr,
		"Files":             filesErr,
		"CheckDatabase":     store.CheckDatabase(t.Context()),
		"CheckCopies":       store.CheckCopies(t.Context(), folder, ID{}, func(ID, Problem) error { t.Error("checked a copy"); return nil }),
		"CopyAgain":         store.CopyAgain(t.Context(), id, folder),
		"ConfirmDamage":     store.ConfirmDamage(t.Context(), []ID{id}),
		"CheckFiles":        store.CheckFiles(t.Context(), ID{}, FullSpeed, func(ID, *Damage) { t.Error("checked a file") }),
		"RemoveUnusedFiles": store.RemoveUnusedFiles(t.Context()),
		"ChangePassphrase":  store.ChangePassphrase(t.Context(), sampleKey, Passphrase{}),
		"SetRecoveryKey":    store.SetRecoveryKey(t.Context(), Passphrase{}, sampleKey),
		"RemoveRecoveryKey": store.RemoveRecoveryKey(t.Context(), Passphrase{}),
		"Duplicate":         store.Duplicate(t.Context(), Paths{filepath.Join(folder, "journal.db"), filepath.Join(folder, "attachments")}),
		"CopyTo":            copyErr,
		"CopyFiles":         store.CopyFiles(t.Context(), folder, false),
	} {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNothingReadableReachesTheDisk(t *testing.T) {
	paths := newJournal(t)
	store, id := openJournal(t, paths, sampleKey), NewID()

	const secret = "Zugspitze"
	files := make(map[string]bool)
	doAtSteps(t, func(int) {
		if err := filepath.WalkDir(filepath.Dir(paths.Database), func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			files[entry.Name()] = true
			content := string(readFile(t, path))
			for _, readable := range []string{secret, fmt.Sprintf("%x", secret), id.String(), "description"} {
				if strings.Contains(content, readable) {
					t.Errorf("%s contains %q", entry.Name(), readable)
				}
			}
			return nil
		}); err != nil {
			t.Error(err)
		}
	})
	content := strings.Repeat(secret, 200_000)
	for range 2 {
		file, err := store.WriteFile(t.Context(), NewID(), secret, secret, int64(len(content)), strings.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Update(t.Context(), testTime, func(tx *Tx) error {
			return errors.Join(tx.Put(id, secret, quoted(secret)), tx.PutFile(file, secret))
		}); err != nil {
			t.Fatal(err)
		}
	}
	if !files["journal.db"] || !files["journal.db-journal"] || len(files) != 6 { // two attachments, each also under its temporary name
		t.Errorf("searched only %v", files)
	}
}

// Errors are logged, so they must not contain anything private.
func TestErrorsRevealNothing(t *testing.T) {
	const private = "Zugspitze"
	store := openJournal(t, newJournal(t), sampleKey)
	missing := pathsIn(filepath.Join(t.TempDir(), private))
	_, openErr := Open(t.Context(), missing, sampleKey, newestVersion)
	_, inspectErr := Inspect(missing)
	store.folder = filepath.Join(missing.Attachments, private)
	_, writeErr := store.WriteFile(t.Context(), NewID(), private, private, 1, strings.NewReader("1"))
	put := func(content string) error {
		return store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.Put(NewID(), private, []byte(content)) })
	}
	for name, err := range map[string]error{
		"a name used twice":           put(`{"` + private + `":1,"` + private + `":2}`),
		"text that is not JSON":       put(private),
		"opening in a missing folder": openErr,
		"inspecting it":               inspectErr,
		"creating in it":              createSample(missing),
		"renaming a file":             ExplainFileError(disk.Move(filepath.Join(missing.Attachments, "a"), filepath.Join(missing.Attachments, "b"))),
		"writing a file":              writeErr,
	} {
		if err == nil || strings.Contains(err.Error(), private) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
