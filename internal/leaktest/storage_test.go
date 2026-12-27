package leaktest

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
	"github.com/papito/deerdairy/internal/settings"
)

// Every feature that saves or logs something must be used here.
func TestNothingReadableReachesTheDisk(t *testing.T) {
	if testing.Short() {
		t.Skip("makes many keys from passphrases")
	}
	watch(t, func(t *testing.T, folder string) {
		log := app.StartLog(slog.LevelDebug)
		if err := log.Open(filepath.Join(folder, "logs")); err != nil {
			t.Fatal(err)
		}
		useLogAndSettings(t, folder)
		useServer(t, folder)
		useJournal(t, folder)
		useBackups(t, folder)
		// What the storage logs must be safe even without the app's own handler.
		options := &slog.HandlerOptions{Level: slog.LevelDebug}
		slog.SetDefault(slog.New(slog.NewMultiHandler(slog.Default().Handler(), slog.NewTextHandler(os.Stderr, options), slog.NewJSONHandler(os.Stderr, options))))
		useStorage(t, folder)
		if err := log.Close(); err != nil {
			t.Fatal(err)
		}
		requireLogged(t, folder, "an attachment is missing from the export", "an attachment is damaged", "did not repair the journal", "a request failed",
			"ignored records that cannot be understood", "could not remove unused attachments")
	}, func(found, searched map[string]bool) {
		for place := range found {
			if !strings.HasPrefix(place, exportsFolder) {
				t.Errorf("readable: %s", place)
			}
		}
		files := strings.Join(slices.Sorted(maps.Keys(searched)), "\n")
		for _, name := range []string{"output.txt", "journal/journal.db", "journal/journal.db-journal", "journal/journal.db.tmp", "attachments/[0-9a-f]+.tmp", "copy/journal.db", "duplicate/journal.db", "duplicate/attachments/[0-9a-f]+", "logs/", "settings.json", "settings.damaged.json", "app/running", "app/journal/journal.db", "app/restoring/journal.db", "app/repairing/journal.db", "app/set-aside/[^/]+/journal.db", "app/deleting/journal.db", "app/journal/journal.db.tmp", "app/journal/checks.json", "app/journal/attachments/[0-9a-f]+.tmp", "app/restoring/attachments/", "app/repairing/attachments/", "app/set-aside/[^/]+/attachments/", `(?m)^app/backups/[0-9a-f]+/[0-9T-]+Z\.files$`, "app/backups/[0-9a-f]+/attachments/", `(?m)^app/backups/[0-9a-f]+/[0-9T-]+Z\.db$`, "chosen drive-unplugged/Deer Dairy backups/", "entries/journal.db-journal", `(?m)^backed-up/[0-9a-f]+\.tmp$`, `(?m)^backups/[0-9a-f]+/[0-9T-]+Z\.db$`, `(?m)^backups/[0-9a-f]+/[0-9T-]+Z\.files$`, "(?m)^backups/[0-9a-f]+/attachments/[0-9a-f]+.tmp", `(?m)^backups/[0-9a-f]+/[0-9T-]+Z\.db\.tmp`, exportsFolder + "/Deer Dairy export [-0-9]+/2026/2026-12-24.md", exportsFolder + "/Deer Dairy export [-0-9]+/2026/attachments/"} {
			if !regexp.MustCompile(name).MatchString(files) {
				t.Errorf("%s was not searched. These files were:\n%s", name, files)
			}
		}
	})
}

// requireLogged makes sure that the test really reached the failures it is meant to reach.
func requireLogged(t *testing.T, folder string, messages ...string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(folder, "logs", "*"))
	if err != nil {
		t.Fatal(err)
	}
	var logged strings.Builder
	for _, path := range files {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		logged.Write(content)
	}
	for _, message := range messages {
		if !strings.Contains(logged.String(), fmt.Sprintf("msg=%q", message)) {
			t.Errorf("%q was never logged", message)
		}
	}
}

func useLogAndSettings(t *testing.T, folder string) {
	_, pathErr := os.Open(recognizable)
	slog.Info("logged", "content", securestore.Hide(recognizable), "path", pathErr, "JSON", json.Unmarshal([]byte(recognizable), new(int)),
		"date", fmt.Errorf("%s: %w", recognizable, new(time.ParseError{Value: recognizable})))
	func() {
		defer func() { app.LogPanic(recover()) }()
		panic(recognizable)
	}()

	err := os.WriteFile(filepath.Join(folder, "settings.json"), []byte("{"), 0o600)
	if err := errors.Join(err, settings.Open(folder).Change(func(changed *settings.Settings) { changed.Port = 51234 })); err != nil {
		t.Fatal(err)
	}
}

func pathsIn(folder, name string) securestore.Paths {
	return securestore.Paths{Database: filepath.Join(folder, name, "journal.db"), Attachments: filepath.Join(folder, name, "attachments")}
}

func useStorage(t *testing.T, folder string) {
	const text = "\"Grüße\" from the " + recognizable
	// A save that is too big for SQLite's memory writes to the database before it is finished.
	const short, long = 1, 100_000

	must := func(errs ...error) {
		t.Helper()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
	}
	// Errors go into the log, so nothing readable may be in them either.
	mustFail := func(err error) {
		t.Helper()
		if err == nil {
			t.Fatal("got no error, want one")
		}
		slog.Info("failed", "error", err)
	}
	passphrase := func(name string) securestore.Passphrase {
		found, err := securestore.NewPassphrase(name + " passphrase é " + recognizable)
		must(err)
		return found
	}
	recoveryKey := func(code string) *securestore.RecoveryKey {
		found, err := securestore.ParseRecoveryKey(code)
		must(err)
		return &found
	}
	content := func(length int) []byte {
		return fmt.Appendf(nil, `{%q:%q}`, recognizable, strings.Repeat(text, length))
	}

	ctx, paths := t.Context(), pathsIn(folder, "journal")
	store, err := securestore.Create(ctx, paths, passphrase("first"), recoveryKey(firstRecoveryKey), journal.ContentVersion, time.Now())
	must(err)
	save := func(change func(tx *securestore.Tx) error) error {
		return store.Update(ctx, time.Now(), func(tx *securestore.Tx) error {
			err := change(tx)
			awaitSearch(t, folder)
			return err
		})
	}
	write := func(id securestore.ID, length int, end error) (*securestore.NewFile, error) {
		content := strings.Repeat(text, length)
		return store.WriteFile(ctx, id, text+".jpg", "image/"+recognizable, int64(len(content)), io.MultiReader(strings.NewReader(content), atEnd(func() error {
			awaitSearch(t, folder)
			return end
		})))
	}
	written := func(id securestore.ID, length int) *securestore.NewFile {
		file, err := write(id, length, io.EOF)
		must(err)
		return file
	}

	record, otherRecord := securestore.ID{1}, securestore.ID{2}
	photo, otherPhoto, thumbnail := securestore.ID{3}, securestore.ID{4}, securestore.ID{5}
	files := []*securestore.NewFile{written(photo, long), written(otherPhoto, short), written(thumbnail, short)}
	must(save(func(tx *securestore.Tx) error {
		return errors.Join(tx.Put(record, text, content(long)), tx.Put(otherRecord, text, content(short)),
			tx.PutFile(files[0], text), tx.PutFile(files[1], text), tx.PutReplaceableFile(files[2], text))
	}))
	must(os.CopyFS(filepath.Join(folder, "copy"), os.DirFS(filepath.Dir(paths.Database))))
	files[1] = written(otherPhoto, long)
	must(save(func(tx *securestore.Tx) error {
		return errors.Join(tx.Put(otherRecord, text, content(long)), tx.PutFile(files[1], text), tx.Delete(thumbnail))
	}))

	mustFail(save(func(tx *securestore.Tx) error {
		return errors.Join(tx.Put(record, text, content(long)), tx.Delete(otherRecord), errors.New("changed my mind"))
	}))
	mustFail(save(func(tx *securestore.Tx) error {
		return tx.Put(record, text, fmt.Appendf(nil, `{%q:1,%q:2}`, recognizable, recognizable))
	}))
	stopped, stop := context.WithCancel(ctx)
	mustFail(store.Update(stopped, time.Now(), func(tx *securestore.Tx) error {
		must(tx.Put(record, text, content(long)))
		stop()
		return tx.Delete(otherRecord)
	}))
	_, err = write(record, long, errors.New("reading stopped"))
	mustFail(err)
	_, err = store.WriteFile(ctx, record, text, text, 1, strings.NewReader(text))
	mustFail(err)
	written(record, long).Discard()

	mustFail(store.ChangePassphrase(ctx, passphrase("wrong"), passphrase("second")))
	must(store.ChangePassphrase(ctx, recoveryKey(firstRecoveryKey), passphrase("second")))
	must(store.SetRecoveryKey(ctx, passphrase("second"), *recoveryKey(secondRecoveryKey)))
	readAll := func(store *securestore.Store) {
		for record, err := range store.Records() {
			must(err)
			slog.Info("read", "record", record)
		}
		for file, err := range store.Files() {
			must(err)
			reader, err := store.OpenFile(file.ID())
			must(err)
			_, err = io.Copy(io.Discard, reader)
			must(err, reader.Close())
			slog.Info("read", "file", file)
		}
	}
	older, err := securestore.OpenCopy(ctx, pathsIn(folder, "copy"), passphrase("first"), journal.ContentVersion)
	must(err)
	readAll(older)
	must(older.Close())
	current, _, err := store.CopyTo(ctx, securestore.Paths{Database: filepath.Join(folder, "current copy.db"), Attachments: pathsIn(folder, "copy").Attachments})
	must(err)
	slog.Info("copied", "secret", current)
	_, err = securestore.OpenCopy(ctx, pathsIn(folder, "copy"), current, journal.ContentVersion)
	mustFail(err)
	must(store.RemoveRecoveryKey(ctx, passphrase("second")), store.Close())

	_, err = securestore.ParseRecoveryKey(secondRecoveryKey + "0")
	mustFail(err)
	_, err = securestore.Open(ctx, paths, recoveryKey(secondRecoveryKey), journal.ContentVersion)
	mustFail(err)
	damage(t, paths)
	store, err = securestore.Open(ctx, paths, passphrase("second"), journal.ContentVersion)
	must(err)
	found := store.Damage()
	if len(found) != 2 || found[0].Part != securestore.PartRecord || found[1].Part != securestore.PartFile {
		t.Fatalf("got %d damaged parts, want one record and one file", len(found))
	}
	slog.Info("found", "record", found[0], "file", found[1])
	mustFail(save(func(tx *securestore.Tx) error { return nil }))
	must(os.Mkdir(filepath.Join(folder, "duplicate"), 0o700), store.Duplicate(ctx, pathsIn(folder, "duplicate")))
	file := written(found[1].ID, long)
	must(store.Repair(ctx, func(tx *securestore.Tx) error {
		err := errors.Join(tx.Put(found[0].ID, text, content(long)), tx.PutFile(file, text))
		awaitSearch(t, folder)
		return err
	}))
	readAll(store)
	must(store.CheckFiles(ctx, securestore.ID{}, securestore.FullSpeed, func(securestore.ID, *securestore.Damage) {}), store.RemoveUnusedFiles(ctx))
	must(save(func(tx *securestore.Tx) error { return errors.Join(tx.Delete(record), tx.Delete(photo)) }), store.Close())

	overwrite(t, paths.Database, make([]byte, 4096), func(int64) int64 { return 4 * 32768 }) // the first page of the groups
	store, err = securestore.Open(ctx, paths, passphrase("second"), journal.ContentVersion)
	must(err)
	if found := store.Damage(); len(found) == 0 || found[0].Part != securestore.PartDatabase {
		t.Fatalf("got %d damaged parts, want a broken database", len(found))
	}
	must(store.Repair(ctx, func(tx *securestore.Tx) error {
		err := tx.Put(record, text, content(long))
		awaitSearch(t, folder)
		return err
	}))
	readAll(store)
	must(store.Close())
	j, err := journal.Open(ctx, paths, passphrase("second"), time.Now()) // ignores the records, because they are not from a real journal
	must(err)
	must(j.Close())
}

type atEnd func() error

func (end atEnd) Read([]byte) (int, error) { return 0, end() }

// damage overwrites part of a long record and deletes a long file.
func damage(t *testing.T, paths securestore.Paths) {
	t.Helper()
	// This avoids the start of a page, where damage would break the database itself.
	overwrite(t, paths.Database, []byte("damage"), func(size int64) int64 { return size/2 + 1000 })
	files, err := filepath.Glob(filepath.Join(paths.Attachments, "*"))
	if err := errors.Join(err, os.Remove(files[0])); err != nil {
		t.Fatal(err)
	}
}

func overwrite(t *testing.T, path string, data []byte, position func(size int64) int64) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteAt(data, position(info.Size()))
	if err := errors.Join(err, file.Close()); err != nil {
		t.Fatal(err)
	}
}
