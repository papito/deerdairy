package backup

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// ErrNotAllDeleted means that there is a new backup, but older backups or copies of the journal are left.
var ErrNotAllDeleted = errors.New("not all older backups and copies were deleted")

// Of returns the backups of one journal in several roots. After an error, it still returns those that it has found.
func Of(id securestore.ID, roots ...string) (found []Backup, err error) {
	roots, err = rootsWith(id, roots)
	for _, root := range roots {
		backups, listErr := listJournal(root, id)
		found, err = append(found, backups...), errors.Join(err, listErr)
	}
	return found, err
}

// rootsWith returns the roots that have a folder for the journal. If several roots lead to the same folder, it returns only the
// first of them. Otherwise, MakeOnly would take its new backup for another one.
func rootsWith(id securestore.ID, roots []string) (found []string, err error) {
	var seen []fs.FileInfo
	for _, root := range roots {
		info, statErr := os.Stat(Backup{Journal: id, root: root}.folder())
		if statErr == nil && !slices.ContainsFunc(seen, func(other fs.FileInfo) bool { return os.SameFile(other, info) }) {
			found, seen = append(found, root), append(seen, info)
		} else if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
			err = errors.Join(err, securestore.ExplainFileError(statErr))
		}
	}
	return found, err
}

// MakeOnly makes a backup like Make, and then deletes all other backups of this journal with their files, in this root and in
// others. If the new backup fails, or its drive is unplugged right after that, it deletes nothing. If something is left later, it
// returns ErrNotAllDeleted, and can be called again.
func MakeOnly(ctx context.Context, j *journal.Journal, root string, now time.Time, others ...string) error {
	var deleteErr error
	_, err := makeThen(ctx, j, root, now, func(ctx context.Context, made Backup) (deleted int) {
		deleted, deleteErr = deleteOthers(ctx, made, append([]string{root}, others...))
		return deleted
	})
	return cmp.Or(err, deleteErr)
}

func deleteOthers(ctx context.Context, made Backup, roots []string) (deleted int, err error) {
	backups, err := Of(made.Journal, roots...)
	if !slices.Contains(backups, made) {
		return 0, errors.Join(ErrMissing, err)
	}
	roots, _ = rootsWith(made.Journal, roots) // Of has returned the same error
	for _, root := range roots {
		err = errors.Join(err, removeUnfinished(Backup{Journal: made.Journal, root: root}.folder()))
	}
	for _, b := range backups {
		if b == made {
			continue
		} else if ctx.Err() != nil {
			err = errors.Join(err, ctx.Err())
			break
		} else if deleteErr := Delete(b); deleteErr != nil {
			err = errors.Join(err, deleteErr)
			continue
		}
		deleted++
	}
	for _, root := range roots {
		err = errors.Join(err, deleteUnused(ctx, Backup{Journal: made.Journal, root: root}.folder(), time.Time{}))
	}
	if err != nil {
		err = fmt.Errorf("%w: %w", ErrNotAllDeleted, err)
	}
	return deleted, err
}
