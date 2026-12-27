package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
	"github.com/papito/deerdairy/internal/settings"
)

var (
	ErrBackupFolderMissing     = errors.New("the backup folder is missing")
	ErrBackupFolderNotReadable = errors.New("the backup folder cannot be read")
	ErrBackupFolderNotWritable = errors.New("the backup folder cannot be written to")
)

const (
	dueAfter     = 24 * time.Hour
	overdueAfter = 7 * 24 * time.Hour

	backupPatience = 2 * time.Second
)

func (a *App) backupRoot(chosen string) string {
	if chosen == "" {
		return filepath.Join(a.folder, "backups")
	}
	const name = "Deer Dairy backups"
	if strings.EqualFold(filepath.Base(chosen), name) {
		return chosen
	}
	return filepath.Join(chosen, name)
}

func (a *App) chosenBackupFolder() string { return a.settings.Settings().BackupFolder }

// SetBackupFolder changes where backups go. An empty path keeps them in the data folder. Any other path must be absolute, and
// the folder must exist and be writable.
func (a *App) SetBackupFolder(folder string) error {
	if err := a.checkBackupFolder(folder); err != nil {
		return err
	}
	if err := a.settings.Change(func(changed *settings.Settings) { changed.BackupFolder = folder }); err != nil {
		return err
	}
	slog.Info("changed the backup folder", "chosen", folder != "")
	return nil
}

func (a *App) checkBackupFolder(chosen string) error {
	if chosen == "" {
		return nil
	}
	info, err := os.Stat(chosen)
	if errors.Is(err, fs.ErrPermission) {
		return ErrBackupFolderNotWritable
	} else if err != nil || !info.IsDir() || !filepath.IsAbs(chosen) {
		return ErrBackupFolderMissing
	}
	err = disk.TryWriting(a.backupRoot(chosen))
	if errors.Is(err, fs.ErrNotExist) {
		err = disk.TryWriting(chosen)
	}
	if err != nil && !disk.IsFull(err) {
		return ErrBackupFolderNotWritable
	}
	return securestore.ExplainFileError(err)
}

// BackUp makes a backup of the journal now: see [backup.Make]. Locking stops it.
func (h *Handle) BackUp(ctx context.Context) error { return h.Job(ctx, h.makeBackup) }

func (h *Handle) makeBackup(ctx context.Context, j *journal.Journal) error {
	defer h.app.countStoppable()()
	return h.useBackupFolder(ctx, func(root string) error {
		_, err := backup.Make(ctx, j, root, h.app.now())
		return err
	})
}

// useBackupFolder also finds out whether a problem with the folder is the reason for an error.
func (h *Handle) useBackupFolder(ctx context.Context, use func(root string) error) error {
	chosen := h.app.chosenBackupFolder()
	if _, err := os.Stat(chosen); chosen != "" && errors.Is(err, fs.ErrNotExist) {
		slog.Info("did not make a backup", "error", ErrBackupFolderMissing)
		return ErrBackupFolderMissing
	}
	err := use(h.app.backupRoot(chosen))
	var damaged *securestore.DamagedFilesError
	if errors.As(err, &damaged) {
		h.checks.setDamaged(damaged.Files, true)
	}
	if err != nil && ctx.Err() == nil {
		if problem := h.app.checkBackupFolder(chosen); problem != nil {
			return fmt.Errorf("%w: %w", problem, err)
		}
	}
	return err
}

func (a *App) changedSinceBackup(j *journal.Journal, limit time.Duration) bool {
	last, now, changed := j.LastBackup(), a.now(), j.LastChange()
	if last.After(now) { // the clock was wrong then
		last = time.Time{}
	}
	return (changed.IsZero() || changed.After(last)) && now.Sub(last) > limit
}

func (h *Handle) backUpIfDue() {
	defer Recover()
	defer close(h.triedBackup)
	_ = h.Use(context.Background(), func(ctx context.Context, j *journal.Journal) error {
		if j.Damage() != (journal.Damage{}) || !h.app.changedSinceBackup(j, dueAfter) {
			return nil
		}
		return h.makeBackup(ctx, j)
	})
}

// Backups is what the writer can know about the backups of the journal.
type Backups struct {
	Folder string    // the one the writer chose. Empty if backups stay in the data folder
	Last   time.Time // when the last good backup was made. Zero if there was none
	// Overdue means that the last good backup is too old, although the writer has changed something since.
	Overdue bool
	Problem error // what is wrong with the chosen folder now, or with the attachments in it
	// Running means that the backup that follows unlocking has not finished yet. Then Overdue and Problem are not known.
	Running bool
}

// Backups first waits a moment for the backup that follows unlocking, if one was due.
func (h *Handle) Backups(ctx context.Context) (found Backups, err error) {
	select {
	case <-h.triedBackup:
	case <-time.After(backupPatience):
		found.Running = true
	case <-h.ended:
		return Backups{}, ErrLocked
	case <-ctx.Done():
		return Backups{}, context.Cause(ctx)
	}
	found.Folder = h.app.chosenBackupFolder()
	if !found.Running {
		found.Problem = h.app.checkBackupFolder(found.Folder)
		if found.Problem == nil && h.checks.hasUnusableCopy(found.Folder) {
			found.Problem = backup.ErrCopyUnusable
		}
	}
	err = h.Use(ctx, func(_ context.Context, j *journal.Journal) error {
		found.Last, found.Overdue = j.LastBackup(), !found.Running && h.app.changedSinceBackup(j, overdueAfter)
		return nil
	})
	return found, err
}
