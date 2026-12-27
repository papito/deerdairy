package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// Repair makes a damaged journal writable again. It brings back the attachments that a backup still has, and deletes everything else
// that is damaged: see [journal.Journal.DropDamaged]. It leaves out a backup folder that cannot be read when it starts, but fails if
// that happens later. It also fails if a single copy there cannot be read, unless the writer goes on without it. Before all this, it
// sets a copy of the journal aside, which the writer can switch back to. It does nothing if there is no damage. After an error, the
// journal is as it was, except for attachments that were already brought back, and there is no copy, unless the error is
// securestore.ErrUnsure. Locking stops it.
func (h *Handle) Repair(ctx context.Context, withoutUnreadable bool) error {
	h.stopChecks() // on Windows, a file that is being read cannot be replaced
	err := h.StoppableJob(ctx, func(ctx context.Context, j *journal.Journal) error {
		h.app.repairing.Lock()
		defer h.app.repairing.Unlock()
		err := ctx.Err()
		if err == nil && j.Damage() != (journal.Damage{}) {
			damaged := j.DamagedAttachments()
			err = h.app.repair(ctx, j, withoutUnreadable)
			h.checks.setDamaged(without(damaged, j.DamagedAttachments()), false)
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

func (a *App) repair(ctx context.Context, j *journal.Journal, withoutUnreadable bool) error {
	// The drive can be disconnected during the copy, which can take long.
	chosen := a.chosenBackupFolder()
	roots := backup.WithAttachments(j.ID(), a.backupRoot(chosen), a.backupRoot(""))
	isGone := chosen != "" && !slices.Contains(roots, a.backupRoot(chosen))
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
		if j.Damage().Attachments > 0 {
			err = recoverAttachments(ctx, j, roots, withoutUnreadable, isGone)
		}
		if err == nil {
			err = j.DropDamaged(ctx)
		}
	}
	if err != nil && !errors.Is(err, securestore.ErrUnsure) {
		// The copy must not be listed while it is being removed.
		_ = moveFolder(aside, folder)
	}
	return err
}

// recoverAttachments fails if the chosen backup folder is gone, even withoutUnreadable: the writer has agreed to lose single attachments
// that cannot be read, not all of them.
func recoverAttachments(ctx context.Context, j *journal.Journal, roots []string, withoutUnreadable, isGone bool) error {
	err := backup.RecoverAttachments(ctx, j, roots...)
	if !withoutUnreadable {
		return err
	} else if errors.Is(err, backup.ErrAttachmentsUnreadable) {
		return nil
	} else if err == nil && isGone && len(j.DamagedAttachments()) > 0 {
		return backup.ErrAttachmentsGone
	}
	return err
}

// repairedLately looks for the copy that a repair sets aside. So it is also true after a copy was set aside for another reason, and
// false once the writer has deleted the copy.
func (a *App) repairedLately(id securestore.ID) bool {
	copies, _, err := a.copiesAside(id)
	if err != nil {
		slog.Info("could not find out whether the journal was repaired", "error", err)
		return true
	}
	earliest := a.now().Add(-journal.KeepFor).Format(time.DateOnly)
	return slices.ContainsFunc(copies, func(day string) bool { return day >= earliest })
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
