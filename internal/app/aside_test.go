package app_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/securestore"
)

// at sets the clock to noon of a day.
func (a *testApp) at(day string) {
	a.t.Helper()
	a.change(must(time.ParseInLocation(time.DateOnly, day, time.Local)).Add(12 * time.Hour).Sub(a.now()))
}

func (a *testApp) aside(name string) string { return filepath.Join(a.AsideFolder(), name) }

func (a *testApp) checkAside(want ...string) {
	a.t.Helper()
	if names, err := a.JournalsAside(); err != nil || !slices.Equal(names, want) {
		a.t.Errorf("set aside: %q, %v, want %q", names, err, want)
	}
}

func (a *testApp) setAside() {
	a.t.Helper()
	if err := a.SetAside(a.t.Context()); err != nil {
		a.t.Fatal(err)
	}
}

func (a *testApp) switchTo(name string) {
	a.t.Helper()
	if err := a.SwitchTo(a.t.Context(), name); err != nil {
		a.t.Fatal(err)
	}
}

// addJournal copies the sample journal to a free place, with its own lock time, so that the tests can recognize it.
func (a *testApp) addJournal(minutes int) {
	a.t.Helper()
	if err := os.MkdirAll(filepath.Join(a.folder, "attachments"), 0o700); err != nil {
		a.t.Fatal(err)
	}
	write(a.t, filepath.Join(a.folder, "journal.db"), string(must(sampleJournal())))
	if err := a.unlock().Use(a.t.Context(), setLockTime(minutes)); err != nil {
		a.t.Fatal(err)
	}
	a.Lock(app.ReasonLock)
}

// allFiles returns the content of every file in the data folder, and the names of its folders. It leaves out checks.json, which can
// change at any moment.
func (a *testApp) allFiles() map[string]string {
	a.t.Helper()
	return filesIn(a.t, filepath.Dir(a.folder))
}

func filesIn(t *testing.T, folder string) map[string]string {
	t.Helper()
	found := make(map[string]string)
	if err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || strings.HasPrefix(entry.Name(), "checks.json") {
			return err
		}
		name := must(filepath.Rel(folder, path))
		if found[name] = "a folder"; entry.Type().IsRegular() {
			found[name] = string(must(os.ReadFile(path)))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return found
}

func TestSwitchingBackAndForthKeepsEveryJournal(t *testing.T) {
	log := captureLog(t)
	a := appWithJournal(t)
	a.checkAside()
	a.at("2026-12-25")
	attachment := filepath.Join("attachments", "0123")
	write(t, filepath.Join(a.folder, attachment), "of the first journal")
	a.setAside()
	if _, err := a.InspectJournal(t.Context()); !errors.Is(err, securestore.ErrNotFound) {
		t.Errorf("there is still a journal: %v", err)
	}
	disktest.CheckOnlyForUser(t, a.AsideFolder())
	a.checkAside("2026-12-25")
	a.addJournal(30)
	a.setAside()
	a.addJournal(60)
	a.checkAside("2026-12-25 (2)", "2026-12-25")

	a.at("2026-12-26")
	for range 2 {
		a.switchTo("2026-12-25")
		if got := a.lockTime(); got != 10 {
			t.Errorf("the first journal locks after %d minutes", got)
		}
		if got := string(must(os.ReadFile(filepath.Join(a.folder, attachment)))); got != "of the first journal" {
			t.Errorf("the attachment is %q", got)
		}
		a.checkAside("2026-12-26", "2026-12-25 (2)")

		a.switchTo("2026-12-25 (2)")
		if got := a.lockTime(); got != 30 {
			t.Errorf("the second journal locks after %d minutes", got)
		}
		a.checkAside("2026-12-26 (2)", "2026-12-26")

		a.switchTo("2026-12-26")
		if got := a.lockTime(); got != 60 {
			t.Errorf("the third journal locks after %d minutes", got)
		}
		// Back to the names from the start, for the next round.
		for from, to := range map[string]string{"2026-12-26 (2)": "2026-12-25", "2026-12-26 (3)": "2026-12-25 (2)"} {
			if err := os.Rename(a.aside(from), a.aside(to)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if text := log(); strings.Contains(text, "(2)") || strings.Contains(text, filepath.Dir(a.folder)) {
		t.Errorf("logged\n%s", text)
	}
}

func TestOnlyTheListedNamesAreAccepted(t *testing.T) {
	a := appWithJournal(t)
	a.setAside()
	a.addJournal(30)
	other := filepath.Join(filepath.Dir(a.folder), "other")
	for _, folder := range []string{a.aside("empty"), a.aside("stopped"), other} {
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(a.aside("stopped"), "journal.db"), "")
	write(t, a.aside("file"), "text")
	write(t, filepath.Join(other, "journal.db"), "another file")
	unlisted := []string{"empty", "stopped", "file", "other"}
	if err := os.Symlink(other, a.aside("link")); err == nil { // Windows does not allow everyone to do this
		unlisted = append(unlisted, "link")
	}
	names := must(a.JournalsAside())
	if len(names) != 1 {
		t.Fatalf("listed %q", names)
	}
	name, before := names[0], a.allFiles()
	for _, wrong := range append(unlisted,
		"", ".", "..", "../journal", "../other", other, a.aside(name), "/"+name, "./"+name, name+"/", name+"/.", name+`\`, name+" ", name+".", name+"\x00",
		"../set-aside/"+name, strings.ReplaceAll(name, "-", "/"), "*",
	) {
		if err := a.SwitchTo(t.Context(), wrong); !errors.Is(err, securestore.ErrNotFound) {
			t.Errorf("%q: %v", wrong, err)
		}
	}
	if after := a.allFiles(); !mapsEqual(before, after) {
		t.Errorf("files before: %q, after: %q", namesOf(before), namesOf(after))
	}
}

func mapsEqual(a, b map[string]string) bool {
	return slices.Equal(namesOf(a), namesOf(b)) && !slices.ContainsFunc(namesOf(a), func(name string) bool { return a[name] != b[name] })
}

func namesOf(files map[string]string) (names []string) {
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func TestJournalsAreNotMovedWhileOneIsInUse(t *testing.T) {
	a := appWithJournal(t)
	a.setAside()
	a.addJournal(30)
	name := must(a.JournalsAside())[0]
	try := func(want error) {
		t.Helper()
		for action, err := range map[string]error{"setting aside": a.SetAside(t.Context()), "switching": a.SwitchTo(t.Context(), name)} {
			if !errors.Is(err, want) {
				t.Errorf("%s: %v, want %v", action, err, want)
			}
		}
	}
	h := a.unlock()
	try(app.ErrJournalOpen)
	if err := h.Use(t.Context(), nothing); err != nil {
		t.Error(err)
	}
	a.Lock(app.ReasonLock)
	if got := a.lockTime(); got != 30 {
		t.Errorf("another journal is in use, which locks after %d minutes", got)
	}
	a.Quit(app.ReasonQuit)
	try(app.ErrQuitting)
	a.checkAside(name)
}

func TestMovingWaitsForLocking(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		h := a.unlock()
		go a.showPage(h, time.Second)
		synctest.Wait()
		go a.Lock(app.ReasonLock)
		synctest.Wait()
		stopped, stop := context.WithTimeout(t.Context(), time.Millisecond)
		defer stop()
		if err := a.SetAside(stopped); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v", err)
		}
		a.setAside()
		if !h.Ended() {
			t.Error("the journal was moved while it was open")
		}
	})
}

func TestNothingToSetAside(t *testing.T) {
	a := &testApp{must(app.Start(t.TempDir(), time.Now)), new(clock), t, ""}
	if err := a.SetAside(t.Context()); !errors.Is(err, securestore.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	a.checkAside()
}

var errStop = errors.New("stop")

func TestFailureWhileMovingKeepsBothJournals(t *testing.T) {
	const day = "2026-12-25"
	for name, test := range map[string]struct {
		failAt  int                   // which move
		how     func(from, to string) // what happens at that moment
		stopped bool                  // the moves after that fail too, as if the app had been stopped
		want    []string              // set aside
		current int                   // the lock time of the current journal, or 0
	}{
		"first move fails":                    {1, func(string, string) {}, false, []string{day}, 30},
		"first move succeeds with an error":   {1, move, false, []string{day}, 30},
		"stopped after the first move":        {1, move, true, []string{day + " (2)", day}, 0},
		"second move fails":                   {2, func(string, string) {}, false, []string{day}, 30},
		"stopped before the second move":      {2, func(string, string) {}, true, []string{day + " (2)", day}, 0},
		"second move succeeds with an error":  {2, move, false, []string{day + " (2)"}, 10},
		"stopped right after the second move": {2, move, true, []string{day + " (2)"}, 10},
	} {
		t.Run(name, func(t *testing.T) {
			a := appWithJournal(t)
			a.at(day)
			a.setAside()
			a.addJournal(30)
			count := 0
			restore := app.ReplaceMoveFolder(func(from, to string) error {
				if count++; count == test.failAt {
					test.how(from, to)
					return errStop
				} else if count > test.failAt && test.stopped {
					return errStop
				}
				return disk.MoveFolder(from, to)
			})
			err := a.SwitchTo(t.Context(), day)
			restore()
			if !errors.Is(err, errStop) {
				t.Errorf("got %v", err)
			}
			a.checkAside(test.want...)
			if _, err := a.InspectJournal(t.Context()); errors.Is(err, securestore.ErrNotFound) != (test.current == 0) {
				t.Errorf("the current journal: %v", err)
			}
			if test.current != 0 && a.lockTime() != test.current {
				t.Error("another journal is in use")
			}
			// Both can still be used.
			var found []int
			for range 2 {
				a.switchTo(must(a.JournalsAside())[0])
				found = append(found, a.lockTime())
			}
			if slices.Sort(found); test.current == 0 && !slices.Equal(found, []int{10, 30}) {
				t.Errorf("found the journals that lock after %d minutes", found)
			}
		})
	}
}

func move(from, to string) { _ = disk.MoveFolder(from, to) }

func TestJournalsWithoutPermissionAreNotMoved(t *testing.T) {
	const day = "2026-12-25"
	for name, folder := range map[string]func(a *testApp) string{
		"the current journal": func(a *testApp) string { return a.folder },
		"the other journal":   func(a *testApp) string { return a.aside(day) },
		"the data folder":     func(a *testApp) string { return filepath.Dir(a.folder) },
	} {
		t.Run(name, func(t *testing.T) {
			a := appWithJournal(t)
			a.at(day)
			a.setAside()
			a.addJournal(30)
			before := a.allFiles()
			disktest.SetRights(t, folder(a), disktest.ReadingOnly)
			err := a.SwitchTo(t.Context(), day)
			disktest.SetRights(t, folder(a), disktest.AllRights)
			if !errors.Is(err, securestore.ErrNoPermission) {
				t.Errorf("got %v", err)
			}
			if after := a.allFiles(); !mapsEqual(before, after) {
				t.Errorf("files before: %q, after: %q", namesOf(before), namesOf(after))
			}
		})
	}
}

func TestEverythingAtOnceLosesNoJournal(t *testing.T) {
	a := appWithJournal(t)
	a.setAside()
	a.addJournal(30)
	var running sync.WaitGroup
	for range 4 {
		running.Go(func() {
			for range 10 {
				if names, err := a.JournalsAside(); err == nil && len(names) > 0 {
					_ = a.SwitchTo(t.Context(), names[0])
				}
			}
		})
		running.Go(func() {
			for range 5 {
				_ = a.SetAside(t.Context())
			}
		})
		running.Go(func() {
			for range 5 {
				if h, err := a.Unlock(t.Context(), recoveryKey); err == nil {
					_ = h.Use(t.Context(), nothing)
					a.Lock(app.ReasonLock)
				}
			}
		})
	}
	running.Wait()
	var found []int
	for range 2 {
		a.switchTo(must(a.JournalsAside())[0])
		found = append(found, a.lockTime())
	}
	if slices.Sort(found); !slices.Equal(found, []int{10, 30}) {
		t.Errorf("found the journals that lock after %d minutes", found)
	}
}
