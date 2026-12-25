package journal_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

var (
	recoveryKey, _ = securestore.ParseRecoveryKey("VT9C-960W-YZZG-D1QQ-NQBC-8KF0-DZ0N")
	now            = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
)

func pathsIn(folder string) securestore.Paths {
	return securestore.Paths{Database: filepath.Join(folder, "journal", "journal.db"), Attachments: filepath.Join(folder, "journal", "attachments")}
}

// empty is the database of a new journal. Making the key from its passphrase takes time, so all tests start with copies of it.
var empty = sync.OnceValues(func() ([]byte, error) {
	folder, err := os.MkdirTemp("", "")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	passphrase, err := journal.ChoosePassphrase("a quiet passphrase")
	if err != nil {
		return nil, err
	}
	paths := pathsIn(folder)
	j, err := journal.Create(context.Background(), paths, passphrase, &recoveryKey, now)
	if err == nil {
		err = j.Close()
	}
	if err != nil {
		return nil, err
	}
	return os.ReadFile(paths.Database)
})

func newJournal(t *testing.T) securestore.Paths {
	t.Helper()
	database, err := empty()
	if err != nil {
		t.Fatal(err)
	}
	return journalWith(t, t.TempDir(), database)
}

func journalWith(t *testing.T, folder string, database []byte) securestore.Paths {
	t.Helper()
	paths := pathsIn(folder)
	if err := errors.Join(os.MkdirAll(paths.Attachments, 0o700), os.WriteFile(paths.Database, database, 0o600)); err != nil {
		t.Fatal(err)
	}
	return paths
}

func open(t *testing.T, paths securestore.Paths) *journal.Journal {
	t.Helper()
	j, err := journal.Open(t.Context(), paths, recoveryKey, now)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func closeJournal(t *testing.T, j *journal.Journal) {
	t.Helper()
	if err := j.Close(); err != nil {
		t.Error(err)
	}
}

// useStore opens the records without the journal package.
func useStore(t *testing.T, paths securestore.Paths, use func(store *securestore.Store) error) {
	t.Helper()
	store, err := securestore.Open(t.Context(), paths, recoveryKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(use(store), store.Close()); err != nil {
		t.Fatal(err)
	}
}

func change(t *testing.T, paths securestore.Paths, statement string) {
	t.Helper()
	db, err := sql.Open("sqlite", paths.Database)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(statement)
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
}

func setLockTime(minutes int) func(*journal.Settings) {
	return func(settings *journal.Settings) { settings.LockAfterMinutes = minutes }
}

func TestSettingsAreKeptInOneRecord(t *testing.T) {
	paths := newJournal(t)
	for _, minutes := range []int{5, 10, 30, 60} {
		j := open(t, paths)
		if err := j.ChangeSettings(t.Context(), setLockTime(minutes)); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if got := j.Settings().LockAfter(); got != time.Duration(minutes)*time.Minute {
				t.Errorf("locks after %v, want %d minutes", got, minutes)
			}
			closeJournal(t, j)
			j = open(t, paths)
		}
		closeJournal(t, j)
	}
	document, err := os.ReadFile("../../docs/format.md")
	if err != nil {
		t.Fatal(err)
	}
	useStore(t, paths, func(store *securestore.Store) error {
		var found []string
		for record, err := range store.Records() {
			if err != nil {
				return err
			}
			if found = append(found, string(record.Content())); record.Description() != "settings" {
				t.Errorf("the description is %q", record.Description())
			}
		}
		if len(found) != 1 || !strings.Contains(string(document), "\ncontent of a settings record = "+found[0]+"\n") {
			t.Errorf("the records are %q, which is not what the format document says", found)
		}
		if !store.LastChange().Equal(now) {
			t.Errorf("a change of settings counts as a change by the writer at %v", store.LastChange())
		}
		return nil
	})
}

func TestSettingsThatAreNotOfferedAreRefused(t *testing.T) {
	j := open(t, newJournal(t))
	defer closeJournal(t, j)
	for _, minutes := range []int{-10, 0, 1, 15, 61} {
		if err := j.ChangeSettings(t.Context(), setLockTime(minutes)); !errors.Is(err, journal.ErrInvalidSettings) {
			t.Errorf("%d minutes: %v", minutes, err)
		}
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if err := j.ChangeSettings(stopped, setLockTime(5)); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	if got := j.Settings().LockAfter(); got != 10*time.Minute {
		t.Errorf("locks after %v", got)
	}
}

func TestUnusableSettingsDoNotStopTheJournalFromOpening(t *testing.T) {
	for name, contents := range map[string][]string{
		"other records":           {`"Only a text"`, `null`, `[]`, `{}`, `{"kind":1}`, `{"kind":"something else","lockAfterMinutes":5}`},
		"a time that is too long": {`{"kind":"settings","lockAfterMinutes":100000}`},
		"no time":                 {`{"kind":"settings"}`},
		"a time of another type":  {`{"kind":"settings","lockAfterMinutes":"5"}`},
	} {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			useStore(t, paths, func(store *securestore.Store) error {
				return store.Update(t.Context(), now, func(tx *securestore.Tx) (err error) {
					for _, content := range contents {
						err = errors.Join(err, tx.Put(securestore.NewID(), "", []byte(content)))
					}
					return err
				})
			})
			j := open(t, paths)
			if got := j.Settings().LockAfter(); got != 10*time.Minute {
				t.Errorf("locks after %v", got)
			}
			if err := j.ChangeSettings(t.Context(), setLockTime(30)); err != nil {
				t.Fatal(err)
			}
			closeJournal(t, j)
			j = open(t, paths)
			if got := j.Settings().LockAfter(); got != 30*time.Minute {
				t.Errorf("locks after %v, want the new time", got)
			}
			closeJournal(t, j)
		})
	}
}

func TestDamagedSettingsRecord(t *testing.T) {
	paths := newJournal(t)
	j := open(t, paths)
	if err := j.ChangeSettings(t.Context(), setLockTime(60)); err != nil {
		t.Fatal(err)
	}
	closeJournal(t, j)
	change(t, paths, `UPDATE records SET data = x'00'`)

	j = open(t, paths)
	if got := j.Settings().LockAfter(); got != 10*time.Minute {
		t.Errorf("locks after %v", got)
	}
	if got, want := j.Damage(), (journal.Damage{Items: 1}); got != want || !j.LastChange().Equal(now) {
		t.Errorf("the damage is %+v, and the last change at %v", got, j.LastChange())
	}
	if err := j.ChangeSettings(t.Context(), setLockTime(5)); !errors.Is(err, securestore.ErrDamaged) {
		t.Errorf("changing the damaged journal: %v", err)
	}
	closeJournal(t, j)
}

func TestFailureToOpenLeavesNothingOpen(t *testing.T) {
	paths := newJournal(t)
	stopped, stop := context.WithCancel(t.Context())
	stop()
	for name, test := range map[string]struct {
		ctx    context.Context
		secret securestore.Secret
		want   error
	}{
		"wrong recovery key": {t.Context(), securestore.NewRecoveryKey(), securestore.ErrWrongSecret},
		"stopped":            {stopped, recoveryKey, context.Canceled},
	} {
		if _, err := journal.Open(test.ctx, paths, test.secret, now); !errors.Is(err, test.want) {
			t.Errorf("%s: %v", name, err)
		}
		disktest.CheckNothingOpen(t, filepath.Dir(paths.Database))
	}
}

func TestDamagedSummaryIsReported(t *testing.T) {
	paths := newJournal(t)
	change(t, paths, `UPDATE top SET data = x'00'`)
	j := open(t, paths)
	defer closeJournal(t, j)
	if got, want := j.Damage(), (journal.Damage{Structure: true}); got != want || !j.LastChange().IsZero() {
		t.Errorf("the damage is %+v, and the last change at %v", got, j.LastChange())
	}
}

func TestSecretsCanBeChanged(t *testing.T) {
	paths := newJournal(t)
	j := open(t, paths)
	defer func() { closeJournal(t, j) }()
	if !j.HasRecoveryKey() || j.Damage() != (journal.Damage{}) || !j.LastChange().Equal(now) {
		t.Errorf("recovery key: %v, damage: %+v, last change: %v", j.HasRecoveryKey(), j.Damage(), j.LastChange())
	}
	chosen, err := journal.ChoosePassphrase("another quiet passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if err := j.ChangePassphrase(t.Context(), recoveryKey, chosen); err != nil {
		t.Fatal(err)
	}
	passphrase, err := securestore.NewPassphrase("another quiet passphrase")
	if err != nil {
		t.Fatal(err)
	}
	next := securestore.NewRecoveryKey()
	if err := j.SetRecoveryKey(t.Context(), passphrase, next); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(j.CheckSecret(t.Context(), next), j.CheckSecret(t.Context(), passphrase)); err != nil {
		t.Error(err)
	}
	if err := j.CheckSecret(t.Context(), recoveryKey); !errors.Is(err, securestore.ErrWrongSecret) {
		t.Errorf("the replaced recovery key: %v", err)
	}
	if err := j.RemoveRecoveryKey(t.Context(), passphrase); err != nil || j.HasRecoveryKey() {
		t.Errorf("removing the recovery key: %v", err)
	}
}
