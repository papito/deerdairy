// Package journal knows what the records of a journal mean.
package journal

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

// ContentVersion is the version of the content that this package writes, and the newest that it opens.
var ContentVersion = securestore.ContentVersion{Number: 1, OldestApp: "1.0.0"}

// Journal is an open journal. Its methods can be called from several goroutines.
type Journal struct {
	store    *securestore.Store
	settings atomic.Pointer[Settings]

	mu           sync.Mutex // guards the fields below. Most methods lock it with begin
	*view                   // nil when the journal is closed
	sessions     map[sessionKey]*session
	settingsID   securestore.ID // ID{} while no record has the settings
	lastBackup   time.Time
	lastBackupID securestore.ID          // ID{} while no record has the last backup
	unsure       *transaction            // the last save, while it is unknown whether it succeeded
	unsaved      map[securestore.ID]bool // the attachments that were added since Open, and that no entry has had yet
	index        *index                  // nil unless KeepIndex is running
	indexed      chan struct{}           // see Indexed
}

// Create makes a new journal and opens it. It never replaces anything. The recovery key can be nil.
func Create(ctx context.Context, paths securestore.Paths, passphrase ChosenPassphrase, recoveryKey *securestore.RecoveryKey, now time.Time) (*Journal, error) {
	return read(securestore.Create(ctx, paths, passphrase.passphrase, recoveryKey, ContentVersion, now))
}

// Open unlocks a journal with its passphrase or recovery key, and removes what was deleted or replaced longer ago than KeepFor. It
// reads the suspected attachments completely. In others, it notices only damage that changes the size of the file.
func Open(ctx context.Context, paths securestore.Paths, secret securestore.Secret, now time.Time, suspected ...securestore.ID) (*Journal, error) {
	store, err := securestore.Open(ctx, paths, secret, ContentVersion)
	if err == nil {
		if err = store.ConfirmDamage(ctx, suspected); err != nil {
			_ = store.Close()
		}
	}
	j, err := read(store, err)
	if err == nil {
		j.cleanUp(ctx, now)
	}
	return j, err
}

func read(store *securestore.Store, err error) (opened *Journal, _ error) {
	if err != nil {
		return nil, err
	}
	defer func() {
		if opened == nil { // also after a panic
			_ = store.Close()
		}
	}()
	j := &Journal{store: store, view: newView(), sessions: make(map[sessionKey]*session), unsaved: make(map[securestore.ID]bool), indexed: make(chan struct{})}
	j.settings.Store(&defaultSettings)
	for record, err := range store.Records() {
		if err != nil {
			return nil, err
		}
		if err := j.learn(record); err != nil {
			j.notUnderstood = append(j.notUnderstood, string(record.Content()))
		}
	}
	if err := j.learnAttachments(); err != nil {
		return nil, err
	}
	slices.SortFunc(j.live, compareEntries)
	slices.SortFunc(j.deleted, latestDeletedFirst)
	if count := len(j.notUnderstood); count > 0 {
		slog.Error("ignored records that cannot be understood", "count", count)
	}
	return j, nil
}

// learn does not keep the lists of entries in order. The caller sorts them once at the end.
func (j *Journal) learn(record securestore.Record) error {
	kind, err := kindOf(record)
	if err != nil {
		return err
	}
	learn, known := kinds[kind]
	if !known {
		return errNotUnderstood
	}
	return learn(j, record)
}

func kindOf(record securestore.Record) (string, error) {
	var content struct {
		Kind string `json:"kind"`
	}
	err := json.Unmarshal(record.Content(), &content)
	return content.Kind, err
}

// kinds has every kind of record that the app understands.
var kinds = map[string]func(*Journal, securestore.Record) error{
	entryKind:       (*Journal).learnEntry,
	pastVersionKind: (*Journal).learnPastVersion,
	tagKind:         (*Journal).learnTag,
	settingsKind:    (*Journal).learnSettings,
	lastBackupKind:  (*Journal).learnLastBackup,
}

func (j *Journal) learnEntry(record securestore.Record) error {
	found, err := readEntry(record, nil)
	if err != nil {
		return err
	}
	e := newEntry(record.ID(), record.Version(), found)
	j.entries[e.id] = e
	list, _ := j.listOf(e)
	*list = append(*list, e)
	return nil
}

func (j *Journal) learnPastVersion(record securestore.Record) error {
	found, err := readPastVersion(record, nil)
	if err != nil {
		return err
	}
	j.pastVersions[record.ID()] = newPastVersion(record.ID(), found)
	return nil
}

func (j *Journal) learnTag(record securestore.Record) error {
	found, err := readTag(record)
	if err != nil {
		return err
	}
	j.tags[record.ID()] = newTag(record.ID(), found)
	return nil
}

// Close closes the journal and forgets its keys. Calls that are still running fail with securestore.ErrClosed, except that a
// save which has already begun can still finish first.
func (j *Journal) Close() error {
	err := j.store.Close()
	j.mu.Lock()
	defer j.mu.Unlock()
	j.view, j.sessions, j.unsure = nil, nil, nil
	if j.index != nil {
		j.index.tell()
	}
	return err
}

// Format keeps dates out of printed text.
func (*Journal) Format(state fmt.State, _ rune) { _, _ = fmt.Fprint(state, "[hidden]") }

// begin locks the journal. If there is no error, the caller must unlock j.mu. If it is unknown whether the last change
// was saved, begin finds out first.
func (j *Journal) begin() error {
	j.mu.Lock()
	err := j.settle()
	if err != nil {
		j.mu.Unlock()
	}
	return err
}

func (j *Journal) settle() error {
	if j.view == nil {
		return securestore.ErrClosed
	}
	if j.unsure == nil {
		return nil
	}
	saved, err := j.unsure.isSaved(j.store)
	if err != nil {
		return err
	}
	if saved {
		j.unsure.apply()
	}
	j.unsure = nil
	return nil
}

// transaction is one save. What the journal knows in memory changes only after everything is on the disk.
type transaction struct {
	*securestore.Tx
	journal *Journal
	after   []func() // changes what is known in memory

	last        securestore.ID // the last changed record or file. It shows later whether the save succeeded
	lastDeleted bool
}

// update needs j.mu. A changedAt of zero means that this does not count as a change by the writer.
func (j *Journal) update(ctx context.Context, changedAt time.Time, do func(*transaction) error) error {
	return j.commit(do, func(change func(*securestore.Tx) error) error { return j.store.Update(ctx, changedAt, change) })
}

// commit needs j.mu, and a function that calls Update or Repair of the store.
func (j *Journal) commit(do func(*transaction) error, save func(change func(*securestore.Tx) error) error) error {
	var saving *transaction
	err := save(func(tx *securestore.Tx) error {
		saving = &transaction{Tx: tx, journal: j}
		return do(saving)
	})
	if err == nil {
		saving.apply()
	} else if errors.Is(err, securestore.ErrUnsure) {
		j.unsure = saving
	}
	return err
}

func (tx *transaction) apply() {
	for _, change := range tx.after {
		change()
	}
}

func (tx *transaction) isSaved(store *securestore.Store) (bool, error) {
	version, err := store.Version(tx.last)
	if errors.Is(err, securestore.ErrNotFound) {
		return tx.lastDeleted, nil
	} else if err != nil {
		return false, err
	}
	return !tx.lastDeleted && version == tx.Version(), nil
}

func (tx *transaction) put(id securestore.ID, description string, record any, after func()) error {
	content, err := json.Marshal(record)
	if err != nil {
		return err
	}
	tx.note(id, false, after)
	return tx.Put(id, description, content)
}

func (tx *transaction) delete(id securestore.ID, after func()) error {
	tx.note(id, true, after)
	return tx.Delete(id)
}

func (tx *transaction) note(id securestore.ID, deleted bool, after func()) {
	tx.last, tx.lastDeleted, tx.after = id, deleted, append(tx.after, after)
}

func (tx *transaction) entry(id securestore.ID) (entryRecord, error) { return readEntry(tx.Record(id)) }

func (tx *transaction) pastVersion(id securestore.ID) (pastVersionRecord, error) {
	return readPastVersion(tx.Record(id))
}

// putEntry takes the revision that the entry will have. A change to a tag itself keeps the old one.
func (tx *transaction) putEntry(id securestore.ID, revision int64, record entryRecord) error {
	e := newEntry(id, revision, record)
	return tx.put(id, string(record.Date), record, func() {
		// The text is still the same if the revision is.
		if old := tx.journal.entries[id]; old == nil || old.revision != revision || old.isDeleted() != e.isDeleted() {
			tx.journal.indexAgain(id)
		}
		tx.journal.putEntry(e)
		tx.journal.noteSaved(e.Attachments)
	})
}

func (tx *transaction) deleteEntry(id securestore.ID) error {
	return tx.delete(id, func() {
		tx.journal.removeEntry(id)
		tx.journal.indexAgain(id)
	})
}

func (tx *transaction) putPastVersion(id securestore.ID, record pastVersionRecord) error {
	p := newPastVersion(id, record)
	return tx.put(id, pastVersionKind, record, func() {
		tx.journal.pastVersions[id] = p
		tx.journal.noteSaved(p.Attachments)
	})
}

func (tx *transaction) deletePastVersion(id securestore.ID) error {
	return tx.delete(id, func() { delete(tx.journal.pastVersions, id) })
}

func (tx *transaction) putTag(id securestore.ID, record tagRecord) error {
	t := newTag(id, record)
	return tx.put(id, tagKind, record, func() { tx.journal.tags[id] = t })
}

func (tx *transaction) deleteTag(id securestore.ID) error {
	return tx.delete(id, func() { delete(tx.journal.tags, id) })
}

// ID stays the same for as long as the journal exists. It can be read without unlocking the journal.
func (j *Journal) ID() securestore.ID { return j.store.JournalID() }

// CheckSecret returns nil if this passphrase or recovery key opens the journal: see [securestore.Store.CheckSecret].
func (j *Journal) CheckSecret(ctx context.Context, secret securestore.Secret) error {
	return j.store.CheckSecret(ctx, secret)
}

// CopyTo writes a copy of the journal, and returns the names of its files: see [securestore.Store.CopyTo].
func (j *Journal) CopyTo(ctx context.Context, to securestore.Paths) (securestore.CopySecret, []securestore.ID, error) {
	return j.store.CopyTo(ctx, to)
}

// ChangePassphrase needs the current passphrase or the recovery key: see [securestore.Store.ChangePassphrase].
func (j *Journal) ChangePassphrase(ctx context.Context, current securestore.Secret, passphrase ChosenPassphrase) error {
	return j.store.ChangePassphrase(ctx, current, passphrase.passphrase)
}

// SetRecoveryKey adds or replaces the recovery key: see [securestore.Store.SetRecoveryKey].
func (j *Journal) SetRecoveryKey(ctx context.Context, current securestore.Passphrase, recoveryKey securestore.RecoveryKey) error {
	return j.store.SetRecoveryKey(ctx, current, recoveryKey)
}

// RemoveRecoveryKey leaves the passphrase as the only way to open the journal: see [securestore.Store.RemoveRecoveryKey].
func (j *Journal) RemoveRecoveryKey(ctx context.Context, current securestore.Passphrase) error {
	return j.store.RemoveRecoveryKey(ctx, current)
}

func (j *Journal) HasRecoveryKey() bool { return j.store.HasRecoveryKey() }

// LastChange is when the writer last changed something. It is zero if that is unknown because of damage.
func (j *Journal) LastChange() time.Time { return j.store.LastChange() }
