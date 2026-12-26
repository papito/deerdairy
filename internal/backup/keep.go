package backup

import (
	"fmt"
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

func deleteOutdated(made Backup) (deleted int) {
	backups, err := listJournal(made.root, made.Journal)
	if err != nil {
		slog.Info("could not look for outdated backups", "error", err)
	}
	for _, b := range outdated(backups) {
		if b == made { // after the clock was set back, other backups seem newer than this one
			continue
		}
		if err := Delete(b); err != nil {
			slog.Info("could not delete an outdated backup", "error", err)
			continue
		}
		deleted++
	}
	return deleted
}

func Delete(b Backup) error {
	if err := os.Remove(b.Paths().Database); err != nil {
		return securestore.ExplainFileError(err)
	}
	atStep()
	return securestore.ExplainFileError(disk.FlushFolder(b.folder()))
}
