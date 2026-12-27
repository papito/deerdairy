package securestore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk/disktest"
)

var (
	otherKey     = must(ParseRecoveryKey("000G-40R4-0M30-E209-185G-R38E-1ZDM"))
	bothTestKeys = map[string]RecoveryKey{"old": sampleKey, "new": otherKey}
)

// replaceRecoveryKey does what SetRecoveryKey does, but needs no passphrase. Making keys from passphrases is slow.
func replaceRecoveryKey(ctx context.Context, store *Store, recoveryKey RecoveryKey) error {
	return store.save(ctx, time.Time{}, false, func(tx *Tx) error {
		return tx.changeMasterKey(newArgon2Settings(), newKey(), recoveryKey.publicKey())
	})
}

// workingKeys returns the names of the recovery keys that open a journal, after checking that everything is in it.
func workingKeys(t *testing.T, paths Paths, keys map[string]RecoveryKey, want map[ID]string) (names []string) {
	t.Helper()
	for name, recoveryKey := range keys {
		store, err := Open(t.Context(), paths, recoveryKey, newestVersion)
		if errors.Is(err, ErrWrongSecret) {
			continue
		} else if err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
		if got := everything(t, store); !maps.Equal(got, want) || store.Damage() != nil || store.KeySlotRestored() {
			t.Errorf("opened with the %s key: got %v, want %v, damage %q, restored: %v", name, got, want, damageOf(store), store.KeySlotRestored())
		}
		closeStore(t, store)
	}
	return names
}

func checkWorkingKey(t *testing.T, paths Paths, want string, content map[ID]string) {
	t.Helper()
	if got := workingKeys(t, paths, bothTestKeys, content); !slices.Equal(got, []string{want}) {
		t.Errorf("opened by the keys %q, want %q", got, want)
	}
}

func TestOnlyTheCurrentSecretsOpenTheJournal(t *testing.T) {
	if testing.Short() {
		t.Skip("makes many keys from passphrases")
	}
	first, second, third := newPassphrase(t, "the first passphrase"), newPassphrase(t, "the second passphrase"), newPassphrase(t, "the third passphrase")
	firstKey, secondKey := NewRecoveryKey(), NewRecoveryKey()
	paths := pathsIn(t.TempDir())
	store, err := Create(t.Context(), paths, first, &firstKey, testVersion, testTime)
	if err != nil {
		t.Fatal(err)
	}
	save(t, store, NewID(), "a text")
	addFile(t, store, photo, sampleContent(10))
	id, want := store.JournalID(), everything(t, store)

	for _, step := range []struct {
		name        string
		openWith    Secret // nil to go on with the open journal
		change      func(*Store) error
		right       []Secret
		wrong       Secret
		recoveryKey *RecoveryKey
	}{
		{"change the passphrase", nil, func(store *Store) error { return store.ChangePassphrase(t.Context(), first, second) },
			[]Secret{second, firstKey}, first, &firstKey},
		{"replace a forgotten passphrase", firstKey, func(store *Store) error { return store.ChangePassphrase(t.Context(), firstKey, third) },
			[]Secret{third, firstKey}, second, &firstKey},
		{"replace the recovery key", nil, func(store *Store) error { return store.SetRecoveryKey(t.Context(), third, secondKey) },
			[]Secret{secondKey}, firstKey, &secondKey},
		{"remove the recovery key", nil, func(store *Store) error { return store.RemoveRecoveryKey(t.Context(), third) },
			[]Secret{third}, secondKey, nil},
		{"add a recovery key", nil, func(store *Store) error { return store.SetRecoveryKey(t.Context(), third, firstKey) },
			[]Secret{firstKey}, secondKey, &firstKey},
	} {
		t.Run(step.name, func(t *testing.T) {
			if step.openWith != nil {
				closeStore(t, store)
				store = must(Open(t.Context(), paths, step.openWith, newestVersion))
			}
			if err := step.change(store); err != nil {
				t.Fatal(err)
			}
			check := func(store *Store) {
				t.Helper()
				if got := everything(t, store); !maps.Equal(got, want) || store.Damage() != nil {
					t.Errorf("got %v, want %v, damage %q", got, want, damageOf(store))
				}
				checkContent(t, store, photo, sampleContent(10))
				if store.JournalID() != id || store.ContentVersion() != testVersion {
					t.Errorf("journal %v with content version %v", store.JournalID(), store.ContentVersion())
				}
				if got := store.HasRecoveryKey(); got != (step.recoveryKey != nil) {
					t.Errorf("has a recovery key: %v", got)
				}
				for _, recoveryKey := range []RecoveryKey{firstKey, secondKey} {
					var want error
					if step.recoveryKey == nil || recoveryKey.value() != step.recoveryKey.value() {
						want = ErrWrongSecret
					}
					if err := store.CheckSecret(t.Context(), recoveryKey); !errors.Is(err, want) {
						t.Errorf("checked a recovery key: %v, want %v", err, want)
					}
				}
			}
			check(store)
			for _, secret := range step.right {
				opened := openJournal(t, paths, secret)
				check(opened)
				closeStore(t, opened)
			}
			if _, err := Open(t.Context(), paths, step.wrong, newestVersion); !errors.Is(err, ErrWrongSecret) {
				t.Errorf("the old secret: %v", err)
			}
			save(t, store, ID{1}, step.name)
			want = everything(t, store)
		})
	}
	closeStore(t, store)
}

func TestChangingSecretsNeedsTheCurrentOne(t *testing.T) {
	passphrase, wrong := newPassphrase(t, "the right passphrase"), newPassphrase(t, "a wrong passphrase")
	paths := pathsIn(t.TempDir())
	store, err := Create(t.Context(), paths, passphrase, &sampleKey, testVersion, testTime)
	if err != nil {
		t.Fatal(err)
	}
	save(t, store, NewID(), "a text")
	before, content := everything(t, store), readFile(t, paths.Database)
	for name, err := range map[string]error{
		"a wrong passphrase for a new one":          store.ChangePassphrase(t.Context(), wrong, wrong),
		"a wrong recovery key for a new passphrase": store.ChangePassphrase(t.Context(), NewRecoveryKey(), wrong),
		"a wrong passphrase for a new recovery key": store.SetRecoveryKey(t.Context(), wrong, NewRecoveryKey()),
		"a wrong passphrase to remove the only key": store.RemoveRecoveryKey(t.Context(), wrong),
	} {
		if !errors.Is(err, ErrWrongSecret) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := store.CheckSecret(t.Context(), sampleKey); err != nil || !bytes.Equal(readFile(t, paths.Database), content) {
		t.Errorf("something changed, and the recovery key gives %v", err)
	}
	checkUnchanged(t, paths, store, before)
}

func TestSecretsOfADamagedJournalChangeOnlyAfterARepair(t *testing.T) {
	paths := damagedJournal(t, false)
	passphrase := newPassphrase(t, "the new passphrase")
	content := readFile(t, paths.Database)
	store := openJournal(t, paths, sampleKey)
	for name, err := range map[string]error{
		"changing the passphrase":    store.ChangePassphrase(t.Context(), sampleKey, passphrase),
		"replacing the recovery key": store.SetRecoveryKey(t.Context(), passphrase, otherKey),
		"removing the recovery key":  store.RemoveRecoveryKey(t.Context(), passphrase),
	} {
		if !errors.Is(err, ErrDamaged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !bytes.Equal(readFile(t, paths.Database), content) {
		t.Error("the journal was changed")
	}
	if got := text(t, store, intactRecord); got != "before" {
		t.Errorf("read %q with the recovery key", got)
	}

	damaged := store.Damage()
	if err := store.Repair(t.Context(), func(tx *Tx) error {
		for _, damage := range damaged {
			if damage.Part == PartRecord {
				if err := tx.Delete(damage.ID); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := everything(t, store)
	if err := store.ChangePassphrase(t.Context(), sampleKey, passphrase); err != nil {
		t.Fatal(err)
	}
	closeStore(t, store)
	for _, secret := range []Secret{passphrase, sampleKey} {
		store := openJournal(t, paths, secret)
		if got := everything(t, store); !maps.Equal(got, want) || store.Damage() != nil {
			t.Errorf("opened with a %T: got %v, want %v, damage %q", secret, got, want, damageOf(store))
		}
		closeStore(t, store)
	}
}

// journalToChange has records in several groups, some of which are too large for one page, and files.
func journalToChange(t *testing.T) (Paths, map[ID]string) {
	t.Helper()
	paths := journalWithFiles(t)
	store := openJournal(t, paths, sampleKey)
	for i := range 4 {
		save(t, store, ID{byte(100 + i/2), byte(i)}, strings.Repeat(fmt.Sprint(i), i*20_000))
	}
	want := everything(t, store)
	closeStore(t, store)
	return paths, want
}

// encryptedRows returns everything encrypted with the master key, and the parts of a key slot that change with it.
func encryptedRows(t *testing.T, paths Paths) map[string][][]byte {
	t.Helper()
	db := must(openDatabase(paths.Database))
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(t.Context(), `SELECT 'record', data FROM records
		UNION ALL SELECT 'group', data FROM groups
		UNION ALL SELECT 'top', data FROM top
		UNION ALL SELECT 'key slot', by_passphrase FROM keys_a
		UNION ALL SELECT 'key slot', by_recovery_key FROM keys_a
		UNION ALL SELECT 'key slot', body FROM keys_a
		UNION ALL SELECT 'key slot', checksum FROM keys_a
		UNION ALL SELECT 'key slot', header ->> 'salt' FROM keys_a`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	found := make(map[string][][]byte)
	for rows.Next() {
		var kind string
		var data []byte
		if err := rows.Scan(&kind, &data); err != nil {
			t.Fatal(err)
		}
		found[kind] = append(found[kind], data)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return found
}

// SQLite leaves copies of rows in the unused space of its pages when it moves them. Someone with an old passphrase and
// an old copy of the journal could decrypt the copies made with the old keys.
func TestNothingOfTheOldKeysIsLeftInTheFile(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	const window = 16
	old := make(map[[window]byte]string)
	remember := func() (stored map[string]int) {
		stored = make(map[string]int)
		for kind, rows := range encryptedRows(t, paths) {
			for _, row := range rows {
				for start := 0; start+window <= len(row); start += window {
					old[[window]byte(row[start:])] = kind
					stored[kind]++
				}
			}
		}
		return stored
	}
	search := func() map[string]int {
		found, content := make(map[string]int), readFile(t, paths.Database)
		for start := range len(content) - window + 1 {
			if kind, isOld := old[[window]byte(content[start:])]; isOld {
				found[kind]++
			}
		}
		return found
	}

	random := rand.New(rand.NewPCG(1, 0))
	var ids []ID
	for _, recoveryKey := range []RecoveryKey{otherKey, sampleKey} {
		var stored map[string]int
		for range 20 {
			for range 40 {
				ids = append(ids, ID{byte(random.IntN(256)), byte(len(ids)), byte(len(ids) >> 8)})
			}
			if err := store.Update(t.Context(), testTime, func(tx *Tx) error {
				for _, id := range append(ids[len(ids)-40:], ids[random.IntN(len(ids))]) {
					if err := tx.Put(id, strings.Repeat("d", random.IntN(2000)), quoted(strings.Repeat("c", random.IntN(4000)))); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			stored = remember()
		}
		if found := search(); len(found) != len(stored) || found["record"] <= stored["record"] || found["group"] <= stored["group"] {
			t.Fatalf("SQLite left too few copies for this test: found %v, stored %v", found, stored)
		}
		want := everything(t, store)
		if err := replaceRecoveryKey(t.Context(), store, recoveryKey); err != nil {
			t.Fatal(err)
		}
		if found := search(); len(found) > 0 {
			t.Errorf("old encrypted data is still in the file, counted in parts of %d bytes: %v", window, found)
		}
		if !maps.Equal(everything(t, store), want) {
			t.Error("the records changed")
		}
	}
}

func TestChangeOfSecretsStoppedAtAnyStep(t *testing.T) {
	type journal struct {
		paths Paths
		want  map[ID]string
	}
	start := sync.OnceValue(func() journal {
		paths, want := journalToChange(t)
		return journal{paths, want}
	})
	stopAtEachStep(t,
		func(t *testing.T) Paths { return copyOf(t, start().paths) },
		func(t *testing.T, paths Paths) {
			if err := replaceRecoveryKey(t.Context(), openJournal(t, paths, sampleKey), otherKey); err != nil {
				t.Fatal(err)
			}
		},
		func(t *testing.T, paths Paths, finished bool) {
			got := workingKeys(t, paths, bothTestKeys, start().want)
			if !slices.Equal(got, []string{"new"}) && (finished || !slices.Equal(got, []string{"old"})) {
				t.Errorf("opened by the keys %q", got)
			}
		})
}

func TestChangesOfSecretsStoppedAtRandomTimes(t *testing.T) {
	const count = 5
	keys := make(map[string]RecoveryKey)
	keyNumber := func(number int) RecoveryKey { return RecoveryKey{hide([16]byte{byte(number % count)})} }
	for number := range count {
		keys[fmt.Sprint(number)] = keyNumber(number)
	}
	var want map[ID]string
	stopAtRandomTimes(t, 10,
		func(t *testing.T) Paths {
			paths := newJournal(t)
			store := openJournal(t, paths, sampleKey)
			for i := range 10 {
				if err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.Put(largeRecord(i), "", largeContent(i)) }); err != nil {
					t.Fatal(err)
				}
			}
			if err := replaceRecoveryKey(t.Context(), store, keyNumber(0)); err != nil {
				t.Fatal(err)
			}
			want = everything(t, store)
			return paths
		},
		func(t *testing.T, paths Paths, report func(int)) {
			for number := range count {
				store, err := Open(t.Context(), paths, keyNumber(number), newestVersion)
				if errors.Is(err, ErrWrongSecret) {
					continue
				} else if err != nil {
					t.Fatal(err)
				}
				for {
					report(number)
					number++
					if err := replaceRecoveryKey(t.Context(), store, keyNumber(number)); err != nil {
						t.Fatal(err)
					}
				}
			}
		},
		func(t *testing.T, paths Paths, reported int) {
			got := workingKeys(t, paths, keys, want)
			if len(got) != 1 || got[0] != fmt.Sprint(reported%count) && got[0] != fmt.Sprint((reported+1)%count) {
				t.Errorf("opened by the keys %q after %d was reported", got, reported%count)
			}
		})
}

func TestChangeOfSecretsCanBeCancelledAtAnyStep(t *testing.T) {
	start, want := journalToChange(t)
	for step := 0; ; step++ {
		paths := copyOf(t, start)
		store := openJournal(t, paths, sampleKey)
		ctx, cancel := context.WithCancel(t.Context())
		left := step
		atStep = func() {
			if left--; left == 0 {
				cancel()
			}
		}
		if step == 0 {
			cancel()
		}
		err := replaceRecoveryKey(ctx, store, otherKey)
		atStep = func() {}
		cancel()
		if err == nil {
			checkWorkingKey(t, paths, "new", want)
			if step < 10 {
				t.Errorf("finished after %d steps", step)
			}
			return
		}
		if !errors.Is(err, context.Canceled) {
			t.Errorf("step %d: %v", step, err)
		}
		checkWorkingKey(t, paths, "old", want)
		checkUnchanged(t, paths, store, want)
	}
}

// Making a key from a passphrase cannot be stopped, so it must not start after the change was cancelled.
func TestCancelledChangeOfSecretsMakesNoKey(t *testing.T) {
	store := openJournal(t, newJournal(t), sampleKey)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	deriving.Lock()
	defer deriving.Unlock()
	done := make(chan error)
	go func() { done <- store.ChangePassphrase(ctx, sampleKey, newPassphrase(t, "the new passphrase")) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("a key is made")
	}
}

// Locking the journal must not wait for a key, which can take long.
func TestJournalCanBeReadAndClosedWhileAKeyIsMade(t *testing.T) {
	for name, do := range map[string]func(store *Store) error{
		"changing": func(store *Store) error {
			return store.ChangePassphrase(t.Context(), sampleKey, newPassphrase(t, "the new passphrase"))
		},
		"checking": func(store *Store) error {
			return store.CheckSecret(t.Context(), newPassphrase(t, "a wrong passphrase"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, err := Open(t.Context(), newJournal(t), sampleKey, newestVersion)
			if err != nil {
				t.Fatal(err)
			}
			deriving.Lock()
			done := make(chan error, 1)
			go func() { done <- do(store) }()
			for store.changing.TryLock() {
				store.changing.Unlock()
				time.Sleep(time.Millisecond)
			}
			time.Sleep(50 * time.Millisecond) // until it waits for the key
			closed := make(chan error, 1)
			go func() {
				for _, err := range store.Records() {
					if err != nil {
						closed <- err
						return
					}
				}
				closed <- store.Close()
			}()
			select {
			case err := <-closed:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(10 * time.Second):
				t.Error("closing waits for the key")
			}
			deriving.Unlock()
			if err := <-done; !errors.Is(err, ErrClosed) {
				t.Errorf("got %v", err)
			}
		})
	}
}

// Otherwise, a change could be made with a secret that another change has just replaced.
func TestSecretsChangeOneAfterTheOther(t *testing.T) {
	passphrase := newPassphrase(t, "the first passphrase")
	store, err := Create(t.Context(), pathsIn(t.TempDir()), passphrase, &sampleKey, testVersion, testTime)
	if err != nil {
		t.Fatal(err)
	}
	defer closeStore(t, store)
	var running sync.WaitGroup
	var keyErr, passphraseErr error
	running.Go(func() { keyErr = store.SetRecoveryKey(t.Context(), passphrase, otherKey) })
	running.Go(func() {
		passphraseErr = store.ChangePassphrase(t.Context(), sampleKey, newPassphrase(t, "the second passphrase"))
	})
	running.Wait()
	if (keyErr == nil) == (passphraseErr == nil) || !errors.Is(errors.Join(keyErr, passphraseErr), ErrWrongSecret) {
		t.Errorf("replacing the recovery key: %v, changing the passphrase: %v", keyErr, passphraseErr)
	}
}

func TestChangeOfSecretsOnAFullDisk(t *testing.T) {
	start, want := journalToChange(t)
	for free := 0; ; free++ {
		paths := copyOf(t, start)
		store := openJournal(t, paths, sampleKey)
		limitPages(t, store, len(readFile(t, paths.Database))/pageSize+free)
		err := replaceRecoveryKey(t.Context(), store, otherKey)
		if err == nil {
			checkWorkingKey(t, paths, "new", want)
			if free == 0 {
				t.Error("the disk was never full")
			}
			return
		}
		if !errors.Is(err, ErrDiskFull) {
			t.Errorf("with %d free pages: %v", free, err)
		}
		checkWorkingKey(t, paths, "old", want)
		limitPages(t, store, 1_000_000)
		if err := replaceRecoveryKey(t.Context(), store, otherKey); err != nil {
			t.Errorf("with more space: %v", err)
		}
		checkWorkingKey(t, paths, "new", want)
	}
}

func TestChangeOfSecretsDoesNotHoldAllRecordsInMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("writes 200 MB")
	}
	store := openJournal(t, newJournal(t), sampleKey)
	content := quoted(strings.Repeat("a", 1_000_000))
	for part := range 4 {
		if err := store.Update(t.Context(), testTime, func(tx *Tx) error {
			for i := range 25 {
				if err := tx.Put(ID{byte(part*25 + i)}, "", content); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	var memory runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&memory)
	before := memory.HeapAlloc
	doAtSteps(t, func(int) {
		runtime.ReadMemStats(&memory)
		if used := int64(memory.HeapAlloc) - int64(before); used > 40_000_000 {
			t.Fatalf("uses %d MB of memory", used/1_000_000)
		}
	})
	if err := replaceRecoveryKey(t.Context(), store, otherKey); err != nil {
		t.Fatal(err)
	}
}

func TestChangeOfSecretsThatFailsAtTheEnd(t *testing.T) {
	start, want := journalToChange(t)
	steps := 0
	atStep = func() { steps++ }
	if err := replaceRecoveryKey(t.Context(), openJournal(t, copyOf(t, start), sampleKey), otherKey); err != nil {
		t.Fatal(err)
	}
	beforeCommit := steps - 1

	for name, test := range map[string]struct {
		end             string
		known, wantDone bool
		wantKey         string
	}{
		"but is saved":                        {"COMMIT", true, true, "new"},
		"and is not saved":                    {"ROLLBACK", true, false, "old"},
		"and is found to be saved only later": {"COMMIT", false, false, "new"},
	} {
		t.Run(name, func(t *testing.T) {
			paths := copyOf(t, start)
			store := openJournal(t, paths, sampleKey)
			letRead := func() {}
			err := store.save(t.Context(), time.Time{}, false, func(tx *Tx) error {
				doAtSteps(t, func(step int) {
					if step != beforeCommit {
						return
					}
					if _, err := tx.db.Exec(test.end); err != nil {
						t.Error(err)
					}
					if !test.known {
						letRead = keepLocked(t, paths)
					}
				})
				return tx.changeMasterKey(newArgon2Settings(), newKey(), otherKey.publicKey())
			})
			if done := err == nil; done != test.wantDone {
				t.Errorf("reported as done: %v, error: %v", done, err)
			}
			letRead()
			for name, recoveryKey := range bothTestKeys {
				if err := store.CheckSecret(t.Context(), recoveryKey); (err == nil) != (name == test.wantKey) {
					t.Errorf("the open journal says about the %s key: %v", name, err)
				}
			}
			checkWorkingKey(t, paths, test.wantKey, want)
			checkContent(t, store, photo, contentOfFile(photo))
			save(t, store, intactRecord, "still works")
			want := everything(t, store)
			closeStore(t, store)
			checkWorkingKey(t, paths, test.wantKey, want)
		})
	}
}

func TestDamagedReplaceableFilesDoNotStopAChangeOfSecrets(t *testing.T) {
	for name, test := range map[string]struct {
		damage func(t *testing.T, paths Paths)
		want   []string
	}{
		"damaged record": {func(t *testing.T, paths Paths) {
			changeDatabase(t, paths, `UPDATE records SET data = x'00' WHERE substr(id, 1, 2) = x'0801'`)
		}, nil},
		"missing record": {func(t *testing.T, paths Paths) {
			changeDatabase(t, paths, `DELETE FROM records WHERE substr(id, 1, 2) = x'0801'`)
		}, nil},
		"missing file": {func(t *testing.T, paths Paths) {
			if err := os.Remove(pathOf(t, paths, thumbnail)); err != nil {
				t.Fatal(err)
			}
		}, []string{`replaceable file missing 0801 "a thumbnail"`}},
	} {
		t.Run(name, func(t *testing.T) {
			paths, want := journalToChange(t)
			test.damage(t, paths)
			store := openJournal(t, paths, sampleKey)
			if store.ReplaceableDamage() == nil {
				t.Fatal("no damage")
			}
			if err := replaceRecoveryKey(t.Context(), store, otherKey); err != nil {
				t.Fatal(err)
			}
			checkWorkingKey(t, paths, "new", want)
			for range 2 {
				if got := describe(store.ReplaceableDamage()); !slices.Equal(got, test.want) {
					t.Errorf("replaceable damage %q, want %q", got, test.want)
				}
				checkContent(t, store, photo, contentOfFile(photo))
				closeStore(t, store)
				store = openJournal(t, paths, otherKey)
			}
			file := writeNewFile(t, store, thumbnail, sampleContent(5))
			if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error { return tx.PutReplaceableFile(file, "made again") }); err != nil {
				t.Fatal(err)
			}
			checkContent(t, store, thumbnail, sampleContent(5))
			if store.ReplaceableDamage() != nil {
				t.Errorf("replaceable damage %q", describe(store.ReplaceableDamage()))
			}
		})
	}
}

func TestRecordDamagedAfterOpeningStopsAChangeOfSecrets(t *testing.T) {
	paths, _ := journalToChange(t)
	store := openJournal(t, paths, sampleKey)
	changeDatabase(t, paths, `UPDATE records SET data = x'00' WHERE substr(id, 1, 2) = x'6502'`)
	content := readFile(t, paths.Database)
	if err := replaceRecoveryKey(t.Context(), store, otherKey); !errors.Is(err, ErrDamaged) {
		t.Errorf("got %v", err)
	}
	if !bytes.Equal(readFile(t, paths.Database), content) {
		t.Error("the journal was changed")
	}
}

func TestJournalCanBeUsedWhileItsSecretsChange(t *testing.T) {
	paths, want := journalToChange(t)
	store := openJournal(t, paths, sampleKey)
	waiting := writeNewFile(t, store, NewID(), sampleContent(20))
	reading, err := store.OpenFile(photo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(reading, make([]byte, 2)); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, err := range store.Records() {
		if err != nil {
			t.Fatal(err)
		}
		if seen++; seen == 2 {
			if err := replaceRecoveryKey(t.Context(), store, otherKey); err != nil {
				t.Fatal(err)
			}
		}
	}
	if seen != len(want)-1 {
		t.Errorf("read %d records, want %d", seen, len(want)-1)
	}
	if rest, err := io.ReadAll(reading); err != nil || !bytes.Equal(rest, contentOfFile(photo)[2:]) {
		t.Errorf("read %d more bytes of the file, %v", len(rest), err)
	}
	if err := errors.Join(reading.Close(), store.RemoveUnusedFiles(t.Context())); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.PutFile(waiting, "") }); err != nil {
		t.Fatal(err)
	}
	checkContent(t, store, waiting.value().id, sampleContent(20))

	var running sync.WaitGroup
	running.Go(func() {
		for number := range 10 {
			if err := replaceRecoveryKey(t.Context(), store, []RecoveryKey{sampleKey, otherKey}[number%2]); err != nil {
				t.Error(err)
			}
		}
	})
	for _, use := range []func(){
		func() { save(t, store, ID{1}, "meanwhile") },
		func() { everything(t, store) },
		func() { checkContent(t, store, photo, contentOfFile(photo)) },
		func() {
			if store.JournalID() == (ID{}) || store.ContentVersion() != testVersion || !store.HasRecoveryKey() {
				t.Error("wrong journal identifier or content version, or no recovery key")
			}
		},
	} {
		running.Go(func() {
			for range 10 {
				use()
			}
		})
	}
	running.Wait()
	want = everything(t, store)
	closeStore(t, store)
	checkWorkingKey(t, paths, "new", want)
}

// An older pair of key slots is valid on its own, and opens with a secret that was replaced.
func TestOldKeySlotsGiveNoAccessToTheCurrentJournal(t *testing.T) {
	before, _ := journalToChange(t)
	after := copyOf(t, before)
	store := openJournal(t, after, sampleKey)
	if err := replaceRecoveryKey(t.Context(), store, otherKey); err != nil {
		t.Fatal(err)
	}
	save(t, store, intactRecord, "written after the change")
	want := everything(t, store)
	closeStore(t, store)

	const putBack = `DELETE FROM %[1]s; INSERT INTO %[1]s SELECT * FROM old.%[1]s;`
	for name, test := range map[string]struct {
		tables           []string
		wantOld, wantNew error
	}{
		"the first":  {[]string{"keys_a"}, ErrWrongSecret, nil},
		"the second": {[]string{"keys_b"}, ErrWrongSecret, nil},
		"both":       {[]string{"keys_a", "keys_b"}, ErrKeySlotsDamaged, ErrWrongSecret},
	} {
		t.Run(name, func(t *testing.T) {
			paths := copyOf(t, after)
			statements := `ATTACH ? AS old;`
			for _, table := range test.tables {
				statements += fmt.Sprintf(putBack, table)
			}
			changeDatabase(t, paths, statements, before.Database)

			if _, err := Open(t.Context(), paths, sampleKey, newestVersion); !errors.Is(err, test.wantOld) {
				t.Errorf("the old key: got %v, want %v", err, test.wantOld)
			}
			store, err := Open(t.Context(), paths, otherKey, newestVersion)
			if !errors.Is(err, test.wantNew) {
				t.Fatalf("the new key: got %v, want %v", err, test.wantNew)
			}
			if err != nil {
				return
			}
			if got := everything(t, store); !maps.Equal(got, want) || !store.KeySlotRestored() || store.Damage() != nil {
				t.Errorf("got %v, want %v, damage %q, restored: %v", got, want, damageOf(store), store.KeySlotRestored())
			}
			closeStore(t, store)
			checkWorkingKey(t, paths, "new", want)
		})
	}

	t.Run("both and the top", func(t *testing.T) {
		paths := copyOf(t, after)
		changeDatabase(t, paths, `ATTACH ? AS old;`+fmt.Sprintf(putBack, "keys_a")+fmt.Sprintf(putBack, "keys_b")+fmt.Sprintf(putBack, "top"), before.Database)
		store := openJournal(t, paths, sampleKey)
		if got := everything(t, store); len(got) != 1 || store.Damage() == nil {
			t.Errorf("read %v with the old key", got)
		}
	})
}

// The recovery key stays the same when the passphrase changes, so it opens the old key slot too.
func TestRecoveryKeyPrefersTheCurrentStateToAnOlderOne(t *testing.T) {
	before, _ := journalToChange(t)
	after := copyOf(t, before)
	store := openJournal(t, after, sampleKey)
	if err := replaceRecoveryKey(t.Context(), store, sampleKey); err != nil {
		t.Fatal(err)
	}
	want := everything(t, store)
	delete(want, ID{}) // the time of the last change is only in the top
	closeStore(t, store)
	const oldRecord = `REPLACE INTO records SELECT * FROM old.records WHERE substr(id, 1, 2) = x'6400';`
	for _, table := range []string{"keys_a", "keys_b"} {
		for name, change := range map[string]string{
			"and an old record":                oldRecord,
			"and an old record, without a top": oldRecord + `DELETE FROM top`,
			"and the old top":                  `DELETE FROM top; INSERT INTO top SELECT * FROM old.top`,
			"and the old top next to the new":  `INSERT INTO top SELECT * FROM old.top`,
		} {
			t.Run("the old "+table+" "+name, func(t *testing.T) {
				paths := copyOf(t, after)
				changeDatabase(t, paths, `ATTACH ? AS old; DELETE FROM `+table+`; INSERT INTO `+table+` SELECT * FROM old.`+table+`; `+change, before.Database)
				store := openJournal(t, paths, sampleKey)
				got := everything(t, store)
				if delete(got, ID{}); store.Damage() == nil || len(got) < len(want)-1 {
					t.Errorf("read %d records, want %d, damage %q", len(got), len(want), damageOf(store))
				}
			})
		}
	}
}

func TestChangesOfSecretsAreLogged(t *testing.T) {
	if testing.Short() {
		t.Skip("makes many keys from passphrases")
	}
	paths := pathsIn(t.TempDir())
	passphrase := newPassphrase(t, "a quiet passphrase")
	store, err := Create(t.Context(), paths, passphrase, nil, testVersion, testTime)
	if err != nil {
		t.Fatal(err)
	}
	log := captureLog(t)
	if err := errors.Join(
		store.ChangePassphrase(t.Context(), passphrase, passphrase),
		store.SetRecoveryKey(t.Context(), passphrase, sampleKey),
		store.RemoveRecoveryKey(t.Context(), passphrase),
	); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(log.String(), "level=INFO"); got != 3 {
		t.Errorf("%d important events, want 3:\n%s", got, log)
	}
	checkLog(t, log, nil, []string{"quiet", sampleKey.Reveal(), store.JournalID().String(), paths.Database})
	closeStore(t, store)
}

func TestSecretIsCheckedAgainstTheKeySlotsOnTheDisk(t *testing.T) {
	if testing.Short() {
		t.Skip("makes many keys from passphrases")
	}
	passphrase := newPassphrase(t, "a quiet passphrase")
	start := newJournal(t)
	settings := newArgon2Settings()
	passphraseKey, err := passphrase.key(settings)
	if err != nil {
		t.Fatal(err)
	}
	both := []string{"keys_a", "keys_b"}
	replaceKeySlots(t, start, both, masterKeyOf(t, start), settings, passphraseKey, testVersion)

	// The checksum is right again after this change, as if the app had written a lock that does not open.
	breakLock := func(t *testing.T, paths Paths, lock string, tables ...string) {
		for _, table := range tables {
			db, err := openDatabase(paths.Database)
			if err != nil {
				t.Fatal(err)
			}
			slot, err := readKeySlot(t.Context(), db, table)
			if err := errors.Join(err, db.Close()); err != nil {
				t.Fatal(err)
			}
			locks := map[string][]byte{"by_passphrase": slot.byPassphrase, "by_recovery_key": slot.byRecoveryKey}
			locks[lock][len(locks[lock])-1] ^= 1
			changeDatabase(t, paths, `UPDATE `+table+` SET `+lock+` = ?, checksum = ?`, locks[lock], slot.checksum())
		}
	}
	for name, test := range map[string]struct {
		change                          func(t *testing.T, paths Paths)
		wantPassphrase, wantRecoveryKey error
		wantOther                       error // for a wrong passphrase or recovery key
	}{
		"intact": {func(*testing.T, Paths) {}, nil, nil, ErrWrongSecret},
		"one damaged": {func(t *testing.T, paths Paths) {
			changeDatabase(t, paths, `UPDATE keys_a SET checksum = x'00'`)
		}, nil, nil, ErrWrongSecret},
		"both damaged": {func(t *testing.T, paths Paths) {
			changeDatabase(t, paths, `UPDATE keys_a SET checksum = x'00'; DELETE FROM keys_b`)
		}, ErrKeySlotsDamaged, ErrKeySlotsDamaged, ErrKeySlotsDamaged},
		"both changed without SQLite": {func(t *testing.T, paths Paths) {
			changeFile(t, paths.Database, func(content []byte) []byte {
				return bytes.ReplaceAll(content, []byte(`"passes":3`), []byte(`"passes":4`))
			})
		}, ErrKeySlotsDamaged, ErrKeySlotsDamaged, ErrKeySlotsDamaged},
		"one lock for the recovery key broken": {func(t *testing.T, paths Paths) {
			breakLock(t, paths, "by_recovery_key", "keys_a")
		}, nil, nil, ErrWrongSecret},
		"both locks for the recovery key broken": {func(t *testing.T, paths Paths) {
			breakLock(t, paths, "by_recovery_key", both...)
		}, ErrKeySlotsDamaged, ErrWrongSecret, ErrWrongSecret},
		"both locks for the passphrase broken": {func(t *testing.T, paths Paths) {
			breakLock(t, paths, "by_passphrase", both...)
		}, ErrWrongSecret, ErrKeySlotsDamaged, ErrWrongSecret},
		"both from another journal with the same secrets": {func(t *testing.T, paths Paths) {
			replaceKeySlots(t, paths, both, newKey(), settings, passphraseKey, testVersion)
		}, ErrKeySlotsDamaged, ErrKeySlotsDamaged, ErrWrongSecret},
	} {
		t.Run(name, func(t *testing.T) {
			paths := copyOf(t, start)
			store := openJournal(t, paths, sampleKey)
			test.change(t, paths)
			for _, check := range []struct {
				name   string
				secret Secret
				want   error
			}{
				{"passphrase", passphrase, test.wantPassphrase},
				{"recovery key", sampleKey, test.wantRecoveryKey},
				{"wrong recovery key", NewRecoveryKey(), test.wantOther},
				{"wrong passphrase", newPassphrase(t, "a loud passphrase"), test.wantOther},
			} {
				if err := store.CheckSecret(t.Context(), check.secret); !errors.Is(err, check.want) {
					t.Errorf("%s: %v, want %v", check.name, err, check.want)
				}
			}
		})
	}
}

func TestSecretOfABrokenDatabaseCanBeChecked(t *testing.T) {
	store := openJournal(t, brokenJournal(t), sampleKey)
	if err := store.CheckSecret(t.Context(), sampleKey); err != nil || store.Damage() == nil {
		t.Errorf("got %v, damage %q", err, damageOf(store))
	}
}

func TestCheckOfASecretEndsWithTheJournal(t *testing.T) {
	store := openJournal(t, newJournal(t), sampleKey)
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if err := store.CheckSecret(stopped, sampleKey); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	closeStore(t, store)
	if err := store.CheckSecret(t.Context(), sampleKey); !errors.Is(err, ErrClosed) {
		t.Errorf("closed: %v", err)
	}
}

func TestPanicWhileOpeningLeavesNothingOpen(t *testing.T) {
	for name, paths := range map[string]Paths{"intact": newJournal(t), "broken": brokenJournal(t)} {
		t.Run(name, func(t *testing.T) {
			func() {
				defer func() {
					if recover() == nil {
						t.Error("no panic")
					}
				}()
				_, _ = Open(t.Context(), paths, RecoveryKey{}, newestVersion)
			}()
			disktest.CheckNothingOpen(t, filepath.Dir(paths.Database))
		})
	}
}
