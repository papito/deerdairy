package app_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk"
)

func TestJournalWithAFileThatAnotherProgramUses(t *testing.T) {
	a := appWithJournal(t)
	file := must(os.Open(filepath.Join(a.folder, "journal.db")))
	if err := a.SetAside(t.Context()); !errors.Is(err, disk.ErrInUse) {
		t.Errorf("got %v", err)
	}
	a.checkAside()
	if got := a.lockTime(); got != 10 {
		t.Errorf("another journal is in use, which locks after %d minutes", got)
	}

	closed := make(chan error, 1)
	go func() {
		time.Sleep(200 * time.Millisecond)
		closed <- file.Close()
	}()
	a.setAside()
	if err := <-closed; err != nil {
		t.Error(err)
	}
}
