package leaktest

import (
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

func useJournal(t *testing.T, folder string) {
	must := func(errs ...error) {
		t.Helper()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
	}
	paths := securestore.Paths{Database: filepath.Join(folder, "entries", "journal.db"), Attachments: filepath.Join(folder, "entries", "attachments")}
	chosen, err := journal.ChoosePassphrase("the quiet " + recognizable)
	must(err)
	key, err := securestore.ParseRecoveryKey(firstRecoveryKey)
	must(err)
	ctx, now := t.Context(), time.Now()
	j, err := journal.Create(ctx, paths, chosen, &key, now)
	must(err)

	// The text does not fit in SQLite's cache, so SQLite writes to the database before a save is finished.
	long := strings.Repeat("# The view from the "+recognizable+"\n", 100_000)
	save := func(entry securestore.ID, base int64, text string) journal.Saved {
		t.Helper()
		request := journal.Save{Entry: entry, Session: securestore.NewID(), Number: 1, Base: base, Text: securestore.Hide(&text), Date: "2026-12-25"}
		saved, err := j.Save(ctx, request, now)
		must(err)
		slog.Info("saved", "request", request, "answer", saved)
		return saved
	}
	read := func(entry securestore.ID) []journal.PastVersion {
		t.Helper()
		found, entryErr := j.Entry(entry)
		day, dayErr := j.Day("2026-12-25")
		deleted, deletedErr := j.RecentlyDeleted()
		versions, versionsErr := j.PastVersions(entry)
		must(entryErr, dayErr, deletedErr, versionsErr)
		slog.Info("read", "journal", j, "entry", found, "day", day, "deleted", deleted, "past versions", versions)
		return versions.Reveal()
	}

	entry := securestore.NewID()
	first := save(entry, 0, long)
	second := save(entry, first.Revision, long+"more")
	kept := save(entry, first.Revision, long+"out of date")
	awaitSearch(t, folder)
	must(j.RestorePastVersion(ctx, read(entry)[0].ID, now), j.MarkTold(ctx, []journal.KeptAt{kept.Kept}), j.Delete(ctx, entry, now))
	save(entry, second.Revision, long+"out of date again")
	read(entry)
	must(j.Restore(ctx, entry, now), j.ClearPastVersions(ctx, entry, now), j.Delete(ctx, entry, now), j.DeleteForGood(ctx, entry, now))

	invalid := journal.Save{Entry: entry, Session: entry, Number: 1, Date: recognizable}
	_, err = j.Save(ctx, invalid, now)
	if err == nil {
		t.Error("saved an entry with an invalid date")
	}
	slog.Info("failed", "error", err, "request", invalid)

	entry = securestore.NewID()
	save(entry, save(entry, 0, long).Revision, "")
	must(j.Close())
	j, err = journal.Open(ctx, paths, key, now.Add(journal.KeepFor)) // cleans up
	must(err)
	awaitSearch(t, folder)
	must(j.Close())
}
