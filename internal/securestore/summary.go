package securestore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"iter"
	"maps"
	"math/rand/v2"
	"slices"
	"time"
)

// summary is the protected summary. It lists every record with its version, which shows if a record was
// removed or replaced with an older one.
type summary struct {
	top
	groups  [256]group
	sealed  [][]byte // the rows of top as they are in the database
	highest int64    // the highest version of any piece when the journal was opened

	// If anything is damaged, the fields above are what a repair saves. Version 0 marks a group that
	// was rebuilt, so a repair must write it.
	damage       []Damage // everything but records and files
	damaged      map[ID]Damage
	damagedFiles map[ID]Damage // files that are damaged although their records are not

	// files has the names on disk of the files that this save started (true) or stopped (false) using.
	files map[ID]bool
}

type top struct {
	Version       int64      `json:"version"` // of the last save
	GroupVersions [256]int64 `json:"groups"`
	LastChange    time.Time  `json:"lastChange,omitzero"` // zero if it is unknown
	KeySlots      hexBytes   `json:"keySlots"`            // their checksum
}

// A group lists the records whose identifier has its number as the first byte.
type group struct {
	Version int64  `json:"version"`
	Items   []item `json:"items"` // sorted by identifier
}

type item struct {
	ID          ID         `json:"id"`
	Version     int64      `json:"version"`
	Type        recordType `json:"type"` // empty if it is unknown because of damage
	Description string     `json:"description"`
}

func (g group) search(id ID) (index int, found bool) {
	return slices.BinarySearchFunc(g.Items, id, func(i item, id ID) int { return i.ID.compare(id) })
}

func (s *summary) find(id ID) (item, bool) {
	group := s.groups[id[0]]
	i, found := group.search(id)
	if !found {
		return item{}, false
	}
	return group.Items[i], true
}

// count returns how many records of a class can be read.
func (s *summary) count(class recordType) (count int) {
	for _, group := range s.groups {
		for _, i := range group.Items {
			if _, damaged := s.damaged[i.ID]; !damaged && i.Type.class() == class {
				count++
			}
		}
	}
	return count
}

// nextFile returns the first file after the given identifier. It skips files whose record is damaged.
func (s *summary) nextFile(after ID) (item, bool) {
	for number := int(after[0]); number < len(s.groups); number++ {
		for _, i := range s.groups[number].Items {
			if _, damaged := s.damaged[i.ID]; !damaged && i.Type.class() == typeFile && i.ID.compare(after) > 0 {
				return i, true
			}
		}
	}
	return item{}, false
}

func (s *summary) listDamage(replaceable bool) []Damage {
	var found []Damage
	for _, list := range []map[ID]Damage{s.damaged, s.damagedFiles} {
		for _, damage := range list {
			if replaceable == (damage.Part == PartReplaceableFile) {
				found = append(found, damage)
			}
		}
	}
	slices.SortFunc(found, func(a, b Damage) int { return a.ID.compare(b.ID) })
	if replaceable {
		return found
	}
	return slices.Concat(s.damage, found)
}

// damageCount leaves out replaceable files, because Update works in spite of them.
func (s *summary) damageCount() int { return len(s.listDamage(false)) }

// longestStep limits the random step from one version to the next. If all steps were 1, saves in two copies of a journal
// would have the same versions, and a piece of one copy could replace a piece of the other unnoticed.
const longestStep = 1 << 24

// next returns a summary for the next save. It shares the items with this one, so put and remove copy them.
func (s *summary) next() *summary {
	next := *s
	next.Version += 1 + rand.Int64N(longestStep)
	next.damaged, next.damagedFiles = maps.Clone(s.damaged), maps.Clone(s.damagedFiles)
	next.files = make(map[ID]bool)
	return &next
}

func (s *summary) put(i item) {
	s.forgetDamage(i.ID)
	index, found := s.groups[i.ID[0]].search(i.ID)
	items := s.change(i.ID[0])
	if found {
		(*items)[index] = i
	} else {
		*items = slices.Insert(*items, index, i)
	}
}

func (s *summary) remove(id ID) {
	s.forgetDamage(id)
	if index, found := s.groups[id[0]].search(id); found {
		items := s.change(id[0])
		*items = slices.Delete(*items, index, index+1)
	}
}

func (s *summary) forgetDamage(id ID) {
	delete(s.damaged, id)
	delete(s.damagedFiles, id)
}

func (s *summary) change(number byte) *[]item {
	group := &s.groups[number]
	if group.Version != s.Version {
		group.Version, group.Items = s.Version, slices.Clone(group.Items)
	}
	return &group.Items
}

// write saves the groups that changed in this save, and top.
func (s *summary) write(ctx context.Context, tx *sql.Tx, k key) error {
	for number, group := range s.groups {
		s.GroupVersions[number] = group.Version
		if group.Version != s.Version {
			continue
		}
		sealed, err := k.sealJSON(groupPlace(byte(number)), group)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `REPLACE INTO groups (number, data) VALUES (?, ?)`, number, sealed); err != nil {
			return err
		}
	}
	atStep()
	sealed, err := k.sealJSON(topPlace(), s.top)
	if err != nil {
		return err
	}
	s.sealed = [][]byte{sealed}
	_, err = tx.ExecContext(ctx, `DELETE FROM top; INSERT INTO top (data) VALUES (?)`, sealed)
	atStep()
	return err
}

// sealedTop returns all rows of top. An intact journal has one.
func sealedTop(ctx context.Context, db querier) (found [][]byte, err error) {
	rows, err := db.QueryContext(ctx, `SELECT data FROM top`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		found = append(found, data)
	}
	return found, rows.Err()
}

// sealedGroups returns the groups by number, and how many rows have a number that no group has.
func sealedGroups(ctx context.Context, db querier) (found map[int][]byte, strays int, err error) {
	rows, err := db.QueryContext(ctx, `SELECT number, data FROM groups`)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	found = make(map[int][]byte)
	for rows.Next() {
		var number int
		var data []byte
		if err := rows.Scan(&number, &data); err != nil {
			return nil, 0, err
		}
		if number < 0 || number > 255 {
			strays++
		} else {
			found[number] = data
		}
	}
	return found, strays, rows.Err()
}

type recordType string

const (
	typeRecord          recordType = "record"
	typeFile            recordType = "file"
	typeReplaceableFile recordType = "replaceable file"
	typeOlderKeys       recordType = "older keys" // at most one record has this type
)

// class is the same for both types of files.
func (t recordType) class() recordType {
	if t == typeReplaceableFile {
		return typeFile
	}
	return t
}

func (t recordType) part() Part {
	switch t {
	case typeFile:
		return PartFile
	case typeReplaceableFile:
		return PartReplaceableFile
	case typeOlderKeys:
		return PartOlderKeys
	}
	return PartRecord
}

type storedRecord struct {
	Version     int64          `json:"version"`
	Type        recordType     `json:"type"`
	Description string         `json:"description"`
	Content     jsontext.Value `json:"content"`
}

// Record is one decrypted record. It prints as "[hidden]".
type Record struct{ hidden[recordFields] }

type recordFields struct {
	id ID
	storedRecord
}

func (r Record) ID() ID { return r.value().id }

// Version is the number of the save that wrote the record. No two saves have the same number. JavaScript can hold it
// exactly.
func (r Record) Version() int64 { return r.value().Version }

func (r Record) Description() string { return r.value().Description }

// Content is JSON.
func (r Record) Content() []byte { return r.value().Content }

// A reader returns only records that match the summary and are not listed as damaged.
type reader struct {
	db      querier
	key     key
	summary *summary
}

func (r reader) record(ctx context.Context, id ID) (Record, error) {
	found, err := r.find(ctx, id, typeRecord)
	return Record{hide(found)}, err
}

func (r reader) file(ctx context.Context, id ID) (File, error) {
	found, err := r.find(ctx, id, typeFile)
	if err != nil {
		return File{}, err
	}
	return found.file()
}

func (r reader) find(ctx context.Context, id ID, class recordType) (recordFields, error) {
	if _, damaged := r.summary.damaged[id]; damaged {
		return recordFields{}, ErrDamaged
	}
	item, found := r.summary.find(id)
	if !found || item.Type.class() != class {
		return recordFields{}, ErrNotFound
	}
	sealed, err := readData(ctx, r.db, `SELECT data FROM records WHERE id = ?`, id[:])
	if err != nil {
		return recordFields{}, err
	}
	return r.open(item, sealed)
}

// group returns the records of one class.
func (r reader) group(ctx context.Context, number byte, class recordType) ([]recordFields, error) {
	items := slices.DeleteFunc(slices.Clone(r.summary.groups[number].Items), func(i item) bool {
		_, damaged := r.summary.damaged[i.ID]
		return damaged || i.Type.class() != class
	})
	if len(items) == 0 {
		return nil, nil
	}
	rows, err := r.rows(ctx, number)
	if err != nil {
		return nil, err
	}
	var records []recordFields
	for _, item := range items {
		record, err := r.open(item, rows[item.ID])
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

// rows returns the encrypted records of a group by identifier.
func (r reader) rows(ctx context.Context, number byte) (map[ID][]byte, error) {
	first, last := ID{number}, ID(bytes.Repeat([]byte{0xff}, len(ID{})))
	last[0] = number
	rows, err := r.db.QueryContext(ctx, `SELECT id, data FROM records WHERE id BETWEEN ? AND ? AND length(id) = 16`, first[:], last[:])
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	found := make(map[ID][]byte)
	for rows.Next() {
		var id, data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		found[ID(id)] = data
	}
	return found, rows.Err()
}

func (r reader) open(i item, sealed []byte) (recordFields, error) {
	var stored storedRecord
	if r.key.openJSON(recordPlace(i.ID), sealed, &stored) != nil || stored.Version != i.Version {
		return recordFields{}, ErrDamaged
	}
	return recordFields{i.ID, stored}, nil
}

// A groupReader calls reader.group with the locking and error handling that the Store or Tx needs.
type groupReader func(number byte, class recordType) ([]recordFields, error)

func (read groupReader) records() iter.Seq2[Record, error] {
	return allGroups(read, typeRecord, func(found recordFields) (Record, error) { return Record{hide(found)}, nil })
}

func (read groupReader) files() iter.Seq2[File, error] {
	return allGroups(read, typeFile, recordFields.file)
}

// allGroups reads one group at a time, so that not all records are in memory at once, and the database is
// free between groups.
func allGroups[T any](read groupReader, class recordType, convert func(recordFields) (T, error)) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for number := range 256 {
			records, err := read(byte(number), class)
			if err != nil {
				yield(*new(T), err)
				return
			}
			for _, record := range records {
				converted, err := convert(record)
				if !yield(converted, err) || err != nil {
					return
				}
			}
		}
	}
}
