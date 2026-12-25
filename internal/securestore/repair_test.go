package securestore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk/disktest"
)

var (
	changedRecord, missingRecord, olderRecord, unexpectedRecord = ID{7, 1}, ID{7, 2}, ID{8, 1}, ID{8, 2}
	intactRecord, referringRecord                               = ID{7, 3}, ID{9, 1}
)

// damagedJournal has one record for each problem. Without its top, one of its key slots is damaged too.
func damagedJournal(t *testing.T, top bool) Paths {
	t.Helper()
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	for _, id := range []ID{changedRecord, missingRecord, olderRecord, unexpectedRecord, intactRecord, referringRecord} {
		save(t, store, id, "before")
	}
	closeStore(t, store)
	old := journalFrom(t, readFile(t, paths.Database))
	store = openJournal(t, paths, sampleKey)
	if err := store.Update(t.Context(), testTime.Add(time.Hour), func(tx *Tx) error {
		return errors.Join(tx.Put(olderRecord, "a text", quoted("after")), tx.Delete(unexpectedRecord))
	}); err != nil {
		t.Fatal(err)
	}
	closeStore(t, store)
	changeDatabase(t, paths, `ATTACH ? AS old; REPLACE INTO records SELECT * FROM old.records WHERE substr(id, 1, 1) = x'08';
		UPDATE records SET data = x'00' WHERE substr(id, 1, 2) = x'0701'; DELETE FROM records WHERE substr(id, 1, 2) = x'0702'`, old.Database)
	if !top {
		changeDatabase(t, paths, `DELETE FROM top; UPDATE keys_b SET body = x''`)
	}
	return paths
}

func TestRepairPutsBackChangesAndDropsRecords(t *testing.T) {
	for name, top := range map[string]bool{"with an intact summary": true, "with a damaged summary": false} {
		t.Run(name, func(t *testing.T) {
			paths := damagedJournal(t, top)
			store := openJournal(t, paths, sampleKey)
			rows := recordRows(t, paths)
			versions := make(map[ID]int64)
			if err := store.Repair(t.Context(), func(tx *Tx) error {
				for record, err := range tx.Records() {
					if err != nil {
						return err
					}
					versions[record.ID()] = record.Version()
				}
				for _, id := range []ID{changedRecord, missingRecord, olderRecord, unexpectedRecord} {
					if _, err := tx.Record(id); !errors.Is(err, ErrDamaged) {
						t.Errorf("reading the damaged record %v: %v", id, err)
					}
				}
				if err := errors.Join(
					tx.Put(changedRecord, "put back", quoted("1")),
					tx.Put(missingRecord, "put back", quoted("2")),
					tx.Delete(unexpectedRecord),
					tx.Put(referringRecord, "changed", quoted("3")),
				); err != nil {
					return err
				}
				if record, err := tx.Record(changedRecord); err != nil || record.Description() != "put back" {
					t.Errorf("reading what was put back: %v, %v", record.Description(), err)
				}
				if _, err := tx.Record(unexpectedRecord); !errors.Is(err, ErrNotFound) {
					t.Errorf("reading what was dropped: %v", err)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if len(versions) != 2 || versions[intactRecord] == 0 || versions[referringRecord] == 0 {
				t.Errorf("records during the repair: %v", versions)
			}

			for _, state := range []string{"after the repair", "after opening again"} {
				if got := damageOf(store); !slices.Equal(got, []string{`record older 0801 "a text"`}) {
					t.Errorf("%s: %q", state, got)
				}
				for id, want := range map[ID]string{changedRecord: "1", missingRecord: "2", referringRecord: "3", intactRecord: "before"} {
					if got := text(t, store, id); got != want {
						t.Errorf("%s: %v is %q, want %q", state, id, got, want)
					}
				}
				if known := store.LastChange().Equal(testTime.Add(time.Hour)); known != top || !known && !store.LastChange().IsZero() {
					t.Errorf("%s: last changed at %v", state, store.LastChange())
				}
				if err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.Delete(intactRecord) }); !errors.Is(err, ErrDamaged) {
					t.Errorf("%s: saving: %v", state, err)
				}
				closeStore(t, store)
				store = openJournal(t, paths, sampleKey)
			}
			after := recordRows(t, paths)
			if len(after) != 5 || after[intactRecord] != rows[intactRecord] || after[olderRecord] != rows[olderRecord] {
				t.Error("other records changed")
			}

			if err := store.Repair(t.Context(), func(tx *Tx) error { return tx.Delete(olderRecord) }); err != nil {
				t.Fatal(err)
			}
			now := testTime.Add(48 * time.Hour)
			if err := store.Update(t.Context(), now, func(tx *Tx) error { return tx.Delete(intactRecord) }); err != nil {
				t.Fatal(err)
			}
			closeStore(t, store)
			if store := openJournal(t, paths, sampleKey); store.Damage() != nil || !store.LastChange().Equal(now) {
				t.Errorf("in the end: damage %q, last changed at %v", damageOf(store), store.LastChange())
			}
		})
	}
}

// Once the summary is rebuilt, nothing shows whether a genuine record that reappears is the latest one.
func TestDamagedRecordIsNotAcceptedAfterTheSummaryIsRebuilt(t *testing.T) {
	paths := newJournal(t)
	store, id := openJournal(t, paths, sampleKey), ID{7, 1}
	save(t, store, id, "genuine")
	closeStore(t, store)
	genuine := recordRows(t, paths)[id]
	for name, change := range map[string]string{
		"the group is missing": `DELETE FROM groups WHERE number = 7`,
		"the group is older":   `REPLACE INTO groups SELECT * FROM old.groups WHERE number = 7`,
	} {
		t.Run(name, func(t *testing.T) {
			damaged := journalFrom(t, readFile(t, paths.Database))
			old := journalFrom(t, readFile(t, paths.Database))
			store := openJournal(t, damaged, sampleKey)
			save(t, store, ID{7, 2}, "another in the same group")
			closeStore(t, store)
			changeDatabase(t, damaged, `ATTACH ? AS old; UPDATE records SET data = x'00' WHERE substr(id, 1, 2) = x'0701'; `+change, old.Database)

			store = openJournal(t, damaged, sampleKey)
			if err := store.Repair(t.Context(), func(*Tx) error { return nil }); err != nil {
				t.Fatal(err)
			}
			closeStore(t, store)
			changeDatabase(t, damaged, `UPDATE records SET data = ? WHERE id = ?`, []byte(genuine), id[:])
			store = openJournal(t, damaged, sampleKey)
			if damage := store.Damage(); len(damage) != 1 || damage[0].Problem != Older || damage[0].ID != id {
				t.Errorf("damage %q", damageOf(store))
			}
		})
	}
}

func TestFailedRepairLeavesTheDamage(t *testing.T) {
	errOwn := errors.New("the caller's own error")
	repair := func(tx *Tx) error {
		return errors.Join(tx.Put(changedRecord, "", quoted("lost")), tx.Delete(missingRecord), tx.Delete(unexpectedRecord), tx.Delete(intactRecord))
	}
	for name, test := range map[string]struct {
		run  func(ctx context.Context, cancel context.CancelFunc, store *Store) error
		want error
	}{
		"the caller returns an error": {func(ctx context.Context, _ context.CancelFunc, store *Store) error {
			return store.Repair(ctx, func(tx *Tx) error { return errors.Join(repair(tx), errOwn) })
		}, errOwn},
		"the context ends": {func(ctx context.Context, cancel context.CancelFunc, store *Store) error {
			return store.Repair(ctx, func(tx *Tx) error { defer cancel(); return repair(tx) })
		}, context.Canceled},
		"the disk is full": {func(ctx context.Context, _ context.CancelFunc, store *Store) error {
			defer func() { _, _ = store.db.Exec(`PRAGMA max_page_count = 1000000`) }()
			return store.Repair(ctx, func(tx *Tx) error {
				_, err := tx.db.Exec(`PRAGMA max_page_count = 1`)
				return errors.Join(err, repair(tx), tx.Put(NewID(), "", quoted(fmt.Sprintf("%0300000d", 0))))
			})
		}, ErrDiskFull},
	} {
		for _, broken := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, broken database: %v", name, broken), func(t *testing.T) {
				paths := damagedJournal(t, false)
				if broken {
					changeDatabase(t, paths, losing("records", 1))
				}
				store := openJournal(t, paths, sampleKey)
				damage, before, content := damageOf(store), everything(t, store), readFile(t, paths.Database)

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if err := test.run(ctx, cancel, store); !errors.Is(err, test.want) {
					t.Errorf("got %v, want %v", err, test.want)
				}
				if got := damageOf(store); !slices.Equal(got, damage) || !maps.Equal(everything(t, store), before) {
					t.Errorf("damage %q, want %q", got, damage)
				}
				if string(readFile(t, paths.Database)) != string(content) {
					t.Error("the journal was changed")
				}
				checkFolder(t, paths)
				closeStore(t, store)
				checkRepairs(t, paths)
			})
		}
	}
}

// captureLog returns what is logged until the test ends.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })
	return &log
}

func checkLog(t *testing.T, log *bytes.Buffer, wanted, private []string) {
	t.Helper()
	for _, text := range wanted {
		if !strings.Contains(log.String(), text) {
			t.Errorf("%s is not in the log:\n%s", text, log)
		}
	}
	for _, text := range private {
		if strings.Contains(log.String(), text) {
			t.Errorf("%s is in the log:\n%s", text, log)
		}
	}
}

func TestLogsCountDamageButRevealNothing(t *testing.T) {
	paths := damagedJournal(t, false)
	log := captureLog(t)
	store := openJournal(t, paths, sampleKey)
	if err := store.Repair(t.Context(), func(tx *Tx) error { return tx.Delete(changedRecord) }); err != nil {
		t.Fatal(err)
	}
	private := []string{"a text", filepath.Dir(paths.Database)}
	for _, damage := range store.Damage() {
		private = append(private, damage.ID.String())
	}
	checkLog(t, log, []string{`records=4 files=0 "replaceable files"=0 summary=1 "key slots"=1 "stray rows"=0`, `"damage before"=6 "damage left"=3`}, private)
}

func TestLogsRevealNothingAboutFiles(t *testing.T) {
	log := captureLog(t)
	paths := journalWithFiles(t)
	private := append(filesOnDisk(t, paths), "lake.jpg", "image/jpeg", "photo", paths.Attachments, photo.String())
	if err := errors.Join(os.Remove(pathOf(t, paths, photo)), os.Remove(pathOf(t, paths, thumbnail))); err != nil {
		t.Fatal(err)
	}
	store := openJournal(t, paths, sampleKey)
	fullCheck(t, store)
	disktest.SetRights(t, paths.Attachments, disktest.ReadingOnly)
	err := store.Repair(t.Context(), func(tx *Tx) error { return errors.Join(tx.Delete(photo), tx.Delete(otherPhoto)) })
	disktest.SetRights(t, paths.Attachments, disktest.AllRights)
	if err != nil {
		t.Fatal(err)
	}
	checkLog(t, log, []string{`records=0 files=1 "replaceable files"=1`, `"checked files" files=3 damaged=2 finished=true`, `could not remove a file`}, private)
}

func TestRepairOfAnIntactJournal(t *testing.T) {
	paths := newJournal(t)
	store, id := openJournal(t, paths, sampleKey), NewID()
	before := readFile(t, paths.Database)
	if err := store.Repair(t.Context(), func(*Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if string(readFile(t, paths.Database)) != string(before) {
		t.Error("a repair without changes changed the journal")
	}
	if err := store.Repair(t.Context(), func(tx *Tx) error { return tx.Put(id, "", quoted("a text")) }); err != nil {
		t.Fatal(err)
	}
	if got := text(t, store, id); got != "a text" || !store.LastChange().Equal(testTime) {
		t.Errorf("got %q, last changed at %v", got, store.LastChange())
	}
}
