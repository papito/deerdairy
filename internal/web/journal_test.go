package web

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

const (
	rightPassphrase = `{"passphrase":"a quiet passphrase"}`
	wrongPassphrase = `{"passphrase":"a loud passphrase"}`
)

// Making a key from a passphrase is slow, so tests that are not about passphrases unlock with this recovery key.
var recoveryKey = securestore.NewRecoveryKey()

// createJournal also waits for the first backup, so that it does not disturb what the tests do.
func (s *server) createJournal() *app.Handle {
	s.t.Helper()
	passphrase, err := journal.ChoosePassphrase("a quiet passphrase")
	if err != nil {
		s.t.Fatal(err)
	}
	handle, err := s.app.CreateJournal(s.t.Context(), passphrase, &recoveryKey)
	if err != nil {
		s.t.Fatal(err)
	}
	for {
		if found, err := handle.Backups(s.t.Context()); err != nil {
			s.t.Fatal(err)
		} else if !found.Running {
			return handle
		}
	}
}

func (s *server) unlock() *app.Handle {
	s.t.Helper()
	handle, err := s.app.Unlock(s.t.Context(), recoveryKey)
	if err != nil {
		s.t.Fatal(err)
	}
	return handle
}

func (s *server) expect(method, path string, secret secret, body string, wantStatus int, wantBody string) {
	s.t.Helper()
	if status, got := s.send(method, path, secret, body); status != wantStatus || got != wantBody {
		s.t.Errorf("%s %s: status %d, %q, want %d, %q", method, path, status, got, wantStatus, wantBody)
	}
}

const unauthorized = `{"error":"unauthorized"}`

// stateLocked is what a locked session is told about a journal that has a backup in the data folder.
func (s *server) stateLocked() string {
	return fmt.Sprintf(`{"journal":"locked","backupFolder":%q}`, filepath.Join(s.folder, "backups"))
}

// expectOpen makes sure that this secret belongs to an open journal that has no damage.
func (s *server) expectOpen(secret secret) {
	s.t.Helper()
	status, got := s.send("GET", "/api/state", secret, "")
	if !regexp.MustCompile(`^{"journal":"open","lastChange":"[^"]+"}$`).MatchString(got) || status != http.StatusOK {
		s.t.Errorf("status %d, %s", status, got)
	}
}

func TestJournalFromANewerVersionIsExplained(t *testing.T) {
	s := newServer(t, nil)
	folder := filepath.Join(s.folder, "journal")
	database := filepath.Join(folder, "journal.db")
	content := func() string {
		t.Helper()
		found, err := os.ReadFile(database)
		if err != nil {
			t.Fatal(err)
		}
		return string(found)
	}
	passphrase, err := securestore.NewPassphrase("a quiet passphrase")
	if err != nil {
		t.Fatal(err)
	}
	newer := securestore.ContentVersion{Number: journal.ContentVersion.Number + 1, OldestApp: "4.1.0"}
	store, err := securestore.Create(t.Context(), securestore.Paths{Database: database, Attachments: filepath.Join(folder, "attachments")}, passphrase, nil, newer, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	before := content()
	first := s.startSession()
	s.expect("POST", "/api/unlock", first, wrongPassphrase, 403, `{"error":"wrong_passphrase"}`)
	s.expect("POST", "/api/unlock", first, rightPassphrase, 409, `{"error":"newer","needsApp":"4.1.0"}`)
	s.expect("GET", "/api/state", first, "", 200, `{"journal":"locked"}`)
	if content() != before {
		t.Error("the journal was changed")
	}

	header := `{"formatVersion":2,"oldestAppVersion":"4.1.0"}`
	checksum := sha256.Sum256(append(binary.BigEndian.AppendUint64(nil, uint64(len(header))), header...))
	changeDatabase(t, s.folder, func(db *sql.DB) error {
		_, err := db.Exec(`DROP TABLE keys_a; DROP TABLE keys_b; CREATE TABLE keys_a AS SELECT ? AS header, ? AS checksum;
			CREATE TABLE keys_b AS SELECT * FROM keys_a`, header, checksum[:])
		return err
	})
	s.expect("GET", "/api/state", first, "", 200, `{"journal":"problem","problem":"newer","needsApp":"4.1.0"}`)
}

// stream is an answer with events. The page stays visible until it is closed.
type stream struct {
	lines <-chan string // is closed when the stream ends
	close func()        // says goodbye too
}

// proven is an answer that only this server can give.
func (s *server) proven() string { return fmt.Sprintf(`{"proof":%q}`, s.proof.Reveal()) }

func newPage() string { return fmt.Sprintf(`{"page":%q}`, securestore.NewID()) }

func (s *server) follow(secret secret) *stream {
	s.t.Helper()
	ctx, stop := context.WithCancel(s.t.Context())
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	page := newPage()
	post := func(path string) (*http.Response, error) {
		request, err := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("http://127.0.0.1:%d%s", s.port, path), strings.NewReader(page))
		if err != nil {
			return nil, err
		}
		request.Header = http.Header{"Sec-Fetch-Site": {"same-origin"}, "Authorization": {"Bearer " + secret.Reveal()}, "Content-Type": {"application/json"}}
		return client.Do(request)
	}
	response, err := post("/api/events")
	if err != nil {
		s.t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/x-ndjson" {
		s.t.Fatalf("status %d, headers %v", response.StatusCode, response.Header)
	}
	checkHeaders(s.t, response)
	lines := make(chan string, 10)
	go func() {
		defer close(lines)
		defer func() { _ = response.Body.Close() }()
		for scanner := bufio.NewScanner(response.Body); scanner.Scan(); {
			lines <- scanner.Text()
		}
	}()
	s.t.Cleanup(stop)
	followed := &stream{lines, func() {
		if response, err := post("/api/goodbye"); err == nil { // the app can be gone already
			_ = response.Body.Close()
		}
		stop()
	}}
	if got := followed.next(s.t); got != fmt.Sprintf(`{"event":"accepted",%s`, s.proven()[1:]) {
		s.t.Fatalf("got %s", got)
	}
	return followed
}

// next returns the next event, or nothing after the end.
func (f *stream) next(t *testing.T) string {
	t.Helper()
	for {
		select {
		case line := <-f.lines:
			if line != `{"event":"searchable"}` { // it can come at any moment
				return line
			}
		case <-time.After(20 * time.Second):
			t.Fatal("waited too long for an event")
			return ""
		}
	}
}

func TestLifeOfAJournal(t *testing.T) {
	s := newServer(t, nil)
	first := s.startSession()
	s.expect("GET", "/api/state", first, "", 200, `{"journal":"none"}`)
	s.expect("POST", "/api/unlock", first, rightPassphrase, 404, `{"error":"not_found"}`)
	second := s.getSecret("/api/journal", first, rightPassphrase)
	s.backups(second) // waits for the first backup
	s.expect("POST", "/api/journal", first, wrongPassphrase, 409, `{"error":"journal_exists"}`)

	for range 2 {
		s.expectOpen(second)
		s.expect("GET", "/api/state", first, "", 200, s.stateLocked())
		s.expect("POST", "/api/activity", second, "", 204, "")
		s.expect("POST", "/api/activity", first, "", 401, `{"error":"locked"}`)
		s.expect("POST", "/api/lock", first, "", 401, `{"error":"locked"}`)
		s.expect("POST", "/api/contact", second, newPage(), 200, s.proven())
		s.expect("POST", "/api/contact", first, newPage(), 200, s.proven())
		s.expect("POST", "/api/goodbye", first, newPage(), 204, "")

		third := s.getSecret("/api/unlock", first, rightPassphrase)
		s.expect("POST", "/api/unlock", second, wrongPassphrase, 403, `{"error":"wrong_passphrase"}`)
		s.expectOpen(third)

		s.expect("POST", "/api/lock", third, "", 204, "")
		for _, secret := range []secret{second, third} {
			s.expect("GET", "/api/state", secret, "", 401, unauthorized)
			s.expect("POST", "/api/contact", secret, newPage(), 401, unauthorized)
			s.expect("POST", "/api/events", secret, newPage(), 401, unauthorized)
		}
		s.expect("GET", "/api/state", first, "", 200, s.stateLocked())
		s.expect("POST", "/api/journal", first, wrongPassphrase, 409, `{"error":"journal_exists"}`)
		second = s.getSecret("/api/unlock", first, rightPassphrase)
	}
}

func TestOnlyASessionLearnsHowTheServerProvesItself(t *testing.T) {
	s := newServer(t, nil)
	token := s.openTab()
	status, answer := s.send("POST", "/api/session", token, "")
	var session struct{ Secret, Proof string }
	if err := json.Unmarshal([]byte(answer), &session, json.MatchCaseInsensitiveNames(true)); err != nil || status != http.StatusOK {
		t.Fatalf("status %d, %q, %v", status, answer, err)
	}
	if len(session.Proof) != 43 || session.Proof == session.Secret || session.Proof == newServer(t, nil).proof.Reveal() {
		t.Error("another program could guess the proof")
	}
	first := securestore.Hide(session.Secret)
	s.expect("POST", "/api/contact", first, newPage(), 200, fmt.Sprintf(`{"proof":%q}`, session.Proof))
	s.follow(first)
	for _, secret := range []secret{token, s.tab, newSecret()} {
		for _, path := range []string{"/api/session", "/api/contact", "/api/events"} {
			s.expect("POST", path, secret, newPage(), 401, unauthorized)
		}
	}
}

func TestWrongPassphrasesInSeveralSessionsHaveToWait(t *testing.T) {
	s := newServer(t, nil)
	s.createJournal()
	s.app.Lock(app.ReasonLock)
	sessions := []secret{s.startSession(), s.startSession()}
	for number := range freeTries - 1 {
		s.expect("POST", "/api/unlock", sessions[number%2], wrongPassphrase, 403, `{"error":"wrong_passphrase"}`)
	}
	s.expect("POST", "/api/unlock", sessions[0], wrongPassphrase, 403, `{"error":"wrong_passphrase","seconds":1}`)
	for _, session := range sessions {
		s.expect("POST", "/api/unlock", session, rightPassphrase, 429, `{"error":"too_early","seconds":1}`)
	}
	s.wait(time.Second)
	s.getSecret("/api/unlock", sessions[0], rightPassphrase)
}

func TestRequestsWithAWrongBodyAreRefused(t *testing.T) {
	s := newServer(t, nil)
	first := s.startSession()
	for path, bodies := range map[string][]string{
		"/api/journal": {`{"passphrase":1}`, `{"passphrase":"a quiet passphrase","other":1}`},
		"/api/unlock":  {`{}`, `{"passphrase":""}`, `null`, `{"passphrase":"a quiet passphrase","recoveryKey":"VT9C-960W-YZZG-D1QQ-NQBC-8KF0-DZ0N"}`},
		"/api/switch":  {`{"name":1}`, `{"path":"../journal"}`},
		"/api/events":  {`{}`, `{"page":""}`, `{"page":"1"}`, `{"page":"00000000000000000000000000000000"}`},
		"/api/contact": {`{}`, `{"page":"ABCDEFABCDEFABCDEFABCDEFABCDEFAB"}`},
		"/api/goodbye": {`{}`, `{"page":7}`},
	} {
		s.expect("POST", path, first, "", 415, `{"error":"not_json"}`)
		for _, body := range bodies {
			s.expect("POST", path, first, body, 400, `{"error":"bad_request"}`)
		}
	}
	s.expect("GET", "/api/state", first, "", 200, `{"journal":"none"}`)
}

func TestLockingInOneTabReachesTheOthersRightAway(t *testing.T) {
	s := newServer(t, nil)
	first, handle := s.startSession(), s.createJournal()
	tab, other := s.sessions.unlock(handle, nil), s.sessions.unlock(handle, nil)
	visible, otherVisible, locked := s.follow(tab), s.follow(other), s.follow(first)
	answered := make(chan time.Duration, 1)
	go func() {
		start := time.Now()
		s.expect("POST", "/api/lock", tab, "", 204, "")
		answered <- time.Since(start)
	}()
	for _, page := range []*stream{visible, otherVisible} {
		if got := page.next(t); got != `{"event":"lock"}` {
			t.Errorf("got %q", got)
		}
		s.expect("GET", "/api/state", first, "", 200, s.stateLocked())
		s.expect("GET", "/api/state", tab, "", 200, s.stateLocked())
		page.close()
	}
	if took := <-answered; took > 1500*time.Millisecond {
		t.Errorf("locking took %v although all pages answered", took)
	}
	s.app.Quit(app.ReasonSystem)
	if got := locked.next(t); got != `{"event":"quit"}` {
		t.Errorf("the locked page was told %q", got)
	}
	if got := locked.next(t); got != "" {
		t.Errorf("and then %q", got)
	}
}

func TestPageThatDoesNotAnswerLosesItsStream(t *testing.T) {
	s := newServer(t, nil)
	tab := s.sessions.unlock(s.createJournal(), nil)
	page := s.follow(tab)
	s.expect("POST", "/api/lock", tab, "", 204, "")
	if first, second := page.next(t), page.next(t); first != `{"event":"lock"}` || second != "" {
		t.Errorf("got %q and %q", first, second)
	}
}

func TestFirstRequestAfterASleepFindsTheJournalLocked(t *testing.T) {
	s := newServer(t, nil)
	tab := s.sessions.unlock(s.createJournal(), nil)
	page := s.follow(tab)
	s.mu.Lock()
	s.slept = 8 * time.Hour
	s.mu.Unlock()
	s.expect("GET", "/api/state", tab, "", 200, s.stateLocked())
	if got := page.next(t); got != `{"event":"lock"}` {
		t.Errorf("got %q", got)
	}
	page.close()
	s.app.Lock(app.ReasonLock)
	s.expect("POST", "/api/activity", tab, "", 401, unauthorized)
}

func TestRequestToQuitGetsItsAnswer(t *testing.T) {
	for name, test := range map[string]struct {
		prepare func(s *server, second secret)
		limit   time.Duration
	}{
		"with nothing else":        {func(*server, secret) {}, time.Second},
		"with a page that answers": {func(s *server, second secret) { page := s.follow(second); go func() { page.next(s.t); page.close() }() }, time.Second},
		"with a locked page":       {func(s *server, _ secret) { s.follow(s.startSession()) }, time.Second},
		"with a page that hangs":   {func(s *server, second secret) { s.follow(second) }, 3 * time.Second},
		"with a large answer that nobody reads": {func(s *server, second secret) {
			connection, err := net.Dial("tcp4", fmt.Sprint("127.0.0.1:", s.port))
			if err != nil {
				s.t.Fatal(err)
			}
			s.t.Cleanup(func() { _ = connection.Close() })
			_, _ = fmt.Fprintf(connection, "GET /test/large HTTP/1.1\r\n%s\r\n%s\r\nAuthorization: Bearer %s\r\n\r\n", s.hostHeader(), sameOrigin, second.Reveal())
			if _, err := io.ReadFull(connection, make([]byte, 100)); err != nil {
				s.t.Fatal(err)
			}
		}, 2500 * time.Millisecond},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t, func(s *Server) {
				s.setRoutes(append(s.routes(), route{"GET /test/large", withOpenJournal(func(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
					return handle.Use(r.Context(), func(context.Context, *journal.Journal) error {
						for {
							if _, err := w.Write(make([]byte, 1<<20)); err != nil {
								return err
							}
						}
					})
				})}))
			})
			first, second := s.startSession(), s.sessions.unlock(s.createJournal(), nil)
			test.prepare(s, second)
			start := time.Now()
			answered := make(chan bool, 2)
			for range 2 {
				connection, err := net.Dial("tcp4", fmt.Sprint("127.0.0.1:", s.port))
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = connection.Close() }()
				if _, err := fmt.Fprintf(connection, "POST /api/quit HTTP/1.1\r\n%s\r\n%s\r\n", s.hostHeader(), sameOrigin); err != nil {
					t.Fatal(err)
				}
				go func() {
					time.Sleep(50 * time.Millisecond)
					_, _ = fmt.Fprintf(connection, "Authorization: Bearer %s\r\n\r\n", first.Reveal())
					response, err := http.ReadResponse(bufio.NewReader(connection), nil)
					if err == nil && response.StatusCode != http.StatusNoContent {
						t.Errorf("status %d", response.StatusCode)
					}
					answered <- err == nil
				}()
			}
			// The later request can find the server already gone, which is as good as an answer.
			if one, other := <-answered, <-answered; !one && !other {
				t.Error("no request got an answer")
			}
			<-s.ended
			if took := time.Since(start); took > test.limit {
				t.Errorf("quitting took %v", took)
			}
			if connection, err := net.Dial("tcp4", fmt.Sprint("127.0.0.1:", s.port)); err == nil {
				_ = connection.Close()
				t.Error("the server still answers")
			}
		})
	}
}

func TestNoTabIsOpenedWhileTheAppIsQuitting(t *testing.T) {
	s := newServer(t, nil)
	page := s.follow(s.sessions.unlock(s.createJournal(), nil))
	first := s.startSession()
	opened := len(s.opened)
	s.app.Quit(app.ReasonQuit)
	if err := AskForTab(t.Context(), s.port, s.tab); err == nil || len(s.opened) != opened {
		t.Errorf("got %v, and %d tabs", err, len(s.opened))
	}
	s.expect("POST", "/api/unlock", first, rightPassphrase, 503, `{"error":"quitting"}`)
	page.close()
}

// sendAndLeave sends a request and closes the connection before the answer.
func (s *server) sendAndLeave(path string, secret secret, body string) {
	s.t.Helper()
	connection, err := net.Dial("tcp4", fmt.Sprint("127.0.0.1:", s.port))
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := fmt.Fprintf(connection, "POST %s HTTP/1.1\r\n%s\r\n%s\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s",
		path, s.hostHeader(), sameOrigin, secret.Reveal(), len(body), body); err != nil {
		s.t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	_ = connection.Close()
}

func TestPageThatIsClosedDuringUnlockingLeavesTheJournalLocked(t *testing.T) {
	s := newServer(t, nil)
	s.createJournal()
	s.app.Lock(app.ReasonLock)
	log := captureLog(t)
	s.sendAndLeave("/api/unlock", s.startSession(), rightPassphrase)
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(log(), `route="POST /api/unlock"`); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the request did not end")
		}
	}
	if text := log(); strings.Contains(text, `msg="unlocked the journal"`) || strings.Contains(text, "ERROR") {
		t.Errorf("logged\n%s", text)
	}
}

func TestSecretsInRequestsAreNotLogged(t *testing.T) {
	log := captureLog(t)
	s := newServer(t, nil)
	first := s.startSession()
	second := s.getSecret("/api/journal", first, rightPassphrase)
	s.send("POST", "/api/unlock", first, wrongPassphrase)
	s.send("POST", "/api/unlock", first, `{"passphrase":"a loud passphrase`)
	s.send("POST", "/api/unlock", first, `{"loud":"a loud passphrase"}`)
	s.send("POST", "/api/lock", second, "")
	text := log()
	for _, private := range []string{"quiet", "loud", first.Reveal(), second.Reveal()} {
		if strings.Contains(text, private) {
			t.Errorf("logged %q:\n%s", private, text)
		}
	}
	for _, want := range []string{`msg="did not unlock the journal"`, `msg="unlocked the journal"`, `msg="locked the journal" reason="the writer chose Lock"`} {
		if !strings.Contains(text, want) {
			t.Errorf("%s is not in the log:\n%s", want, text)
		}
	}
}
