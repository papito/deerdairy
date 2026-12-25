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
func Create(ctx context.Context, paths securestore.Paths, passphrase securestore.Passphrase, recoveryKey *securestore.RecoveryKey, now time.Time) (*Journal, error) {
	return read(securestore.Create(ctx, paths, passphrase, recoveryKey, contentVersion, now))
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

// CheckSecret returns nil if this passphrase or recovery key opens the journal: see [securestore.Store.CheckSecret].
func (j *Journal) CheckSecret(ctx context.Context, secret securestore.Secret) error {
	return j.store.CheckSecret(ctx, secret)
}

// ChangePassphrase needs the current passphrase or the recovery key: see [securestore.Store.ChangePassphrase].
func (j *Journal) ChangePassphrase(ctx context.Context, current securestore.Secret, passphrase securestore.Passphrase) error {
	return j.store.ChangePassphrase(ctx, current, passphrase)
}
