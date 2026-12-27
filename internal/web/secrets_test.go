package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/securestore"
)

func keyBody(key securestore.RecoveryKey) string {
	return fmt.Sprintf(`{"recoveryKey":%q}`, key.Reveal())
}

// ask returns one text from the answer.
func (s *server) ask(path string, secret secret, body, field string) string {
	s.t.Helper()
	status, content := s.send("POST", path, secret, body)
	var answer map[string]string
	if err := json.Unmarshal([]byte(content), &answer); status != http.StatusOK || err != nil || answer[field] == "" {
		s.t.Fatalf("%s: status %d, %q", path, status, content)
	}
	return answer[field]
}

func TestNewPassphrasesAreChecked(t *testing.T) {
	s := newServer(t, nil)
	first := s.startSession()
	for text, code := range map[string]string{
		"":                             "passphrase_too_short",
		"a short one":                  "passphrase_too_short",
		"correct horse battery staple": "passphrase_common",
		"deer deer deer deer":          "passphrase_repeats",
		"9876543210987654":             "passphrase_sequence",
	} {
		want := fmt.Sprintf(`{"error":%q}`, code)
		s.expect("POST", "/api/passphrase/check", first, fmt.Sprintf(`{"passphrase":%q}`, text), 400, want)
		s.expect("POST", "/api/journal", first, fmt.Sprintf(`{"passphrase":%q}`, text), 400, want)
	}
	s.expect("GET", "/api/state", first, "", 200, `{"journal":"none"}`)
	suggested, other := s.ask("/api/passphrase/suggestion", first, "", "passphrase"), s.ask("/api/passphrase/suggestion", first, "", "passphrase")
	if suggested == other {
		t.Error("the same passphrase twice")
	}
	s.expect("POST", "/api/passphrase/check", first, fmt.Sprintf(`{"passphrase":%q}`, suggested), 204, "")

	tab := s.sessions.unlock(s.createJournal(), nil)
	s.expect("POST", "/api/passphrase", tab, `{"passphrase":"a quiet passphrase","newPassphrase":"a short one"}`, 400, `{"error":"passphrase_too_short"}`)
}

func TestTyposInARecoveryKeyAreExplainedAndAreNotTries(t *testing.T) {
	s := newServer(t, nil)
	tab := s.sessions.unlock(s.createJournal(), nil)
	first := s.startSession()
	code := recoveryKey.Reveal()
	for range 3 {
		for typed, want := range map[string]string{
			"u" + code[1:] + "ü": `{"error":"recovery_key_typo","unusable":"uü"}`,
			code[:7] + code[8:]:  `{"error":"recovery_key_typo","group":2,"characters":3}`,
			code[5:]:             `{"error":"recovery_key_typo","characters":24}`,
		} {
			body := fmt.Sprintf(`{"recoveryKey":%q}`, typed)
			for path, secret := range map[string]secret{"/api/unlock": first, "/api/recovery-key/read": first, "/api/recovery-key/check": tab} {
				s.expect("POST", path, secret, body, 400, want)
			}
		}
	}
	s.expect("POST", "/api/recovery-key/check", tab, keyBody(recoveryKey), 204, "")
	typed := strings.ToLower(strings.ReplaceAll(code, "-", " "))
	if got := s.ask("/api/recovery-key/read", first, fmt.Sprintf(`{"recoveryKey":%q}`, typed), "recoveryKey"); got != code {
		t.Error("the key was read as another one")
	}
}

func TestSetupWithARecoveryKey(t *testing.T) {
	s := newServer(t, nil)
	first := s.startSession()
	suggested := s.ask("/api/recovery-key/suggestion", first, "", "recoveryKey")
	if suggested == s.ask("/api/recovery-key/suggestion", first, "", "recoveryKey") {
		t.Error("the same recovery key twice")
	}
	s.expect("POST", "/api/journal", first, fmt.Sprintf(`{"passphrase":"a quiet passphrase","recoveryKey":%q}`, suggested[1:]), 400, `{"error":"recovery_key_typo","group":1,"characters":3}`)
	s.expect("GET", "/api/state", first, "", 200, `{"journal":"none"}`)
	tab := s.getSecret("/api/journal", first, fmt.Sprintf(`{"passphrase":"a quiet passphrase","recoveryKey":%q}`, suggested))
	s.expectOpen(tab)
	s.expect("POST", "/api/recovery-key/check", tab, fmt.Sprintf(`{"recoveryKey":%q}`, suggested), 204, "")
}

func TestForgottenPassphraseIsReplaced(t *testing.T) {
	s := newServer(t, nil)
	s.createJournal()
	s.app.Lock(app.ReasonLock)
	first := s.startSession()
	s.expect("POST", "/api/unlock", first, keyBody(securestore.NewRecoveryKey()), 403, `{"error":"wrong_recovery_key"}`)

	limited, other := s.getSecret("/api/unlock", first, keyBody(recoveryKey)), s.getSecret("/api/unlock", first, keyBody(recoveryKey))
	known := s.getSecret("/api/unlock", first, rightPassphrase)
	const newPassphrase = `{"newPassphrase":"another quiet passphrase"}`
	for _, tab := range []secret{limited, other} {
		if _, state := s.send("GET", "/api/state", tab, ""); !strings.HasPrefix(state, `{"journal":"open","newPassphraseNeeded":true,"lastChange":"`) {
			t.Errorf("the state is %s", state)
		}
		s.expect("GET", "/api/settings", tab, "", 403, `{"error":"new_passphrase_needed"}`)
		s.expect("POST", "/api/recovery-key/remove", tab, rightPassphrase, 403, `{"error":"new_passphrase_needed"}`)
	}
	s.expect("POST", "/api/passphrase", known, newPassphrase, 400, `{"error":"bad_request"}`)
	s.expect("POST", "/api/passphrase", limited, newPassphrase, 204, "")
	for _, tab := range []secret{limited, other, known} {
		s.expectOpen(tab)
		s.expect("GET", "/api/settings", tab, "", 200, settingsAnswer("", true))
	}
	s.expect("POST", "/api/passphrase", limited, newPassphrase, 400, `{"error":"bad_request"}`)

	s.expect("POST", "/api/lock", limited, "", 204, "")
	s.expect("POST", "/api/unlock", first, rightPassphrase, 403, `{"error":"wrong_passphrase"}`)
	s.expectOpen(s.getSecret("/api/unlock", first, `{"passphrase":"another quiet passphrase"}`))
}

func TestUsedRecoveryKeyIsForgottenWhenTheJournalIsLocked(t *testing.T) {
	s := newServer(t, nil)
	s.sessions.unlock(s.createJournal(), &recoveryKey)
	s.app.Lock(app.ReasonLock)
	remembered := func() bool {
		s.sessions.mu.Lock()
		defer s.sessions.mu.Unlock()
		for _, u := range s.sessions.unlocked {
			if u.usedKey != nil {
				return true
			}
		}
		return false
	}
	for deadline := time.Now().Add(20 * time.Second); remembered(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the key is still there")
		}
	}
}

func TestSecretsAreChangedOnlyWithTheRightOne(t *testing.T) {
	s := newServer(t, nil)
	tab := s.sessions.unlock(s.createJournal(), nil)
	next := securestore.NewRecoveryKey()
	body := func(passphrase, field, value string) string {
		return fmt.Sprintf(`{"passphrase":%q,%q:%q}`, passphrase, field, value)
	}
	const right, wrong = "a quiet passphrase", "a loud passphrase"
	s.expect("POST", "/api/passphrase", tab, body(wrong, "newPassphrase", "another quiet passphrase"), 403, `{"error":"wrong_passphrase"}`)
	s.expect("POST", "/api/recovery-key", tab, body(wrong, "recoveryKey", next.Reveal()), 403, `{"error":"wrong_passphrase"}`)
	s.expect("POST", "/api/recovery-key", tab, keyBody(next), 400, `{"error":"bad_request"}`)
	s.expect("POST", "/api/recovery-key", tab, body(right, "recoveryKey", next.Reveal()[5:]), 400, `{"error":"recovery_key_typo","characters":24}`)
	s.expect("POST", "/api/recovery-key/remove", tab, wrongPassphrase, 403, `{"error":"wrong_passphrase"}`)
	s.expect("POST", "/api/recovery-key/remove", tab, `{}`, 400, `{"error":"bad_request"}`)
	s.expect("POST", "/api/recovery-key/check", tab, keyBody(next), 403, `{"error":"wrong_recovery_key"}`)
	s.expect("POST", "/api/recovery-key/check", tab, keyBody(recoveryKey), 204, "")

	s.expect("POST", "/api/recovery-key", tab, body(right, "recoveryKey", next.Reveal()), 204, "")
	s.expect("POST", "/api/recovery-key/check", tab, keyBody(recoveryKey), 403, `{"error":"wrong_recovery_key"}`)
	s.expect("POST", "/api/passphrase", tab, fmt.Sprintf(`{"recoveryKey":%q,"newPassphrase":"another quiet passphrase"}`, next.Reveal()), 204, "")
	s.expect("POST", "/api/recovery-key/remove", tab, rightPassphrase, 403, `{"error":"wrong_passphrase"}`)
	s.expect("POST", "/api/recovery-key/remove", tab, `{"passphrase":"another quiet passphrase"}`, 204, "")
	s.expect("GET", "/api/settings", tab, "", 200, settingsAnswer("", false))
	s.expect("POST", "/api/recovery-key/check", tab, keyBody(next), 403, `{"error":"wrong_recovery_key"}`)
}

func TestWrongSecretsCountTogetherEverywhere(t *testing.T) {
	s := newServer(t, nil)
	first, tab := s.startSession(), s.sessions.unlock(s.createJournal(), nil)
	other := securestore.NewRecoveryKey()
	s.expect("POST", "/api/unlock", first, wrongPassphrase, 403, `{"error":"wrong_passphrase"}`)
	s.expect("POST", "/api/unlock", first, keyBody(other), 403, `{"error":"wrong_recovery_key"}`)
	s.expect("POST", "/api/recovery-key/check", tab, keyBody(other), 403, `{"error":"wrong_recovery_key"}`)
	s.expect("POST", "/api/recovery-key/remove", tab, wrongPassphrase, 403, `{"error":"wrong_passphrase"}`)
	s.expect("POST", "/api/passphrase", tab, `{"passphrase":"a loud passphrase","newPassphrase":"another quiet passphrase"}`, 403, `{"error":"wrong_passphrase","seconds":1}`)
	for path, body := range map[string]string{
		"/api/unlock":              keyBody(recoveryKey),
		"/api/recovery-key/check":  keyBody(recoveryKey),
		"/api/recovery-key/remove": rightPassphrase,
		"/api/recovery-key":        fmt.Sprintf(`{"passphrase":"a quiet passphrase","recoveryKey":%q}`, other.Reveal()),
		"/api/passphrase":          `{"passphrase":"a quiet passphrase","newPassphrase":"another quiet passphrase"}`,
	} {
		s.expect("POST", path, tab, body, 429, `{"error":"too_early","seconds":1}`)
	}
	s.wait(time.Second)
	s.expect("POST", "/api/recovery-key/check", tab, keyBody(recoveryKey), 204, "")
}

func TestWrongTriesCountForTheirJournalAlone(t *testing.T) {
	s := newServer(t, nil)
	first := s.startSession()
	s.createJournal()
	s.app.Lock(app.ReasonLock)
	switchBack := func() {
		t.Helper()
		names, err := s.app.JournalsAside()
		if err != nil || len(names) != 1 {
			t.Fatalf("set aside: %q, %v", names, err)
		}
		s.expect("POST", "/api/switch", first, fmt.Sprintf(`{"name":%q}`, names[0]), 204, "")
	}
	guess := func(count int) {
		t.Helper()
		for range count {
			s.expect("POST", "/api/unlock", first, keyBody(securestore.NewRecoveryKey()), 403, `{"error":"wrong_recovery_key"}`)
		}
	}

	guess(3)
	s.expect("POST", "/api/set-aside", first, "", 204, "")
	for range freeTries + 1 {
		s.expect("POST", "/api/unlock", first, wrongPassphrase, 404, `{"error":"not_found"}`)
	}
	another := securestore.NewRecoveryKey()
	created := s.getSecret("/api/journal", first, fmt.Sprintf(`{"passphrase":"another quiet passphrase","recoveryKey":%q}`, another.Reveal()))
	guess(4)
	s.expect("POST", "/api/recovery-key/check", created, keyBody(another), 204, "")
	s.expect("POST", "/api/lock", created, "", 204, "")

	switchBack()
	guess(1)
	s.expect("POST", "/api/unlock", first, keyBody(another), 403, `{"error":"wrong_recovery_key","seconds":1}`)
	switchBack()
	s.expect("POST", "/api/lock", s.getSecret("/api/unlock", first, keyBody(another)), "", 204, "")
	switchBack()
	s.expect("POST", "/api/unlock", first, keyBody(recoveryKey), 429, `{"error":"too_early","seconds":1}`)
	s.wait(time.Second)
	s.getSecret("/api/unlock", first, keyBody(recoveryKey))
}

func TestJournalCannotBeReplacedDuringATry(t *testing.T) {
	for _, path := range []string{"/api/set-aside", "/api/switch"} {
		t.Run(path, func(t *testing.T) {
			s := newServer(t, nil)
			first := s.startSession()
			s.createJournal()
			s.app.Lock(app.ReasonLock)
			s.expect("POST", "/api/set-aside", first, "", 204, "")
			names, err := s.app.JournalsAside()
			if err != nil {
				t.Fatal(err)
			}
			s.expect("POST", "/api/lock", s.getSecret("/api/journal", first, rightPassphrase), "", 204, "")
			tried, err := s.app.InspectJournal(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			moved := make(chan struct{})
			s.tries.current = func(ctx context.Context) (securestore.ID, error) {
				go func() {
					defer close(moved)
					body := ""
					if path == "/api/switch" {
						body = fmt.Sprintf(`{"name":%q}`, names[0])
					}
					s.expect("POST", path, first, body, 204, "")
				}()
				select {
				case <-moved:
					t.Error("the journal was replaced")
				case <-time.After(300 * time.Millisecond):
				}
				return s.app.InspectJournal(ctx)
			}
			s.expect("POST", "/api/unlock", first, keyBody(securestore.NewRecoveryKey()), 403, `{"error":"wrong_recovery_key"}`)
			<-moved
			if s.tries.journals[tried].count != 1 {
				t.Error("the try was not counted")
			}
		})
	}
}

// settingsAnswer is what the page gets if only some fields differ from the defaults. The fields replace those with the same name.
func settingsAnswer(changed string, hasRecoveryKey bool) string {
	answer := `{"lockAfterMinutes":10,"interfaceFont":"automatic","writingFont":"automatic","interfaceTextSize":"normal","writingTextSize":"normal",` +
		`"firstDayOfWeek":"automatic","spellChecker":false,"shortcuts":true,"lockChoices":[5,10,30,60],"hasRecoveryKey":` + fmt.Sprint(hasRecoveryKey) + `}`
	for _, field := range regexp.MustCompile(`"\w+":("[^"]*"|\w+)`).FindAllString(changed, -1) {
		name, _, _ := strings.Cut(field, ":")
		answer = regexp.MustCompile(name+`:("[^"]*"|\w+)`).ReplaceAllString(answer, field)
	}
	return answer
}

func TestSettingsAreChangedOneByOne(t *testing.T) {
	s := newServer(t, nil)
	tab := s.sessions.unlock(s.createJournal(), nil)
	changes := []string{
		`"lockAfterMinutes":30`, `"interfaceFont":"serif"`, `"writingFont":"monospace"`, `"interfaceTextSize":"small"`, `"writingTextSize":"large"`,
		`"firstDayOfWeek":"saturday"`, `"spellChecker":true`, `"shortcuts":false`,
	}
	var pages sync.WaitGroup
	for _, change := range changes {
		pages.Go(func() { s.expect("POST", "/api/settings", tab, `{`+change+`}`, 204, "") })
	}
	pages.Wait()
	for _, wrong := range []string{
		`{"lockAfterMinutes":31}`, `{"lockAfterMinutes":0}`, `{"other":1}`, `{"kind":"entry"}`, `{"writingFont":"Papyrus","shortcuts":true}`, `{"shortcuts":"yes"}`,
	} {
		s.expect("POST", "/api/settings", tab, wrong, 400, `{"error":"bad_request"}`)
	}
	s.expect("POST", "/api/settings", tab, `{}`, 204, "")
	s.expect("GET", "/api/settings", tab, "", 200, settingsAnswer(strings.Join(changes, ","), true))
}

func TestThemeIsKeptOutsideTheJournal(t *testing.T) {
	folder := t.TempDir()
	s := newServerIn(t, folder, nil)
	tab := s.sessions.unlock(s.createJournal(), nil)
	dark := strings.TrimSuffix(settingsAnswer("", true), "}") + `,"theme":"dark"}`
	s.expect("POST", "/api/theme", tab, `{"theme":"dark"}`, 204, "")
	s.expect("GET", "/api/settings", tab, "", 200, dark)
	for _, wrong := range []string{`{"theme":"blue"}`, `{"theme":1}`, `{}`} {
		s.expect("POST", "/api/theme", tab, wrong, 400, `{"error":"bad_request"}`)
	}
	s.app.Lock(app.ReasonLock)
	if _, page := s.send("GET", "/", secret{}, ""); !strings.Contains(page, `data-theme="dark"`) {
		t.Error("the locked page does not have the theme")
	}
	changeDatabase(t, folder, func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE top SET data = x'00'`)
		return err
	})
	tab = s.getSecret("/api/unlock", s.startSession(), rightPassphrase)
	s.expect("GET", "/api/settings", tab, "", 200, dark)
	s.expect("POST", "/api/theme", tab, `{"theme":""}`, 204, "")
	s.expect("GET", "/api/settings", tab, "", 200, settingsAnswer("", true))
}

func TestThemeThatCannotBeSaved(t *testing.T) {
	folder := t.TempDir()
	if err := os.Mkdir(filepath.Join(folder, "settings.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := newServerIn(t, folder, nil)
	s.expect("POST", "/api/theme", s.sessions.unlock(s.createJournal(), nil), `{"theme":"dark"}`, 409, `{"error":"settings_unreadable"}`)
}

// changeDatabase changes the journal without the app.
func changeDatabase(t *testing.T, folder string, change func(db *sql.DB) error) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(folder, "journal", "journal.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(change(db), db.Close()); err != nil {
		t.Fatal(err)
	}
}

// The public key in the open journal still matches the recovery key here, so only opening the key slot on the disk shows that
// the key no longer works.
func TestRecoveryKeyWithADamagedKeySlotIsNotReportedAsWorking(t *testing.T) {
	folder := t.TempDir()
	s := newServerIn(t, folder, nil)
	tab := s.sessions.unlock(s.createJournal(), nil)
	s.expect("POST", "/api/recovery-key/check", tab, keyBody(recoveryKey), 204, "")
	changeDatabase(t, folder, func(db *sql.DB) error {
		for _, table := range []string{"keys_a", "keys_b"} {
			fields := make([][]byte, 4)
			if err := db.QueryRow(`SELECT header, by_passphrase, by_recovery_key, body FROM `+table).Scan(&fields[0], &fields[1], &fields[2], &fields[3]); err != nil {
				return err
			}
			fields[2][len(fields[2])-1] ^= 1
			var joined bytes.Buffer
			for _, field := range fields {
				_ = binary.Write(&joined, binary.BigEndian, uint64(len(field)))
				joined.Write(field)
			}
			checksum := sha256.Sum256(joined.Bytes())
			if _, err := db.Exec(`UPDATE `+table+` SET by_recovery_key = ?, checksum = ?`, fields[2], checksum[:]); err != nil {
				return err
			}
		}
		return nil
	})
	s.expect("POST", "/api/recovery-key/check", tab, keyBody(recoveryKey), 403, `{"error":"wrong_recovery_key"}`)
	s.expect("GET", "/api/settings", tab, "", 200, settingsAnswer("", true))
}

func TestDamagedJournalCanOnlyBeRead(t *testing.T) {
	folder := t.TempDir()
	s := newServerIn(t, folder, nil)
	first := s.startSession()
	s.expect("POST", "/api/settings", s.sessions.unlock(s.createJournal(), nil), `{"lockAfterMinutes":30}`, 204, "")
	s.app.Lock(app.ReasonLock)
	changeDatabase(t, folder, func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE records SET data = x'00'; UPDATE top SET data = x'00'`)
		return err
	})
	limited, tab := s.getSecret("/api/unlock", first, keyBody(recoveryKey)), s.getSecret("/api/unlock", first, rightPassphrase)
	const damage = `"damage":{"items":2,"structure":true,"summary":true},"damagedItems":{"settings":true,"lastBackup":true}}`
	s.expect("GET", "/api/state", limited, "", 200, `{"journal":"open","newPassphraseNeeded":true,`+damage)
	s.expect("GET", "/api/state", tab, "", 200, `{"journal":"open",`+damage)
	const refused = `{"error":"damaged"}`
	s.expect("POST", "/api/passphrase", limited, `{"newPassphrase":"another quiet passphrase"}`, 409, refused)
	s.expect("GET", "/api/settings", limited, "", 403, `{"error":"new_passphrase_needed"}`)
	s.expect("POST", "/api/settings", tab, `{"lockAfterMinutes":5}`, 409, refused)
	s.expect("POST", "/api/recovery-key/remove", tab, rightPassphrase, 409, refused)
	s.expect("POST", "/api/backups/make", tab, "", 409, refused)
	s.expect("POST", "/api/backups/folder", tab, `{"folder":""}`, 204, "")
	s.expect("POST", "/api/recovery-key/check", tab, keyBody(recoveryKey), 204, "")
}

func TestJournalsAreSetAsideAndSwitched(t *testing.T) {
	folder := t.TempDir()
	s := newServerIn(t, folder, nil)
	first := s.startSession()
	s.expect("POST", "/api/set-aside", first, "", 404, `{"error":"not_found"}`)
	tab := s.sessions.unlock(s.createJournal(), nil)
	for _, secret := range []secret{first, tab} {
		s.expect("POST", "/api/set-aside", secret, "", 409, `{"error":"journal_open"}`)
		s.expect("POST", "/api/switch", secret, `{"name":"2026-12-25"}`, 409, `{"error":"journal_open"}`)
	}
	s.app.Lock(app.ReasonLock)

	names := func(state string) []string {
		t.Helper()
		_, content := s.send("GET", "/api/state", first, "")
		var answer struct {
			Journal  string
			SetAside struct {
				Folder string
				Names  []string
			}
		}
		if err := json.Unmarshal([]byte(content), &answer, json.MatchCaseInsensitiveNames(true)); err != nil || answer.Journal != state {
			t.Errorf("the state is %s, %v", content, err)
		}
		if want := filepath.Join(folder, "set-aside"); answer.SetAside.Folder != want {
			t.Errorf("the folder is %q, want %q", answer.SetAside.Folder, want)
		}
		return answer.SetAside.Names
	}
	s.expect("POST", "/api/set-aside", first, "", 204, "")
	aside := names("none")
	if len(aside) != 1 {
		t.Fatalf("set aside: %q", aside)
	}
	newest := s.getSecret("/api/journal", first, `{"passphrase":"another quiet passphrase"}`)
	s.expect("POST", "/api/lock", newest, "", 204, "")
	for _, wrong := range []string{"", "..", "../journal", "./" + aside[0], filepath.Join(folder, "set-aside", aside[0])} {
		s.expect("POST", "/api/switch", first, fmt.Sprintf(`{"name":%q}`, wrong), 404, `{"error":"not_found"}`)
	}
	s.expect("POST", "/api/switch", first, fmt.Sprintf(`{"name":%q}`, aside[0]), 204, "")
	if other := names("locked"); len(other) != 1 || slices.Equal(other, aside) {
		t.Errorf("set aside: %q", other)
	}
	s.expectOpen(s.getSecret("/api/unlock", first, rightPassphrase))
	if entries, err := os.ReadDir(filepath.Join(folder, "set-aside")); err != nil || len(entries) != 1 {
		t.Errorf("found %v, %v", entries, err)
	}
}

func TestRepeatedRequestIsNotAnsweredAsIfItWereTheFirst(t *testing.T) {
	s := newServer(t, nil)
	tab := s.sessions.unlock(s.createJournal(), nil)
	check := func(id string, wantStatus int, want string) {
		t.Helper()
		body := `{"passphrase":"a quiet passphrase","newPassphrase":"another quiet passphrase"}`
		response, answer := s.sendRaw("POST /api/passphrase HTTP/1.1", []string{
			s.hostHeader(), sameOrigin, "Authorization: Bearer " + tab.Reveal(), "Content-Type: application/json",
			fmt.Sprint("Content-Length: ", len(body)), "Idempotency-Key: " + id,
		}, body)
		if response.StatusCode != wantStatus || answer != want {
			t.Errorf("%s: status %d, %q", id, response.StatusCode, answer)
		}
	}
	check("first", 204, "")
	check("first", 409, `{"error":"repeated"}`)
	check("second", 403, `{"error":"wrong_passphrase"}`)
	s.app.Lock(app.ReasonLock)
	check("first", 409, `{"error":"repeated"}`)
	check("third", 401, `{"error":"unauthorized"}`)
	check("third", 401, `{"error":"unauthorized"}`)
}

func TestUnsureSaveIsNotReportedAsStopped(t *testing.T) {
	if got := answerTo(errors.Join(app.ErrLocked, securestore.ErrDiskFull, securestore.ErrUnsure)); got != errInternal {
		t.Errorf("got %q", got.Code)
	}
}

// The connection can break when the computer changes its network. The writer has already decided by then.
func TestChangeOfASecretFinishesWithoutThePage(t *testing.T) {
	s := newServer(t, nil)
	first, tab := s.startSession(), s.sessions.unlock(s.createJournal(), nil)
	log := captureLog(t)
	s.sendAndLeave("/api/passphrase", tab, `{"passphrase":"a quiet passphrase","newPassphrase":"another quiet passphrase"}`)
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(log(), "changed the passphrase"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the passphrase did not change")
		}
	}
	s.app.Lock(app.ReasonLock)
	s.getSecret("/api/unlock", first, `{"passphrase":"another quiet passphrase"}`)
}
