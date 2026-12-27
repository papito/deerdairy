package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// Repair makes a damaged journal writable again by deleting what is damaged: see [journal.Journal.DropDamaged]. Before that, it
// sets a copy of the journal aside, which the writer can switch back to. It does nothing if there is no damage. After an error,
// the journal is as it was, and there is no copy, unless the error is securestore.ErrUnsure. Locking stops it.
func (h *Handle) Repair(ctx context.Context) error {
	err := h.StoppableJob(ctx, func(ctx context.Context, j *journal.Journal) error {
		h.app.repairing.Lock()
		defer h.app.repairing.Unlock()
		err := ctx.Err()
		if err == nil && j.Damage() != (journal.Damage{}) {
			err = h.app.repair(ctx, j)
		}
		if err != nil && ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return err
	})
	if err != nil {
		slog.Info("did not repair the journal", "error", err)
	}
	return err
}

func (a *App) repair(ctx context.Context, j *journal.Journal) error {
	folder, remove, err := a.temporaryFolder(repairingFolder)
	defer remove()
	if err != nil {
		return err
	}
	if err := j.Duplicate(ctx, pathsIn(folder)); err != nil {
		return err
	}
	if err := disk.PrivateFolder(a.AsideFolder()); err != nil {
		return securestore.ExplainFileError(err)
	}
	aside, err := a.newNameAside()
	if err != nil {
		return securestore.ExplainFileError(err)
	}
	if err = securestore.ExplainFileError(moveFolder(folder, aside)); err == nil {
		slog.Info("set a copy of the damaged journal aside")
		err = j.DropDamaged(ctx)
	}
	if err != nil && !errors.Is(err, securestore.ErrUnsure) {
		// The copy must not be listed while it is being removed.
		_ = moveFolder(aside, folder)
	}
	return err
}

// These folders hold a journal until it is complete, or until it is deleted.
const (
	repairingFolder = "repairing"
	restoringFolder = "restoring"
	deletingFolder  = "deleting"
)

// temporaryFolder makes an empty folder in the data folder. The caller must always call remove.
func (a *App) temporaryFolder(name string) (folder string, remove func(), err error) {
	folder = filepath.Join(a.folder, name)
	remove = func() { _ = os.RemoveAll(folder) }
	if err = os.RemoveAll(folder); err == nil {
		err = disk.PrivateFolder(folder)
	}
	return folder, remove, securestore.ExplainFileError(err)
}
