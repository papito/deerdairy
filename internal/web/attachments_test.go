package web

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	_ "unsafe" // for go:linkname

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// writePiece is a variable of securestore that its own tests replace too.
//
//go:linkname writePiece github.com/papito/deerdairy/internal/securestore.writePiece
var writePiece func(file *os.File, sealed []byte) error

// upload is a request to add an attachment. Its body is sent bit by bit.
type upload struct {
	*net.TCPConn
	t *testing.T
}

// connect leaves the connection open until the test ends.
func (s *server) connect() *net.TCPConn {
	s.t.Helper()
	connection, err := net.DialTCP("tcp4", nil, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: s.port})
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { _ = connection.Close() })
	return connection
}

func (w writer) startUpload(name, mediaType, length string) upload {
	w.t.Helper()
	u := upload{w.connect(), w.t}
	u.send(fmt.Appendf(nil, "POST /api/attachments/add HTTP/1.1\r\n%s\r\n%s\r\nAuthorization: Bearer %s\r\nX-File-Name: %s\r\nContent-Type: %s\r\n%s\r\n\r\n",
		w.hostHeader(), sameOrigin, w.secret.Reveal(), name, mediaType, length))
	return u
}

func contentLength(length int) string { return fmt.Sprint("Content-Length: ", length) }

func (u upload) send(content []byte) {
	u.t.Helper()
	if _, err := u.Write(content); err != nil {
		u.t.Fatal(err)
	}
}

func (u upload) answer() (status int, answer string) {
	u.t.Helper()
	response, err := http.ReadResponse(bufio.NewReader(u), nil)
	if err != nil {
		u.t.Fatal(err)
	}
	content, err := io.ReadAll(response.Body)
	if err != nil {
		u.t.Fatal(err)
	}
	return response.StatusCode, string(content)
}

// added returns the attachment that an upload has added.
func (u upload) added() (added journal.Attachment) {
	u.t.Helper()
	status, answer := u.answer()
	if err := json.Unmarshal([]byte(answer), &added); err != nil || status != http.StatusOK {
		u.t.Fatalf("status %d, %s, %v", status, answer, err)
	}
	return added
}

func (w writer) contentOf(id securestore.ID) (content []byte) {
	w.t.Helper()
	if err := w.unlock().Use(w.t.Context(), func(_ context.Context, j *journal.Journal) error {
		file, err := j.OpenAttachment(id)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		content, err = io.ReadAll(file)
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	return content
}

func (s *server) attachmentFiles() []string {
	s.t.Helper()
	files, err := filepath.Glob(filepath.Join(s.folder, "journal", "attachments", "*"))
	if err != nil {
		s.t.Fatal(err)
	}
	return files
}

// spoilAttachment changes the content of the only file, but not its size.
func (s *server) spoilAttachment() {
	s.t.Helper()
	file := s.attachmentFiles()[0]
	info, err := os.Stat(file)
	if err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(file, make([]byte, info.Size()), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long until %s", what)
		}
	}
}

func TestTypeOfAnUploadedFileComesFromItsContent(t *testing.T) {
	log := captureLog(t)
	w := newWriter(t)
	const unknown, page = "application/octet-stream", "<!DOCTYPE html><script>alert(1)</script>"
	for _, test := range []struct {
		name, claimed, content, want string
		image                        bool
	}{
		{"lake.jpg", "image/jpeg", "\xff\xd8\xff\xe0 lake", "image/jpeg", true},
		{"lake.txt", "text/plain", "\x89PNG\r\n\x1a\n lake", "image/png", true},
		{"lake", "", "GIF89a lake", "image/gif", true},
		{"lake.webp", "image/webp", "RIFF\x10\x00\x00\x00WEBPVP8 lake", "image/webp", true},
		{"lake.avif", "", "\x00\x00\x00\x18ftypmif1\x00\x00\x00\x00miafavif lake", "image/avif", true},
		{"lake.heic", "", "\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic lake", "image/heic", true},
		{"false.jpg", "image/jpeg", page, unknown, false},
		{"false.png", "IMAGE/PNG; a=b", page, unknown, false},
		{"lake.svg", "image/svg+xml", "<svg/>", "image/svg+xml", false},
		{"lake.mp4", "video/mp4", "\x00\x00\x00\x14ftypisom\x00\x00\x00\x00mp42avif", "video/mp4", false},
		{"lake.wav", "audio/wav", "RIFF\x10\x00\x00\x00WAVEfmt ", "audio/wav", false},
		{"short.heic", "", "\x00\x00\x00\x04ftyp", unknown, false},
		{"湖 🏔 \"a\";\r\nb%.txt", "text/plain; charset=utf-8", "lake", "text/plain", false},
		{"empty.txt", "what is this", "", unknown, false},
	} {
		u := w.startUpload(url.PathEscape(test.name), test.claimed, contentLength(len(test.content)))
		u.send([]byte(test.content))
		added := u.added()
		if want := (journal.Attachment{ID: added.ID, Name: test.name, Type: test.want, Size: int64(len(test.content)), Image: test.image}); added != want {
			t.Errorf("added %+v, want %+v", added, want)
		}
		if content := w.contentOf(added.ID); string(content) != test.content {
			t.Errorf("%s has the content %q", test.name, content)
		}
	}
	if lines := log(); strings.Contains(lines, "lake") || strings.Contains(lines, "image/") || !strings.Contains(lines, `route="POST /api/attachments/add" status=200`) {
		t.Errorf("logged\n%s", lines)
	}
}

func TestUploadsThatAreRefused(t *testing.T) {
	log := captureLog(t)
	w := newWriter(t)
	// The body ends early, so an upload that is not refused before it is received is a bad request.
	expect := func(name, length string, wantStatus int, want string) {
		t.Helper()
		u := w.startUpload(name, "", length)
		u.send([]byte("half"))
		if err := u.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		if status, answer := u.answer(); status != wantStatus || answer != want {
			t.Errorf("%.20s, %s: status %d, %s", name, length, status, answer)
		}
		if files := w.attachmentFiles(); len(files) > 0 {
			t.Errorf("%.20s, %s: left %d files", name, length, len(files))
		}
	}
	const badRequest = `{"error":"bad_request"}`
	expect("lake.jpg", contentLength(500<<20+1), 413, `{"error":"attachment_too_large"}`)
	expect("lake.jpg", contentLength(500<<20), 400, badRequest)
	expect("lake.jpg", "Transfer-Encoding: chunked", 400, badRequest)
	for _, name := range []string{"", "%zz", "%ff", strings.Repeat("a", 1025)} {
		expect(name, contentLength(4), 400, badRequest)
	}

	write, pieces := writePiece, 0
	t.Cleanup(func() { writePiece = write })
	writePiece = func(file *os.File, sealed []byte) error {
		if pieces++; pieces == 2 {
			return &os.PathError{Op: "write", Path: "lake.jpg", Err: disktest.ErrFull}
		}
		return write(file, sealed)
	}
	large := make([]byte, 20<<20)
	u := w.startUpload("lake.jpg", "", contentLength(len(large)))
	u.send(large) // a browser reads the answer only after that
	if status, answer := u.answer(); status != 507 || answer != `{"error":"disk_full"}` || pieces != 2 || len(w.attachmentFiles()) > 0 {
		t.Errorf("on a full disk: status %d, %s, %d pieces, %d files", status, answer, pieces, len(w.attachmentFiles()))
	}
	writePiece = write

	w.save(firstEntry, 1, `"text":"a"`)
	w.app.Lock(app.ReasonLock)
	changeDatabase(t, w.folder, func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE records SET data = x'00'`)
		return err
	})
	w.secret = w.sessions.unlock(w.unlock(), nil)
	expect("lake.jpg", contentLength(100), 409, `{"error":"damaged"}`)
	if lines := log(); strings.Contains(lines, "lake") || strings.Contains(lines, `msg="a request failed"`) {
		t.Errorf("logged\n%s", lines)
	}
}

func TestLargeUploadUsesLittleMemoryAndLeavesNothingWhenItIsStopped(t *testing.T) {
	const sent = 32 // MiB
	for name, stop := range map[string]func(w writer, u upload){
		"by the page": func(_ writer, u upload) { _ = u.Close() },
		"by Lock":     func(w writer, _ upload) { w.app.Lock(app.ReasonLock) },
		"by Quit":     func(w writer, _ upload) { w.app.Quit(app.ReasonQuit); <-w.ended },
	} {
		t.Run(name, func(t *testing.T) {
			log := captureLog(t)
			w := newWriter(t)
			before := usedMemory()
			u := w.startUpload("lake.jpg", "", contentLength((sent+1)<<20))
			piece := bytes.Repeat([]byte("lake"), 1<<18)
			for range sent {
				u.send(piece)
			}
			eventually(t, "the file is on the disk", func() bool {
				files := w.attachmentFiles()
				if len(files) != 1 {
					return false
				}
				info, err := os.Stat(files[0])
				return err == nil && info.Size() >= sent<<20
			})
			if used := usedMemory() - before; used > sent<<20/2 {
				t.Errorf("uses %d MiB of memory after receiving %d MiB", used>>20, sent)
			}
			stop(w, u)
			eventually(t, "the file is gone", func() bool { return len(w.attachmentFiles()) == 0 })
			if lines := log(); strings.Contains(lines, "level=ERROR") {
				t.Errorf("logged\n%s", lines)
			}
		})
	}
}

func usedMemory() int64 {
	runtime.GC()
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	return int64(memory.HeapAlloc)
}

func TestEntriesAreSavedDuringALongUpload(t *testing.T) {
	w := newWriter(t)
	content := bytes.Repeat([]byte("lake"), 1<<19)
	u := w.startUpload("lake.txt", "text/plain", contentLength(len(content)))
	half := len(content) / 2
	u.send(content[:half])
	eventually(t, "the upload has begun", func() bool { return len(w.attachmentFiles()) == 1 })
	w.save(firstEntry, 1, `"text":"a"`)
	if !testing.Short() {
		time.Sleep(12 * time.Second) // longer than the server's time limit for other requests
	}
	u.send(content[half:])
	added := u.added()
	if !bytes.Equal(w.contentOf(added.ID), content) {
		t.Error("the content has changed")
	}
	w.save(firstEntry, 2, `"addAttachments":["`+added.ID.String()+`"]`)
	if entry := w.post("/api/entries/read", `{"id":"`+firstEntry+`"}`, 200); !strings.Contains(entry, `"name":"lake.txt"`) {
		t.Errorf("got %s", entry)
	}
}
