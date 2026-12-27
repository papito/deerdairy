package leaktest

import (
	"errors"
	"log/slog"
	"os"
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
	picture := "\xff\xd8\xff" + strings.Repeat(recognizable, 1000)
	photo, err := j.AddAttachment(ctx, recognizable+".jpg", "", int64(len(picture)), strings.NewReader(picture))
	must(err, j.AddThumbnail(ctx, photo.Reveal().ID, []byte(picture)))
	_, err = j.Save(ctx, journal.Save{Entry: securestore.NewID(), Session: securestore.NewID(), Number: 1, Text: securestore.Hide(&text), Date: "2026-12-25", NewTags: securestore.Hide([]string{recognizable}),
		AddAttachments: []securestore.ID{photo.Reveal().ID}}, now)
	must(err)

	// The search also has to see the backup, and the copy that it is made from, before it is finished.
	search := func() { awaitSearch(t, folder) }
	backupStep, storeStep = search, search
	_, err = backup.Make(ctx, j, filepath.Join(folder, "backups"), now)
	backupStep, storeStep = func() {}, func() {}
	must(err)
	// This also deletes the first backup, which is from the same day.
	made, err := backup.Make(ctx, j, filepath.Join(folder, "backups"), now)
	must(err)
	copies, err := filepath.Glob(filepath.Join(made.Paths().Attachments, "*"))
	must(err)
	for _, path := range copies {
		overwrite(t, path, []byte("damage"), func(int64) int64 { return 0 })
	}
	backupStep, storeStep = search, search
	must(backup.CheckCopies(ctx, j, filepath.Join(folder, "backups"), securestore.ID{}, func(securestore.ID, bool) {}))
	backupStep, storeStep = func() {}, func() {}
	restored := securestore.Paths{Database: filepath.Join(folder, "restored", "journal.db"), Attachments: filepath.Join(folder, "restored", "attachments")}
	must(os.Mkdir(filepath.Dir(restored.Database), 0o700), backup.Restore(ctx, made, key, restored, false), os.RemoveAll(restored.Attachments))
	damaged, err := journal.Open(ctx, restored, key, now)
	must(err)
	must(backup.RecoverAttachments(ctx, damaged, filepath.Join(folder, "backups")))
	if damage := damaged.Damage(); damage != (journal.Damage{}) {
		t.Errorf("the damage is %+v", damage)
	}
	must(damaged.Close())
	_, err = backup.Make(ctx, j, filepath.Join(folder, "unplugged", "backups"), now)
	if err == nil {
		t.Error("made a backup in a folder that is missing")
	}
	slog.Info("failed", "error", err)
	must(j.Close())
}
