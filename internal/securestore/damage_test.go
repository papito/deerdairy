package securestore

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk/disktest"
)

func damageOf(store *Store) []string { return describe(store.Damage()) }

// describe returns damage as text, such as `record changed 0701 "a text"`.
func describe(damage []Damage) []string {
	var found []string
	for _, damage := range damage {
		line := fmt.Sprintf("%s %s", damage.Part, damage.Problem)
		if damage.ID != (ID{}) {
			line += fmt.Sprintf(" %x %q", damage.ID[:2], damage.Description())
		}
		found = append(found, line)
	}
	return found
}

// recordRows returns the encrypted records.
func recordRows(t *testing.T, paths Paths) map[ID]string {
	t.Helper()
	db, err := openDatabase(paths.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	return recordRowsIn(t, db)
}

func recordRowsIn(t *testing.T, db *sql.DB) map[ID]string {
	t.Helper()
	rows, err := db.Query(`SELECT id, data FROM records WHERE length(id) = 16`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	found := make(map[ID]string)
	for rows.Next() {
		var id, data []byte
		if err := rows.Scan(&id, &data); err != nil {
			t.Fatal(err)
		}
		found[ID(id)] = string(data)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return found
}

// checkReadable compares what can be read with the states the journal had, the last of which is the current one.
// Without the protected summary, a record can be older or missing without being listed.
func checkReadable(t *testing.T, store *Store, states ...map[ID]string) {
	t.Helper()
	current := states[len(states)-1]
	summaryDamaged, listed := false, make(map[ID]bool)
	for _, damage := range store.Damage() {
		summaryDamaged = summaryDamaged || damage.Part == PartSummary
		listed[damage.ID] = true
	}
	found := everything(t, store)
	for id, record := range found {
		known := slices.ContainsFunc(states, func(state map[ID]string) bool { return state[id] == record })
		if id == (ID{}) {
			known = store.LastChange().IsZero()
		}
		if record != current[id] && (!summaryDamaged || !known) {
			t.Errorf("%v is %s, want %s", id, record, current[id])
		}
		if id != (ID{}) && listed[id] {
			t.Errorf("%v is damaged, but can be read", id)
		}
	}
	for id := range current {
		if _, readable := found[id]; !readable && !listed[id] && !summaryDamaged {
			t.Errorf("%v is gone, but not listed", id)
		}
	}
}

// checkRepairs duplicates the journal, repairs it without a decision about any record, and then drops the damaged ones.
func checkRepairs(t *testing.T, paths Paths) {
	t.Helper()
	if testing.Short() {
		return
	}
	store := openJournal(t, paths, sampleKey)
	readable, rows := everything(t, store), recordRowsIn(t, store.db)
	duplicate, content := duplicateOf(t, store), readFile(t, paths.Database)
	if !bytes.Equal(readFile(t, duplicate.Database), content) {
		t.Error("the duplicate has another content")
	}
	check := func(step string, damage []string) {
		t.Helper()
		for _, reopen := range []bool{true, false} {
			if got := damageOf(store); !slices.Equal(got, damage) {
				t.Errorf("%s: damage %q, want %q", step, got, damage)
			}
			if got := everything(t, store); !maps.Equal(got, readable) {
				t.Errorf("%s: got %v, want %v", step, got, readable)
			}
			if got := recordRows(t, paths); !maps.Equal(got, rows) {
				t.Errorf("%s: other records changed", step)
			}
			if reopen {
				closeStore(t, store)
				store = openJournal(t, paths, sampleKey)
			}
		}
	}

	records := slices.DeleteFunc(damageOf(store), func(line string) bool { return !strings.HasPrefix(line, string(PartRecord)) })
	if err := store.Repair(t.Context(), func(*Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	check("left alone", records)

	damaged := store.Damage()
	if err := store.Repair(t.Context(), func(tx *Tx) error {
		for _, damage := range damaged {
			delete(rows, damage.ID)
			if err := tx.Delete(damage.ID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check("dropped", nil)

	save(t, store, NewID(), "still works")
	readable, rows = everything(t, store), recordRows(t, paths)
	check("saved", nil)
	closeStore(t, store)
}

const lastByteChanged = `CAST(substr(data, 1, length(data) - 1) || iif(substr(data, -1) = x'00', x'01', x'00') AS BLOB)`

// changedHeader needs the position of a byte in the header of the file and its new value.
const changedHeader = `UPDATE sqlite_dbpage SET data = CAST(substr(data, 1, %[1]d) || %[2]s || substr(data, %[1]d + 2) AS BLOB) WHERE pgno = 1`

func TestOpeningNamesDamage(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	first, second, deleted, added := ID{7, 1}, ID{7, 2}, ID{7, 3}, ID{8, 1}
	if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error {
		return errors.Join(tx.Put(first, "first, old", quoted("old")), tx.Put(second, "second", quoted("old")), tx.Put(deleted, "deleted", quoted("old")))
	}); err != nil {
		t.Fatal(err)
	}
	oldState := everything(t, store)
	closeStore(t, store)
	old := readFile(t, paths.Database)

	store = openJournal(t, paths, sampleKey)
	if err := store.Update(t.Context(), testTime.Add(time.Hour), func(tx *Tx) error {
		return errors.Join(tx.Put(first, "first, new", quoted("new")), tx.Put(added, "added", quoted("new")), tx.Delete(deleted))
	}); err != nil {
		t.Fatal(err)
	}
	currentState := everything(t, store)
	closeStore(t, store)
	current := readFile(t, paths.Database)

	for name, test := range map[string]struct {
		change string // "old" is the journal before the last save
		want   []string
	}{
		"nothing": {`SELECT 1`, nil},

		"a record changed":                {`UPDATE records SET data = ` + lastByteChanged + ` WHERE substr(id, 1, 2) = x'0701'`, []string{`record changed 0701 "first, new"`}},
		"a record emptied":                {`UPDATE records SET data = x'' WHERE substr(id, 1, 2) = x'0701'`, []string{`record changed 0701 "first, new"`}},
		"a record removed":                {`DELETE FROM records WHERE substr(id, 1, 2) = x'0701'`, []string{`record missing 0701 "first, new"`}},
		"all records removed":             {`DELETE FROM records`, []string{`record missing 0701 "first, new"`, `record missing 0702 "second"`, `record missing 0801 "added"`}},
		"a record replaced by an old one": {`REPLACE INTO records SELECT * FROM old.records WHERE substr(id, 1, 2) = x'0701'`, []string{`record older 0701 "first, new"`}},
		"a deleted record put back":       {`INSERT INTO records SELECT * FROM old.records WHERE substr(id, 1, 2) = x'0703'`, []string{`record unexpected 0703 "deleted"`}},
		"an unknown record added":         {`INSERT INTO records VALUES (x'07040000000000000000000000000000', x'00')`, []string{`record unexpected 0704 ""`}},
		"two records swapped": {`CREATE TEMP TABLE pair AS SELECT id, data FROM records WHERE substr(id, 1, 1) = x'07';
			UPDATE records SET data = (SELECT data FROM pair WHERE pair.id != records.id) WHERE substr(id, 1, 1) = x'07'`, []string{`record changed 0701 "first, new"`, `record changed 0702 "second"`}},
		"records with identifiers of a wrong length": {`INSERT INTO records VALUES (x'', x''), (x'0702', x''), (x'0702000000000000000000000000000001', x'')`, []string{`stray row unexpected`}},

		"a group changed":                {`UPDATE groups SET data = ` + lastByteChanged + ` WHERE number = 7`, []string{`protected summary changed`}},
		"a group removed":                {`DELETE FROM groups WHERE number = 200`, []string{`protected summary missing`}},
		"all groups removed":             {`DELETE FROM groups`, []string{`protected summary missing`}},
		"a group replaced by an old one": {`REPLACE INTO groups SELECT * FROM old.groups WHERE number = 7`, []string{`protected summary older`}},
		"groups with other numbers":      {`INSERT INTO groups VALUES (256, x''), (-1, x'')`, []string{`stray row unexpected`}},
		"two groups swapped": {`CREATE TEMP TABLE pair AS SELECT number, data FROM groups WHERE number IN (8, 9);
			UPDATE groups SET data = (SELECT data FROM pair WHERE pair.number != groups.number) WHERE number IN (8, 9)`, []string{`protected summary changed`}},

		"the top changed":                {`UPDATE top SET data = ` + lastByteChanged, []string{`protected summary changed`}},
		"the top removed":                {`DELETE FROM top`, []string{`protected summary missing`}},
		"the top replaced by an old one": {`UPDATE top SET data = (SELECT data FROM old.top)`, []string{`protected summary older`}},
		"an old top added":               {`INSERT INTO top SELECT data FROM old.top`, []string{`stray row unexpected`}},
		"an old top added before it":     {`INSERT INTO top (rowid, data) SELECT 0, data FROM old.top`, []string{`stray row unexpected`}},
		"two damaged tops":               {`UPDATE top SET data = x''; INSERT INTO top VALUES (x'')`, []string{`protected summary changed`}},

		"a damaged group with damaged records": {`UPDATE groups SET data = x'' WHERE number = 7;
			UPDATE records SET data = x'' WHERE substr(id, 1, 2) = x'0701'; DELETE FROM records WHERE substr(id, 1, 2) = x'0801'`,
			[]string{`protected summary changed`, `record changed 0701 ""`, `record missing 0801 "added"`}},
		"an old group with damaged records": {`REPLACE INTO groups SELECT * FROM old.groups WHERE number = 7;
			UPDATE records SET data = x'' WHERE substr(id, 1, 1) = x'07'; INSERT INTO records VALUES (x'07040000000000000000000000000000', x'')`,
			[]string{`protected summary older`, `record changed 0701 "first, old"`, `record changed 0702 "second"`, `record changed 0704 ""`}},
		"everything damaged": {`UPDATE keys_a SET body = x''; DELETE FROM top; UPDATE groups SET data = x''; UPDATE records SET data = x'' WHERE substr(id, 1, 1) = x'07';
			INSERT INTO records VALUES (x'', x'')`,
			[]string{`protected summary missing`, `protected summary changed`, `stray row unexpected`, `key slot changed`, `record changed 0701 ""`, `record changed 0702 ""`}},

		"a key slot removed and a record changed": {`DELETE FROM keys_b; UPDATE records SET data = x'' WHERE substr(id, 1, 2) = x'0701'`,
			[]string{`key slot missing`, `record changed 0701 "first, new"`}},
		"a key slot and the top changed": {`UPDATE keys_a SET body = x''; UPDATE top SET data = x''`, []string{`protected summary changed`, `key slot changed`}},

		"the start of the records lost":                      {losing("records", 1), []string{`database changed`}},
		"the start of the records lost and a record changed": {`PRAGMA secure_delete = ON; UPDATE records SET data = x'' WHERE substr(id, 1, 2) = x'0701';` + losing("records", 1), []string{`database changed`, `record changed 0701 "first, new"`}},
		"the start of the groups lost":                       {losing("groups", 1), []string{`database changed`}},
		"the start of the top lost":                          {losing("top", 1), []string{`database changed`}},
		"the whole page of the records lost":                 {losing("records", wholePage), []string{`database changed`, `record missing 0701 "first, new"`, `record missing 0702 "second"`, `record missing 0801 "added"`}},
		"the whole page of the groups lost":                  {losing("groups", wholePage), []string{`protected summary missing`, `database changed`}},
		"the whole page of the top lost":                     {losing("top", wholePage), []string{`protected summary missing`, `database changed`}},
		"the whole page of a key slot lost":                  {losing("keys_a", wholePage), []string{`database changed`, `key slot changed`}},
		"the start of the top, the groups and the records lost, and a key slot changed": {`UPDATE keys_b SET body = x'';` + losing("top", 1) + losing("groups", 1) + losing("records", 1),
			[]string{`database changed`, `key slot changed`}},
		"a wrong number of unused pages":     {fmt.Sprintf(changedHeader, 39, `x'01'`), []string{`database changed`}},
		"a newer version needed for writing": {fmt.Sprintf(changedHeader, 18, `x'03'`), []string{`database changed`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			damaged := journalFrom(t, current)
			changeDatabase(t, damaged, `ATTACH ? AS old; `+test.change, journalFrom(t, old).Database)
			before := readFile(t, damaged.Database)

			store := openJournal(t, damaged, sampleKey)
			if got := damageOf(store); !slices.Equal(got, test.want) {
				t.Errorf("got %q, want %q", got, test.want)
			}
			checkReadable(t, store, oldState, currentState)
			for _, damage := range store.Damage() {
				if damage.Part != PartRecord {
					continue
				}
				if _, err := store.Record(damage.ID); !errors.Is(err, ErrDamaged) {
					t.Errorf("reading a damaged record: %v", err)
				}
			}
			err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.Put(NewID(), "", quoted("")) })
			if refused := errors.Is(err, ErrDamaged); refused != (test.want != nil) {
				t.Errorf("saving: %v", err)
			}
			if test.want != nil && !bytes.Equal(readFile(t, damaged.Database), before) {
				t.Error("the damaged journal was changed")
			}
			closeStore(t, store)
			checkRepairs(t, damaged)
		})
	}
}

func TestVersionsShowWhatIsOlder(t *testing.T) {
	const olderSummary = `protected summary older`
	id := ID{7, 1}
	put := func(text string) func(*Tx) error {
		return func(tx *Tx) error { return tx.Put(id, text, quoted(text)) }
	}
	remove := func(tx *Tx) error { return tx.Delete(id) }
	none := func(tx *Tx) error { return tx.Delete(ID{8, 1}) }
	for lastSave, test := range map[string]struct {
		before, last func(*Tx) error
		want         map[string][]string // by what is put back as it was before the last save
	}{
		"changes a record": {put("old"), put("new"), map[string][]string{
			"record":           {`record older 0701 "new"`},
			"group":            {olderSummary},
			"top":              {olderSummary},
			"record group":     {olderSummary},
			"record top":       {olderSummary, `record older 0701 "new"`},
			"group top":        {olderSummary},
			"record group top": nil, // an older copy of the whole journal
		}},
		"deletes a record": {put("old"), remove, map[string][]string{
			"record":           {`record unexpected 0701 "old"`},
			"group":            {olderSummary},
			"top":              {olderSummary},
			"record group":     {olderSummary},
			"record top":       {olderSummary, `record unexpected 0701 "old"`},
			"group top":        {`record missing 0701 "old"`},
			"record group top": nil,
		}},
		"adds a record": {none, put("new"), map[string][]string{
			"record":           {`record missing 0701 "new"`},
			"group":            {olderSummary},
			"top":              {olderSummary},
			"record group":     {olderSummary},
			"record top":       {olderSummary, `record missing 0701 "new"`},
			"group top":        {olderSummary},
			"record group top": nil,
		}},
	} {
		paths := newJournal(t)
		store := openJournal(t, paths, sampleKey)
		save(t, store, ID{8, 1}, "")
		save(t, store, ID{9, 1}, "")
		if err := store.Update(t.Context(), time.Time{}, test.before); err != nil {
			t.Fatal(err)
		}
		oldState := everything(t, store)
		closeStore(t, store)
		old := readFile(t, paths.Database)
		store = openJournal(t, paths, sampleKey)
		if err := store.Update(t.Context(), time.Time{}, test.last); err != nil {
			t.Fatal(err)
		}
		state := everything(t, store)
		closeStore(t, store)
		current := readFile(t, paths.Database)

		for back, want := range test.want {
			t.Run("the last save "+lastSave+", put back "+back, func(t *testing.T) {
				t.Parallel()
				paths := journalFrom(t, current)
				statements := `ATTACH ? AS old;`
				for _, part := range strings.Fields(back) {
					statements += map[string]string{
						"record": `DELETE FROM records WHERE substr(id, 1, 1) = x'07'; INSERT INTO records SELECT * FROM old.records WHERE substr(id, 1, 1) = x'07';`,
						"group":  `REPLACE INTO groups SELECT * FROM old.groups WHERE number = 7;`,
						"top":    `UPDATE top SET data = (SELECT data FROM old.top);`,
					}[part]
				}
				changeDatabase(t, paths, statements, journalFrom(t, old).Database)

				store := openJournal(t, paths, sampleKey)
				if got := damageOf(store); !slices.Equal(got, want) {
					t.Errorf("got %q, want %q", got, want)
				}
				if want == nil {
					checkReadable(t, store, oldState)
				} else {
					checkReadable(t, store, oldState, state)
				}
				closeStore(t, store)
				checkRepairs(t, paths)
			})
		}
	}
}

// Both copies are saved equally often, as when a backup was restored and the original is still in use.
func TestPiecesOfAnotherCopyAreNoticed(t *testing.T) {
	paths := newJournal(t)
	store, id := openJournal(t, paths, sampleKey), ID{7, 1}
	save(t, store, id, "shared")
	closeStore(t, store)
	other := journalFrom(t, readFile(t, paths.Database))
	for text, paths := range map[string]Paths{"this": paths, "other": other} {
		store := openJournal(t, paths, sampleKey)
		save(t, store, id, text)
		closeStore(t, store)
	}
	current := readFile(t, paths.Database)

	const record, group = `REPLACE INTO records SELECT * FROM other.records;`, `REPLACE INTO groups SELECT * FROM other.groups WHERE number = 7;`
	for name, change := range map[string]string{
		"a record":             record,
		"a group":              group,
		"a record and a group": record + group,
	} {
		t.Run(name, func(t *testing.T) {
			paths := journalFrom(t, current)
			changeDatabase(t, paths, `ATTACH ? AS other; `+change, other.Database)
			store := openJournal(t, paths, sampleKey)
			if store.Damage() == nil {
				t.Error("no damage found")
			}
			closeStore(t, store)
			checkRepairs(t, paths)
		})
	}
}

// Without the top, nobody knows the number of the last save. Lost pieces must not look newer than the repair.
func TestLostSaveIsNotAcceptedAfterARepair(t *testing.T) {
	paths := newJournal(t)
	store, id := openJournal(t, paths, sampleKey), ID{7, 1}
	save(t, store, id, "first")
	first := readFile(t, paths.Database)
	save(t, store, ID{8, 1}, "second")
	second := readFile(t, paths.Database)
	for range 20 {
		save(t, store, id, "lost")
	}
	closeStore(t, store)

	for name, change := range map[string]string{
		"the top is missing": `DELETE FROM top`,
		"the top is older":   `ATTACH ? AS old; UPDATE top SET data = (SELECT data FROM old.top)`,
	} {
		t.Run(name, func(t *testing.T) {
			damaged := journalFrom(t, second)
			changeDatabase(t, damaged, change, journalFrom(t, first).Database)
			store := openJournal(t, damaged, sampleKey)
			if err := store.Repair(t.Context(), func(tx *Tx) error { return tx.Put(id, "a text", quoted("repaired")) }); err != nil {
				t.Fatal(err)
			}
			save(t, store, ID{8, 1}, "after the repair")
			closeStore(t, store)
			for _, lost := range []struct{ change, want string }{
				{`REPLACE INTO groups SELECT * FROM lost.groups WHERE number = 7`, "repaired"},
				{`REPLACE INTO records SELECT * FROM lost.records WHERE substr(id, 1, 1) = x'07'`, "lost"},
			} {
				changeDatabase(t, damaged, `ATTACH ? AS lost; `+lost.change, paths.Database)
				store := openJournal(t, damaged, sampleKey)
				if got := damageOf(store); !slices.Equal(got, []string{`protected summary older`}) || text(t, store, id) != lost.want {
					t.Errorf("damage %q, read %q, want %q", got, text(t, store, id), lost.want)
				}
				closeStore(t, store)
			}
		})
	}
}

func TestDamagedKeySlotIsRestoredWhenOpening(t *testing.T) {
	for name, change := range map[string]string{
		"changed":              `UPDATE keys_a SET body = x'00'`,
		"the second changed":   `UPDATE keys_b SET by_recovery_key = NULL`,
		"removed":              `DELETE FROM keys_a`,
		"the second twice":     `INSERT INTO keys_b SELECT * FROM keys_b`,
		"with an empty header": `UPDATE keys_a SET header = ''`,
	} {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			store, id := openJournal(t, paths, sampleKey), NewID()
			save(t, store, id, "a text")
			if store.KeySlotRestored() {
				t.Error("restored an intact key slot")
			}
			want, rows := everything(t, store), recordRows(t, paths)
			closeStore(t, store)
			changeDatabase(t, paths, change)

			for _, restored := range []bool{true, false} {
				store := openJournal(t, paths, sampleKey)
				if store.KeySlotRestored() != restored || store.Damage() != nil {
					t.Errorf("restored: %v, damage %q", store.KeySlotRestored(), damageOf(store))
				}
				if got := everything(t, store); !maps.Equal(got, want) || !maps.Equal(recordRows(t, paths), rows) {
					t.Errorf("got %v, want %v", got, want)
				}
				closeStore(t, store)
			}
			save(t, openJournal(t, paths, sampleKey), id, "still works")
		})
	}
}

func TestOpeningCanBeCancelledWhileAKeySlotIsRestored(t *testing.T) {
	paths := newJournal(t)
	changeDatabase(t, paths, `DELETE FROM keys_a`)
	ctx, cancel := context.WithCancel(t.Context())
	doAtSteps(t, func(step int) {
		if step == 1 {
			cancel()
		}
	})
	if _, err := Open(ctx, paths, sampleKey, newestVersion); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if store := openJournal(t, paths, sampleKey); !store.KeySlotRestored() {
		t.Error("the key slot was not restored later")
	}
}

// The journal can still be read, for example from a full disk.
func TestKeySlotThatCannotBeRestoredIsReported(t *testing.T) {
	paths := newJournal(t)
	changeDatabase(t, paths, `DELETE FROM keys_a`)
	folder := filepath.Dir(paths.Database)
	disktest.SetRights(t, folder, disktest.ReadingOnly)
	store, err := Open(t.Context(), paths, sampleKey, newestVersion)
	disktest.SetRights(t, folder, disktest.AllRights)
	if err != nil {
		t.Fatal(err)
	}
	defer closeStore(t, store)
	if got := damageOf(store); store.KeySlotRestored() || !slices.Equal(got, []string{`key slot missing`}) {
		t.Errorf("restored: %v, damage %q", store.KeySlotRestored(), got)
	}
}

// A key slot can be replaced with one that is valid on its own, but whose checksum is not the one in the
// protected summary.
func TestKeySlotOfAnotherTime(t *testing.T) {
	other := func(key) key { return newKey() }
	same := func(current key) key { return current }
	for name, test := range map[string]struct {
		tables       []string
		master       func(current key) key
		version      ContentVersion
		otherDamage  string
		wantErr      error
		want         []string
		wantRestored bool
		wantVersion  ContentVersion
	}{
		"the first with another master key":       {[]string{"keys_a"}, other, newestVersion, ``, nil, nil, true, testVersion},
		"the second with another master key":      {[]string{"keys_b"}, other, newestVersion, ``, nil, nil, true, testVersion},
		"both with another master key":            {[]string{"keys_a", "keys_b"}, other, newestVersion, ``, ErrKeySlotsDamaged, nil, false, ContentVersion{}},
		"the first with another content version":  {[]string{"keys_a"}, same, newestVersion, ``, nil, nil, true, testVersion},
		"the second with another content version": {[]string{"keys_b"}, same, newestVersion, ``, nil, nil, true, testVersion},
		"both with another content version":       {[]string{"keys_a", "keys_b"}, same, newestVersion, ``, nil, []string{`key slot older`}, false, newestVersion},
		"one with another content version, and a record is damaged": {[]string{"keys_a"}, same, newestVersion, `INSERT INTO records VALUES (x'07000000000000000000000000000000', x'')`,
			nil, []string{`key slot older`, `record unexpected 0700 ""`}, false, testVersion},
		"one with another master key, and a record is damaged": {[]string{"keys_a"}, other, newestVersion, `INSERT INTO records VALUES (x'07000000000000000000000000000000', x'')`,
			nil, []string{`key slot changed`, `record unexpected 0700 ""`}, false, testVersion},
		"the first with a newer content version, without a top": {[]string{"keys_a"}, same, newestVersion, `DELETE FROM top`,
			nil, []string{`protected summary missing`, `key slot older`}, false, newestVersion},
		"the second with a newer content version, without a top": {[]string{"keys_b"}, same, newestVersion, `DELETE FROM top`,
			nil, []string{`protected summary missing`, `key slot older`}, false, newestVersion},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			paths := newJournal(t)
			replaceKeySlots(t, paths, test.tables, test.master(masterKeyOf(t, paths)), newArgon2Settings(), newKey(), test.version)
			if test.otherDamage != "" {
				changeDatabase(t, paths, test.otherDamage)
			}
			store, err := Open(t.Context(), paths, sampleKey, newestVersion)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("got %v, want %v", err, test.wantErr)
			}
			if err != nil {
				return
			}
			if got := damageOf(store); !slices.Equal(got, test.want) || store.KeySlotRestored() != test.wantRestored {
				t.Errorf("got %q, want %q, restored: %v", got, test.want, store.KeySlotRestored())
			}
			if got := store.ContentVersion(); got != test.wantVersion {
				t.Errorf("content version %v, want %v", got, test.wantVersion)
			}
			closeStore(t, store)
			checkRepairs(t, paths)
			store = openJournal(t, paths, sampleKey)
			if got := store.ContentVersion(); got != test.wantVersion {
				t.Errorf("content version %v after the repair, want %v", got, test.wantVersion)
			}
		})
	}
}

func replaceKeySlots(t *testing.T, paths Paths, tables []string, master key, settings argon2Settings, passphraseKey key, version ContentVersion) {
	t.Helper()
	slot, err := newKeySlot(NewID(), master, settings, passphraseKey, sampleKey.publicKey(), version)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		changeDatabase(t, paths, `UPDATE `+table+` SET header = ?, by_passphrase = ?, by_recovery_key = ?, body = ?, checksum = ?`,
			string(slot.header), slot.byPassphrase, slot.byRecoveryKey, slot.body, slot.checksum())
	}
}

func TestKeySlotWithAnOldPassphrase(t *testing.T) {
	paths := newJournal(t)
	master, current, old := masterKeyOf(t, paths), newPassphrase(t, "the current passphrase"), newPassphrase(t, "the old passphrase")
	settings := newArgon2Settings() // the same for both, because making a key is slow
	for _, slots := range []struct {
		tables     []string
		master     key
		passphrase Passphrase
	}{
		{[]string{"keys_a", "keys_b"}, master, current},
		{[]string{"keys_a"}, newKey(), old},
	} {
		passphraseKey, err := slots.passphrase.key(settings)
		if err != nil {
			t.Fatal(err)
		}
		replaceKeySlots(t, paths, slots.tables, slots.master, settings, passphraseKey, testVersion)
	}
	changeDatabase(t, paths, `DELETE FROM top`)

	if _, err := Open(t.Context(), paths, old, newestVersion); !errors.Is(err, ErrWrongSecret) {
		t.Errorf("the old passphrase: %v", err)
	}
	store := openJournal(t, paths, current)
	if err := store.Repair(t.Context(), func(*Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	closeStore(t, store)
	if store := openJournal(t, paths, sampleKey); store.Damage() != nil || store.KeySlotRestored() {
		t.Errorf("damage %q, restored: %v", damageOf(store), store.KeySlotRestored())
	}
}

func masterKeyOf(t *testing.T, paths Paths) key {
	t.Helper()
	db, err := openDatabase(paths.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	slots, err := readKeySlots(t.Context(), db, paths.Database)
	if err != nil {
		t.Fatal(err)
	}
	master, err := sampleKey.unlocker()(slots.first())
	if err != nil {
		t.Fatal(err)
	}
	return master
}

func TestRecoveryKeyMustMatchTheStoredPublicKey(t *testing.T) {
	paths := newJournal(t)
	master := masterKeyOf(t, paths)
	slot, err := newKeySlot(NewID(), master, newArgon2Settings(), newKey(), sampleKey.publicKey(), testVersion)
	if err != nil {
		t.Fatal(err)
	}
	slot.body, err = master.derive(forSummary).sealJSON(slot.bodyPlace(), keySlotBody{testVersion, hexBytes(NewRecoveryKey().publicKey())})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"keys_a", "keys_b"} {
		changeDatabase(t, paths, `UPDATE `+table+` SET header = ?, by_passphrase = ?, by_recovery_key = ?, body = ?, checksum = ?`,
			string(slot.header), slot.byPassphrase, slot.byRecoveryKey, slot.body, slot.checksum())
	}
	if _, err := Open(t.Context(), paths, sampleKey, newestVersion); !errors.Is(err, ErrKeySlotsDamaged) {
		t.Errorf("got %v", err)
	}
}

func TestDatabaseThatCannotBeTrusted(t *testing.T) {
	for name, change := range map[string]string{
		"a table removed":                   `DROP TABLE groups`,
		"the table of one key slot removed": `DROP TABLE keys_a`,
		"a table added":                     `CREATE TABLE other (value)`,
		"a trigger added":                   `CREATE TRIGGER other AFTER UPDATE ON top BEGIN DELETE FROM records; END`,
		"a table replaced by a view":        `ALTER TABLE records RENAME TO other; CREATE VIEW records AS SELECT * FROM other`,
	} {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			changeDatabase(t, paths, change)
			if _, err := Open(t.Context(), paths, sampleKey, newestVersion); !errors.Is(err, ErrUnreadable) {
				t.Errorf("got %v", err)
			}
		})
	}
}
