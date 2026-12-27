package securestore

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk/disktest"
)

// losing returns a statement that erases a part of the first page of a table, as a failing disk does. The first blocks
// of a page have no rows if the page is not full, but without the first one, SQLite cannot find any row.
func losing(table string, blocks int) string {
	return fmt.Sprintf(`UPDATE sqlite_dbpage SET data = CAST(zeroblob(%d) || substr(data, %d) AS BLOB)
		WHERE pgno = (SELECT rootpage FROM sqlite_schema WHERE name = '%s');`, blocks*blockSize, blocks*blockSize+1, table)
}

const (
	wholePage = pageSize / blockSize
	// lastLevelOfRecords is how SQLite marks a page of the records table that leads to no other pages.
	lastLevelOfRecords = 0x0a
)

// storedRow returns a row of the records table as SQLite stores it in one piece. Longer rows are split.
func storedRow(id ID, data string) []byte {
	number := func(n int) []byte {
		var digits []byte
		for ; n > 0; n >>= 7 {
			digits = append([]byte{byte(n)&0x7f | 0x80}, digits...)
		}
		digits[len(digits)-1] &= 0x7f
		return digits
	}
	kind := number(12 + 2*len(data))
	header := append([]byte{byte(2 + len(kind)), 12 + 2*16}, kind...)
	return slices.Concat(number(len(header)+16+len(data)), header, id[:], []byte(data))
}

// placesOf returns where all copies of a row are. When SQLite moves a row, the old copy can stay for a while.
func placesOf(database, row []byte) (places []int) {
	for start := 0; ; start++ {
		next := bytes.Index(database[start:], row)
		if next < 0 {
			return places
		}
		start += next
		places = append(places, start)
	}
}

// largeJournal has so many records that SQLite needs several levels of pages to find them. Some are longer than a page.
func largeJournal(t *testing.T) (Paths, map[ID]string) {
	t.Helper()
	paths, texts := newJournal(t), make(map[ID]string)
	store := openJournal(t, paths, sampleKey)
	for range 3 {
		if err := store.Update(t.Context(), testTime, func(tx *Tx) error {
			for i := range 200 {
				length := 500 + i%40*100
				if i%50 == 0 {
					length = 45_000
				}
				id := NewID()
				texts[id] = strings.Repeat(fmt.Sprintf("%x ", id[:4]), length/9)
				if err := tx.Put(id, "a text", quoted(texts[id])); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	closeStore(t, store)
	return paths, texts
}

func TestLostBlockCostsOnlyTheRecordsInIt(t *testing.T) {
	paths, _ := largeJournal(t)
	store := openJournal(t, paths, sampleKey)
	want, current := everything(t, store), readFile(t, paths.Database)
	closeStore(t, store)
	places, sizes := make(map[ID][]int), make(map[ID]int)
	for id, data := range recordRows(t, paths) {
		row := storedRow(id, data)
		places[id], sizes[id] = placesOf(current, row), len(row)
	}
	step := 5 // not a divisor of the number of blocks in a page, so that each part of a page is lost in some test
	if testing.Short() {
		step = 41
	}
	for start := rand.IntN(step) * blockSize; start < len(current); start += step * blockSize {
		database := bytes.Clone(current)
		clear(database[start : start+blockSize])
		if bytes.Equal(database, current) {
			continue
		}
		t.Run(fmt.Sprintf("block %d of page %d", start%pageSize/blockSize, start/pageSize+1), func(t *testing.T) {
			t.Parallel()
			store, err := Open(t.Context(), journalFrom(t, database), sampleKey, newestVersion)
			if start < pageSize && errors.Is(err, ErrUnreadable) {
				return
			} else if err != nil {
				t.Fatal(err)
			}
			defer closeStore(t, store)
			checkReadable(t, store, want)
			found, lost := everything(t, store), 0
			for id := range places {
				if _, readable := found[id]; readable {
					continue
				}
				lost++
				hit := func(place int) bool { return place < start+blockSize && start < place+sizes[id] }
				if len(places[id]) > 0 && !slices.ContainsFunc(places[id], hit) {
					t.Errorf("%v is not in the lost block, but cannot be read", id)
				}
			}
			if lost > 10 {
				t.Errorf("%d of %d records cannot be read", lost, len(places))
			}
		})
	}
}

func TestRepairPutsBackWhatABrokenDatabaseLost(t *testing.T) {
	paths, texts := largeJournal(t)
	changeFile(t, paths.Database, func(database []byte) []byte {
		left := 2
		for page := range slices.Chunk(database, pageSize) {
			if left > 0 && page[0] == lastLevelOfRecords {
				clear(page[:blockSize])
				clear(page[pageSize-blockSize:])
				left--
			}
		}
		return database
	})
	store := openJournal(t, paths, sampleKey)
	damage := store.Damage()
	if len(damage) < 3 || damage[0].Part != PartDatabase {
		t.Fatalf("damage %q", damageOf(store))
	}
	if err := store.Repair(t.Context(), func(tx *Tx) error {
		for _, damage := range damage[1:] {
			var err error
			if text, found := texts[damage.ID]; found {
				err = tx.Put(damage.ID, damage.Description(), quoted(text))
			} else { // half of the identifier was in a lost block
				err = tx.Delete(damage.ID)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	added := NewID()
	texts[added] = "still works"
	save(t, store, added, texts[added])
	for range 2 {
		if store.Damage() != nil || len(everything(t, store)) != len(texts)+1 {
			t.Errorf("damage %q, %d records, want %d", damageOf(store), len(everything(t, store))-1, len(texts))
		}
		for id, want := range texts {
			if got := text(t, store, id); got != want {
				t.Errorf("%v is %q, want %q", id, got, want)
			}
		}
		closeStore(t, store)
		store = openJournal(t, paths, sampleKey)
	}
	checkFolder(t, paths)
}

// checkFolder makes sure that a repair left nothing next to the journal.
func checkFolder(t *testing.T, paths Paths) {
	t.Helper()
	var names []string
	for _, entry := range must(os.ReadDir(filepath.Dir(paths.Database))) {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{"attachments", "journal.db"}) {
		t.Errorf("in the journal's folder: %q", names)
	}
}

func TestBrokenDatabaseWithTwoRowsForOneRecord(t *testing.T) {
	paths := newJournal(t)
	store, id, other := openJournal(t, paths, sampleKey), ID{7, 1}, ID{7, 2}
	save(t, store, id, "old")
	old := readFile(t, paths.Database)
	save(t, store, id, "new")
	save(t, store, other, "other")
	closeStore(t, store)
	current := readFile(t, paths.Database)

	records := bytes.Index(current, id[:]) / pageSize * pageSize
	// addPage adds a page to which nothing leads.
	addPage := func(database, page []byte) []byte {
		database = slices.Concat(database, page)
		binary.BigEndian.PutUint32(database[28:], uint32(len(database)/pageSize))
		return database
	}
	for name, test := range map[string]struct {
		database []byte
		id       ID
		want     string
		damage   []string
	}{
		"an older one in a later page": {addPage(current, old[records:records+pageSize]), id, "new", []string{`database changed`}},
		"an older one in an earlier page": {addPage(slices.Concat(current[:records], old[records:records+pageSize], current[records+pageSize:]), current[records:records+pageSize]),
			id, "new", []string{`database changed`}},
		"one that belongs to another record": {bytes.ReplaceAll(current, id[:], other[:]), other, "other", []string{`database changed`, `record missing 0701 "a text"`}},
	} {
		t.Run(name, func(t *testing.T) {
			paths := journalFrom(t, test.database)
			store := openJournal(t, paths, sampleKey)
			if got := damageOf(store); !slices.Equal(got, test.damage) || text(t, store, test.id) != test.want {
				t.Errorf("read %q, want %q, damage %q", text(t, store, test.id), test.want, got)
			}
			closeStore(t, store)
			checkRepairs(t, paths)
		})
	}
}

// SQLite can leave copies of rows in the free space of a page. A copy of a deleted record must not look like damage.
func TestDeletedRecordStaysDeletedInABrokenDatabase(t *testing.T) {
	const firstPageOfRecords = 5 * pageSize
	for records, kindOfPage := range map[int]byte{1: lastLevelOfRecords, 30: 0x02} {
		t.Run(fmt.Sprintf("other records: %d", records), func(t *testing.T) {
			paths := newJournal(t)
			store, deleted := openJournal(t, paths, sampleKey), NewID()
			save(t, store, deleted, "a text")
			row := storedRow(deleted, recordRows(t, paths)[deleted])
			if err := store.Update(t.Context(), testTime, func(tx *Tx) error {
				for range records {
					if err := tx.Put(NewID(), "", quoted(strings.Repeat("long ", 500))); err != nil {
						return err
					}
				}
				return tx.Delete(deleted)
			}); err != nil {
				t.Fatal(err)
			}
			want := everything(t, store)
			closeStore(t, store)
			changeFile(t, paths.Database, func(database []byte) []byte {
				if kind := database[firstPageOfRecords]; kind != kindOfPage {
					t.Fatalf("the kind of the page is %d, want %d", kind, kindOfPage)
				}
				copy(database[firstPageOfRecords+blockSize:], row)
				return database
			})
			changeDatabase(t, paths, fmt.Sprintf(changedHeader, 39, `x'01'`))
			store = openJournal(t, paths, sampleKey)
			if got := damageOf(store); !slices.Equal(got, []string{`database changed`}) || !maps.Equal(everything(t, store), want) {
				t.Errorf("damage %q", got)
			}
		})
	}
}

func brokenJournal(t *testing.T) Paths {
	t.Helper()
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	save(t, store, intactRecord, "a text")
	closeStore(t, store) // Windows does not replace open files
	changeDatabase(t, paths, losing("records", 1))
	return paths
}

func TestRepairOfABrokenDatabaseNoticesThatAnotherProgramChangedIt(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, paths Paths){
		"repaired it": func(t *testing.T, paths Paths) {
			if err := openJournal(t, paths, sampleKey).Repair(t.Context(), func(tx *Tx) error { return tx.Delete(intactRecord) }); err != nil {
				t.Fatal(err)
			}
		},
		"wrote to it": func(t *testing.T, paths Paths) {
			later := time.Now().Add(time.Second) // some systems do not notice two changes in a row
			if err := os.Chtimes(paths.Database, later, later); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			paths := brokenJournal(t)
			store := openJournal(t, paths, sampleKey)
			change(t, paths)
			before := readFile(t, paths.Database)
			if err := store.Repair(t.Context(), func(*Tx) error { return nil }); !errors.Is(err, ErrChangedElsewhere) {
				t.Errorf("got %v", err)
			}
			if got := text(t, store, intactRecord); got != "a text" || !bytes.Equal(readFile(t, paths.Database), before) {
				t.Errorf("read %q, or the database was changed", got)
			}
			checkFolder(t, paths)
		})
	}
}

// If the file of the interrupted save stayed, SQLite would use it on the repaired database.
func TestInterruptedSaveOfABrokenDatabaseDoesNotReachTheRepairedOne(t *testing.T) {
	paths := brokenJournal(t)
	store := openJournal(t, paths, sampleKey)
	want := everything(t, store)
	_, rollbackJournal := interruptedSave(t)
	if err := os.WriteFile(paths.Database+"-journal", rollbackJournal, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Repair(t.Context(), func(*Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	closeStore(t, store)
	store = openJournal(t, paths, sampleKey)
	if got := everything(t, store); store.Damage() != nil || !maps.Equal(got, want) {
		t.Errorf("got %v, want %v, damage %q", got, want, damageOf(store))
	}
	checkFolder(t, paths)
}

func TestOnlyTheUserCanReachARepairedDatabase(t *testing.T) {
	shared := t.TempDir()
	disktest.ShareWithEveryone(t, shared)
	paths := pathsIn(shared)
	if err := createSample(paths); err != nil {
		t.Fatal(err)
	}
	changeDatabase(t, paths, losing("records", 1))
	store := openJournal(t, paths, sampleKey)
	if err := store.Repair(t.Context(), func(*Tx) error {
		disktest.CheckOnlyForUser(t, paths.Database+temporarySuffix)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	disktest.CheckOnlyForUser(t, paths.Database)
}

func TestRepairOfABrokenDatabaseWithoutPermission(t *testing.T) {
	for forbidAt := range 50 {
		paths := brokenJournal(t)
		store := openJournal(t, paths, sampleKey)
		before, damage, folder := everything(t, store), damageOf(store), filepath.Dir(paths.Database)
		doAtSteps(t, func(step int) {
			if step == forbidAt {
				disktest.SetRights(t, folder, disktest.ReadingOnly)
			}
		})
		err := store.Repair(t.Context(), func(tx *Tx) error { return tx.Put(NewID(), "", quoted("added")) })
		atStep = func() {}
		disktest.SetRights(t, folder, disktest.AllRights)
		if err == nil {
			if forbidAt == 0 {
				t.Error("repaired without permission")
			}
			save(t, store, NewID(), "still works")
			return
		}
		if !errors.Is(err, ErrNoPermission) {
			t.Errorf("forbidden after step %d: %v", forbidAt, err)
		}
		for range 2 {
			if got := damageOf(store); !slices.Equal(got, damage) || !maps.Equal(everything(t, store), before) {
				t.Errorf("forbidden after step %d: damage %q, want %q", forbidAt, got, damage)
			}
			closeStore(t, store)
			store = openJournal(t, paths, sampleKey)
		}
		checkFolder(t, paths)
	}
	t.Error("the repair never finished")
}

func TestBrokenJournalWithoutAKeySlot(t *testing.T) {
	paths := newJournal(t)
	changeDatabase(t, paths, losing("keys_a", wholePage)+losing("keys_b", wholePage))
	_, inspectErr := Inspect(paths)
	_, openErr := Open(t.Context(), paths, sampleKey, newestVersion)
	if !errors.Is(inspectErr, ErrKeySlotsDamaged) || !errors.Is(openErr, ErrKeySlotsDamaged) {
		t.Errorf("Inspect: %v, Open: %v", inspectErr, openErr)
	}

	paths = newJournal(t)
	want := must(Inspect(paths))
	changeDatabase(t, paths, losing("keys_a", wholePage)+losing("records", wholePage))
	if got, err := Inspect(paths); err != nil || got != want {
		t.Errorf("got %v, want %v, %v", got, want, err)
	}
	if _, err := Open(t.Context(), paths, NewRecoveryKey(), newestVersion); !errors.Is(err, ErrWrongSecret) {
		t.Errorf("with a wrong recovery key: %v", err)
	}
}
