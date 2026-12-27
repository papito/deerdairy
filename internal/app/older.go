package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// OlderCopies counts what DeleteOlderCopies would delete.
type OlderCopies struct {
	Backups  int
	SetAside int // copies of this journal, including one that could not be deleted completely
	// Unidentified journals were set aside too, but are too damaged or too new to tell whose copies they are. They are kept.
	Unidentified int
}

// OlderCopies fails if the backup folder or a journal that was set aside cannot be read now.
func (h *Handle) OlderCopies(ctx context.Context) (found OlderCopies, err error) {
	chosen := h.app.chosenBackupFolder()
	if err := h.app.checkBackupFolder(chosen); err != nil {
		return found, err
	}
	backups, err := backup.Of(h.id, h.app.backupRoot(chosen), h.app.backupRoot(""))
	if err != nil {
		return found, fmt.Errorf("%w: %w", ErrBackupFolderNotReadable, err)
	}
	err = h.Use(ctx, func(context.Context, *journal.Journal) error {
		aside, unidentified, err := h.app.copiesAside(h.id)
		found = OlderCopies{len(backups), len(aside), unidentified}
		if isFolder(filepath.Join(h.app.folder, deletingFolder)) {
			found.SetAside++
		}
		return err
	})
	return found, err
}

// DeleteOlderCopies deletes unused attachments, makes a new backup, and then deletes the older ones and the copies of this journal that
// were set aside. If one of the first two steps fails, it deletes no backup or copy. If something is left after that, it returns
// backup.ErrNotAllDeleted, and can be called again. Locking stops it.
func (h *Handle) DeleteOlderCopies(ctx context.Context) error {
	h.stopChecks() // on Windows, a file that is being read cannot be deleted
	return h.Job(ctx, func(ctx context.Context, j *journal.Journal) error {
		defer h.app.countStoppable()()
		if err := j.RemoveUnusedAttachments(ctx); err != nil {
			return err
		}
		err := h.useBackupFolder(ctx, func(root string) error {
			return backup.MakeOnly(ctx, j, root, h.app.now(), h.app.backupRoot(""))
		})
		if err != nil && !errors.Is(err, backup.ErrNotAllDeleted) {
			return err
		}
		deleted, asideErr := h.app.deleteCopiesAside(ctx, h.id)
		if asideErr != nil {
			err = errors.Join(err, fmt.Errorf("%w: %w", backup.ErrNotAllDeleted, asideErr))
		}
		slog.Info("deleted older copies of the journal", "setAside", deleted)
		if err != nil {
			slog.Info("some older copies of the journal are left", "error", err)
		}
		return err
	})
}

// copiesAside returns the names of the journals that were set aside and have this identifier. An error means that there can be more.
func (a *App) copiesAside(id securestore.ID) (names []string, unidentified int, err error) {
	aside, err := a.JournalsAside()
	for _, name := range aside {
		header, inspectErr := securestore.Inspect(pathsIn(filepath.Join(a.AsideFolder(), name)))
		var newer *securestore.NewerVersionError
		switch {
		case inspectErr == nil && header.JournalID == id:
			names = append(names, name)
		case errors.Is(inspectErr, securestore.ErrUnreadable), errors.Is(inspectErr, securestore.ErrKeySlotsDamaged), errors.As(inspectErr, &newer):
			slog.Info("could not identify a journal that was set aside", "error", inspectErr)
			unidentified++
		default:
			err = errors.Join(err, inspectErr)
		}
	}
	return names, unidentified, err
}

// deleteCopiesAside also deletes what an unfinished repair, restore or earlier deletion has left. The journal must be open, because
// then nothing is restored, and no journal is moved.
func (a *App) deleteCopiesAside(ctx context.Context, id securestore.ID) (deleted int, err error) {
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	deleting := filepath.Join(a.folder, deletingFolder)
	err = os.RemoveAll(deleting)
	for _, unfinished := range []string{repairingFolder, restoringFolder} {
		err = errors.Join(err, os.RemoveAll(filepath.Join(a.folder, unfinished)))
	}
	names, _, listErr := a.copiesAside(id)
	err = errors.Join(err, listErr)
	for _, name := range names {
		if ctx.Err() != nil {
			return deleted, errors.Join(err, ctx.Err())
		}
		// In one step, the copy is no longer among the journals that the writer can switch to.
		if moveErr := moveFolder(filepath.Join(a.AsideFolder(), name), deleting); moveErr != nil {
			err = errors.Join(err, moveErr)
			continue
		}
		if deleteErr := errors.Join(os.RemoveAll(deleting), disk.FlushFolder(a.folder)); deleteErr != nil {
			err = errors.Join(err, deleteErr)
			continue
		}
		deleted++
	}
	return deleted, err
}
