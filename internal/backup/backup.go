// Package backup makes, checks and lists the backups of a journal. A root is a folder that holds the backups of any number of
// journals, each journal in a folder of its own.
package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// ErrDamaged means that a new backup was damaged when it was read back, or could not be read at all.
var ErrDamaged = errors.New("the backup is damaged")

const (
	nameLayout        = "2006-01-02T15-04-05Z.db"
	temporarySuffix   = ".tmp"
	attachmentsFolder = "attachments"
)

var making = make(chan struct{}, 1)

func beginMaking(ctx context.Context) error {
	select {
	case making <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func endMaking() { <-making }

// atStep is called after each step of a change on disk. Tests replace it to act at that moment.
var atStep = func() {}

type Backup struct {
	Journal securestore.ID
	Made    time.Time // in UTC, to the second
	root    string
}

func (b Backup) folder() string { return filepath.Join(b.root, b.Journal.String()) }

// Paths says where the backup is. All backups of a journal share one attachments folder.
func (b Backup) Paths() securestore.Paths {
	return securestore.Paths{
		Database:    filepath.Join(b.folder(), b.Made.Format(nameLayout)),
		Attachments: filepath.Join(b.folder(), attachmentsFolder),
	}
}

// List returns the backups of every journal in a root, the newest first. There are none if the root is missing. Anything
// that is not named exactly like a backup is left out, and so are the backups of a journal whose folder cannot be read.
func List(root string) ([]Backup, error) {
	folders, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, securestore.ExplainFileError(err)
	}
	var found []Backup
	for _, folder := range folders {
		id, err := securestore.ParseID(folder.Name())
		if err != nil || !folder.IsDir() {
			continue
		}
		backups, err := listJournal(root, id)
		if err != nil {
			slog.Info("could not list the backups of a journal", "error", err)
			continue
		}
		found = append(found, backups...)
	}
	sortNewestFirst(found)
	return found, nil
}

func listJournal(root string, id securestore.ID) (found []Backup, err error) {
	files, err := os.ReadDir(Backup{Journal: id, root: root}.folder())
	if err != nil {
		return nil, securestore.ExplainFileError(err)
	}
	for _, file := range files {
		if made, ok := parseName(nameLayout, file); ok {
			found = append(found, Backup{id, made, root})
		}
	}
	sortNewestFirst(found)
	return found, nil
}

func sortNewestFirst(backups []Backup) {
	slices.SortFunc(backups, func(a, b Backup) int { return b.Made.Compare(a.Made) })
}

// Make makes a backup and checks it, saves the time in the journal, and deletes the backups of this journal that are no longer
// kept. It creates the root, but not the folder that holds the root. If saving the time fails, it returns the error, but the
// new backup stays. If deleting fails, it only logs that.
func Make(ctx context.Context, j *journal.Journal, root string, now time.Time) (Backup, error) {
	return makeThen(ctx, j, root, now, deleteOutdated)
}

// makeThen deletes older backups only after the new one is good. No other backup is made meanwhile.
func makeThen(ctx context.Context, j *journal.Journal, root string, now time.Time, deleteOlder func(ctx context.Context, made Backup) (deleted int)) (Backup, error) {
	start := time.Now()
	if err := beginMaking(ctx); err != nil {
		slog.Info("did not make a backup", "error", err)
		return Backup{}, err
	}
	defer endMaking()
	b := Backup{j.ID(), now.UTC().Truncate(time.Second), root}
	if err := b.write(ctx, j); err != nil {
		slog.Info("did not make a backup", "error", err)
		return Backup{}, err
	}
	if err := j.NoteBackup(context.WithoutCancel(ctx), now); err != nil {
		slog.Info("made a backup, but could not save its time", "error", err)
		return Backup{}, err
	}
	deleted := deleteOlder(ctx, b)
	slog.Info("made a backup", "took", time.Since(start), "deleted", deleted)
	return b, nil
}

func (b *Backup) write(ctx context.Context, j *journal.Journal) error {
	for _, folder := range []string{b.root, b.folder(), b.Paths().Attachments} {
		if err := makeFolder(folder); err != nil {
			return securestore.ExplainFileError(err)
		}
	}
	_ = removeUnfinished(b.folder())
	atStep()

	unchecked := b.Paths()
	unchecked.Database += temporarySuffix
	secret, files, err := j.CopyTo(ctx, unchecked)
	if errors.Is(err, securestore.ErrCopyDamaged) {
		return fmt.Errorf("%w: %w", ErrDamaged, err)
	} else if err != nil {
		return err
	}
	atStep()
	if err := b.finish(ctx, unchecked, secret, files); err != nil {
		_ = os.Remove(unchecked.Database)
		return err
	}
	atStep()
	return securestore.ExplainFileError(disk.FlushFolder(b.folder()))
}

// makeFolder must not make missing parents. Otherwise, a backup for a drive that is not connected would go to the computer's own disk.
func makeFolder(path string) error {
	if err := os.Mkdir(path, 0o700); errors.Is(err, fs.ErrExist) {
		return nil
	} else if err != nil {
		return err
	}
	return disk.FlushFolder(filepath.Dir(path))
}

func removeUnfinished(folder string) error {
	files, err := os.ReadDir(folder)
	for _, file := range files {
		_, backupErr := time.Parse(nameLayout+temporarySuffix, file.Name())
		_, listErr := time.Parse(listLayout+temporarySuffix, file.Name())
		if backupErr == nil || listErr == nil {
			err = errors.Join(err, os.Remove(filepath.Join(folder, file.Name())))
		}
	}
	return securestore.ExplainFileError(err)
}

func (b *Backup) finish(ctx context.Context, unchecked securestore.Paths, secret securestore.CopySecret, files []securestore.ID) error {
	if err := check(ctx, unchecked, secret); err != nil {
		return err
	}
	atStep()
	for {
		if isFree, err := b.nameIsFree(); err != nil {
			return securestore.ExplainFileError(err)
		} else if isFree {
			break
		}
		b.Made = b.Made.Add(time.Second)
	}
	if err := disk.Replace(b.list(), encodeList(files)); err != nil {
		return securestore.ExplainFileError(err)
	}
	atStep()
	return securestore.ExplainFileError(disk.Move(unchecked.Database, b.Paths().Database))
}

func (b Backup) nameIsFree() (bool, error) {
	for _, path := range []string{b.Paths().Database, b.list()} {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
	}
	return true, nil
}

// check accepts a backup without a thumbnail, because the journal itself may have lost it.
func check(ctx context.Context, paths securestore.Paths, secret securestore.CopySecret) error {
	copied, err := securestore.OpenCopy(ctx, paths, secret, journal.ContentVersion)
	if err == nil {
		damaged := len(copied.Damage()) > 0
		if err = copied.Close(); err == nil && damaged {
			return ErrDamaged
		}
	}
	if err != nil && ctx.Err() == nil {
		return fmt.Errorf("%w: %w", ErrDamaged, err)
	}
	return err
}
