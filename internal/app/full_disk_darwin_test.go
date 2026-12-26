package app_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/securestore"
)

func TestJournalsAreNotMovedOnAFullDisk(t *testing.T) {
	data := disktest.SmallDisk(t, "4m")
	c := new(clock)
	a := &testApp{must(app.Start(data, c.now)), c, t, filepath.Join(data, "journal")}
	a.at("2026-12-25")
	a.addJournal(30)
	a.setAside()
	a.addJournal(60)
	free := disktest.Fill(t, data)
	for action, err := range map[string]error{"setting aside": a.SetAside(t.Context()), "switching": a.SwitchTo(t.Context(), "2026-12-25")} {
		if !errors.Is(err, securestore.ErrDiskFull) {
			t.Errorf("%s: %v", action, err)
		}
	}
	free()
	if got := a.lockTime(); got != 60 {
		t.Errorf("another journal is in use, which locks after %d minutes", got)
	}
	a.switchTo("2026-12-25")
	if got := a.lockTime(); got != 30 {
		t.Errorf("switched to a journal that locks after %d minutes", got)
	}
}

func TestFullBackupDiskIsNotMistakenForAnotherProblem(t *testing.T) {
	a, drive := appWithJournal(t), disktest.SmallDisk(t, "1m")
	if err := a.SetBackupFolder(drive); err != nil {
		t.Fatal(err)
	}
	disktest.Fill(t, drive)
	h := a.unlock()
	found, err := h.Backups(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for action, err := range map[string]error{"looking": found.Problem, "choosing": a.SetBackupFolder(drive), "backing up": h.BackUp(t.Context())} {
		if !errors.Is(err, securestore.ErrDiskFull) {
			t.Errorf("%s: %v", action, err)
		}
	}
	a.Lock(app.ReasonLock)
}

func TestNoBackupIsRestoredToAFullDisk(t *testing.T) {
	data := disktest.SmallDisk(t, "4m")
	c := new(clock)
	a := &testApp{must(app.Start(data, c.now)), c, t, filepath.Join(data, "journal")}
	a.addJournal(10)
	chosen := a.backUpAndChange()
	free := disktest.Fill(t, data)
	_, err := a.Restore(t.Context(), chosen, recoveryKey)
	free()
	if !errors.Is(err, securestore.ErrDiskFull) {
		t.Errorf("got %v", err)
	}
	if got := a.lockTime(); got != 30 {
		t.Errorf("another journal is in use, which locks after %d minutes", got)
	}
	if _, err := os.Stat(filepath.Join(data, "restoring")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the temporary folder: %v", err)
	}
}

func TestNothingIsRepairedOnAFullDisk(t *testing.T) {
	data := disktest.SmallDisk(t, "4m")
	c := new(clock)
	a := &testApp{must(app.Start(data, c.now)), c, t, filepath.Join(data, "journal")}
	a.addJournal(10)
	a.damage("one entry")
	h, before := a.unlock(), a.allFiles()
	free := disktest.Fill(t, data)
	err := h.Repair(t.Context())
	free()
	if !errors.Is(err, securestore.ErrDiskFull) {
		t.Errorf("got %v", err)
	}
	after := a.allFiles()
	delete(after, "set-aside")
	if !mapsEqual(before, after) {
		t.Errorf("files before: %q, after: %q", namesOf(before), namesOf(after))
	}
	if err := h.Repair(t.Context()); err != nil {
		t.Errorf("with enough space: %v", err)
	}
	a.Lock(app.ReasonLock)
	a.checkAside(a.now().Format(time.DateOnly))
}
