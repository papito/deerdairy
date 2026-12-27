package web

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
	_ "unsafe" // for go:linkname

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/disk/disktest"
)

type shownBackups struct {
	Folder, Problem string
	Last            time.Time
	Overdue         bool
	Running         bool
}

// backups first waits for a backup after unlocking.
func (s *server) backups(tab secret) (shown shownBackups) {
	s.t.Helper()
	status, answer := s.send("GET", "/api/backups", tab, "")
	if err := json.Unmarshal([]byte(answer), &shown, json.MatchCaseInsensitiveNames(true)); status != 200 || err != nil {
		s.t.Errorf("status %d, %q, %v", status, answer, err)
	} else if shown.Running {
		return s.backups(tab)
	}
	return shown
}

func folderBody(folder string) string { return fmt.Sprintf(`{"folder":%q}`, folder) }

func TestBackupFolderIsChosenByItsPath(t *testing.T) {
	s := newServer(t, nil)
	tab := s.sessions.unlock(s.createJournal(), nil)
	parent := t.TempDir()
	good, readOnly, file := filepath.Join(parent, "My backups"), filepath.Join(parent, "read-only"), filepath.Join(parent, "file")
	if err := errors.Join(os.Mkdir(good, 0o700), os.Mkdir(readOnly, 0o700), os.WriteFile(file, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	disktest.SetRights(t, readOnly, disktest.ReadingOnly)
	t.Cleanup(func() { disktest.SetRights(t, readOnly, disktest.AllRights) })

	for _, pasted := range []string{good, " \"" + good + "\"\r\n"} {
		s.expect("POST", "/api/backups/folder", tab, folderBody(pasted), 204, "")
		for refused, code := range map[string]string{
			filepath.Join(parent, "missing"): "backup_folder_missing",
			file:                             "backup_folder_missing",
			readOnly:                         "backup_folder_not_writable",
		} {
			s.expect("POST", "/api/backups/folder", tab, folderBody(refused), 409, fmt.Sprintf(`{"error":%q}`, code))
		}
		s.expect("POST", "/api/backups/folder", tab, folderBody("My backups"), 400, `{"error":"folder_not_absolute"}`)
		if shown := s.backups(tab); shown.Folder != good || shown.Problem != "" {
			t.Errorf("the page shows %+v", shown)
		}
		s.expect("POST", "/api/backups/folder", tab, folderBody(" "), 204, "")
		if shown := s.backups(tab); shown.Folder != "" {
			t.Errorf("the page shows %+v", shown)
		}
	}
}

func TestLastGoodBackupIsShownWhateverHappensToTheFolder(t *testing.T) {
	s := newServer(t, nil)
	tab := s.sessions.unlock(s.createJournal(), nil)
	first := s.backups(tab)
	drive := filepath.Join(t.TempDir(), "drive")
	if err := os.Mkdir(drive, 0o700); err != nil {
		t.Fatal(err)
	}
	s.expect("POST", "/api/backups/folder", tab, folderBody(drive), 204, "")
	s.expect("POST", "/api/backups/make", tab, "", 204, "")
	made := s.backups(tab)
	if listed, err := backup.List(filepath.Join(drive, "Deer Dairy backups")); err != nil || len(listed) != 1 || !made.Last.After(first.Last) {
		t.Errorf("%d backups, %v, the last one from %v", len(listed), err, made.Last)
	}

	expect := func(problem string) {
		t.Helper()
		want := made
		want.Problem = problem
		if shown := s.backups(tab); shown != want {
			t.Errorf("the page shows %+v, want %+v", shown, want)
		}
		s.expect("POST", "/api/backups/make", tab, "", 409, fmt.Sprintf(`{"error":%q}`, problem))
	}
	if err := os.RemoveAll(drive); err != nil {
		t.Fatal(err)
	}
	expect("backup_folder_missing")
	if err := os.WriteFile(drive, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	expect("backup_folder_missing")
	if err := errors.Join(os.Remove(drive), os.Mkdir(drive, 0o700)); err != nil {
		t.Fatal(err)
	}
	disktest.SetRights(t, drive, disktest.ReadingOnly)
	expect("backup_folder_not_writable")
	disktest.SetRights(t, drive, disktest.AllRights)
	s.expect("POST", "/api/backups/make", tab, "", 204, "")
	if shown := s.backups(tab); shown.Problem != "" || !shown.Last.After(made.Last) {
		t.Errorf("the page shows %+v", shown)
	}
}

// This is a variable of backup that its own tests replace too.
//
//go:linkname backupStep github.com/papito/deerdairy/internal/backup.atStep
var backupStep func()

func TestBackupFinishesWithoutThePage(t *testing.T) {
	s := newServer(t, nil)
	tab := s.sessions.unlock(s.createJournal(), nil)
	before := s.backups(tab).Last
	first := true
	backupStep = func() {
		if first {
			first = false
			time.Sleep(300 * time.Millisecond) // until the page is gone
		}
	}
	t.Cleanup(func() {
		s.app.Lock(app.ReasonLock) // waits for the end of the backup
		backupStep = func() {}
	})
	s.sendAndLeave("/api/backups/make", tab, "")
	for deadline := time.Now().Add(20 * time.Second); !s.backups(tab).Last.After(before); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the backup was not made")
		}
	}
}

func TestOlderCopiesAreCountedAndThenDeleted(t *testing.T) {
	s := newServer(t, nil)
	tab := s.sessions.unlock(s.createJournal(), nil)
	aside := filepath.Join(s.app.AsideFolder(), "2026-12-24")
	if err := errors.Join(os.MkdirAll(aside, 0o700), os.WriteFile(filepath.Join(aside, "journal.db"), []byte("not a database"), 0o600)); err != nil {
		t.Fatal(err)
	}
	drive := filepath.Join(t.TempDir(), "drive")
	if err := os.Mkdir(drive, 0o700); err != nil {
		t.Fatal(err)
	}
	s.expect("POST", "/api/backups/folder", tab, folderBody(drive), 204, "")
	s.expect("POST", "/api/backups/make", tab, "", 204, "")
	older := func(backups int) string {
		return fmt.Sprintf(`{"backups":%d,"setAside":0,"unidentified":1,"asideFolder":%q}`, backups, s.app.AsideFolder())
	}
	s.expect("GET", "/api/backups/older", tab, "", 200, older(2))

	if err := disk.MoveFolder(drive, drive+"-unplugged"); err != nil {
		t.Fatal(err)
	}
	s.expect("GET", "/api/backups/older", tab, "", 409, `{"error":"backup_folder_missing"}`)
	s.expect("POST", "/api/backups/delete-older", tab, "", 409, `{"error":"backup_folder_missing"}`)
	if err := disk.MoveFolder(drive+"-unplugged", drive); err != nil {
		t.Fatal(err)
	}
	s.expect("GET", "/api/backups/older", tab, "", 200, older(2))

	inData := filepath.Join(s.folder, "backups")
	journals, err := os.ReadDir(inData)
	if err != nil || len(journals) != 1 {
		t.Fatalf("%d journals have a backup in the data folder, %v", len(journals), err)
	}
	locked := filepath.Join(inData, journals[0].Name())
	disktest.SetRights(t, locked, disktest.ReadingOnly)
	s.expect("POST", "/api/backups/delete-older", tab, "", 409, `{"error":"older_copies_left"}`)
	disktest.SetRights(t, locked, disktest.AllRights)
	s.expect("GET", "/api/backups/older", tab, "", 200, older(2))
	s.expect("POST", "/api/backups/delete-older", tab, "", 204, "")
	s.expect("GET", "/api/backups/older", tab, "", 200, older(1))
}
