package securestore

import (
	"context"
	"database/sql"
	"errors"
	"iter"
	"log/slog"
	"time"
)

// Update keeps either every change the function makes or none. None are kept if it returns an error or
// panics, or if the context ends before the commit. The function must use only the Tx, because the Store is locked until
// it returns. changedAt becomes the time of the writer's last change, unless it is zero.
//
// Update returns ErrDamaged while the journal is damaged.
func (s *Store) Update(ctx context.Context, changedAt time.Time, change func(*Tx) error) error {
	return s.save(ctx, changedAt, false, change)
}

// Repair is Update for a damaged journal. A damaged record is repaired by putting or deleting it, and otherwise
// stays as it is. Any other damage is always repaired. The function can also change intact records, for
// example if they refer to a deleted one. A repair does not count as a change by the writer.
func (s *Store) Repair(ctx context.Context, change func(*Tx) error) error {
	return s.save(ctx, time.Time{}, true, change)
}

func (s *Store) save(ctx context.Context, changedAt time.Time, repair bool, change func(*Tx) error) error {
	start := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}

	// The context can stop each statement, but not the commit. Otherwise it would be harder to know whether
	// the changes were saved.
	db, err := s.db.BeginTx(context.WithoutCancel(ctx), nil)
	if err != nil {
		return explain(s.path, err)
	}
	defer func() { _ = db.Rollback() }()
	if err := s.settle(db); err != nil {
		return err
	}
	before := s.summary.damageCount()
	if before > 0 && !repair {
		return ErrDamaged
	}
	tx := &Tx{ctx: ctx, store: s, db: db, summary: s.summary.next()}
	if err := change(tx); err != nil {
		return err
	}
	if tx.err != nil {
		return tx.err
	}
	if len(tx.summary.damage) > 0 {
		if err := tx.repairAllButRecords(); err != nil {
			return explain(s.path, err)
		}
	}
	if !tx.changed {
		return nil
	}

	if !changedAt.IsZero() {
		tx.summary.LastChange = changedAt
	}
	if err := tx.summary.write(ctx, db, s.summaryKey); err != nil {
		return explain(s.path, err)
	}
	if err := db.Commit(); err == nil {
		s.summary = tx.summary
	} else {
		s.unsure = tx.summary
		if s.settle(s.db) != nil || s.summary != tx.summary {
			return explain(s.path, err)
		}
	}
	atStep()
	slog.Debug("saved", "took", time.Since(start))
	if before > 0 {
		slog.Info("repaired the journal", "damage before", before, "damage left", s.summary.damageCount())
	}
	return nil
}

func (tx *Tx) repairAllButRecords() error {
	tx.changed = true
	tx.summary.damage = nil
	for number, group := range tx.summary.groups {
		if group.Version == 0 {
			tx.summary.change(byte(number))
		}
	}
	if _, err := tx.db.ExecContext(tx.ctx, `DELETE FROM records WHERE length(id) != 16; DELETE FROM groups WHERE number NOT BETWEEN 0 AND 255`); err != nil {
		return err
	}
	atStep()
	err := tx.store.slot.write(tx.ctx, tx.db)
	atStep()
	return err
}

// Tx reads and changes records in one save. Reading sees the changes made so far.
type Tx struct {
	ctx     context.Context
	store   *Store
	db      *sql.Tx
	summary *summary
	changed bool
	// err is the first failure. After it, SQLite may have undone all changes, and would save later ones
	// immediately. So nothing more is allowed.
	err error
}

func (tx *Tx) reader() reader {
	return reader{tx.db, tx.store.recordKey, tx.summary}
}

func (tx *Tx) fail(err error) error {
	if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrDamaged) {
		tx.err = explain(tx.store.path, err)
		return tx.err
	}
	return err
}

// Record returns ErrNotFound if there is no such record, and ErrDamaged if it is damaged.
func (tx *Tx) Record(id ID) (Record, error) {
	if tx.err != nil {
		return Record{}, tx.err
	}
	record, err := tx.reader().record(tx.ctx, id)
	return record, tx.fail(err)
}

// Records goes through all records that are not listed as damaged. Records can be changed meanwhile, and such
// changes may or may not be seen.
func (tx *Tx) Records() iter.Seq2[Record, error] {
	return allGroups(func(number byte) ([]Record, error) {
		if tx.err != nil {
			return nil, tx.err
		}
		records, err := tx.reader().group(tx.ctx, number)
		return records, tx.fail(err)
	})
}

// Put adds or replaces a record. The content must be JSON. It keeps its meaning, but spaces and
// escapes in it can change. If the record is damaged later, the description says what it was.
func (tx *Tx) Put(id ID, description string, content []byte) error {
	if tx.err != nil {
		return tx.err
	}
	version := tx.summary.Version
	sealed, err := tx.store.recordKey.sealJSON(recordPlace(id), storedRecord{version, typeRecord, description, content})
	if err != nil {
		return tx.fail(err)
	}
	if _, err := tx.db.ExecContext(tx.ctx, `REPLACE INTO records (id, data) VALUES (?, ?)`, id[:], sealed); err != nil {
		return tx.fail(err)
	}
	atStep()
	tx.changed = true
	tx.summary.put(item{id, version, typeRecord, description})
	return nil
}

// Delete returns ErrNotFound if there is no such record.
func (tx *Tx) Delete(id ID) error {
	if tx.err != nil {
		return tx.err
	}
	_, listed := tx.summary.find(id)
	if _, damaged := tx.summary.damaged[id]; !listed && !damaged {
		return ErrNotFound
	}
	if _, err := tx.db.ExecContext(tx.ctx, `DELETE FROM records WHERE id = ?`, id[:]); err != nil {
		return tx.fail(err)
	}
	atStep()
	tx.changed = true
	tx.summary.remove(id)
	return nil
}
