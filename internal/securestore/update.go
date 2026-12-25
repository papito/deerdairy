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
func (s *Store) Update(ctx context.Context, changedAt time.Time, change func(*Tx) error) error {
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
	tx := &Tx{ctx: ctx, store: s, db: db, summary: s.summary.next()}
	if err := change(tx); err != nil {
		return err
	}
	if tx.err != nil {
		return tx.err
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
	return nil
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
	if err != nil && !errors.Is(err, ErrNotFound) {
		tx.err = explain(tx.store.path, err)
		return tx.err
	}
	return err
}

// Record returns ErrNotFound if there is no such record.
func (tx *Tx) Record(id ID) (Record, error) {
	if tx.err != nil {
		return Record{}, tx.err
	}
	record, err := tx.reader().record(tx.ctx, id)
	return record, tx.fail(err)
}

// Records goes through all records. Records can be changed meanwhile, and such changes may or may
// not be seen.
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
	if _, found := tx.summary.find(id); !found {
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
