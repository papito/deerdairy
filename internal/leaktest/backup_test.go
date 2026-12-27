package leaktest

import (
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "unsafe" // for go:linkname

	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// This is a variable of backup that its own tests replace too.
//
//go:linkname backupStep github.com/papito/deerdairy/internal/backup.atStep
var backupStep func()

// This is a variable of securestore that its own tests replace too.
//
//go:linkname storeStep github.com/papito/deerdairy/internal/securestore.atStep
var storeStep func()

// This is a variable of app that its own tests replace too.
//
//go:linkname moveFolder github.com/papito/deerdairy/internal/app.moveFolder
var moveFolder func(from, to string) error

func useBackups(t *testing.T, folder string) {
	must := func(errs ...error) {
		t.Helper()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
	}
	paths := securestore.Paths{Database: filepath.Join(folder, "backed-up", "journal.db"), Attachments: filepath.Join(folder, "backed-up", "attachments")}
	chosen, err := journal.ChoosePassphrase("the quiet " + recognizable)
	must(err)
	key, err := securestore.ParseRecoveryKey(firstRecoveryKey)
	must(err)
	ctx, now := t.Context(), time.Now()
	j, err := journal.Create(ctx, paths, chosen, &key, now)
	must(err)
	text := strings.Repeat("# The view from the "+recognizable+"\n", 100_000)
	_, err = j.Save(ctx, journal.Save{Entry: securestore.NewID(), Session: securestore.NewID(), Number: 1, Text: securestore.Hide(&text), Date: "2026-12-25", NewTags: securestore.Hide([]string{recognizable})}, now)
	must(err)

	// The search also has to see the backup, and the copy that it is made from, before it is finished.
	backupStep = func() { awaitSearch(t, folder) }
	storeStep = backupStep
	_, err = backup.Make(ctx, j, filepath.Join(folder, "backups"), now)
	backupStep, storeStep = func() {}, func() {}
	must(err)
	// This also deletes the first backup, which is from the same day.
	_, err = backup.Make(ctx, j, filepath.Join(folder, "backups"), now)
	must(err)
	_, err = backup.Make(ctx, j, filepath.Join(folder, "unplugged", "backups"), now)
	if err == nil {
		t.Error("made a backup in a folder that is missing")
	}
	slog.Info("failed", "error", err)
	must(j.Close())
}
