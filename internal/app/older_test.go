package app_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// addOlderCopies chooses a backup folder, and makes copies of the journal that all have the same entry: a backup in the data folder, two
// backups in the chosen folder, and a journal that was set aside. It returns the chosen folder.
func (a *testApp) addOlderCopies() (drive string) {
	a.t.Helper()
	drive = filepath.Join(a.t.TempDir(), "drive")
	a.backUp()
	if err := errors.Join(os.Mkdir(drive, 0o700), a.SetBackupFolder(drive)); err != nil {
		a.t.Fatal(err)
	}
	for range 2 {
		a.change(24 * time.Hour)
		a.backUp()
	}
	if _, err := a.Restore(a.t.Context(), must(a.BackupsIn(drive))[0], recoveryKey, false); err != nil {
		a.t.Fatal(err)
	}
	a.Lock(app.ReasonLock)
	return drive
}

// deleteEntries deletes every entry for good.
func (a *testApp) deleteEntries(h *app.Handle) {
	a.t.Helper()
	if err := h.Use(a.t.Context(), func(ctx context.Context, j *journal.Journal) error {
		for entry, err := range j.Entries(ctx, journal.Range{}) {
			id := entry.Reveal().ID
			if err := errors.Join(err, j.Delete(ctx, id, a.now()), j.DeleteForGood(ctx, id, a.now())); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		a.t.Fatal(err)
	}
}

// databasesIn opens every database in a folder with the recovery key, and tells which of them have an entry. It returns the paths of
// the others that it cannot open.
func databasesIn(t *testing.T, folder string) (hasEntry map[string]bool, closed []string) {
	t.Helper()
	hasEntry = make(map[string]bool)
	for name, content := range filesIn(t, folder) {
		if !strings.HasPrefix(content, "SQLite format 3") {
			continue
		}
		copied, err := securestore.OpenCopy(t.Context(), securestore.Paths{Database: filepath.Join(folder, name), Attachments: t.TempDir()}, recoveryKey, journal.ContentVersion)
		if err != nil {
			closed = append(closed, name)
			continue
		}
		hasEntry[name] = false
		for record, err := range copied.Records() {
			if err != nil {
				t.Error(err)
			}
			if strings.Contains(string(record.Content()), "The deer came down") {
				hasEntry[name] = true
			}
		}
		if err := copied.Close(); err != nil {
			t.Error(err)
		}
	}
	slices.Sort(closed)
	return hasEntry, closed
}

func TestDeletedTextIsInNoBackupOrCopyOfTheJournal(t *testing.T) {
	log := captureLog(t)
	a := appWithJournal(t)
	a.setAside()
	h := must(a.CreateJournal(t.Context(), chosen, nil)) // another journal, which the recovery key does not open
	a.writeEntry(h)
	if err := h.BackUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.Lock(app.ReasonLock)
	a.switchTo(must(a.JournalsAside())[0])
	a.change(24 * time.Hour)
	drive := a.addOlderCopies()
	unreadable := a.aside("2020-01-01")
	if err := os.Mkdir(unreadable, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(unreadable, "journal.db"), "not a database")
	for _, leftover := range []string{"repairing", "restoring", "deleting"} { // from a crash
		if err := os.CopyFS(filepath.Join(a.data(), leftover), os.DirFS(a.folder)); err != nil {
			t.Fatal(err)
		}
	}
	h = a.unlock()
	a.deleteEntries(h)

	before, others := databasesIn(t, a.data())
	onDrive, _ := databasesIn(t, drive)
	if count := func(found map[string]bool) (count int) {
		for _, has := range found {
			if has {
				count++
			}
		}
		return count
	}; count(before) != 5 || count(onDrive) != 2 || len(others) != 2 {
		t.Fatalf("before, the text is in %v and %v, and %q belong to the other journal", before, onDrive, others)
	}
	files := a.allFiles()
	if found, err := h.OlderCopies(t.Context()); err != nil || found != (app.OlderCopies{Backups: 3, SetAside: 2, Unidentified: 1}) {
		t.Errorf("found %+v, %v", found, err)
	}

	if err := h.DeleteOlderCopies(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.Lock(app.ReasonLock)
	made := must(a.BackupsIn(drive))
	if len(made) != 1 {
		t.Fatalf("left %d backups", len(made))
	}
	left, othersLeft := databasesIn(t, a.data())
	if want := map[string]bool{filepath.Join("journal", "journal.db"): false}; !maps.Equal(left, want) {
		t.Errorf("the data folder has %v, want %v", left, want)
	}
	left, _ = databasesIn(t, drive)
	if want := map[string]bool{must(filepath.Rel(drive, made[0].Paths().Database)): false}; !maps.Equal(left, want) {
		t.Errorf("the drive has %v, want %v", left, want)
	}
	after := a.allFiles()
	for _, name := range append(othersLeft, must(filepath.Rel(a.data(), filepath.Join(unreadable, "journal.db")))) {
		if after[name] != files[name] || files[name] == "" {
			t.Errorf("%s has changed", name)
		}
	}
	if !slices.Equal(others, othersLeft) {
		t.Errorf("of the other journal, %q are left, want %q", othersLeft, others)
	}
	if text := log(); !strings.Contains(text, `msg="deleted older copies of the journal" setAside=1`) || !strings.Contains(text, `msg="made a backup"`) || strings.Contains(text, a.data()) || strings.Contains(text, drive) {
		t.Errorf("logged\n%s", text)
	}
}

func TestNoOlderCopyIsDeletedAfterAFailure(t *testing.T) {
	for name, test := range map[string]struct {
		prepare func(a *testApp, drive string) (undo func())
		want    error
	}{
		"because the drive is not connected": {func(a *testApp, drive string) func() { return moveAway(a.t, drive) }, app.ErrBackupFolderMissing},
		"because nothing can be written to the drive": {func(a *testApp, drive string) func() {
			folder := filepath.Dir(must(a.BackupsIn(drive))[0].Paths().Database)
			disktest.SetRights(a.t, folder, disktest.ReadingOnly)
			return func() { disktest.SetRights(a.t, folder, disktest.AllRights) }
		}, securestore.ErrNoPermission},
		"because unused attachments cannot be removed": {func(a *testApp, _ string) func() {
			folder := filepath.Join(a.folder, "attachments")
			disktest.SetRights(a.t, folder, disktest.NoRights)
			return func() { disktest.SetRights(a.t, folder, disktest.AllRights) }
		}, securestore.ErrNoPermission},
		"because the new backup cannot be read back": {func(a *testApp, drive string) func() {
			folder := filepath.Dir(must(a.BackupsIn(drive))[0].Paths().Database)
			atBackupStep(a.t, 2, func() {
				unchecked := must(filepath.Glob(filepath.Join(folder, "*.tmp")))
				if err := os.Truncate(unchecked[0], 10_000); err != nil {
					a.t.Error(err)
				}
			})
			return func() {}
		}, backup.ErrDamaged},
	} {
		t.Run(name, func(t *testing.T) {
			a := appWithJournal(t)
			drive := a.addOlderCopies()
			h := a.unlock()
			before, onDrive := a.allFiles(), filesIn(t, drive)
			undo := test.prepare(a, drive)
			err := h.DeleteOlderCopies(t.Context())
			undo()
			if !errors.Is(err, test.want) || errors.Is(err, backup.ErrNotAllDeleted) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if after := a.allFiles(); !mapsEqual(before, after) {
				t.Errorf("files before: %q, after: %q", namesOf(before), namesOf(after))
			}
			if after := filesIn(t, drive); !mapsEqual(onDrive, after) {
				t.Errorf("on the drive before: %q, after: %q", namesOf(onDrive), namesOf(after))
			}
			a.Lock(app.ReasonLock)
		})
	}
}

func TestLockOrQuitWhileOlderCopiesAreDeletedLeavesThemOrTheNewBackup(t *testing.T) {
	for name, test := range map[string]struct {
		stop  func(a *testApp)
		again bool // the app can be used after that
	}{
		"Lock": {func(a *testApp) { a.Lock(app.ReasonLock) }, true},
		"Quit": {func(a *testApp) { a.Quit(app.ReasonQuit); a.Lock(app.ReasonQuit) }, false},
	} {
		for step, state := range []string{"before the copy", "before the copy is checked", "after the check", "after the new backup", "after the first deletion"} {
			t.Run(fmt.Sprintf("%s %s", name, state), func(t *testing.T) {
				inBubble(t, func(t *testing.T, a *testApp) {
					drive := a.addOlderCopies()
					older := append(must(a.BackupsIn(drive)), must(a.BackupsIn(a.backupRoot()))...)
					h := a.unlock()
					reached, stopped, ended := make(chan struct{}), make(chan struct{}), make(chan struct{})
					atBackupStep(t, step+1, func() {
						close(reached)
						<-stopped
					})
					go func() {
						defer close(ended)
						if err := h.DeleteOlderCopies(t.Context()); !errors.Is(err, app.ErrLocked) {
							t.Errorf("got %v", err)
						}
					}()
					<-reached
					test.stop(a)
					// A restore can begin as soon as the journal is locked.
					restoring := filepath.Join(a.data(), "restoring")
					if err := os.Mkdir(restoring, 0o700); err != nil {
						t.Fatal(err)
					}
					close(stopped)
					<-ended
					synctest.Wait()
					left := append(must(a.BackupsIn(drive)), must(a.BackupsIn(a.backupRoot()))...)
					if isMade := !slices.Contains(older, left[0]); isMade != (step >= 2) || !isMade && !slices.Equal(left, older) {
						t.Errorf("left %v, and before %v", left, older)
					}
					a.checkAside(a.now().Format(time.DateOnly))
					if _, err := os.Stat(restoring); err != nil {
						t.Errorf("the folder of a restore: %v", err)
					}
					disktest.CheckNothingOpen(t, a.data())
					if !test.again {
						return
					}
					a.change(time.Minute) // the name of the new backup must be free
					h = a.unlock()
					if err := h.DeleteOlderCopies(t.Context()); err != nil {
						t.Error(err)
					}
					a.expectBackups(h, filepath.Join(drive, "Deer Dairy backups"), 1, false)
					if found, err := h.OlderCopies(t.Context()); err != nil || found != (app.OlderCopies{Backups: 1}) {
						t.Errorf("when done again, left %+v, %v", found, err)
					}
				})
			})
		}
	}
}

func TestCopyThatIsLeftIsReported(t *testing.T) {
	for name, test := range map[string]struct {
		prepare func(a *testApp) (undo func())
		want    error
	}{
		"because it cannot be moved": {func(*testApp) func() {
			return app.ReplaceMoveFolder(func(string, string) error { return disk.ErrInUse })
		}, disk.ErrInUse},
		"because it cannot be deleted after it was moved": {func(a *testApp) func() {
			moved := ""
			restore := app.ReplaceMoveFolder(func(from, to string) error {
				moved = to
				err := disk.MoveFolder(from, to)
				disktest.SetRights(a.t, to, disktest.ReadingOnly)
				return err
			})
			return func() {
				restore()
				disktest.SetRights(a.t, moved, disktest.AllRights)
			}
		}, fs.ErrPermission},
		"because it cannot be read": {func(a *testApp) func() {
			database := filepath.Join(a.aside(must(a.JournalsAside())[0]), "journal.db")
			disktest.SetRights(a.t, database, disktest.NoRights)
			return func() { disktest.SetRights(a.t, database, disktest.AllRights) }
		}, securestore.ErrNoPermission},
	} {
		t.Run(name, func(t *testing.T) {
			a := appWithJournal(t)
			a.addOlderCopies()
			h := a.unlock()
			undo := test.prepare(a)
			err := h.DeleteOlderCopies(t.Context())
			undo()
			if !errors.Is(err, backup.ErrNotAllDeleted) || !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			for _, want := range []app.OlderCopies{{Backups: 1, SetAside: 1}, {Backups: 1}} {
				if found, err := h.OlderCopies(t.Context()); err != nil || found != want {
					t.Errorf("found %+v, %v, want %+v", found, err, want)
				}
				if err := h.DeleteOlderCopies(t.Context()); err != nil {
					t.Error(err)
				}
			}
			a.Lock(app.ReasonLock)
		})
	}
}

func TestCopyWhoseDeletionWasStoppedIsGoneAfterTheNextStart(t *testing.T) {
	if h, second := unlockAndStopAtStep(t); second {
		if err := h.DeleteOlderCopies(t.Context()); err != nil {
			t.Fatal(err)
		}
		return
	}
	if testing.Short() {
		t.Skip("starts a process for each step")
	}
	for step, finished := 1, false; !finished; step++ {
		a := appWithJournal(t)
		a.change(-time.Hour) // the second process uses the real time, and the backup must not be from after that
		h, err := a.Restore(t.Context(), a.backUp(), recoveryKey, false)
		if err != nil {
			t.Fatal(err)
		}
		a.deleteEntries(h)
		a.Lock(app.ReasonLock)
		finished = a.runUntilStep(step)

		a.change(2 * time.Hour)
		next := &testApp{must(app.Start(a.data(), a.now)), a.clock, t, a.folder}
		if left := next.allFiles()["deleting"]; left != "" {
			t.Errorf("step %d: the copy that was being deleted is still there", step)
		}
		if err := next.unlock().DeleteOlderCopies(t.Context()); err != nil {
			t.Error(err)
		}
		next.Lock(app.ReasonLock)
		if left, _ := databasesIn(t, a.data()); len(left) != 2 || slices.Contains(slices.Collect(maps.Values(left)), true) {
			t.Errorf("step %d: in the end, the deleted text is in %v", step, left)
		}
	}
}
