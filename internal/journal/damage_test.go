package journal_test

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"testing"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

func TestJournalContinuesWithoutItsDamagedItems(t *testing.T) {
	records := func(ids string) string { return fmt.Sprintf(`UPDATE records SET data = x'00' WHERE id IN (%s)`, ids) }
	for name, test := range map[string]struct {
		damage func(ids map[string]string) string
		want   journal.Damage
		items  journal.DamagedItems
	}{
		"entries": {
			func(ids map[string]string) string { return records(ids["2026-12-25"] + "," + ids["2026-11-30"]) },
			journal.Damage{Items: 2}, journal.DamagedItems{Entries: []journal.Date{"2026-11-30", "2026-12-25"}},
		},
		"a past version": {
			func(ids map[string]string) string { return records(ids["past version"]) },
			journal.Damage{Items: 1}, journal.DamagedItems{PastVersions: 1},
		},
		"a tag": {
			func(ids map[string]string) string { return records(ids["tag"]) },
			journal.Damage{Items: 1}, journal.DamagedItems{Tags: 1},
		},
		"the settings and the last backup": {
			func(ids map[string]string) string { return records(ids["settings"] + "," + ids["last backup"]) },
			journal.Damage{Items: 2}, journal.DamagedItems{Settings: true, LastBackup: true},
		},
		"the protected summary": {
			func(map[string]string) string { return `UPDATE top SET data = x'00'` },
			journal.Damage{Structure: true, Summary: true}, journal.DamagedItems{},
		},
		"a group and all records": {
			func(map[string]string) string {
				return `UPDATE records SET data = x'00'; UPDATE groups SET data = x'00'`
			},
			journal.Damage{Items: 6, Structure: true, Summary: true}, journal.DamagedItems{Unknown: 6},
		},
		"a key slot and a stray row": {
			func(map[string]string) string { return `UPDATE keys_a SET body = x''; INSERT INTO top VALUES (x'00')` },
			journal.Damage{Structure: true}, journal.DamagedItems{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			d.newEntry().write("in another month").move("2026-11-30")
			tab := d.newEntry().write("before")
			tab.save.NewTags = securestore.Hide([]string{"Lake"})
			tab.write("before, with a tag")
			d.edit(tab.save.Entry).write("after")
			d.must(errors.Join(d.ChangeSettings(t.Context(), setLockTime(60)), d.NoteBackup(t.Context(), now)))
			closeJournal(t, d.Journal)
			ids := make(map[string]string)
			before := contentsOf(t, d.paths)
			for id, record := range before {
				ids[record.Description()] = fmt.Sprintf("x'%s'", id)
			}
			if len(ids) != 6 {
				t.Fatalf("the journal has %d kinds of records", len(ids))
			}
			change(t, d.paths, test.damage(ids))

			d.open()
			if got := d.Damage(); got != test.want {
				t.Errorf("the damage is %+v, want %+v", got, test.want)
			}
			if got := d.DamagedItems(); !reflect.DeepEqual(got, test.items) {
				t.Errorf("damaged: %d entries, %+v", len(got.Entries), got)
			}
			intact := contentsOf(t, d.paths)
			d.must(d.DropDamaged(t.Context()))
			for range 2 {
				if d.Damage() != (journal.Damage{}) || !reflect.DeepEqual(d.DamagedItems(), journal.DamagedItems{}) {
					t.Errorf("after the repair, the damage is %+v", d.Damage())
				}
				if after := contentsOf(t, d.paths); len(after) != len(before)-test.want.Items || !sameRecords(after, intact) {
					t.Errorf("%d records after the repair, %d before the damage", len(after), len(before))
				}
				d.lock()
			}
			entries := len(d.texts(today))
			d.newEntry().write("written after the repair")
			d.must(errors.Join(d.ChangeSettings(t.Context(), setLockTime(5)), d.NoteBackup(t.Context(), now)))
			d.lock()
			if got := d.texts(today); len(got) != entries+1 || d.Settings().LockAfterMinutes != 5 {
				t.Errorf("%q, locks after %d minutes", got, d.Settings().LockAfterMinutes)
			}
		})
	}
}

func contentsOf(t *testing.T, paths securestore.Paths) map[securestore.ID]securestore.Record {
	t.Helper()
	found := make(map[securestore.ID]securestore.Record)
	store, err := securestore.OpenCopy(t.Context(), paths, recoveryKey, journal.ContentVersion)
	if err != nil {
		t.Fatal(err)
	}
	for record, err := range store.Records() {
		if err != nil {
			t.Fatal(err)
		}
		found[record.ID()] = record
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	return found
}

func sameRecords(a, b map[securestore.ID]securestore.Record) bool {
	return maps.EqualFunc(a, b, func(a, b securestore.Record) bool {
		return a.Version() == b.Version() && string(a.Content()) == string(b.Content())
	})
}
