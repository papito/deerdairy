// Package securestore keeps the records of a journal encrypted on disk.
package securestore

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"iter"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrJournalExists = errors.New("there is already a journal")
	ErrDamaged       = errors.New("the journal is damaged")
	ErrClosed        = errors.New("the journal is closed")

	// ErrChangedElsewhere means that the journal has to be opened again before anything can be saved.
	ErrChangedElsewhere = errors.New("another program changed the journal")
)

// Paths says where a journal is. The two are separate because all backups in a folder share one
// attachments folder.
type Paths struct {
	Database, Attachments string
}

// Store is an open journal. Its methods can be called from several goroutines, but not from a
// function given to Update.
type Store struct {
	mu     sync.Mutex
	closed bool
	path   string
	db     *sql.DB

	header     header
	body       keySlotBody
	recordKey  key
	summaryKey key

	summary *summary
	// unsure is a summary that may have been saved, because SQLite failed while finishing the save.
	unsure *summary
}

// Create makes a new journal and opens it. It never replaces anything. If an earlier try was
// stopped, it can be called again. The recovery key can be nil.
func Create(ctx context.Context, paths Paths, passphrase Passphrase, recoveryKey *RecoveryKey, version ContentVersion, now time.Time) (*Store, error) {
	var public publicKey
	if recoveryKey != nil {
		public = recoveryKey.publicKey()
	}
	master, settings := newKey(), newArgon2Settings()
	passphraseKey, err := passphrase.key(settings)
	if err != nil {
		return nil, err
	}
	slot, err := newKeySlot(NewID(), master, settings, passphraseKey, public, version)
	if err != nil {
		return nil, err
	}
	if err := create(ctx, paths, slot, master.derive(forSummary), now); err != nil {
		return nil, err
	}
	slog.Info("created a journal")
	return load(ctx, paths, func(keySlot) (key, error) { return master, nil })
}

func create(ctx context.Context, paths Paths, slot keySlot, summaryKey key, now time.Time) (err error) {
	defer func() { err = explain(paths.Database, err) }()
	for _, folder := range []string{filepath.Dir(paths.Database), paths.Attachments} {
		if err := privateFolder(folder); err != nil {
			return err
		}
		atStep()
	}
	// SQLite would create a file that others can read, so an empty private one is created first.
	file, err := os.OpenFile(paths.Database, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err == nil {
		err = file.Close()
	}
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	atStep()

	db, err := openDatabase(paths.Database)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if empty, err := isEmpty(paths.Database); err != nil {
		return err
	} else if !empty {
		return ErrJournalExists
	}
	if _, err := tx.ExecContext(ctx, strings.Join(schema, ";\n")); err != nil {
		return err
	}
	atStep()
	if err := slot.write(ctx, tx); err != nil {
		return err
	}
	atStep()
	first := &summary{top: top{Version: 1, LastChange: now, KeySlots: slot.checksum()}}
	for number := range first.groups {
		first.groups[number].Version = first.Version
	}
	if err := first.write(ctx, tx, summaryKey); err != nil {
		return err
	}
	err = tx.Commit()
	atStep()
	return err
}

// Open unlocks a journal with its passphrase or recovery key, and checks every record.
func Open(ctx context.Context, paths Paths, secret Secret) (*Store, error) {
	return load(ctx, paths, secret.unlocker())
}

// Header is what a journal says about itself without its passphrase or recovery key.
type Header struct {
	JournalID ID
}

// Inspect reads what can be known about a journal before it is unlocked.
func Inspect(paths Paths) (_ Header, err error) {
	defer func() { err = explain(paths.Database, err) }()
	db, err := openDatabase(paths.Database)
	if err != nil {
		return Header{}, err
	}
	defer func() { _ = db.Close() }()
	slots, err := readKeySlots(context.Background(), db, paths.Database)
	if err != nil {
		return Header{}, err
	}
	return Header{slots.first().parsed.Journal}, nil
}

func load(ctx context.Context, paths Paths, unlock func(keySlot) (key, error)) (_ *Store, err error) {
	start := time.Now()
	defer func() { err = explain(paths.Database, err) }()
	db, err := openDatabase(paths.Database)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = db.Close()
		}
	}()

	s := &Store{path: paths.Database, db: db}
	slots, err := readKeySlots(ctx, db, paths.Database)
	if err != nil {
		return nil, err
	}
	if err := s.unlock(ctx, slots, unlock); err != nil {
		return nil, err
	}
	if !slots.same() {
		return nil, ErrDamaged
	}
	count, err := s.check(ctx)
	if err != nil {
		return nil, err
	}
	slog.Info("opened the journal", "records", count, "took", time.Since(start))
	return s, nil
}

func (s *Store) unlock(ctx context.Context, slots keySlots, unlock func(keySlot) (key, error)) error {
	for _, slot := range slots {
		if slot == nil {
			continue
		}
		master, err := unlock(*slot)
		if err == nil {
			err = s.use(ctx, *slot, master)
		}
		if !errors.Is(err, ErrWrongSecret) {
			return err
		}
	}
	return ErrWrongSecret
}

// use returns ErrDamaged if the protected summary does not belong to the key slot. The key slot could be
// from an older copy of the journal and open with an old passphrase.
func (s *Store) use(ctx context.Context, slot keySlot, master key) (err error) {
	s.header = slot.parsed
	s.recordKey, s.summaryKey = master.derive(forRecords), master.derive(forSummary)
	if s.body, err = slot.open(s.summaryKey); err != nil {
		return ErrDamaged
	}
	if s.summary, err = readTop(ctx, s.db, s.summaryKey); err != nil {
		return err
	}
	if !bytes.Equal(s.summary.KeySlots, slot.checksum()) {
		return ErrDamaged
	}
	return nil
}

// check reads the whole journal and compares it with the protected summary.
func (s *Store) check(ctx context.Context) (records int, err error) {
	var result string
	if err := s.db.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&result); err != nil {
		return 0, err
	}
	if result != "ok" {
		return 0, ErrUnreadable
	}

	for number := range s.summary.groups {
		if err := s.summary.readGroup(ctx, s.db, s.summaryKey, byte(number)); err != nil {
			return 0, err
		}
		group, err := s.reader().group(ctx, byte(number))
		if err != nil {
			return 0, err
		}
		records += len(group)
	}

	// The checks above do not notice extra rows.
	var rows, groups, tops int
	err = s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM records), (SELECT count(*) FROM groups), (SELECT count(*) FROM top)`).
		Scan(&rows, &groups, &tops)
	if err != nil {
		return 0, err
	}
	if rows != records || groups != len(s.summary.groups) || tops != 1 {
		return 0, ErrDamaged
	}
	return records, nil
}

func (s *Store) reader() reader {
	return reader{s.db, s.recordKey, s.summary}
}

// settle must be called before the summary is used. The one in memory can differ from the one in the
// database because another program saved something, or because a save failed at the very end.
func (s *Store) settle(db querier) error {
	if s.closed {
		return ErrClosed
	}
	sealed, err := sealedTop(context.Background(), db)
	if err != nil && !errors.Is(err, ErrDamaged) {
		return explain(s.path, err)
	}
	if s.unsure != nil && bytes.Equal(sealed, s.unsure.sealed) {
		s.summary = s.unsure
	}
	s.unsure = nil
	if !bytes.Equal(sealed, s.summary.sealed) {
		return ErrChangedElsewhere
	}
	return nil
}

// Record returns ErrNotFound if there is no such record.
func (s *Store) Record(id ID) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settle(s.db); err != nil {
		return Record{}, err
	}
	record, err := s.reader().record(context.Background(), id)
	return record, explain(s.path, err)
}

// Records goes through all records. The journal can be used and changed meanwhile, and such
// changes may or may not be seen. After an error there are no more records.
func (s *Store) Records() iter.Seq2[Record, error] {
	return allGroups(s.group)
}

func (s *Store) group(number byte) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settle(s.db); err != nil {
		return nil, err
	}
	records, err := s.reader().group(context.Background(), number)
	return records, explain(s.path, err)
}

func (s *Store) JournalID() ID { return s.header.Journal }

func (s *Store) ContentVersion() ContentVersion { return s.body.ContentVersion }

// LastChange is when the writer last changed something.
func (s *Store) LastChange() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.summary.LastChange
}

// Close waits for running calls, closes the journal and forgets its keys.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.recordKey, s.summaryKey, s.summary, s.unsure = key{}, key{}, &summary{}, nil
	return explain(s.path, s.db.Close())
}
