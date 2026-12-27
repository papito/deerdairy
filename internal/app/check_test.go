package app_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

func (a *testApp) checked(h *app.Handle) app.Checked {
	a.t.Helper()
	found, err := h.Checked(a.t.Context())
	if err != nil {
		a.t.Error(err)
	}
	return found
}

// spoil changes the content of a file, but not its size.
func spoil(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, make([]byte, len(read(t, path))), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMonthlyCheckGoesOnAfterLockingAndRestarting(t *testing.T) {
	log := captureLog(t)
	reads := regexp.MustCompile(`msg="(checked [a-z ]+)" files=(\d+) .*finished=(\w+)`)
	readSince := func(start int) (found []string) {
		for _, match := range reads.FindAllStringSubmatch(log()[start:], -1) {
			found = append(found, match[1]+" "+match[2]+" "+match[3])
		}
		slices.Sort(found)
		return found
	}
	inBubble(t, func(t *testing.T, a *testApp) {
		h := a.unlock()
		synctest.Wait()
		var photos []securestore.ID
		for size := range 5 {
			photos = append(photos, a.attach(h, size))
		}
		a.saveWith(h, photos...)
		if err := h.BackUp(t.Context()); err != nil {
			t.Fatal(err)
		}
		a.Lock(app.ReasonLock)
		a.change(31 * 24 * time.Hour)
		a.writeEntry(a.unlock()) // with the time of a backup, so that none is due later
		// A check rests for a millisecond after opening a file of the journal, and for another one after reading it or its copy.
		time.Sleep(4500 * time.Microsecond)
		start := len(log())
		a.Lock(app.ReasonLock)
		synctest.Wait()
		if got, want := readSince(start), []string{"checked copies of files 4 false", "checked files 2 false"}; !slices.Equal(got, want) {
			t.Errorf("until locking: %q, want %q", got, want)
		}

		a.Quit(app.ReasonQuit)
		a.App = must(app.Start(a.data(), a.now))
		go a.WatchTheTime()
		for _, step := range []struct {
			later time.Duration
			want  []string
		}{
			{0, []string{"checked copies of files 1 true", "checked files 3 true"}},
			{29 * 24 * time.Hour, nil},
			{2 * 24 * time.Hour, []string{"checked copies of files 5 true", "checked files 5 true"}},
		} {
			a.change(step.later)
			start := len(log())
			h := a.unlock()
			time.Sleep(time.Second)
			if got := readSince(start); !slices.Equal(got, step.want) {
				t.Errorf("%v later: %q, want %q", step.later, got, step.want)
			}
			if since := a.now().Sub(a.checked(h).Finished); step.want != nil && since > time.Second {
				t.Errorf("the last check was %v ago", since)
			}
			a.Lock(app.ReasonLock)
		}
	})
}

func TestDamagedPhotoIsListedAfterTheNextUnlock(t *testing.T) {
	const damaged, intact = 1001, 1002
	checkNow := func(t *testing.T, a *testApp, h *app.Handle) {
		if found, err := h.CheckNow(t.Context()); err != nil || found.Attachments != 1 || found.Database || a.now().Sub(found.Finished) > time.Second {
			t.Errorf("found %+v, %v", found, err)
		}
	}
	for name, test := range map[string]struct {
		isBackedUp bool
		damage     func(t *testing.T, path string)
		find       func(t *testing.T, a *testApp, h *app.Handle)
	}{
		"found by the monthly check": {true, spoil, func(t *testing.T, a *testApp, h *app.Handle) {
			a.Lock(app.ReasonLock)
			a.change(31 * 24 * time.Hour)
			a.unlock()
			time.Sleep(time.Second)
		}},
		"found by a check that was asked for": {true, spoil, checkNow},
		"because it cannot be opened":         {true, func(t *testing.T, path string) { disktest.SetRights(t, path, disktest.NoRights) }, checkNow},
		"found by a backup": {false, spoil, func(t *testing.T, _ *testApp, h *app.Handle) {
			if err := h.BackUp(t.Context()); !errors.Is(err, securestore.ErrDamaged) {
				t.Errorf("made a backup of a damaged photo: %v", err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T, a *testApp) {
				h := a.unlock()
				synctest.Wait()
				photo, other := a.attach(h, damaged), a.attach(h, intact)
				a.saveWith(h, photo, other)
				if test.isBackedUp {
					if err := h.BackUp(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
				path := attachmentWithSize(t, a.folder, damaged)
				test.damage(t, path)
				test.find(t, a, h)

				h = a.unlock() // in a second tab
				if found, _ := a.damageOf(h); found != (journal.Damage{}) || a.checked(h).Attachments != 1 {
					t.Errorf("before locking, the damage is %+v, and the check found %+v", found, a.checked(h))
				}
				a.writeEntry(h)
				a.Lock(app.ReasonLock)
				h = a.unlock()
				if found, entries := a.damageOf(h); found != (journal.Damage{Attachments: 1}) || entries != 2 || a.checked(h).Attachments != 0 {
					t.Errorf("after unlocking, the damage is %+v with %d entries, and the check found %+v", found, entries, a.checked(h))
				}

				disktest.SetRights(t, path, disktest.AllRights) // otherwise Windows refuses to set a copy of it aside
				if err := h.Repair(t.Context(), false); err != nil {
					t.Fatal(err)
				}
				for range 2 {
					if found, _ := a.damageOf(h); found != (journal.Damage{}) || a.checked(h).Attachments != 0 {
						t.Errorf("after the repair, the damage is %+v, and the check found %+v", found, a.checked(h))
					}
					if err := a.readAttachment(h, photo); (err == nil) != test.isBackedUp {
						t.Errorf("the photo: %v", err)
					}
					if err := a.readAttachment(h, other); err != nil {
						t.Errorf("the other photo: %v", err)
					}
					a.Lock(app.ReasonLock)
					h = a.unlock()
				}
			})
		})
	}
}

func TestCheckNowFindsDamageToTheOpenDatabase(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		h := a.unlock()
		a.writeEntry(h)
		a.writeEntry(h)
		if found, err := h.CheckNow(t.Context()); err != nil || found.Database || found.Attachments != 0 {
			t.Errorf("before the damage: %+v, %v", found, err)
		}
		file := must(os.OpenFile(a.database(), os.O_RDWR, 0))
		_, err := file.WriteAt(damages["one entry"].data, damages["one entry"].position)
		if err := errors.Join(err, file.Close()); err != nil {
			t.Fatal(err)
		}
		if found, err := h.CheckNow(t.Context()); err != nil || !found.Database || !a.checked(h).Database {
			t.Errorf("found %+v, %v", found, err)
		}
		a.writeEntry(h)
		a.Lock(app.ReasonLock)
		h = a.unlock()
		if damage, _ := a.damageOf(h); damage.Items != 1 || a.checked(h).Database {
			t.Errorf("after unlocking, the damage is %+v", damage)
		}
	})
}

func TestLockingStopsACheckThatWasAskedFor(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		h := a.unlock()
		a.attach(h, 10)
		a.at("2026-12-25")
		result := make(chan error, 1)
		if err := h.Use(t.Context(), func(context.Context, *journal.Journal) error {
			go a.Lock(app.ReasonLock)
			synctest.Wait()
			_, err := h.CheckNow(t.Context())
			result <- err
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := <-result; !errors.Is(err, app.ErrLocked) {
			t.Errorf("got %v", err)
		}
	})
}

func TestDamagedCopiesInTheBackupFolderAreNotDamageToTheJournal(t *testing.T) {
	const size = 1001
	for name, test := range map[string]struct {
		prepare func(t *testing.T, folder string)
		want    error
	}{
		"replaced": {func(*testing.T, string) {}, nil},
		"cannot be replaced": {func(t *testing.T, folder string) {
			disktest.SetRights(t, folder, disktest.ReadingOnly)
			t.Cleanup(func() { disktest.SetRights(t, folder, disktest.AllRights) })
		}, backup.ErrCopyUnusable},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T, a *testApp) {
				h := a.unlock()
				synctest.Wait()
				a.saveWith(h, a.attach(h, size))
				if err := h.BackUp(t.Context()); err != nil {
					t.Fatal(err)
				}
				a.Lock(app.ReasonLock)
				original, copied := attachmentWithSize(t, a.folder, size), attachmentWithSize(t, a.backupRoot(), size)
				spoil(t, copied)
				test.prepare(t, filepath.Dir(copied))
				a.change(31 * 24 * time.Hour)
				h = a.unlock()
				time.Sleep(time.Second)

				found, err := h.Backups(t.Context())
				if err != nil || !errors.Is(found.Problem, test.want) {
					t.Errorf("the problem with the backups is %v, %v, want %v", found.Problem, err, test.want)
				}
				if isIntact := read(t, copied) == read(t, original); isIntact != (test.want == nil) {
					t.Errorf("the copy is intact: %v", isIntact)
				}
				if damage, _ := a.damageOf(h); damage != (journal.Damage{}) || a.checked(h).Attachments != 0 {
					t.Errorf("the damage is %+v, and the check found %+v", damage, a.checked(h))
				}
			})
		})
	}
}
