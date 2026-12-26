package securestore

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"time"
)

// Update keeps either every change the function makes or none. None are kept if it returns an error or
// panics, or if the context ends before the commit. The function must use only the Tx, because the Store is locked until
// it returns. changedAt becomes the time of the writer's last change, unless it is zero.
//
// Update returns ErrDamaged while the journal is damaged. ErrUnsure is the only error after which the changes may have been
// saved.
func (s *Store) Update(ctx context.Context, changedAt time.Time, change func(*Tx) error) error {
	return s.save(ctx, changedAt, false, change)
}

// Repair is Update for a damaged journal. A damaged record or file is repaired by putting or deleting it, and
// otherwise stays as it is. Any other damage is always repaired. The function can also change intact records, for
// example if they refer to a deleted one. A repair does not count as a change by the writer.
//
// If the damage includes PartDatabase, the disk needs space for a second database during the repair.
func (s *Store) Repair(ctx context.Context, change func(*Tx) error) error {
	return s.save(ctx, time.Time{}, true, change)
}

func (s *Store) save(ctx context.Context, changedAt time.Time, repair bool, change func(*Tx) error) error {
	start := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkWritable(); err != nil {
		return err
	}

	target := s.db
	if repair && s.broken != nil {
		defer removeNewFile(s.path)
		var err error
		if target, err = s.copyToNewFile(ctx); err != nil {
			return s.explain(err)
		}
		defer func() { _ = target.Close() }()
	}
	db, err := begin(ctx, target, false)
	if err != nil {
		return s.explain(err)
	}
	defer func() { _ = db.Rollback() }()
	if err := s.settle(db); err != nil {
		return err
	}
	before := s.summary.damageCount()
	if before > 0 && !repair {
		return ErrDamaged
	}
	tx := &Tx{ctx: ctx, store: s, db: db, opened: s.opened}
	tx.summary = s.summary.next()
	if err := change(tx); err != nil {
		return err
	}
	if tx.err != nil {
		return tx.err
	}
	if len(tx.summary.damage) > 0 {
		if err := tx.repairAllButRecords(); err != nil {
			return s.explain(err)
		}
	}
	if !tx.changed {
		return nil
	}

	if !changedAt.IsZero() {
		tx.summary.LastChange = changedAt
	}
	if err := tx.summary.write(ctx, db, tx.summaryKey); err != nil {
		return s.explain(err)
	}
	err = commit(db)
	if err == nil && target != s.db {
		err = s.replaceDatabase(ctx, target)
	}
	if err == nil {
		s.keep(tx.opened)
	} else {
		s.unsure = &tx.opened
		if s.settle(s.db) != nil || errors.Is(err, ErrUnsure) {
			return fmt.Errorf("%w: %w", ErrUnsure, s.explain(err))
		} else if s.summary != tx.summary {
			return s.explain(err)
		}
	}
	atStep()
	s.removeLeftFiles(tx.summary.files)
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
	err := tx.slot.write(tx.ctx, tx.db)
	atStep()
	return err
}

// Tx reads and changes records and files in one save. Reading sees the changes made so far.
type Tx struct {
	ctx     context.Context
	store   *Store
	db      *sql.Tx
	opened  // as it is after the changes made so far
	changed bool
	// err is the first failure. After it, SQLite may have undone all changes, and would save later ones
	// immediately. So nothing more is allowed.
	err error
}

func (tx *Tx) reader() reader {
	return reader{tx.db, tx.recordKey, tx.summary}
}

// Version is the number of this save. Every record that is written in this save gets the same number: see [Record.Version].
func (tx *Tx) Version() int64 { return tx.summary.Version }

func (tx *Tx) fail(err error) error {
	if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrDamaged) {
		tx.err = tx.store.explain(err)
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
	return groupReader(func(number byte, class recordType) ([]recordFields, error) {
		if tx.err != nil {
			return nil, tx.err
		}
		records, err := tx.reader().group(tx.ctx, number, class)
		return records, tx.fail(err)
	}).records()
}

// Put adds or replaces a record. The content must be JSON. It keeps its meaning, but spaces and
// escapes in it can change. If the record is damaged later, the description says what it was.
func (tx *Tx) Put(id ID, description string, content []byte) error {
	return tx.put(id, typeRecord, description, content)
}

func (tx *Tx) put(id ID, kind recordType, description string, content []byte) error {
	if err := tx.leaveFile(id); err != nil {
		return err
	}
	version := tx.summary.Version
	sealed, err := tx.recordKey.sealJSON(recordPlace(id), storedRecord{version, kind, description, content})
	if err != nil {
		return tx.fail(err)
	}
	if _, err := tx.db.ExecContext(tx.ctx, `REPLACE INTO records (id, data) VALUES (?, ?)`, id[:], sealed); err != nil {
		return tx.fail(err)
	}
	atStep()
	tx.changed = true
	tx.summary.put(item{id, version, kind, description})
	return nil
}

// PutFile adds a new file under the identifier it was written for, or replaces what is there. A replaced file
// is removed from the disk after the save. If the new file is damaged later, the description says what it was.
func (tx *Tx) PutFile(file *NewFile, description string) error {
	return tx.putFile(file, typeFile, description)
}

// PutReplaceableFile is PutFile for a file that the caller can make again. Damage to it does not stop Update.
func (tx *Tx) PutReplaceableFile(file *NewFile, description string) error {
	return tx.putFile(file, typeReplaceableFile, description)
}

func (tx *Tx) putFile(file *NewFile, kind recordType, description string) error {
	fields := file.value()
	if tx.err == nil && !tx.store.waiting[fields.stored.File] {
		return tx.fail(errNotWaiting)
	}
	content, err := json.Marshal(fields.stored)
	if err != nil {
		return tx.fail(errNotJSON)
	}
	if err := tx.put(fields.id, kind, description, content); err != nil {
		return err
	}
	tx.summary.files[fields.stored.File] = true
	return nil
}

// leaveFile notes that the file with this identifier, if there is one, will not be used anymore. If the record is
// damaged, the file's name on disk is unknown, so the file stays until RemoveUnusedFiles removes it.
func (tx *Tx) leaveFile(id ID) error {
	if tx.err != nil {
		return tx.err
	}
	file, err := tx.reader().file(tx.ctx, id)
	if err == nil {
		tx.summary.files[file.value().stored.File] = false
	}
	_ = tx.fail(err)
	return tx.err
}

// Delete deletes a record, or a file and its record. It returns ErrNotFound if there is neither.
func (tx *Tx) Delete(id ID) error {
	if tx.err != nil {
		return tx.err
	}
	_, listed := tx.summary.find(id)
	if _, damaged := tx.summary.damaged[id]; !listed && !damaged {
		return ErrNotFound
	}
	if err := tx.leaveFile(id); err != nil {
		return err
	}
	if _, err := tx.db.ExecContext(tx.ctx, `DELETE FROM records WHERE id = ?`, id[:]); err != nil {
		return tx.fail(err)
	}
	atStep()
	tx.changed = true
	tx.summary.remove(id)
	return nil
}
