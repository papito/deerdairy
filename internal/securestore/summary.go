package securestore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"iter"
	"slices"
	"time"
)

// summary is the protected summary. It lists every record with its version, which shows if a record was
// removed or replaced with an older one.
type summary struct {
	top
	groups [256]group
	sealed []byte // top as it is in the database
}

type top struct {
	Version       int64      `json:"version"` // of the last save
	GroupVersions [256]int64 `json:"groups"`
	LastChange    time.Time  `json:"lastChange"`
	KeySlots      hexBytes   `json:"keySlots"` // their checksum
}

// A group lists the records whose identifier has its number as the first byte.
type group struct {
	Version int64  `json:"version"`
	Items   []item `json:"items"` // sorted by identifier
}

type item struct {
	ID          ID     `json:"id"`
	Version     int64  `json:"version"`
	Type        string `json:"type"`
	Description string `json:"description"`
}

func (g group) search(id ID) (index int, found bool) {
	return slices.BinarySearchFunc(g.Items, id, func(i item, id ID) int { return bytes.Compare(i.ID[:], id[:]) })
}

func (s *summary) find(id ID) (item, bool) {
	group := s.groups[id[0]]
	i, found := group.search(id)
	if !found {
		return item{}, false
	}
	return group.Items[i], true
}

// next returns a summary for the next save. It shares the items with this one, so put and remove copy them.
func (s *summary) next() *summary {
	next := *s
	next.Version++
	return &next
}

func (s *summary) put(i item) {
	index, found := s.groups[i.ID[0]].search(i.ID)
	items := s.change(i.ID[0])
	if found {
		(*items)[index] = i
	} else {
		*items = slices.Insert(*items, index, i)
	}
}

func (s *summary) remove(id ID) {
	index, _ := s.groups[id[0]].search(id)
	items := s.change(id[0])
	*items = slices.Delete(*items, index, index+1)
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
		s.GroupVersions[number] = group.Version
	}
	atStep()
	var err error
	if s.sealed, err = k.sealJSON(topPlace(), s.top); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `REPLACE INTO top (rowid, data) VALUES (1, ?)`, s.sealed)
	atStep()
	return err
}

func readTop(ctx context.Context, db querier, k key) (*summary, error) {
	sealed, err := sealedTop(ctx, db)
	if err != nil {
		return nil, err
	}
	s := &summary{sealed: sealed}
	if k.openJSON(topPlace(), sealed, &s.top) != nil {
		return nil, ErrDamaged
	}
	return s, nil
}

func sealedTop(ctx context.Context, db querier) ([]byte, error) {
	return readData(ctx, db, `SELECT data FROM top`)
}

func (s *summary) readGroup(ctx context.Context, db querier, k key, number byte) error {
	sealed, err := readData(ctx, db, `SELECT data FROM groups WHERE number = ?`, number)
	if err != nil {
		return err
	}
	group := &s.groups[number]
	if k.openJSON(groupPlace(number), sealed, group) != nil || group.Version != s.GroupVersions[number] {
		return ErrDamaged
	}
	return nil
}

const typeRecord = "record"

type storedRecord struct {
	Version     int64          `json:"version"`
	Type        string         `json:"type"`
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

// Version is the number of the save that wrote the record. No two saves have the same number.
func (r Record) Version() int64 { return r.value().Version }

func (r Record) Description() string { return r.value().Description }

// Content is JSON.
func (r Record) Content() []byte { return r.value().Content }

// A reader returns only records that match the summary.
type reader struct {
	db      querier
	key     key
	summary *summary
}

func (r reader) record(ctx context.Context, id ID) (Record, error) {
	item, found := r.summary.find(id)
	if !found {
		return Record{}, ErrNotFound
	}
	rows, err := r.rows(ctx, id, id)
	if err != nil {
		return Record{}, err
	}
	return r.open(item, rows[id])
}

func (r reader) group(ctx context.Context, number byte) ([]Record, error) {
	first, last := ID{number}, ID(bytes.Repeat([]byte{0xff}, len(ID{})))
	last[0] = number
	rows, err := r.rows(ctx, first, last)
	if err != nil {
		return nil, err
	}
	items := r.summary.groups[number].Items
	records := make([]Record, len(items))
	for i, item := range items {
		if records[i], err = r.open(item, rows[item.ID]); err != nil {
			return nil, err
		}
	}
	return records, nil
}

// rows returns encrypted records by identifier.
func (r reader) rows(ctx context.Context, first, last ID) (map[ID][]byte, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, data FROM records WHERE id BETWEEN ? AND ?`, first[:], last[:])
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
		if len(id) != len(ID{}) {
			return nil, ErrDamaged
		}
		found[ID(id)] = data
	}
	return found, rows.Err()
}

func (r reader) open(i item, sealed []byte) (Record, error) {
	var stored storedRecord
	if r.key.openJSON(recordPlace(i.ID), sealed, &stored) != nil || stored.Version != i.Version {
		return Record{}, ErrDamaged
	}
	return Record{hide(recordFields{i.ID, stored})}, nil
}

// allGroups reads one group at a time, so that not all records are in memory at once, and the database is
// free between groups.
func allGroups(read func(number byte) ([]Record, error)) iter.Seq2[Record, error] {
	return func(yield func(Record, error) bool) {
		for number := range 256 {
			records, err := read(byte(number))
			if err != nil {
				yield(Record{}, err)
				return
			}
			for _, record := range records {
				if !yield(record, nil) {
					return
				}
			}
		}
	}
}
