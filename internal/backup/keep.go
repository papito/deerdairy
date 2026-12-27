package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"time"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/securestore"
)

var rules = []struct {
	count  int
	period func(time.Time) string
}{
	{7, func(made time.Time) string { return made.Format(time.DateOnly) }},
	{4, func(made time.Time) string { return fmt.Sprint(made.ISOWeek()) }},
	{3, func(made time.Time) string { return made.Format("2006-01") }},
}

func outdated(newestFirst []Backup) (found []Backup) {
	kept := map[Backup]bool{}
	for _, rule := range rules {
		left, last := rule.count, ""
		for _, b := range newestFirst {
			if period := rule.period(b.Made); period != last && left > 0 {
				kept[b] = true
				left, last = left-1, period
			}
		}
	}
	for _, b := range newestFirst {
		if !kept[b] {
			found = append(found, b)
		}
	}
	return found
}

func deleteOutdated(ctx context.Context, made Backup) (deleted int) {
	backups, err := listJournal(made.root, made.Journal)
	if err != nil {
		slog.Info("could not look for outdated backups", "error", err)
	}
	for _, b := range outdated(backups) {
		if ctx.Err() != nil {
			return deleted
		}
		if b == made { // after the clock was set back, other backups seem newer than this one
			continue
		}
		if err := Delete(b); err != nil {
			slog.Info("could not delete an outdated backup", "error", err)
			continue
		}
		deleted++
	}
	if err := deleteUnused(ctx, made.folder(), made.Made.Add(-unfinishedLimit)); err != nil {
		slog.Info("could not delete all unused files of backups", "error", err)
	}
	return deleted
}

// Delete deletes a backup and the list of its files, but not the files, which other backups can use too.
func Delete(b Backup) error {
	for _, path := range []string{b.Paths().Database, b.list()} {
		err := os.Remove(path)
		if err != nil && (path != b.list() || !errors.Is(err, fs.ErrNotExist)) {
			return securestore.ExplainFileError(err)
		}
		atStep()
		if err := disk.FlushFolder(b.folder()); err != nil {
			return securestore.ExplainFileError(err)
		}
	}
	return nil
}
