package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// These overwrite a part of a journal that has two entries.
var damages = map[string]struct {
	data     []byte
	position int64
	want     journal.Damage
}{
	"one entry":             {[]byte("damage"), 6*32768 - 300, journal.Damage{Items: 1}},
	"the protected summary": {[]byte("damage"), 4*32768 - 6, journal.Damage{Structure: true, Summary: true}},
	"a broken database":     {make([]byte, 4096), 4 * 32768, journal.Damage{Structure: true}},
}

// appWithDamage also returns the content of the damaged database.
func appWithDamage(t *testing.T, name string) (a *testApp, database string) {
	t.Helper()
	a = appWithJournal(t)
	a.damage(name)
	return a, read(t, a.database())
}

func (a *testApp) database() string { return filepath.Join(a.folder, "journal.db") }

func (a *testApp) damage(name string) {
	a.t.Helper()
	h := a.unlock()
	a.writeEntry(h)
	a.writeEntry(h)
	a.Lock(app.ReasonLock)
	file := must(os.OpenFile(a.database(), os.O_RDWR, 0))
	_, err := file.WriteAt(damages[name].data, damages[name].position)
	if err := errors.Join(err, file.Close()); err != nil {
		a.t.Fatal(err)
	}
}

func (a *testApp) damageOf(h *app.Handle) (found journal.Damage, entries int) {
	a.t.Helper()
	if err := h.Use(a.t.Context(), func(ctx context.Context, j *journal.Journal) error {
		found = j.Damage()
		for _, err := range j.Entries(ctx, journal.Range{}) {
			if err != nil {
				return err
			}
			entries++
		}
		return nil
	}); err != nil {
		a.t.Error(err)
	}
	return found, entries
}

func TestRepairedJournalCanBeChangedAndItsCopyIsSetAside(t *testing.T) {
	for name, damage := range damages {
		t.Run(name, func(t *testing.T) {
			log := captureLog(t)
			a, damaged := appWithDamage(t, name)
			write(t, filepath.Join(a.folder, "attachments", "0123"), "an attachment")
			h := a.unlock()
			before, entries := a.damageOf(h)
			if before != damage.want || entries != 2-damage.want.Items {
				t.Fatalf("the damage is %+v, with %d entries", before, entries)
			}
			for range 2 { // the second time, there is nothing left to do
				if err := h.Repair(t.Context(), false); err != nil {
					t.Fatal(err)
				}
			}
			a.writeEntry(h)
			a.Lock(app.ReasonLock)
			if after, found := a.damageOf(a.unlock()); after != (journal.Damage{}) || found != entries+1 {
				t.Errorf("after the repair, the damage is %+v, with %d entries", after, found)
			}
			a.Lock(app.ReasonLock)
			if text := log(); !strings.Contains(text, `msg="set a copy of the damaged journal aside"`) || !strings.Contains(text, `msg="repaired the journal"`) || strings.Contains(text, a.data()) {
				t.Errorf("logged\n%s", text)
			}

			day := a.now().Format(time.DateOnly)
			a.checkAside(day)
			disktest.CheckOnlyForUser(t, a.aside(day))
			if a.allFiles()["repairing"] != "" || read(t, filepath.Join(a.aside(day), "journal.db")) != damaged {
				t.Error("the copy is not the journal as it was")
			}
			a.switchTo(day)
			if got := read(t, filepath.Join(a.folder, "attachments", "0123")); got != "an attachment" {
				t.Errorf("the attachment is %q", got)
			}
			h = a.unlock()
			if again, found := a.damageOf(h); again != before || found != entries {
				t.Errorf("the damage of the copy is %+v, with %d entries", again, found)
			}
			if err := h.Repair(t.Context(), false); err != nil {
				t.Error(err)
			}
			a.writeEntry(h)
			a.Lock(app.ReasonLock)
			a.checkAside(day+" (2)", day)
		})
	}
}

func TestSeveralRepairsAtOnceSetOneCopyAside(t *testing.T) {
	a, _ := appWithDamage(t, "one entry")
	h := a.unlock()
	var running sync.WaitGroup
	for range 5 {
		running.Go(func() {
			if err := h.Repair(t.Context(), false); err != nil {
				t.Error(err)
			}
		})
	}
	running.Wait()
	a.Lock(app.ReasonLock)
	a.checkAside(a.now().Format(time.DateOnly))
}

// expectOldOrNew makes sure that the journal is either still damaged and unchanged, or repaired with a copy set aside. It returns
// whether it is repaired.
func (a *testApp) expectOldOrNew(damaged string) (repaired bool) {
	a.t.Helper()
	aside := must(a.JournalsAside())
	for _, name := range aside {
		if read(a.t, filepath.Join(a.aside(name), "journal.db")) != damaged {
			a.t.Errorf("the copy %q is not the journal as it was", name)
		}
	}
	if files := a.allFiles(); files["repairing"] != "" {
		a.t.Errorf("the temporary folder is left: %q", namesOf(files))
	}
	before := read(a.t, a.database())
	h := a.unlock()
	damage, _ := a.damageOf(h)
	if repaired = damage == (journal.Damage{}); repaired && len(aside) == 0 || !repaired && before != damaged {
		a.t.Errorf("the damage is %+v, and these were set aside: %q", damage, aside)
	}
	if err := h.Repair(a.t.Context(), false); err != nil {
		a.t.Error(err)
	}
	a.writeEntry(h)
	a.Lock(app.ReasonLock)
	return repaired
}

func TestLockOrQuitDuringARepairLeavesTheOldOrTheNewState(t *testing.T) {
	for name, stop := range map[string]func(a *testApp){
		"Lock": func(a *testApp) { a.Lock(app.ReasonLock) },
		"Quit": func(a *testApp) { a.Quit(app.ReasonQuit); a.Lock(app.ReasonQuit) },
	} {
		states := make(map[bool]int)
		for step, finished := 1, false; !finished; step++ {
			t.Run(fmt.Sprintf("%s at step %d", name, step), func(t *testing.T) {
				inBubble(t, func(t *testing.T, a *testApp) {
					a.damage("a broken database")
					damaged := read(t, a.database())
					h, left := a.unlock(), step
					finished = true
					atStep(t, func() {
						if left--; left == 0 {
							finished = false
							go stop(a)
							<-h.End()
						}
					})
					err := h.Repair(t.Context(), false)
					atStep(t, func() {})
					a.Lock(app.ReasonLock)
					synctest.Wait()
					disktest.CheckNothingOpen(t, a.data())
					next := &testApp{must(app.Start(a.data(), a.now)), a.clock, t, a.folder}
					if err != nil && len(must(next.JournalsAside())) > 0 {
						t.Errorf("%v, but the copy is still there", err)
					}
					repaired := next.expectOldOrNew(damaged)
					if repaired != (err == nil) || err != nil && !errors.Is(err, app.ErrLocked) {
						t.Errorf("repaired: %v, %v", repaired, err)
					}
					states[repaired]++
				})
			})
		}
		if states[false] < 5 || states[true] < 2 { // the last one was not stopped
			t.Errorf("%s: %d states before the repair, %d after it", name, states[false], states[true])
		}
	}
}

// atStep calls a function at each step of writing a journal, and before and after each folder is moved.
func atStep(t *testing.T, do func()) {
	t.Helper()
	storeStep = do
	restore := app.ReplaceMoveFolder(func(from, to string) error {
		do()
		err := disk.MoveFolder(from, to)
		do()
		return err
	})
	t.Cleanup(func() {
		storeStep = func() {}
		restore()
	})
}

const (
	folderVariable  = "APP_TEST_FOLDER"
	stepVariable    = "APP_TEST_STEP"
	keyVariable     = "APP_TEST_KEY"
	stoppingMessage = "stopping now"
)

// unlockAndStopAtStep tells whether this is the second process of a test that starts itself again. There, it unlocks the journal, and
// makes the process stop at the step that the test chose, without any chance to clean up, as in a crash.
func unlockAndStopAtStep(t *testing.T) (h *app.Handle, isSecond bool) {
	t.Helper()
	folder, isSecond := os.LookupEnv(folderVariable)
	if !isSecond {
		return nil, false
	}
	left, key := must(strconv.Atoi(os.Getenv(stepVariable))), must(securestore.ParseRecoveryKey(os.Getenv(keyVariable)))
	h, err := must(app.Start(folder, time.Now)).Unlock(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	atStep(t, func() {
		if left--; left == 0 {
			fmt.Println(stoppingMessage)
			if err := must(os.FindProcess(os.Getpid())).Kill(); err != nil {
				panic(err)
			}
			select {}
		}
	})
	return h, true
}

// runUntilStep runs the current test in a second process. It returns true if the process has ended before that step.
func (a *testApp) runUntilStep(step int) (finished bool) {
	a.t.Helper()
	command := exec.CommandContext(a.t.Context(), must(os.Executable()), "-test.run", "^"+a.t.Name()+"$")
	command.Env = append(os.Environ(), folderVariable+"="+a.data(), stepVariable+"="+strconv.Itoa(step), keyVariable+"="+recoveryKey.Reveal())
	output, err := command.CombinedOutput()
	if err != nil && !bytes.Contains(output, []byte(stoppingMessage)) {
		a.t.Fatalf("step %d: %v\n%s", step, err, output)
	}
	return err == nil
}

func TestRepairStoppedAtAnyStepLeavesTheOldOrTheNewState(t *testing.T) {
	if h, second := unlockAndStopAtStep(t); second {
		if err := h.Repair(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		return
	}
	if testing.Short() {
		t.Skip("starts a process for each step")
	}
	states := make(map[bool]int)
	for step, finished := 1, false; !finished; step++ {
		a, damaged := appWithDamage(t, "a broken database")
		finished = a.runUntilStep(step)
		next := &testApp{must(app.Start(a.data(), a.now)), a.clock, t, a.folder}
		repaired := next.expectOldOrNew(damaged)
		if finished && !repaired {
			t.Error("the repair did not finish")
		}
		if t.Failed() {
			t.Fatalf("stopped at step %d", step)
		}
		states[repaired]++
	}
	if states[false] < 5 || states[true] < 2 {
		t.Errorf("%d states before the repair, %d after it", states[false], states[true])
	}
}

func TestFailedRepairLeavesTheJournalAsItWas(t *testing.T) {
	for name, test := range map[string]struct {
		prepare func(a *testApp) (undo func())
		want    error
	}{
		"data folder without permission": {func(a *testApp) func() {
			disktest.SetRights(a.t, a.data(), disktest.ReadingOnly)
			return func() { disktest.SetRights(a.t, a.data(), disktest.AllRights) }
		}, securestore.ErrNoPermission},
		"copy that cannot be set aside": {func(a *testApp) func() {
			return app.ReplaceMoveFolder(func(string, string) error { return errStop })
		}, errStop},
		"journal that cannot be changed": {func(a *testApp) func() {
			disktest.SetRights(a.t, a.folder, disktest.ReadingOnly)
			return func() { disktest.SetRights(a.t, a.folder, disktest.AllRights) }
		}, securestore.ErrNoPermission},
	} {
		t.Run(name, func(t *testing.T) {
			log := captureLog(t)
			a, _ := appWithDamage(t, "a broken database")
			before := a.allFiles()
			h := a.unlock()
			undo := test.prepare(a)
			err := h.Repair(t.Context(), false)
			undo()
			if !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if text := log(); !strings.Contains(text, `msg="did not repair the journal" error=`) || strings.Contains(text, a.data()) {
				t.Errorf("logged\n%s", text)
			}
			if err := h.Repair(t.Context(), false); err != nil {
				t.Errorf("another try: %v", err)
			}
			a.Lock(app.ReasonLock)
			names := must(a.JournalsAside())
			if len(names) != 1 || !slices.Equal([]string{read(t, filepath.Join(a.aside(names[0]), "journal.db"))}, []string{before[filepath.Join("journal", "journal.db")]}) {
				t.Errorf("set aside: %q", names)
			}
		})
	}
}

func TestCopyStaysIfItIsUnknownWhetherTheRepairWasSaved(t *testing.T) {
	a, damaged := appWithDamage(t, "a broken database")
	h, away, isWritten := a.unlock(), filepath.Join(t.TempDir(), "journal.db"), false
	atStep(t, func() {
		_, err := os.Stat(a.database() + ".tmp")
		if err == nil {
			isWritten = true
		} else if isWritten { // the repaired database has just replaced the broken one
			isWritten = false
			if err := os.Rename(a.database(), away); err != nil {
				t.Error(err)
			}
		}
	})
	if err := h.Repair(t.Context(), false); !errors.Is(err, securestore.ErrUnsure) {
		t.Errorf("got %v", err)
	}
	a.Lock(app.ReasonLock)
	if err := os.Rename(away, a.database()); err != nil {
		t.Fatal(err)
	}
	if !a.expectOldOrNew(damaged) {
		t.Error("the journal was not repaired")
	}
}
