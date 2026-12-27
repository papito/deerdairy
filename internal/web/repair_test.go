package web

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
)

func TestJournalOpenedWithTheRecoveryKeyIsRepairedBeforeItGetsANewPassphrase(t *testing.T) {
	folder := t.TempDir()
	s := newServerIn(t, folder, nil)
	first := s.startSession()
	s.expect("POST", "/api/settings", s.sessions.unlock(s.createJournal(), nil), `{"lockAfterMinutes":30}`, 204, "")
	s.app.Lock(app.ReasonLock)
	changeDatabase(t, folder, func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE records SET data = x'00'; UPDATE keys_a SET body = x''; DELETE FROM groups WHERE number > 100`)
		return err
	})
	s.expect("POST", "/api/repair", first, "", 401, `{"error":"locked"}`)

	tab := s.getSecret("/api/unlock", first, keyBody(recoveryKey))
	const newPassphrase = `{"newPassphrase":"another quiet passphrase"}`
	s.expect("POST", "/api/passphrase", tab, newPassphrase, 409, `{"error":"damaged"}`)
	s.expect("POST", "/api/repair", tab, "{}", 204, "")
	s.expect("GET", "/api/settings", tab, "", 403, `{"error":"new_passphrase_needed"}`)
	s.expect("POST", "/api/passphrase", tab, newPassphrase, 204, "")
	s.expect("POST", "/api/settings", tab, `{"lockAfterMinutes":60}`, 204, "")
	s.expectOpen(tab)

	s.app.Lock(app.ReasonLock)
	s.expect("POST", "/api/unlock", first, rightPassphrase, 403, `{"error":"wrong_passphrase"}`)
	for _, secret := range []string{`{"passphrase":"another quiet passphrase"}`, keyBody(recoveryKey)} {
		s.getSecret("/api/unlock", first, secret)
		s.app.Lock(app.ReasonLock)
	}
	names, err := s.app.JournalsAside()
	if err != nil || len(names) != 1 {
		t.Fatalf("set aside: %q, %v", names, err)
	}
	s.expect("POST", "/api/switch", first, `{"name":"`+names[0]+`"}`, 204, "")
	s.getSecret("/api/unlock", first, rightPassphrase)
}

func TestRepairSaysThatTheJournalMustBeOpenedAgain(t *testing.T) {
	folder := t.TempDir()
	s := newServerIn(t, folder, nil)
	s.createJournal()
	s.app.Lock(app.ReasonLock)
	database := filepath.Join(folder, "journal", "journal.db")
	content, err := os.ReadFile(database)
	if err != nil {
		t.Fatal(err)
	}
	clear(content[4*32768:][:4096]) // the start of the groups
	if err := os.WriteFile(database, content, 0o600); err != nil {
		t.Fatal(err)
	}
	tab := s.sessions.unlock(s.unlock(), nil)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(database, later, later); err != nil {
		t.Fatal(err)
	}
	s.expect("POST", "/api/repair", tab, "{}", 409, `{"error":"changed_elsewhere"}`)
	s.app.Lock(app.ReasonLock)
	tab = s.sessions.unlock(s.unlock(), nil)
	s.expect("POST", "/api/repair", tab, "{}", 204, "")
	s.expect("POST", "/api/settings", tab, `{"lockAfterMinutes":60}`, 204, "")
}
