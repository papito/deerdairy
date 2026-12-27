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
	_ "unsafe" // for go:linkname

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// This is a variable of backup that its own tests replace too.
//
//go:linkname backupStep github.com/papito/deerdairy/internal/backup.atStep
var backupStep func()

// atBackupStep calls a function once, at a step of the next backup.
func atBackupStep(t *testing.T, step int, do func()) {
	t.Helper()
	backupStep = func() {
		if step--; step == 0 {
			do()
		}
	}
	t.Cleanup(func() { backupStep = func() {} })
}

// This is a variable of securestore that its own tests replace too.
//
//go:linkname storeStep github.com/papito/deerdairy/internal/securestore.atStep
var storeStep func()

// stallNextBackup stops the next backup when its file is made on the drive, but still empty, until connected is closed.
func stallNextBackup(t *testing.T) (reached, connected chan struct{}) {
	t.Helper()
	reached, connected = make(chan struct{}), make(chan struct{})
	atBackupStep(t, 1, func() {
		step := 0
		storeStep = func() {
			if step++; step == 3 {
				storeStep = func() {}
				close(reached)
				<-connected
			}
		}
	})
	t.Cleanup(func() { storeStep = func() {} })
	return reached, connected
}

func (a *testApp) backupRoot() string { return filepath.Join(filepath.Dir(a.folder), "backups") }

func TestBackupGoesToTheChosenFolderOrTheDataFolder(t *testing.T) {
	for name, test := range map[string]struct {
		chosen string // by the writer, in a temporary folder
		want   error
	}{
		"to the data folder":                           {},
		"to a chosen folder":                           {chosen: private + " 100% & more #1 日記"},
		"to a chosen folder that is missing":           {chosen: private, want: app.ErrBackupFolderMissing},
		"to a missing folder named Deer Dairy backups": {chosen: "Deer Dairy backups", want: app.ErrBackupFolderMissing},
	} {
		t.Run(name, func(t *testing.T) {
			log := captureLog(t)
			a := appWithJournal(t)
			root := a.backupRoot()
			if test.chosen != "" {
				folder := filepath.Join(t.TempDir(), test.chosen)
				if err := errors.Join(os.Mkdir(folder, 0o700), a.SetBackupFolder(folder)); err != nil {
					t.Fatal(err)
				}
				if test.want != nil {
					if err := os.Remove(folder); err != nil {
						t.Fatal(err)
					}
				}
				root = filepath.Join(folder, "Deer Dairy backups")
			}
			id, err := a.InspectJournal(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			if err := a.unlock().BackUp(t.Context()); !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
			a.Lock(app.ReasonLock)
			event := `msg="made a backup" took=`
			if test.want != nil {
				event = `msg="did not make a backup" error="the backup folder is missing"`
			}
			if text := log(); !strings.Contains(text, event) || strings.Contains(text, private) {
				t.Errorf("want %q and no path:\n%s", event, text)
			}
			listed, err := backup.List(root)
			if err != nil || test.want != nil {
				if listed != nil || err != nil {
					t.Errorf("listed %d backups, %v", len(listed), err)
				}
				return
			}
			if len(listed) != 1 || listed[0].Journal != id || a.now().Sub(listed[0].Made).Abs() > time.Minute {
				t.Errorf("listed %v, want one backup of %v", listed, id)
			}
		})
	}
}

// writeEntry adds an entry, a minute later.
func (a *testApp) writeEntry(h *app.Handle) {
	a.t.Helper()
	a.change(time.Minute)
	text := "The deer came down to the fence."
	if err := h.Use(a.t.Context(), func(ctx context.Context, j *journal.Journal) error {
		_, err := j.Save(ctx, journal.Save{Entry: securestore.NewID(), Session: securestore.NewID(), Number: 1, Text: securestore.Hide(&text), Date: "2026-12-26"}, a.now())
		return err
	}); err != nil {
		a.t.Error(err)
	}
}

// awaitBackup waits until the backup after unlocking has succeeded or failed.
func (a *testApp) awaitBackup(h *app.Handle) app.Backups {
	a.t.Helper()
	for {
		if found, err := h.Backups(a.t.Context()); err != nil {
			a.t.Fatal(err)
		} else if !found.Running {
			return found
		}
	}
}

func (a *testApp) expectBackups(h *app.Handle, root string, count int, overdue bool) {
	a.t.Helper()
	found := a.awaitBackup(h)
	listed, err := backup.List(root)
	if err != nil || len(listed) != count || found.Overdue != overdue {
		a.t.Errorf("%d backups, overdue: %v, %v, want %d, %v", len(listed), found.Overdue, err, count, overdue)
	}
	if len(listed) > 0 && (found.Last.Before(listed[0].Made) || found.Last.Sub(listed[0].Made) >= time.Second) {
		a.t.Errorf("the last backup is from %v, want %v", found.Last, listed[0].Made)
	}
}

func TestDaysWithoutWritingAddNoBackup(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		const day = 24 * time.Hour
		later := func(duration time.Duration) *app.Handle {
			a.Lock(app.ReasonLock)
			a.change(duration)
			return a.unlock()
		}
		a.at("2026-12-25")
		a.setAside()
		h := must(a.CreateJournal(t.Context(), chosen, &recoveryKey))
		a.expectBackups(h, a.backupRoot(), 1, false)
		for range 10 {
			h = later(day + time.Second)
			a.expectBackups(h, a.backupRoot(), 1, false)
		}
		a.writeEntry(h)
		a.expectBackups(h, a.backupRoot(), 1, true)
		h = later(0)
		a.expectBackups(h, a.backupRoot(), 2, false)

		a.writeEntry(h)
		a.expectBackups(later(day-time.Minute), a.backupRoot(), 2, false)
		for range 2 {
			a.expectBackups(later(time.Second), a.backupRoot(), 3, false)
		}
	})
}

func TestBackupsGoOnAfterTheClockWasWrong(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		drive := filepath.Join(t.TempDir(), "drive")
		if err := errors.Join(os.Mkdir(drive, 0o700), a.SetBackupFolder(drive)); err != nil {
			t.Fatal(err)
		}
		a.at("2028-12-26")
		if err := a.unlock().BackUp(t.Context()); err != nil {
			t.Fatal(err)
		}
		a.Lock(app.ReasonLock)

		a.at("2026-12-26")
		if err := os.RemoveAll(drive); err != nil {
			t.Fatal(err)
		}
		h, root := a.unlock(), filepath.Join(drive, "Deer Dairy backups")
		a.writeEntry(h)
		a.expectBackups(h, root, 0, true)
		a.Lock(app.ReasonLock)
		if err := os.Mkdir(drive, 0o700); err != nil {
			t.Fatal(err)
		}
		a.expectBackups(a.unlock(), root, 1, false)
	})
}

func TestBackupsGoOnAfterARepair(t *testing.T) {
	for name := range damages {
		for day, isOverdue := range map[string]bool{"2026-12-26": false, "2027-01-01": true} { // the last backup is from 2026-12-24
			t.Run(name+", on "+day, func(t *testing.T) {
				inBubble(t, func(t *testing.T, a *testApp) {
					drive := filepath.Join(t.TempDir(), "drive")
					if err := errors.Join(os.Mkdir(drive, 0o700), a.SetBackupFolder(drive), os.Remove(drive)); err != nil {
						t.Fatal(err)
					}
					a.damage(name)
					if err := a.unlock().Repair(t.Context(), false); err != nil {
						t.Fatal(err)
					}
					a.Lock(app.ReasonLock)

					a.at(day)
					root := filepath.Join(drive, "Deer Dairy backups")
					a.expectBackups(a.unlock(), root, 0, isOverdue)
					a.Lock(app.ReasonLock)
					if err := os.Mkdir(drive, 0o700); err != nil {
						t.Fatal(err)
					}
					a.expectBackups(a.unlock(), root, 1, false)
				})
			})
		}
	}
}

func TestUnpluggedDriveBlocksNothingAndLeadsToAWarning(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		drive := filepath.Join(t.TempDir(), "drive")
		root := filepath.Join(drive, "Deer Dairy backups")
		if err := errors.Join(os.Mkdir(drive, 0o700), a.SetBackupFolder(drive)); err != nil {
			t.Fatal(err)
		}
		a.at("2026-12-24") // the day of the last backup
		h := a.unlock()
		a.writeEntry(h)
		a.expectBackups(h, root, 0, false)
		a.Lock(app.ReasonLock)

		reached, connected := stallNextBackup(t)
		a.at("2026-12-26")
		h, start := a.unlock(), time.Now()
		<-reached
		a.writeEntry(h)
		if took := time.Since(start); took != 0 {
			t.Errorf("writing had to wait for %v", took)
		}
		if found, err := h.Backups(t.Context()); err != nil || !found.Running || found.Folder != drive || found.Last.IsZero() || found.Overdue {
			t.Errorf("during the backup, the settings show %+v, %v", found, err)
		}
		start = time.Now()
		a.Lock(app.ReasonLock)
		if took := time.Since(start); took > time.Second { // what locking gives to anything that is running
			t.Errorf("locking had to wait for %v", took)
		}
		close(connected)
		synctest.Wait()
		if err := os.RemoveAll(drive); err != nil {
			t.Fatal(err)
		}
		h = a.unlock()
		a.expectBackups(h, root, 0, false)
		for i, day := range []string{"2026-12-31", "2027-01-01"} { // the first is exactly a week after the last backup
			a.Lock(app.ReasonLock)
			a.at(day)
			h = a.unlock()
			a.expectBackups(h, root, 0, i > 0)
		}
		if _, err := os.Stat(drive); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the folder of the missing drive: %v", err)
		}
		if listed, err := backup.List(a.backupRoot()); listed != nil || err != nil {
			t.Errorf("made %d backups in the data folder, %v", len(listed), err)
		}

		if err := os.Mkdir(drive, 0o700); err != nil {
			t.Fatal(err)
		}
		if again := a.unlock(); again != h { // in a second tab
			t.Error("got another handle")
		}
		a.expectBackups(h, root, 0, true)
		a.Lock(app.ReasonLock)
		a.expectBackups(a.unlock(), root, 1, false)
	})
}

func TestLockOrQuitDuringABackupLeavesNoFile(t *testing.T) {
	stops := map[string]func(a *testApp){
		"Lock": func(a *testApp) { a.Lock(app.ReasonLock) },
		"Quit": func(a *testApp) { a.Quit(app.ReasonQuit); a.Lock(app.ReasonQuit) },
	}
	starts := map[string]func(a *testApp, h *app.Handle){
		"backup that was asked for": func(a *testApp, h *app.Handle) {
			go func() {
				if err := h.BackUp(a.t.Context()); !errors.Is(err, app.ErrLocked) {
					a.t.Errorf("got %v", err)
				}
			}()
		},
		"automatic backup": func(a *testApp, h *app.Handle) {
			a.at("2026-12-24") // the day of the last backup
			a.writeEntry(h)
			a.Lock(app.ReasonLock)
			a.at("2026-12-26")
			h = a.unlock()
			go func() {
				if _, err := h.Backups(a.t.Context()); !errors.Is(err, app.ErrLocked) {
					a.t.Errorf("got %v", err)
				}
			}()
		},
	}
	for name, stop := range stops {
		for kind, start := range starts {
			for step, state := range []string{"before the copy", "before the copy is checked"} {
				t.Run(fmt.Sprintf("%s during the %s, %s", name, kind, state), func(t *testing.T) {
					inBubble(t, func(t *testing.T, a *testApp) {
						h := a.unlock()
						reached, locked := make(chan struct{}), make(chan struct{})
						atBackupStep(t, step+1, func() {
							close(reached)
							<-locked
						})
						start(a, h)
						<-reached
						stop(a)
						close(locked)
						synctest.Wait()
						for name, content := range a.allFiles() {
							if strings.HasPrefix(name, "backups") && content != "a folder" {
								t.Errorf("left %s", name)
							}
						}
						disktest.CheckNothingOpen(t, a.backupRoot())
						a.checkUnlocksUnlessQuitting()
						a.checkNothingOpen()
					})
				})
			}
		}
	}
}
