package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// BackupFolder returns the folder that was chosen for backups, even if it is missing now. If none was chosen, it returns the one in
// the data folder, or nothing before the first backup.
func (a *App) BackupFolder() string {
	if chosen := a.chosenBackupFolder(); chosen != "" {
		return chosen
	}
	if folder := a.backupRoot(""); isFolder(folder) {
		return folder
	}
	return ""
}

// BackupsIn returns the backups of every journal in a folder that the writer named, the newest first. It accepts the folder that
// was chosen for backups, and also the one inside it that has the backups.
func (a *App) BackupsIn(folder string) ([]backup.Backup, error) {
	if !isFolder(folder) {
		return nil, ErrBackupFolderMissing
	}
	if root := a.backupRoot(folder); isFolder(root) {
		folder = root
	}
	found, err := backup.List(folder)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBackupFolderNotReadable, err)
	}
	return found, nil
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// Restore puts a backup in the place of the journal, which must be locked or missing, and unlocks it with the passphrase or
// recovery key from that time. It sets the current journal aside, but only after it has checked the backup. If the app is stopped
// in between, there is no current journal, and the previous one is among those that were set aside.
func (a *App) Restore(ctx context.Context, chosen backup.Backup, secret securestore.Secret) (_ *Handle, err error) {
	defer a.countStoppable()()
	restored := false
	defer func() {
		if restored {
			logNotUnlocked(err)
		} else if err != nil {
			slog.Info("did not restore a backup", "error", err)
		}
	}()
	return a.open(ctx, func(ctx context.Context) (*journal.Journal, error) {
		if err := a.restore(ctx, chosen, secret); err != nil {
			return nil, err
		}
		restored = true
		j, err := journal.Open(ctx, a.journalPaths(), secret, a.now())
		if err != nil {
			return nil, err
		}
		made := chosen.Made
		// A backup's name has no fractions of a second, so the last change can seem later than the backup that holds it.
		if last := j.LastChange(); last.After(made) {
			made = last
		}
		_ = j.NoteBackup(ctx, made)
		return j, nil
	}, func(context.Context, *Handle) error { return ErrJournalOpen })
}

func (a *App) restore(ctx context.Context, chosen backup.Backup, secret securestore.Secret) error {
	start, folder := time.Now(), filepath.Join(a.folder, "restoring")
	if err := os.RemoveAll(folder); err != nil {
		return securestore.ExplainFileError(err)
	}
	defer func() { _ = os.RemoveAll(folder) }()
	if err := disk.PrivateFolder(folder); err != nil {
		return securestore.ExplainFileError(err)
	}
	if err := backup.Restore(ctx, chosen, secret, pathsIn(folder)); err != nil {
		return err
	}
	if err := a.replaceJournal(folder); err != nil {
		return securestore.ExplainFileError(err)
	}
	slog.Info("restored a backup", "took", time.Since(start))
	return nil
}
