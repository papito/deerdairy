// Package journal knows what the records of a journal mean.
package journal

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

var contentVersion = securestore.ContentVersion{Number: 1, OldestApp: "1.0.0"}

// Journal is an open journal. Its methods can be called from several goroutines.
type Journal struct {
	store *securestore.Store

	settings   atomic.Pointer[Settings]
	changing   sync.Mutex     // for changes of the settings
	settingsID securestore.ID // ID{} while there is no record for them
}

// Create makes a new journal and opens it. It never replaces anything. The recovery key can be nil.
func Create(ctx context.Context, paths securestore.Paths, passphrase ChosenPassphrase, recoveryKey *securestore.RecoveryKey, now time.Time) (*Journal, error) {
	return read(securestore.Create(ctx, paths, passphrase.passphrase, recoveryKey, contentVersion, now))
}

// Open unlocks a journal with its passphrase or recovery key.
func Open(ctx context.Context, paths securestore.Paths, secret securestore.Secret) (*Journal, error) {
	return read(securestore.Open(ctx, paths, secret))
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
	j := &Journal{store: store}
	if err := j.readSettings(); err != nil {
		return nil, err
	}
	return j, nil
}

// Close closes the journal and forgets its keys. Calls that are still running fail with securestore.ErrClosed, except that a
// save which has already begun can still finish first.
func (j *Journal) Close() error { return j.store.Close() }

// ID stays the same for as long as the journal exists. It can be read without unlocking the journal.
func (j *Journal) ID() securestore.ID { return j.store.JournalID() }

// CheckSecret returns nil if this passphrase or recovery key opens the journal: see [securestore.Store.CheckSecret].
func (j *Journal) CheckSecret(ctx context.Context, secret securestore.Secret) error {
	return j.store.CheckSecret(ctx, secret)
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

// Damage counts what is damaged. While it is not zero, the journal can only be read.
type Damage struct {
	Items, Attachments int
	// Structure means that something else in the journal's files is damaged.
	Structure bool
}

func (j *Journal) Damage() (found Damage) {
	for _, d := range j.store.Damage() {
		switch d.Part {
		case securestore.PartRecord:
			found.Items++
		case securestore.PartFile:
			found.Attachments++
		default:
			found.Structure = true
		}
	}
	return found
}
