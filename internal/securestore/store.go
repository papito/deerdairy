// Package securestore keeps the records of a journal encrypted on disk.
package securestore

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"iter"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/papito/deerdairy/internal/disk"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrJournalExists = errors.New("there is already a journal")
	ErrDamaged       = errors.New("the journal is damaged")
	ErrClosed        = errors.New("the journal is closed")
	ErrReadOnly      = errors.New("a copy of a journal can only be read")
	// ErrUnsure means that a save failed at the very end, so its changes may or may not be in the database.
	ErrUnsure = errors.New("it is unknown whether the changes were saved")

	// ErrChangedElsewhere means that the journal has to be opened again before anything can be saved.
	ErrChangedElsewhere = errors.New("another program changed the journal")
)

// Paths says where a journal is. The two are separate because all backups in a folder share one
// attachments folder.
type Paths struct {
	Database, Attachments string
}

// Store is an open journal. Its methods can be called from several goroutines, but not from a
// function given to Update or Repair.
type Store struct {
	mu     sync.Mutex
	closed atomic.Bool // changes only while mu is locked
	// changing is locked while the passphrase or recovery key is changed. It must be locked before mu.
	changing sync.Mutex
	path     string
	folder   string // where the files are
	readOnly bool   // for a copy
	db       *sql.DB
	broken   *brokenFile // if this is not nil, db is a copy in memory of what could be read

	opened
	// unsure is a state that may have been saved, because SQLite failed while finishing the save.
	unsure *opened
	// waiting are the files that are being written, or were written and are not used by a save yet.
	waiting map[ID]bool
	// While copying is not 0, deleted files stay on the disk, and are listed in left.
	copying int
	left    map[ID]bool

	keySlotRestored bool
}

// opened is what a passphrase or recovery key gives access to.
type opened struct {
	slot       keySlot
	body       keySlotBody
	master     key
	recordKey  key
	summaryKey key
	summary    *summary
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
	return load(ctx, paths, false, version, func(keySlot) (key, error) { return master, nil })
}

func create(ctx context.Context, paths Paths, slot keySlot, summaryKey key, now time.Time) (err error) {
	defer func() { err = explain(paths.Database, false, err) }()
	for _, folder := range []string{filepath.Dir(paths.Database), paths.Attachments} {
		if err := disk.PrivateFolder(folder); err != nil {
			return err
		}
		atStep()
	}
	if err := createEmpty(paths.Database); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	atStep()

	db, err := openDatabase(paths.Database)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	tx, err := begin(ctx, db, false)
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

// Open unlocks a journal with its passphrase or recovery key. It checks every record, and whether every file is
// there and has the right size. It also removes files that were not completely written because the app was stopped.
//
// It returns ErrUnreadable only if SQLite cannot even read which tables the database has. If any other part of the
// database is broken, it opens with what can still be read, and Damage lists PartDatabase.
//
// The content version is the newest that the caller understands. If the journal has a newer one, Open changes nothing and returns
// a NewerVersionError.
func Open(ctx context.Context, paths Paths, secret Secret, version ContentVersion) (*Store, error) {
	s, err := load(ctx, paths, false, version, secret.unlocker())
	if err == nil {
		removeTemporaryFiles(paths.Attachments)
		removeTemporaryFiles(filepath.Dir(paths.Database))
		removeNewFile(paths.Database)
	}
	return s, err
}

// OpenCopy opens a copy of a journal, such as a backup, only for reading. It checks the copy like Open does, but changes
// nothing on the disk. A file that it cannot look at is damage. Everything that would change the copy returns ErrReadOnly, even Repair.
func OpenCopy(ctx context.Context, paths Paths, secret CopySecret, version ContentVersion) (*Store, error) {
	return load(ctx, paths, true, version, secret.unlocker())
}

// Header is what a journal says about itself without its passphrase or recovery key.
type Header struct {
	JournalID ID
}

// Inspect reads what can be known about a journal before it is unlocked.
func Inspect(paths Paths) (_ Header, err error) {
	defer func() { err = explain(paths.Database, false, err) }()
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

func load(ctx context.Context, paths Paths, readOnly bool, version ContentVersion, unlock func(keySlot) (key, error)) (opened *Store, err error) {
	start, event := time.Now(), "opened the journal"
	defer func() { err = explain(paths.Database, readOnly, err) }()
	open := openDatabase
	if readOnly {
		open, event = openForReading, "opened a copy of the journal"
	}
	db, err := open(paths.Database)
	if err != nil {
		return nil, err
	}
	s := &Store{path: paths.Database, folder: paths.Attachments, readOnly: readOnly, db: db, waiting: make(map[ID]bool), left: make(map[ID]bool)}
	defer func() {
		if opened == nil { // also after a panic
			_ = s.db.Close()
		}
	}()
	onlyKeySlot, err := s.read(ctx, version, unlock)
	if err != nil {
		return nil, err
	}
	slog.Info(event, "records", s.summary.count(typeRecord), "files", s.summary.count(typeFile), "took", time.Since(start))
	if damage := slices.Concat(s.Damage(), s.ReplaceableDamage()); damage != nil {
		logDamage(damage)
	}
	if onlyKeySlot && !readOnly {
		if err := s.Repair(ctx, func(*Tx) error { return nil }); err == nil {
			s.keySlotRestored = true
		} else if ctx.Err() != nil {
			return nil, err
		} else {
			slog.Info("could not restore a key slot", "error", err)
		}
	}
	return s, nil
}

// read reports whether the only damage is one key slot, and the other one is known to be current.
func (s *Store) read(ctx context.Context, version ContentVersion, unlock func(keySlot) (key, error)) (onlyKeySlot bool, err error) {
	// One transaction shows the journal as it is at one moment, even if another program is saving.
	tx, err := begin(ctx, s.db, true)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	slots, err := readKeySlots(ctx, tx, s.path)
	if err != nil {
		return false, err
	}
	broken, err := isBroken(ctx, tx)
	if err != nil {
		return false, err
	}
	unlocked, failure := slots.unlock(unlock)
	if unlocked == nil {
		return false, failure
	}
	var db querier = tx
	if broken {
		_ = tx.Rollback() // fails if SQLite has already done it because it could not read the disk
		if err := s.rescue(ctx, unlocked); err != nil {
			return false, err
		}
		db = s.db
	}
	for _, found := range unlocked {
		if found.summary, err = check(ctx, db, s.folder, s.readOnly, found.recordKey, found.summaryKey); err != nil {
			return false, err
		}
		if found.summary != nil && (s.summary == nil || found.isNewerThan(s.opened)) {
			s.opened = found
		}
	}
	if s.summary == nil {
		return false, failure
	}
	if s.body.Number > version.Number {
		return false, &NewerVersionError{s.body.OldestApp}
	}
	if s.broken != nil {
		s.summary.report(PartDatabase, s.broken.problem())
	}

	intact := s.summary.damageCount() == 0 && s.slotIsCurrent()
	s.checkKeySlots(slots)
	return intact && s.summary.damageCount() > 0, nil
}

// isNewerThan compares what the two key slots give access to. After a change of the passphrase or recovery key, an old
// key slot can decrypt only old pieces, which have lower versions. The content version never goes down.
func (o opened) isNewerThan(other opened) bool {
	if o.summary.highest != other.summary.highest {
		return o.summary.highest > other.summary.highest
	}
	return o.slotIsCurrent() || !other.slotIsCurrent() && o.body.Number > other.body.Number
}

func (o opened) slotIsCurrent() bool {
	return bytes.Equal(o.summary.KeySlots, o.slot.checksum())
}

func (s *Store) checkKeySlots(slots keySlots) {
	if s.summary.KeySlots == nil {
		s.summary.KeySlots = s.slot.checksum()
	}
	for _, slot := range slots {
		if slot.problem != "" {
			s.summary.report(PartKeySlot, slot.problem)
		} else if bytes.Equal(slot.checksum(), s.summary.KeySlots) {
			continue
		} else if _, err := slot.open(s.summaryKey); err == nil {
			s.summary.report(PartKeySlot, Older)
		} else {
			s.summary.report(PartKeySlot, Changed)
		}
	}
	s.summary.KeySlots = s.slot.checksum()
}

func (s *Store) explain(err error) error { return explain(s.path, s.readOnly, err) }

func (s *Store) checkWritable() error {
	if s.closed.Load() {
		return ErrClosed
	}
	if s.readOnly {
		return ErrReadOnly
	}
	return nil
}

func (s *Store) reader() reader {
	return reader{s.db, s.recordKey, s.summary}
}

// settle must be called before the summary is used. The one in memory can differ from the one in the
// database because another program saved something, or because a save failed at the very end.
func (s *Store) settle(db querier) error {
	if s.closed.Load() {
		return ErrClosed
	}
	sealed, err := sealedTop(context.Background(), db)
	if err != nil {
		return s.explain(err)
	}
	if s.unsure != nil && slices.EqualFunc(sealed, s.unsure.summary.sealed, bytes.Equal) {
		s.keep(*s.unsure)
	}
	s.unsure = nil
	if !slices.EqualFunc(sealed, s.summary.sealed, bytes.Equal) {
		return ErrChangedElsewhere
	}
	return nil
}

// keep makes a state the current one, once it is known to be in the database.
func (s *Store) keep(saved opened) {
	s.opened = saved
	for name := range saved.summary.files {
		delete(s.waiting, name)
	}
}

// checkIntact returns nil if Update can save changes.
func (s *Store) checkIntact() error {
	if err := s.checkWritable(); err != nil {
		return err
	}
	if err := s.settle(s.db); err != nil {
		return err
	}
	if s.summary.damageCount() > 0 {
		return ErrDamaged
	}
	return nil
}

func (s *Store) current() opened {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.settle(s.db) // a save whose result was unknown may be in the database
	return s.opened
}

// Damage lists what was wrong with the journal when it was opened and has not been repaired since. While there
// is any, only Repair can change the journal.
func (s *Store) Damage() []Damage { return s.listDamage(false) }

// ReplaceableDamage lists the damaged and missing files that can be made again. Update still works while
// there are any. To repair one, put a new file under its identifier or delete it.
func (s *Store) ReplaceableDamage() []Damage { return s.listDamage(true) }

func (s *Store) listDamage(replaceable bool) []Damage {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.settle(s.db) // a repair whose result was unknown may be in the database
	return s.summary.listDamage(replaceable)
}

// KeySlotRestored tells whether one of the two key slots was damaged, and was restored from the other one when
// the journal was opened.
func (s *Store) KeySlotRestored() bool { return s.keySlotRestored }

// Record returns ErrNotFound if there is no such record, and ErrDamaged if it is damaged.
func (s *Store) Record(id ID) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settle(s.db); err != nil {
		return Record{}, err
	}
	record, err := s.reader().record(context.Background(), id)
	return record, s.explain(err)
}

// Version is [Record.Version] for a record or a file. It returns ErrNotFound if there is neither.
func (s *Store) Version(id ID) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settle(s.db); err != nil {
		return 0, err
	}
	item, found := s.summary.find(id)
	if !found {
		return 0, ErrNotFound
	}
	return item.Version, nil
}

// Records goes through all records that are not listed as damaged. The journal can be used and changed
// meanwhile, and such changes may or may not be seen. After an error there are no more records.
func (s *Store) Records() iter.Seq2[Record, error] { return groupReader(s.group).records() }

// Files goes through all files whose record is not damaged, in the same way as Records. The files
// themselves can be damaged or missing.
func (s *Store) Files() iter.Seq2[File, error] { return groupReader(s.group).files() }

func (s *Store) group(number byte, class recordType) ([]recordFields, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settle(s.db); err != nil {
		return nil, err
	}
	records, err := s.reader().group(context.Background(), number, class)
	return records, s.explain(err)
}

func (s *Store) JournalID() ID { return s.current().slot.parsed.Journal }

func (s *Store) ContentVersion() ContentVersion { return s.current().body.ContentVersion }

// LastChange is when the writer last changed something. It is zero if that is unknown because of damage.
func (s *Store) LastChange() time.Time { return s.current().summary.LastChange }

// CopyTo writes a copy of the journal. The database must be a new file. The folder of the files must exist, and can already have
// some of them. Those with the right size are not copied again. Each new file is read back. CopyTo returns the names of all
// files of this copy in that folder. Damaged files that can be made again are left out.
//
// After an error, there is no new database, but the files that were already copied stay, so another call goes on from there. While
// the journal is damaged, the error is ErrDamaged. If one of its files turns out to be damaged, it is a DamagedFilesError.
//
// The disk of the journal needs space for a second database meanwhile. The journal can be used and closed, however slow the other
// disk is. Files deleted from the journal meanwhile are still copied, and then removed.
//
// The returned secret opens this copy, even if the passphrase or recovery key has been changed meanwhile.
func (s *Store) CopyTo(ctx context.Context, to Paths) (CopySecret, []ID, error) {
	s.holdFiles()
	defer s.releaseFiles()
	master, files, err := s.copyDatabase(ctx, to.Database)
	if err != nil {
		return nil, nil, err
	}
	names, damaged, err := s.copyFiles(ctx, files, to.Attachments, nil)
	if err == nil && len(damaged) > 0 {
		err = &DamagedFilesError{damaged}
	}
	if err != nil {
		removeFile(to.Database)
		return nil, nil, err
	}
	return master, names, nil
}

func (s *Store) copyDatabase(ctx context.Context, to string) (key, []File, error) {
	database := filepath.Join(filepath.Dir(s.path), NewID().String())
	defer removeNewFile(database)
	master, files, err := s.snapshot(ctx, database+temporarySuffix)
	if err != nil {
		return key{}, nil, err
	}
	return master, files, ExplainFileError(copyFile(ctx, database+temporarySuffix, to))
}

// snapshot also returns the files that the copy of the database refers to.
func (s *Store) snapshot(ctx context.Context, path string) (master key, files []File, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkIntact(); err != nil {
		return key{}, nil, err
	}
	for file, err := range s.allFiles(ctx) {
		if err != nil {
			return key{}, nil, s.explain(err)
		}
		files = append(files, file)
	}
	return s.master, files, s.explain(s.vacuumInto(ctx, path))
}

func (s *Store) vacuumInto(ctx context.Context, path string) error {
	if err := createEmpty(path); err != nil {
		return err
	}
	atStep()
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		return err
	}
	atStep()
	return nil
}

func copyFile(ctx context.Context, from, to string) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	return writeNew(ctx, to, source)
}

func writeNew(ctx context.Context, path string, content io.Reader) error {
	target, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	atStep()
	_, err = io.Copy(target, contextReader{ctx, content})
	if err == nil {
		err = target.Sync()
	}
	if err = errors.Join(err, target.Close()); err != nil {
		removeFile(path)
		return err
	}
	atStep()
	return nil
}

type contextReader struct {
	ctx context.Context
	io.Reader
}

func (r contextReader) Read(into []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(into)
}

// Close closes the journal and forgets its keys. It waits for running calls, except those that read, write or
// check the content of files. These fail with ErrClosed at the next piece. Each FileReader still has to be closed.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed.Store(true)
	s.opened, s.unsure = opened{slot: s.slot, body: s.body, summary: &summary{}}, nil
	return s.explain(s.db.Close())
}
