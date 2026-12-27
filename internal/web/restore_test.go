package web

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/securestore"
)

type listedBackups struct {
	Backups []struct{ Journal, Made string }
	Current string
}

func (s *server) listBackups(session secret, folder string) (listed listedBackups) {
	s.t.Helper()
	status, answer := s.send("POST", "/api/backups/list", session, folderBody(folder))
	if err := json.Unmarshal([]byte(answer), &listed, json.MatchCaseInsensitiveNames(true)); status != 200 || err != nil {
		s.t.Fatalf("status %d, %q, %v", status, answer, err)
	}
	return listed
}

// createAndLock returns the identifier of a new journal that has one backup.
func (s *server) createAndLock() string {
	s.t.Helper()
	s.createJournal()
	s.app.Lock(app.ReasonLock)
	id, err := s.app.InspectJournal(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	return id.String()
}

// restoreBody asks for a backup. The secret is JSON, such as rightPassphrase.
func restoreBody(folder, journal, made, secret string) string {
	return fmt.Sprintf(`{"folder":%q,"journal":%q,"made":%q,%s`, folder, journal, made, secret[1:])
}

func TestBackupIsRestoredFromTheListOfAFolder(t *testing.T) {
	s := newServer(t, nil)
	first := s.startSession()
	id := s.createAndLock()
	folder := s.app.BackupFolder()
	listed := s.listBackups(first, folder)
	if len(listed.Backups) != 1 || listed.Backups[0].Journal != id || listed.Current != id {
		t.Fatalf("listed %+v, want one backup of %s", listed, id)
	}
	made := listed.Backups[0].Made
	s.expect("POST", "/api/backups/list", first, folderBody("backups"), 400, `{"error":"folder_not_absolute"}`)
	s.expect("POST", "/api/restore", first, restoreBody(folder, id, "2026-12-01T00:00:00Z", rightPassphrase), 404, `{"error":"backup_missing"}`)
	s.expect("POST", "/api/restore", first, restoreBody(folder, id, made, wrongPassphrase), 403, `{"error":"wrong_passphrase"}`)
	s.expect("GET", "/api/state", first, "", 200, s.stateLocked())

	database := filepath.Join(folder, id, strings.ReplaceAll(made, ":", "-")+".db")
	content, err := os.ReadFile(database)
	if err := errors.Join(err, os.WriteFile(database, []byte("not a database"), 0o600)); err != nil {
		t.Fatal(err)
	}
	s.expect("POST", "/api/restore", first, restoreBody(folder, id, made, rightPassphrase), 409, `{"error":"backup_unusable"}`)
	if got := answerTo(fmt.Errorf("%w: %w", backup.ErrUnusable, &securestore.NewerVersionError{OldestApp: "4.1.0"})); got.Code != "backup_unusable" {
		t.Errorf("a backup from a newer version: %s", got.Code)
	}
	if got := answerTo(fmt.Errorf("%w: %w", backup.ErrAttachmentsGone, securestore.ErrNotFound)); got.Code != "backup_attachments_gone" {
		t.Errorf("a drive that was disconnected meanwhile: %s", got.Code)
	}
	if err := errors.Join(os.WriteFile(database, content, 0o600), os.RemoveAll(filepath.Join(s.folder, "journal"))); err != nil {
		t.Fatal(err)
	}

	if listed := s.listBackups(first, " \""+folder+"\"\n"); len(listed.Backups) != 1 || listed.Current != "" {
		t.Errorf("without a journal, listed %+v", listed)
	}
	tab := s.getSecret("/api/restore", first, restoreBody(folder, id, made, rightPassphrase))
	s.expectOpen(tab)
	s.expect("POST", "/api/restore", first, restoreBody(folder, id, made, rightPassphrase), 409, `{"error":"journal_open"}`)
}

func TestLockedSessionSeesNoFileNamesExceptThoseOfBackups(t *testing.T) {
	const private = "zugspitze"
	log := captureLog(t)
	s := newServer(t, nil)
	first := s.startSession()
	id, other := s.createAndLock(), securestore.ID{1}.String()
	folder := t.TempDir()
	root := filepath.Join(folder, "Deer Dairy backups")
	for _, name := range []string{
		id + "/2026-12-24T10-00-00Z.db", other + "/2026-12-25T10-00-00Z.db", id + "/2026-12-26T10-00-00Z.db",
		id + "/2026-12-27T10-00-00Z " + private + ".db", id + "/2026-12-27T10-00-00Z.db." + private, id + "/" + private + "/2026-12-27T10-00-00Z.db",
		other + "/" + private + ".txt", private + "/2026-12-27T10-00-00Z.db", private + ".db", "../" + private + ".txt", "../" + private + "/letter.txt",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(private), 0o600)); err != nil {
			t.Fatal(err)
		}
	}

	want := fmt.Sprintf(`{"backups":[{"journal":%q,"made":"2026-12-26T10:00:00Z"},{"journal":%q,"made":"2026-12-25T10:00:00Z"},{"journal":%q,"made":"2026-12-24T10:00:00Z"}],"current":%q}`, id, other, id, id)
	for _, pasted := range []string{folder, root} {
		s.expect("POST", "/api/backups/list", first, folderBody(pasted), 200, want)
	}
	for _, empty := range []string{filepath.Join(root, id), filepath.Join(folder, private)} {
		s.expect("POST", "/api/backups/list", first, folderBody(empty), 200, fmt.Sprintf(`{"backups":[],"current":%q}`, id))
	}
	for _, missing := range []string{filepath.Join(folder, private+".txt"), filepath.Join(folder, "missing")} {
		s.expect("POST", "/api/backups/list", first, folderBody(missing), 409, `{"error":"backup_folder_missing"}`)
	}
	disktest.SetRights(t, root, disktest.NoRights)
	for _, unreadable := range []string{folder, root} {
		s.expect("POST", "/api/backups/list", first, folderBody(unreadable), 409, `{"error":"backup_folder_not_readable"}`)
	}
	disktest.SetRights(t, root, disktest.AllRights)

	bodies := []string{"", fmt.Sprintf(`{"name":%q}`, "../"+private)}
	for _, asked := range []string{folder, root, filepath.Join(folder, private), filepath.Join(folder, private+".txt"), private} {
		bodies = append(bodies, folderBody(asked))
		for _, journal := range []string{id, private, "../" + private, securestore.ID{2}.String()} {
			for _, made := range []string{"2026-12-26T10:00:00Z", "2026-12-27T10:00:00Z", "2026-12-27T10:00:00Z " + private, private} {
				bodies = append(bodies, restoreBody(asked, journal, made, keyBody(recoveryKey)))
			}
		}
	}
	for _, route := range s.routes() {
		if route.guard.access != session || slices.Contains([]string{"POST /api/quit", "POST /api/events"}, route.pattern) {
			continue
		}
		method, path, _ := strings.Cut(route.pattern, " ")
		for _, body := range bodies {
			if _, answer := s.send(method, path, first, body); strings.Contains(answer, private) {
				t.Errorf("%s with %s: %s", route.pattern, body, answer)
			}
		}
	}
	if text := log(); strings.Contains(text, private) || strings.Contains(text, folder) || !strings.Contains(text, "did not restore a backup") {
		t.Errorf("logged\n%s", text)
	}
}

func TestWrongSecretsForABackupCountForItsJournal(t *testing.T) {
	s := newServer(t, nil)
	first := s.startSession()
	id := s.createAndLock()
	s.expect("POST", "/api/set-aside", first, "", 204, "")
	s.createAndLock()
	folder := s.app.BackupFolder()
	listed := s.listBackups(first, folder)
	if len(listed.Backups) != 2 || listed.Current == id {
		t.Fatalf("listed %+v, want backups of two journals", listed)
	}
	i := slices.IndexFunc(listed.Backups, func(b struct{ Journal, Made string }) bool { return b.Journal == id })
	restore := func(secret string) string { return restoreBody(folder, id, listed.Backups[i].Made, secret) }

	for range 2 {
		s.expect("POST", "/api/restore", first, restore(`{"recoveryKey":"VT9C"}`), 400, `{"error":"recovery_key_typo","characters":4}`)
	}
	for range freeTries - 1 {
		s.expect("POST", "/api/restore", first, restore(wrongPassphrase), 403, `{"error":"wrong_passphrase"}`)
	}
	s.expect("POST", "/api/restore", first, restore(keyBody(securestore.NewRecoveryKey())), 403, `{"error":"wrong_recovery_key","seconds":1}`)
	s.expect("POST", "/api/restore", first, restore(rightPassphrase), 429, `{"error":"too_early","seconds":1}`)
	s.expect("POST", "/api/unlock", first, wrongPassphrase, 403, `{"error":"wrong_passphrase"}`)
	s.wait(time.Second)
	tab := s.getSecret("/api/restore", first, restore(keyBody(recoveryKey)))
	s.expect("GET", "/api/settings", tab, "", 403, `{"error":"new_passphrase_needed"}`)
	s.expect("POST", "/api/passphrase", tab, `{"newPassphrase":"another quiet passphrase"}`, 204, "")
	s.expectOpen(tab)
}

func TestQuittingWaitsUntilAStoppedBackupOrRestoreHasRemovedItsFiles(t *testing.T) {
	for name, test := range map[string]struct {
		step      int
		start     func(s *server, first secret, folder, id string)
		temporary string // in the data folder
	}{
		"backup": {2, func(s *server, first secret, _, _ string) {
			s.sendAndLeave("/api/backups/make", s.getSecret("/api/unlock", first, rightPassphrase), "")
		}, "backups/*/*.tmp"},
		"restore": {1, func(s *server, first secret, folder, id string) {
			made := s.listBackups(first, folder).Backups[0].Made
			s.sendAndLeave("/api/restore", first, restoreBody(folder, id, made, rightPassphrase))
		}, "restoring"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t, nil)
			first := s.startSession()
			id := s.createAndLock()
			temporary := filepath.Join(s.folder, filepath.FromSlash(test.temporary))
			step := 0
			backupStep = func() {
				if step++; step != test.step {
					return
				}
				if found, err := filepath.Glob(temporary); err != nil || len(found) != 1 {
					t.Errorf("before quitting: %q, %v", found, err)
				}
				s.app.Quit(app.ReasonQuit)
				time.Sleep(2600 * time.Millisecond) // longer than the rest of quitting takes
			}
			t.Cleanup(func() { backupStep = func() {} })
			test.start(s, first, s.app.BackupFolder(), id)
			<-s.ended
			if left, err := filepath.Glob(temporary); err != nil || left != nil {
				t.Errorf("after quitting: %q, %v", left, err)
			}
		})
	}
}
