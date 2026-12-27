package web

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	_ "unsafe" // for go:linkname

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/ui"
)

// afterEntry is a variable of export that its own tests replace too.
//
//go:linkname afterEntry github.com/papito/deerdairy/internal/export.afterEntry
var afterEntry func()

func exportBody(folder string) string { return fmt.Sprintf(`{"folder":%q,"offset":-300}`, folder) }

// exports lists the folders of finished exports in a folder, and fails if anything else is there.
func exports(t *testing.T, folder string) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !regexp.MustCompile(`^Deer Dairy export \d{4}-\d\d-\d\d( \(\d\))?$`).MatchString(entry.Name()) {
			t.Errorf("the folder has %q", entry.Name())
		}
		names = append(names, entry.Name())
	}
	return names
}

func TestExportGoesToANewFolderInTheOneThatTheWriterNames(t *testing.T) {
	log := captureLog(t)
	w := newWriter(t)
	w.save(firstEntry, 1, `"text":"a quiet day","newTags":["Work"]`)
	folder := filepath.Join(t.TempDir(), "the folder that the writer chose")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	today := func() string { return time.Now().UTC().Add(-5 * time.Hour).Format(time.DateOnly) }
	before := today()
	// Windows Explorer puts quotes around a path that it copies.
	for _, typed := range []string{folder, ` "` + folder + `" `} {
		answer := w.post("/api/export", exportBody(typed), 200)
		names := exports(t, folder)
		if want := fmt.Sprintf(`{"folder":%q}`, filepath.Join(folder, names[len(names)-1])); answer != want {
			t.Errorf("got %s, want %s", answer, want)
		}
	}
	names := exports(t, folder)
	day := strings.TrimPrefix(names[0], "Deer Dairy export ")
	if len(names) != 2 || names[1] != names[0]+" (2)" || day != before && day != today() {
		t.Errorf("the exports are %q", names)
	}
	for file, want := range map[string]string{"README.txt": ui.Text("export_readme", "date", day), "2026/2026-12-24.md": "\na quiet day\n"} {
		content, err := os.ReadFile(filepath.Join(folder, names[0], file))
		if err != nil || !strings.HasSuffix(string(content), want) || strings.ContainsAny(want, "{}") {
			t.Errorf("%s is %q, want %q at its end: %v", file, content, want, err)
		}
	}

	file := filepath.Join(folder, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	const missing = `{"error":"export_folder_missing"}`
	for _, typed := range []string{filepath.Join(folder, "missing"), file, filepath.Join(folder, strings.Repeat("long", 100)), "exports", ""} {
		w.expect("POST", "/api/export", w.secret, exportBody(typed), 400, missing)
	}
	readOnly := t.TempDir()
	disktest.SetRights(t, readOnly, disktest.ReadingOnly)
	w.expect("POST", "/api/export", w.secret, exportBody(readOnly), 409, `{"error":"export_folder_not_writable"}`)
	disktest.SetRights(t, readOnly, disktest.AllRights)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if lines := log(); len(exports(t, folder)) != 2 || strings.Count(lines, `msg="exported the journal" entries=1`) != 2 ||
		!strings.Contains(lines, `msg="did not export the journal"`) || strings.Contains(lines, filepath.Base(folder)) {
		t.Errorf("logged\n%s", lines)
	}
}

func TestPartialExportHasOnlyTheChosenEntries(t *testing.T) {
	log := captureLog(t)
	w := newWriter(t)
	w.save(firstEntry, 1, `"text":"a quiet lake","newTags":["Summer"]`)
	w.save(secondEntry, 1, `"text":"a wild lake"`)
	folder := t.TempDir()
	chosen := func(from, text string) string {
		tag := w.id("/api/entries/read", `{"id":"`+firstEntry+`"}`, `"tags":[`)
		return fmt.Sprintf(`{"from":%q,"to":"2026-12-24","tags":[%s],"text":%q,%s`, from, tag, text, exportBody(folder)[1:])
	}
	w.post("/api/export", chosen("2026-12-24", "lake"), 200)
	names := exports(t, folder)
	files, _ := filepath.Glob(filepath.Join(folder, names[0], "2026", "*.md"))
	if len(files) != 1 {
		t.Fatalf("%d entries were exported, want one", len(files))
	}
	if content, err := os.ReadFile(files[0]); err != nil || !strings.HasSuffix(string(content), "\na quiet lake\n") {
		t.Errorf("exported %q: %v", content, err)
	}
	const noEntries = `{"error":"export_no_entries"}`
	w.expect("POST", "/api/export", w.secret, chosen("2026-12-24", "wild"), 409, noEntries)
	w.expect("POST", "/api/export", w.secret, chosen("2026-12-25", ""), 409, noEntries)
	w.expect("POST", "/api/export", w.secret, chosen("yesterday", ""), 400, `{"error":"bad_request"}`)
	if len(exports(t, folder)) != 1 {
		t.Errorf("the exports are %q", exports(t, folder))
	}
	if lines := log(); strings.Contains(lines, "lake") || strings.Contains(lines, "wild") || strings.Contains(lines, "2026-12-24") || strings.Contains(lines, "ERROR") {
		t.Errorf("logged\n%s", lines)
	}
}

func TestExportOfADamagedJournalSaysHowMuchIsMissing(t *testing.T) {
	data, folder := t.TempDir(), t.TempDir()
	s := newServerIn(t, data, nil)
	w := writer{s, s.sessions.unlock(s.createJournal(), nil)}
	w.save(firstEntry, 1, `"text":"a"`)
	w.save(secondEntry, 1, fmt.Sprintf(`"text":"b","addAttachments":[%q]`, w.addFile("lake.txt", "text/plain", []byte("a lake")).ID))
	s.app.Lock(app.ReasonLock)
	s.spoilAttachment()
	changeDatabase(t, data, func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE records SET data = x'00' WHERE id = x'` + firstEntry + `'`)
		return err
	})
	w.secret = s.sessions.unlock(s.unlock(), nil)
	answer := w.post("/api/export", exportBody(folder), 200)
	name := exports(t, folder)[0]
	if want := fmt.Sprintf(`{"folder":%q,"attachmentsMissing":true}`, filepath.Join(folder, name)); answer != want {
		t.Errorf("got %s, want %s", answer, want)
	}
	readme, err := os.ReadFile(filepath.Join(folder, name, "README.txt"))
	want := ui.Text("export_readme", "date", strings.TrimPrefix(name, "Deer Dairy export ")) + ui.Text("export_readme_damage") + ui.Text("export_readme_damaged_items", "number", "1") +
		ui.Text("export_readme_missing") + "- 2026/2026-12-24.md: lake.txt\n"
	if err != nil || string(readme) != want || strings.ContainsAny(want, "{}") {
		t.Errorf("the README is %q, want %q: %v", readme, want, err)
	}
	if entries, _ := filepath.Glob(filepath.Join(folder, name, "2026", "*.md")); len(entries) != 1 {
		t.Errorf("%d entries were exported, want the one that is intact", len(entries))
	}
}

// holdAfterFirstEntry makes the next export wait after its first entry. It returns a channel that is closed when the export
// waits, and a function that lets it go on.
func holdAfterFirstEntry(t *testing.T) (waiting <-chan struct{}, release func()) {
	reached, released := make(chan struct{}), make(chan struct{})
	var once sync.Once
	afterEntry = func() {
		once.Do(func() {
			close(reached)
			<-released
		})
	}
	t.Cleanup(func() { afterEntry = func() {} })
	return reached, sync.OnceFunc(func() { close(released) })
}

func TestExportThatIsStoppedLeavesNothing(t *testing.T) {
	for name, test := range map[string]struct {
		stop func(w writer, connection net.Conn, request context.Context)
		// slowly means that the export needs longer to remove its files than locking takes.
		slowly bool
	}{
		"by Lock": {stop: func(w writer, _ net.Conn, _ context.Context) { w.app.Lock(app.ReasonLock) }},
		"by Quit": {stop: func(w writer, _ net.Conn, _ context.Context) { w.app.Quit(app.ReasonQuit) }, slowly: true},
		"by a night asleep": {stop: func(w writer, _ net.Conn, _ context.Context) {
			w.mu.Lock()
			w.slept = 8 * time.Hour
			w.mu.Unlock()
			w.expect("GET", "/api/state", w.secret, "", 200, w.stateLocked())
			w.app.Lock(app.ReasonLock) // waits until the journal is closed
		}},
		"by the page": {stop: func(_ writer, connection net.Conn, request context.Context) {
			_ = connection.Close()
			<-request.Done()
			time.Sleep(100 * time.Millisecond) // the context of the export ends a moment later
		}},
	} {
		t.Run(name, func(t *testing.T) {
			log := captureLog(t)
			requests := make(chan context.Context, 1)
			s := newServer(t, func(s *Server) {
				routes := s.routes()
				for i, route := range routes {
					if route.pattern == "POST /api/export" {
						routes[i].guard.handle = func(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
							requests <- r.Context()
							return route.guard.handle(w, r, handle)
						}
					}
				}
				s.setRoutes(routes)
			})
			w := writer{s, s.sessions.unlock(s.createJournal(), nil)}
			w.save(firstEntry, 1, `"text":"a"`)
			w.save(secondEntry, 1, `"text":"b"`)
			folder := t.TempDir()
			waiting, release := holdAfterFirstEntry(t)
			defer release()

			connection, err := net.Dial("tcp4", fmt.Sprint("127.0.0.1:", s.port))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = connection.Close() }()
			body := exportBody(folder)
			if _, err := fmt.Fprintf(connection, "POST /api/export HTTP/1.1\r\n%s\r\n%s\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s",
				s.hostHeader(), sameOrigin, w.secret.Reveal(), len(body), body); err != nil {
				t.Fatal(err)
			}
			select {
			case <-waiting:
			case <-time.After(20 * time.Second):
				t.Fatal("the export did not start")
			}
			if written, _ := filepath.Glob(filepath.Join(folder, "*.tmp", "2026", "*.md")); len(written) != 1 {
				t.Errorf("%d entries are written", len(written))
			}
			test.stop(w, connection, <-requests)
			if test.slowly {
				time.AfterFunc(2*time.Second, release)
				<-w.ended // a real app would be gone now
			} else {
				release()
				for deadline := time.Now().Add(20 * time.Second); !strings.Contains(log(), `route="POST /api/export"`); time.Sleep(10 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatal("the request did not end")
					}
				}
			}
			if left, err := os.ReadDir(folder); err != nil || len(left) > 0 {
				t.Errorf("%d things are left in the folder: %v", len(left), err)
			}
			if lines := log(); !strings.Contains(lines, `msg="did not export the journal"`) || strings.Contains(lines, "ERROR") {
				t.Errorf("logged\n%s", lines)
			}
		})
	}
}

// The writer does nothing else for longer than the ten minutes after which the journal locks.
func TestRunningExportCountsAsActivity(t *testing.T) {
	s := newServer(t, nil)
	w := writer{s, s.sessions.unlock(s.createJournal(), nil)}
	s.follow(w.secret)
	w.save(firstEntry, 1, `"text":"a"`)
	folder := t.TempDir()
	sleep := func(duration time.Duration) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.slept += duration
	}
	sleep(9 * time.Minute)
	waiting, release := holdAfterFirstEntry(t)
	defer release()
	answered := make(chan string, 1)
	go func() {
		_, answer := w.send("POST", "/api/export", w.secret, exportBody(folder))
		answered <- answer
	}()
	select {
	case <-waiting:
	case <-time.After(20 * time.Second):
		t.Fatal("the export did not start")
	}
	sleep(9 * time.Minute)
	w.expectOpen(w.secret)
	release()
	if answer, names := <-answered, exports(t, folder); len(names) != 1 || answer != fmt.Sprintf(`{"folder":%q}`, filepath.Join(folder, names[0])) {
		t.Errorf("got %s, and the exports %q", answer, names)
	}
}
