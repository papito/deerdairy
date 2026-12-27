package securestore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk/disktest"
)

// contextEndingAt ends right after someone has asked for the given number of times whether it has ended, and was told that it
// has not. What reacts to the end in the background then comes before what the caller does next.
type contextEndingAt struct {
	context.Context
	end  func()
	left atomic.Int64
}

func (c *contextEndingAt) Done() <-chan struct{} {
	if c.left.Add(-1) != 0 {
		return c.Context.Done()
	}
	c.end()
	time.Sleep(20 * time.Millisecond)
	return nil
}

func TestEveryOperationCanBeCancelledAtAnyMoment(t *testing.T) {
	broken := losing("records", 1)
	open := func(ctx context.Context, paths Paths) error {
		store, err := Open(ctx, paths, sampleKey, newestVersion)
		return closed(store, err)
	}
	with := func(do func(ctx context.Context, store *Store) error) func(context.Context, Paths) error {
		return func(ctx context.Context, paths Paths) error {
			store, err := Open(context.Background(), paths, sampleKey, newestVersion)
			if err != nil {
				return err
			}
			return closed(store, do(ctx, store))
		}
	}
	for name, test := range map[string]struct {
		change string // of the database beforehand
		do     func(context.Context, Paths) error
	}{
		"opening":                   {"", open},
		"opening a broken database": {broken, open},
		"opening a copy": {"", func(ctx context.Context, paths Paths) error {
			store, err := OpenCopy(ctx, paths, sampleKey, newestVersion)
			return closed(store, err)
		}},
		"checking a secret": {"", with(func(ctx context.Context, store *Store) error { return store.CheckSecret(ctx, sampleKey) })},
		"changing": {"", with(func(ctx context.Context, store *Store) error {
			return store.Update(ctx, testTime, func(tx *Tx) error { return tx.Put(NewID(), "", quoted("new")) })
		})},
		"repairing": {broken, with(func(ctx context.Context, store *Store) error {
			return store.Repair(ctx, func(*Tx) error { return nil })
		})},
		"changing secrets": {"", with(func(ctx context.Context, store *Store) error {
			return store.save(ctx, time.Time{}, false, func(tx *Tx) error { return tx.changeMasterKey(newArgon2Settings(), newKey(), sampleKey.publicKey()) })
		})},
		"copying": {"", with(func(ctx context.Context, store *Store) error {
			path := store.path + ".copy"
			_, _, err := store.CopyTo(ctx, Paths{path, store.folder})
			if _, statErr := os.Stat(path); (statErr == nil) != (err == nil) {
				t.Errorf("copying: %v, the copy: %v", err, statErr)
			}
			return err
		})},
	} {
		t.Run(name, func(t *testing.T) {
			damage := func(paths Paths) []string {
				store := openJournal(t, paths, sampleKey)
				defer closeStore(t, store)
				return damageOf(store)
			}
			journal := func() Paths {
				paths := newJournal(t)
				changeDatabase(t, paths, test.change)
				return paths
			}
			before := damage(journal())
			cancelAtEachMoment(t, func(ctx context.Context) error {
				paths := journal()
				err := test.do(ctx, paths)
				disktest.CheckNothingOpen(t, filepath.Dir(paths.Database))
				if after := damage(paths); err != nil && !slices.Equal(after, before) {
					t.Errorf("found damage %q, and before %q", after, before)
				}
				return err
			})
		})
	}

	t.Run("creating", func(t *testing.T) {
		cancelAtEachMoment(t, func(ctx context.Context) error {
			paths := pathsIn(t.TempDir())
			master := newKey()
			slot := must(newKeySlot(NewID(), master, newArgon2Settings(), newKey(), sampleKey.publicKey(), testVersion))
			err := create(ctx, paths, slot, master.derive(forSummary), testTime)
			if _, reopened := Inspect(paths); (reopened == nil) != (err == nil) {
				t.Errorf("creating: %v, opening: %v", err, reopened)
			}
			return err
		})
	})
}

func closed(store *Store, err error) error {
	if store == nil {
		return err
	}
	return errors.Join(err, store.Close())
}

// cancelAtEachMoment cancels an operation earlier and later, until it finishes first.
func cancelAtEachMoment(t *testing.T, do func(context.Context) error) {
	t.Helper()
	slowness := int64(4)
	if testing.Short() {
		slowness = 1
	}
	for moment := int64(1); ; moment += 1 + moment/slowness {
		parent, end := context.WithCancel(t.Context())
		ctx := &contextEndingAt{Context: parent, end: end}
		ctx.left.Store(moment)
		err := do(ctx)
		end()
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled at moment %d: %v", moment, err)
		}
		if ctx.left.Load() > 0 {
			if err != nil || moment == 1 {
				t.Errorf("finished at moment %d: %v", moment, err)
			}
			return
		}
	}
}
