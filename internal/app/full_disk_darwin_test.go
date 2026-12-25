package app_test

import (
	"errors"
	"path/filepath"
	"testing"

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
