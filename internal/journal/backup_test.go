package journal_test

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

func expectLastBackup(t *testing.T, j *journal.Journal, want time.Time) {
	t.Helper()
	if got := j.LastBackup(); !got.Equal(want) {
		t.Errorf("the last backup is from %v, want %v", got, want)
	}
}

func TestTimeOfTheLastBackupIsKeptInOneRecord(t *testing.T) {
	paths := newJournal(t)
	j := open(t, paths)
	expectLastBackup(t, j, time.Time{})
	for _, made := range []time.Time{
		now.Add(time.Hour + time.Nanosecond),
		now.Add(-time.Hour), // after the clock was set back
		time.Date(2026, 12, 24, 21, 30, 0, 0, time.FixedZone("", -5*60*60)),
	} {
		if err := j.NoteBackup(t.Context(), made); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			expectLastBackup(t, j, made)
			closeJournal(t, j)
			j = open(t, paths)
		}
	}
	closeJournal(t, j)
	document := string(must(os.ReadFile("../../docs/format.md"))(t))
	useStore(t, paths, func(store *securestore.Store) error {
		var found []string
		for record, err := range store.Records() {
			if err != nil {
				return err
			}
			if found = append(found, string(record.Content())); record.Description() != "last backup" {
				t.Errorf("the description is %q", record.Description())
			}
		}
		if len(found) != 1 || !strings.Contains(document, "\ncontent of a last backup record = "+found[0]+"\n") {
			t.Errorf("the records are %q, which is not what the format document says", found)
		}
		if !store.LastChange().Equal(now) {
			t.Errorf("noting a backup counts as a change by the writer at %v", store.LastChange())
		}
		return nil
	})
}

func TestLastBackupThatMakesNoSenseIsReplaced(t *testing.T) {
	for name, content := range map[string]string{
		"no time": `{"kind":"last backup"}`,
		"a date":  `{"kind":"last backup","made":"2026-12-25"}`,
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			closeJournal(t, d.Journal)
			useStore(t, d.paths, func(store *securestore.Store) error {
				return store.Update(t.Context(), now, func(tx *securestore.Tx) error {
					return tx.Put(securestore.NewID(), "last backup", []byte(content))
				})
			})
			d.open()
			expectLastBackup(t, d.Journal, time.Time{})
			d.must(d.NoteBackup(t.Context(), now))
			useStoreAfter(d, func(records map[string]int) {
				if records["last backup"] != 1 {
					t.Errorf("records: %v", records)
				}
			})
			expectLastBackup(t, d.Journal, now)
		})
	}
}

func TestNoBackupIsNotedInADamagedJournal(t *testing.T) {
	paths := newJournal(t)
	j := open(t, paths)
	if err := j.NoteBackup(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	closeJournal(t, j)
	change(t, paths, `UPDATE top SET data = x'00'`)

	j = open(t, paths)
	defer closeJournal(t, j)
	if err := j.NoteBackup(t.Context(), now.Add(time.Hour)); !errors.Is(err, securestore.ErrDamaged) {
		t.Errorf("got %v", err)
	}
	expectLastBackup(t, j, now)
}
