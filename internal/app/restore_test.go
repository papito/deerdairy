package app_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// backUp writes an entry and makes a backup.
func (a *testApp) backUp() backup.Backup {
	a.t.Helper()
	h := a.unlock()
	if _, err := h.Backups(a.t.Context()); err != nil { // otherwise the automatic backup could still find the new entry
		a.t.Fatal(err)
	}
	a.writeEntry(h)
	if err := h.BackUp(a.t.Context()); err != nil {
		a.t.Fatal(err)
	}
	a.Lock(app.ReasonLock)
	return must(a.BackupsIn(a.backupRoot()))[0]
}

// backUpAndChange returns a backup of the journal with one entry and a lock time of 10 minutes. After that, the journal has two
// entries and locks after 30 minutes.
func (a *testApp) backUpAndChange() backup.Backup {
	a.t.Helper()
	made := a.backUp()
	h := a.unlock()
	a.writeEntry(h)
	if err := h.Use(a.t.Context(), setLockTime(30)); err != nil {
		a.t.Fatal(err)
	}
	a.Lock(app.ReasonLock)
	return made
}

func (a *testApp) data() string { return filepath.Dir(a.folder) }

// expectUntouched makes sure that a restore changed nothing. The folder for journals that were set aside may be new, but is empty.
func (a *testApp) expectUntouched(before map[string]string) {
	a.t.Helper()
	after := a.allFiles()
	delete(after, "set-aside")
	if !mapsEqual(before, after) {
		a.t.Errorf("files before: %q, after: %q", namesOf(before), namesOf(after))
	}
	disktest.CheckNothingOpen(a.t, a.data())
}

func TestRestoredBackupIsUnlockedAndTheJournalIsSetAside(t *testing.T) {
	for name, test := range map[string]struct {
		withoutJournal, damaged bool
	}{
		"over a journal":        {},
		"without a journal":     {withoutJournal: true},
		"from a damaged backup": {damaged: true},
	} {
		t.Run(name, func(t *testing.T) {
			log := captureLog(t)
			a := appWithJournal(t)
			chosen := a.backUpAndChange()
			if test.withoutJournal {
				if err := os.RemoveAll(a.folder); err != nil {
					t.Fatal(err)
				}
			}
			if test.damaged {
				file := must(os.OpenFile(chosen.Paths().Database, os.O_RDWR, 0))
				_, err := file.WriteAt([]byte("damage"), must(file.Stat()).Size()-6)
				if err := errors.Join(err, file.Close()); err != nil {
					t.Fatal(err)
				}
			}
			a.change(48 * time.Hour)
			if err := os.Mkdir(filepath.Join(a.data(), "restoring"), 0o700); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(a.data(), "restoring", "journal.db"), "from a restore that was stopped")

			h, err := a.Restore(t.Context(), chosen, recoveryKey)
			if err != nil {
				t.Fatal(err)
			}
			entries := 0
			if err := h.Use(t.Context(), func(_ context.Context, j *journal.Journal) error {
				for _, err := range j.Entries() {
					if err != nil {
						return err
					}
					entries++
				}
				if damaged := j.Damage() != (journal.Damage{}); damaged != test.damaged || !test.damaged && (entries != 1 || j.Settings().LockAfterMinutes != 10) {
					t.Errorf("damaged: %v, %d entries, locks after %d minutes", damaged, entries, j.Settings().LockAfterMinutes)
				}
				return nil
			}); err != nil {
				t.Error(err)
			}
			if !test.damaged {
				a.expectBackups(h, a.backupRoot(), 1, false)
			}
			a.Lock(app.ReasonLock)
			if _, err := os.Stat(filepath.Join(a.data(), "restoring")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the temporary folder: %v", err)
			}
			disktest.CheckOnlyForUser(t, a.folder)
			if text := log(); !strings.Contains(text, `msg="restored a backup" took=`) || strings.Contains(text, a.data()) || strings.Contains(text, chosen.Made.Format("T15-04-05")) {
				t.Errorf("logged\n%s", text)
			}

			if test.withoutJournal {
				a.checkAside()
				return
			}
			day := a.now().Format(time.DateOnly)
			a.checkAside(day)
			a.switchTo(day)
			if got := a.lockTime(); got != 30 {
				t.Errorf("switched to a journal that locks after %d minutes", got)
			}
		})
	}
}

func TestFailedRestoreLeavesTheJournalInPlace(t *testing.T) {
	failingMove := func(number int) func(a *testApp, _ string) func() {
		return func(*testApp, string) func() {
			count := 0
			return app.ReplaceMoveFolder(func(from, to string) error {
				if count++; count == number {
					return errStop
				}
				return disk.MoveFolder(from, to)
			})
		}
	}
	readOnly := func(folder func(a *testApp) string) func(a *testApp, _ string) func() {
		return func(a *testApp, _ string) func() {
			disktest.SetRights(a.t, folder(a), disktest.ReadingOnly)
			return func() { disktest.SetRights(a.t, folder(a), disktest.AllRights) }
		}
	}
	for name, test := range map[string]struct {
		prepare func(a *testApp, database string) (undo func())
		secret  securestore.Secret
		want    error
	}{
		"wrong passphrase":               {secret: must(securestore.NewPassphrase("a loud passphrase")), want: securestore.ErrWrongSecret},
		"panic":                          {secret: securestore.RecoveryKey{}, want: errPanic},
		"missing backup":                 {prepare: func(a *testApp, database string) func() { return moveAway(a.t, database) }, want: backup.ErrMissing},
		"data folder without permission": {prepare: readOnly((*testApp).data), want: securestore.ErrNoPermission},
		"journal without permission":     {prepare: readOnly(func(a *testApp) string { return a.folder }), want: securestore.ErrNoPermission},
		"journal that cannot be moved":   {prepare: failingMove(1), want: errStop},
		"backup that cannot be moved":    {prepare: failingMove(2), want: errStop},
		"open journal": {prepare: func(a *testApp, _ string) func() {
			a.unlock()
			return func() { a.Lock(app.ReasonLock) }
		}, want: app.ErrJournalOpen},
	} {
		t.Run(name, func(t *testing.T) {
			log := captureLog(t)
			a := appWithJournal(t)
			chosen := a.backUpAndChange()
			before := a.allFiles()
			undo := func() {}
			if test.prepare != nil {
				undo = test.prepare(a, chosen.Paths().Database)
			}
			if test.secret == nil {
				test.secret = recoveryKey
			}
			err := catch(func() error {
				_, err := a.Restore(t.Context(), chosen, test.secret)
				return err
			})
			undo()
			if !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if text := log(); !errors.Is(test.want, errPanic) && !strings.Contains(text, `msg="did not restore a backup" error=`) || strings.Contains(text, "restored a backup") || strings.Contains(text, "did not unlock") {
				t.Errorf("logged\n%s", text)
			}
			a.expectUntouched(before)
			if got := a.lockTime(); got != 30 {
				t.Errorf("another journal is in use, which locks after %d minutes", got)
			}
		})
	}
}

func TestLockOrQuitDuringARestoreLeavesNothingHalfFinished(t *testing.T) {
	for name, test := range map[string]struct {
		stop func(a *testApp)
		want error
	}{
		"Lock": {func(a *testApp) { a.Lock(app.ReasonLock) }, app.ErrLocked},
		"Quit": {func(a *testApp) { a.Quit(app.ReasonQuit); a.Lock(app.ReasonQuit) }, app.ErrQuitting},
	} {
		for step := range 5 {
			t.Run(fmt.Sprintf("%s at step %d", name, step+1), func(t *testing.T) {
				inBubble(t, func(t *testing.T, a *testApp) {
					chosen := a.backUpAndChange()
					before := a.allFiles()
					reached, stopped, ended := make(chan struct{}), make(chan struct{}), make(chan struct{})
					pause := func() {
						close(reached)
						<-stopped
					}
					isMoving := step == 4
					if isMoving {
						moves := 0
						defer app.ReplaceMoveFolder(func(from, to string) error {
							if moves++; moves == 1 {
								pause()
							}
							return disk.MoveFolder(from, to)
						})()
					} else {
						atBackupStep(t, step+1, pause)
					}
					go func() {
						defer close(ended)
						if _, err := a.Restore(t.Context(), chosen, recoveryKey); !errors.Is(err, test.want) {
							t.Errorf("got %v, want %v", err, test.want)
						}
					}()
					<-reached
					test.stop(a)
					close(stopped)
					<-ended
					synctest.Wait()
					if !isMoving {
						a.expectUntouched(before)
						return
					}
					after := a.allFiles()
					database := filepath.Join("journal", "journal.db")
					aside := filepath.Join("set-aside", a.now().Format(time.DateOnly), "journal.db")
					if after[database] != string(must(os.ReadFile(chosen.Paths().Database))) || after[aside] != before[database] || after["restoring"] != "" {
						t.Errorf("files before: %q, after: %q", namesOf(before), namesOf(after))
					}
					disktest.CheckNothingOpen(t, a.data())
				})
			})
		}
	}
}

func TestOnlyOneOfSeveralRestoresAtOnceSucceeds(t *testing.T) {
	a := appWithJournal(t)
	first := a.backUpAndChange()
	a.change(24 * time.Hour) // a second backup on the same day would replace the first one
	second := a.backUp()
	type result struct {
		minutes int
		err     error
	}
	results := make(chan result, 6)
	for number := range cap(results) {
		go func() {
			chosen, minutes := first, 10
			if number%2 == 1 {
				chosen, minutes = second, 30
			}
			_, err := a.Restore(t.Context(), chosen, recoveryKey)
			results <- result{minutes, err}
		}()
	}
	restored := 0
	for range cap(results) {
		if r := <-results; r.err == nil {
			restored = r.minutes
		} else if !errors.Is(r.err, app.ErrJournalOpen) {
			t.Error(r.err)
		}
	}
	a.Lock(app.ReasonLock)
	if got := a.lockTime(); got != restored {
		t.Errorf("the journal locks after %d minutes, want %d", got, restored)
	}
	a.checkAside(a.now().Format(time.DateOnly))
}

func TestFolderInsideTheChosenOneHoldsTheSameBackups(t *testing.T) {
	a, outer := appWithJournal(t), t.TempDir()
	inner := filepath.Join(outer, "Deer Dairy backups")
	for _, chosen := range []string{outer, inner} {
		if err := a.SetBackupFolder(chosen); err != nil {
			t.Fatal(err)
		}
		if err := a.unlock().BackUp(t.Context()); err != nil {
			t.Fatal(err)
		}
		a.Lock(app.ReasonLock)
		a.change(24 * time.Hour)
	}
	for _, named := range []string{outer, inner} {
		if found, err := a.BackupsIn(named); err != nil || len(found) != 2 || filepath.Dir(filepath.Dir(found[0].Paths().Database)) != inner {
			t.Errorf("in %s: %v, %v", named, found, err)
		}
	}
}
