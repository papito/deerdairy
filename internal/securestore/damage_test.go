package securestore

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

func TestOpeningNoticesDamage(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	first, second, deleted, added := ID{7, 1}, ID{7, 2}, ID{7, 3}, ID{8, 1}
	for _, id := range []ID{first, second, deleted} {
		save(t, store, id, "old")
	}
	closeStore(t, store)
	old := readFile(t, paths.Database)

	store = openJournal(t, paths, sampleKey)
	if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error {
		return errors.Join(tx.Put(first, "a text", quoted("new")), tx.Put(added, "", quoted("new")), tx.Delete(deleted))
	}); err != nil {
		t.Fatal(err)
	}
	closeStore(t, store)
	current := readFile(t, paths.Database)

	const lastByteChanged = `CAST(substr(data, 1, length(data) - 1) || iif(substr(data, -1) = x'00', x'01', x'00') AS BLOB)`
	for name, test := range map[string]struct {
		change string // "old" is the journal before the last save
		want   error
	}{
		"nothing": {`SELECT 1`, nil},

		"a record changed":                  {`UPDATE records SET data = ` + lastByteChanged + ` WHERE id = x'07010000000000000000000000000000'`, ErrDamaged},
		"a record emptied":                  {`UPDATE records SET data = x'' WHERE id = x'07010000000000000000000000000000'`, ErrDamaged},
		"a record removed":                  {`DELETE FROM records WHERE id = x'07010000000000000000000000000000'`, ErrDamaged},
		"all records removed":               {`DELETE FROM records`, ErrDamaged},
		"a record replaced by an old one":   {`REPLACE INTO records SELECT * FROM old.records WHERE id = x'07010000000000000000000000000000'`, ErrDamaged},
		"a deleted record put back":         {`INSERT INTO records SELECT * FROM old.records WHERE id = x'07030000000000000000000000000000'`, ErrDamaged},
		"a record with a short identifier":  {`INSERT INTO records VALUES (x'0702', x'')`, ErrDamaged},
		"a record with a long identifier":   {`INSERT INTO records VALUES (x'0702000000000000000000000000000001', x'')`, ErrDamaged},
		"a record with an empty identifier": {`INSERT INTO records VALUES (x'', x'')`, ErrDamaged},
		"two records swapped": {`UPDATE records SET data = (SELECT data FROM records AS other WHERE other.id != records.id AND substr(other.id, 1, 1) = x'07')
			WHERE substr(id, 1, 1) = x'07'`, ErrDamaged},

		"a group changed":                {`UPDATE groups SET data = ` + lastByteChanged + ` WHERE number = 7`, ErrDamaged},
		"a group removed":                {`DELETE FROM groups WHERE number = 200`, ErrDamaged},
		"a group replaced by an old one": {`REPLACE INTO groups SELECT * FROM old.groups WHERE number = 7`, ErrDamaged},
		"a group and its records replaced by old ones": {`REPLACE INTO groups SELECT * FROM old.groups WHERE number = 7;
			DELETE FROM records WHERE substr(id, 1, 1) = x'07';
			INSERT INTO records SELECT * FROM old.records WHERE substr(id, 1, 1) = x'07'`, ErrDamaged},
		"an extra group": {`INSERT INTO groups VALUES (256, x'')`, ErrDamaged},
		"two groups swapped": {`UPDATE groups SET data = (SELECT data FROM groups AS other WHERE other.number = 17 - groups.number)
			WHERE number IN (8, 9)`, ErrDamaged},

		"the top changed":                {`UPDATE top SET data = ` + lastByteChanged, ErrDamaged},
		"the top removed":                {`DELETE FROM top`, ErrDamaged},
		"the top replaced by an old one": {`UPDATE top SET data = (SELECT data FROM old.top)`, ErrDamaged},
		"a second top":                   {`INSERT INTO top SELECT data FROM old.top`, ErrDamaged},

		"one key slot changed":   {`UPDATE keys_a SET body = x'00'`, ErrDamaged},
		"one key slot removed":   {`DELETE FROM keys_b`, ErrDamaged},
		"one key slot twice":     {`INSERT INTO keys_b SELECT * FROM keys_b`, ErrDamaged},
		"both key slots changed": {`UPDATE keys_a SET body = x'00'; UPDATE keys_b SET header = '{}'`, ErrKeySlotsDamaged},
		"both key slots removed": {`DELETE FROM keys_a; DELETE FROM keys_b`, ErrKeySlotsDamaged},

		"a table removed":                   {`DROP TABLE groups`, ErrUnreadable},
		"the table of one key slot removed": {`DROP TABLE keys_a`, ErrUnreadable},
		"a table added":                     {`CREATE TABLE other (value)`, ErrUnreadable},
		"a trigger added":                   {`CREATE TRIGGER other AFTER UPDATE ON top BEGIN DELETE FROM records; END`, ErrUnreadable},
		"a table replaced by a view":        {`ALTER TABLE records RENAME TO other; CREATE VIEW records AS SELECT * FROM other`, ErrUnreadable},
		"everything replaced by an older copy": {`DELETE FROM records; DELETE FROM groups; DELETE FROM top;
			INSERT INTO records SELECT * FROM old.records; INSERT INTO groups SELECT * FROM old.groups; INSERT INTO top SELECT * FROM old.top`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			damaged := journalFrom(t, current)
			changeDatabase(t, damaged, `ATTACH ? AS old; `+test.change, journalFrom(t, old).Database)
			before := readFile(t, damaged.Database)

			store, err := Open(t.Context(), damaged, sampleKey)
			if err == nil {
				closeStore(t, store)
			}
			if !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if string(readFile(t, damaged.Database)) != string(before) {
				t.Error("opening changed the journal")
			}
		})
	}
}

// Such damage can make a save overwrite other records, although all of them can still be read.
func TestOpeningNoticesABrokenDatabaseStructure(t *testing.T) {
	database := bytes.Clone(must(sampleJournal()))
	database[39] = 1 // the number of unused pages, which was 0
	if _, err := Open(t.Context(), journalFrom(t, database), sampleKey); !errors.Is(err, ErrUnreadable) {
		t.Errorf("got %v", err)
	}
}

// A key slot can be replaced with one that is valid on its own but does not belong to the protected
// summary.
func TestKeySlotThatDoesNotBelongToTheSummaryIsNoticed(t *testing.T) {
	for name, test := range map[string]struct {
		tables  []string
		master  func(current key) key
		version ContentVersion
	}{
		"one with another master key":       {[]string{"keys_a"}, func(key) key { return newKey() }, testVersion},
		"both with another master key":      {[]string{"keys_a", "keys_b"}, func(key) key { return newKey() }, testVersion},
		"both with another content version": {[]string{"keys_a", "keys_b"}, func(current key) key { return current }, ContentVersion{2, "1.1.0"}},
	} {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			slot, err := newKeySlot(NewID(), test.master(masterKeyOf(t, paths)), newArgon2Settings(), newKey(), sampleKey.publicKey(), test.version)
			if err != nil {
				t.Fatal(err)
			}
			for _, table := range test.tables {
				changeDatabase(t, paths, `UPDATE `+table+` SET header = ?, by_passphrase = ?, by_recovery_key = ?, body = ?, checksum = ?`,
					string(slot.header), slot.byPassphrase, slot.byRecoveryKey, slot.body, slot.checksum())
			}
			if _, err := Open(t.Context(), paths, sampleKey); !errors.Is(err, ErrDamaged) {
				t.Errorf("got %v", err)
			}
		})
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
	master, err := sampleKey.unlocker()(*slots.first())
	if err != nil {
		t.Fatal(err)
	}
	return master
}

func TestRecoveryKeyMustMatchTheStoredPublicKey(t *testing.T) {
	master := newKey()
	slot, err := newKeySlot(NewID(), master, newArgon2Settings(), newKey(), sampleKey.publicKey(), testVersion)
	if err != nil {
		t.Fatal(err)
	}
	slot.body, err = master.derive(forSummary).sealJSON(slot.bodyPlace(), keySlotBody{testVersion, hexBytes(NewRecoveryKey().publicKey())})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sampleKey.unlocker()(slot); !errors.Is(err, ErrDamaged) {
		t.Errorf("got %v", err)
	}
}
