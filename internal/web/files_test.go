package web

import (
	"bufio"
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

func (w writer) addFile(name, mediaType string, content []byte) journal.Attachment {
	w.t.Helper()
	u := w.startUpload(url.PathEscape(name), mediaType, contentLength(len(content)))
	u.send(content)
	return u.added()
}

func (w writer) addressesOf(attachments ...journal.Attachment) (addresses []string) {
	w.t.Helper()
	var ids []securestore.ID
	for _, a := range attachments {
		ids = append(ids, a.ID)
	}
	body, err := json.Marshal(map[string]any{"ids": ids})
	if err != nil {
		w.t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(w.post("/api/attachments/addresses", string(body), 200)), &addresses); err != nil || len(addresses) != len(ids) {
		w.t.Fatalf("got %q, %v", addresses, err)
	}
	return addresses
}

// open asks for a file the way an image or a link in the page does: without the secret of the session.
func (s *server) open(address string) (*http.Response, string) {
	s.t.Helper()
	return s.sendRaw("GET "+address+" HTTP/1.1", []string{s.hostHeader(), sameOrigin}, "")
}

func TestOnlyImagesAreShownAndOtherFilesAreSaved(t *testing.T) {
	log := captureLog(t)
	w := newWriter(t)
	const page = "<!DOCTYPE html><script>alert(1)</script>"
	var secrets []string
	for _, test := range []struct {
		name, claimed, content, shown, saved string
	}{
		{"lake.jpg", "", "\xff\xd8\xff\xe0 lake", "image/jpeg", "lake.jpg"},
		{"lake.heic", "", "\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic lake", "image/heic", "lake.heic"},
		{"lake.html", "text/html", page, "", "lake.html"},
		{"lake.svg", "image/svg+xml", "<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>", "", "lake.svg"},
		{"lake.bmp", "image/bmp", "BM lake", "", "lake.bmp"},
		{"false.png", "image/png", page, "", "false.png"},
		{"empty", "", "", "", "empty"},
		{"lake 100%25;=\"\r\nX-Lake: a\\b/湖🏔\u202Egpj.exe", "", "lake", "", "lake 100%2525%3B%3D___X-Lake_ a_b_%E6%B9%96%F0%9F%8F%94_gpj.exe"},
	} {
		attachment := w.addFile(test.name, test.claimed, []byte(test.content))
		address := w.addressesOf(attachment)[0]
		secrets = append(secrets, address, attachment.ID.String())
		if !strings.HasPrefix(address, "/files/") || strings.Contains(address, attachment.ID.String()) {
			t.Errorf("%s has the address %s", test.name, address)
		}
		for path, shown := range map[string]string{address: test.shown, address + "/save": ""} {
			response, content := w.open(path)
			mediaType, policy, disposition := response.Header.Get("Content-Type"), []string{headers["Content-Security-Policy"]}, ""
			want := shown
			if shown == "" {
				want, policy = "application/octet-stream", append(policy, "sandbox")
				disposition = "attachment; filename*=UTF-8''" + strings.ReplaceAll(test.saved, " ", "%20")
			}
			if response.StatusCode != 200 || content != test.content || response.ContentLength != int64(len(content)) || mediaType != want ||
				!slices.Equal(response.Header["Content-Security-Policy"], policy) || response.Header.Get("Content-Disposition") != disposition {
				t.Errorf("%q: status %d, headers %q, %q", test.name, response.StatusCode, response.Header, content)
			}
			for name, value := range headers {
				if name != "Content-Security-Policy" && response.Header.Get(name) != value {
					t.Errorf("%q: %s is %q", test.name, name, response.Header[name])
				}
			}
		}
	}
	lines := log()
	for _, secret := range append(secrets, "lake") {
		if strings.Contains(lines, secret) {
			t.Errorf("%s is in the log", secret)
		}
	}
	if !strings.Contains(lines, `route="GET /files/{address}" status=200`) {
		t.Errorf("logged\n%s", lines)
	}
}

func TestAddressOfAFileWorksOnlyForOneSession(t *testing.T) {
	w := newWriter(t)
	photo, other := w.addFile("lake.jpg", "", []byte("\xff\xd8\xff\xe0 lake")), w.addFile("b.txt", "", nil)
	expect := func(address string, want int) {
		t.Helper()
		for _, path := range []string{address, address + "/save"} {
			if response, answer := w.open(path); response.StatusCode != want {
				t.Errorf("status %d, want %d, %q", response.StatusCode, want, answer)
			}
		}
	}
	addresses := w.addressesOf(photo, other, photo)
	address := addresses[0]
	if again := w.addressesOf(photo)[0]; address != addresses[2] || address != again || address == addresses[1] {
		t.Errorf("got the addresses %q and then %q", addresses, again)
	}
	second := writer{w.server, w.sessions.unlock(w.unlock(), nil)}
	if inSecond := second.addressesOf(photo)[0]; inSecond == address {
		t.Error("two sessions have the same address")
	}
	expect(address, 200)
	expect("/files/"+photo.ID.String(), 401)
	expect("/files/"+w.secret.Reveal(), 401)
	expect(w.addressesOf(journal.Attachment{ID: securestore.NewID()})[0], 404)
	for _, site := range []string{"cross-site", "same-site", "none"} {
		if response, _ := w.sendRaw("GET "+address+" HTTP/1.1", []string{w.hostHeader(), "Sec-Fetch-Site: " + site}, ""); response.StatusCode != 403 {
			t.Errorf("%s: status %d", site, response.StatusCode)
		}
	}

	response, _ := w.sendRaw("HEAD "+address+"/save HTTP/1.1", []string{w.hostHeader(), sameOrigin}, "")
	if response.StatusCode != 200 || response.ContentLength != 9 {
		t.Errorf("HEAD: status %d, headers %q", response.StatusCode, response.Header)
	}

	w.app.Lock(app.ReasonLock)
	expect(address, 401)
	state := []string{w.hostHeader(), sameOrigin, "Authorization: Bearer " + w.startSession().Reveal()}
	if response, _ := w.sendRaw("GET /api/state HTTP/1.1", state, ""); response.Header.Get("Clear-Site-Data") != `"cache"` {
		t.Errorf("the browser keeps the images: status %d, headers %q", response.StatusCode, response.Header)
	}
	w.secret = w.sessions.unlock(w.unlock(), nil)
	expect(address, 401)
}

// startDownload receives only the start of a file.
func (w writer) startDownload(address string) *http.Response {
	w.t.Helper()
	connection := w.connect()
	if _, err := fmt.Fprintf(connection, "GET %s/save HTTP/1.1\r\n%s\r\n%s\r\n\r\n", address, w.hostHeader(), sameOrigin); err != nil {
		w.t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(connection), nil)
	if err != nil {
		w.t.Fatal(err)
	}
	return response
}

// large is more than the buffers of a connection can hold.
const large = 32 << 20

func TestDownloadThatIsNotCompleteFails(t *testing.T) {
	content := bytes.Repeat([]byte("lake"), large/4)
	for name, stop := range map[string]func(w writer){
		"after damage": func(w writer) {
			file, err := os.OpenFile(w.attachmentFiles()[0], os.O_WRONLY, 0)
			if err != nil {
				w.t.Fatal(err)
			}
			if _, err := file.WriteAt([]byte("damage"), large-100); err != nil {
				w.t.Error(err)
			}
			if err := file.Close(); err != nil {
				w.t.Error(err)
			}
		},
		"after Lock": func(w writer) { w.app.Lock(app.ReasonLock) },
		"after Quit": func(w writer) { w.app.Quit(app.ReasonQuit); <-w.ended },
	} {
		t.Run(name, func(t *testing.T) {
			log := captureLog(t)
			w := newWriter(t)
			d := w.startDownload(w.addressesOf(w.addFile("lake.txt", "", content))[0])
			start := time.Now()
			stop(w)
			if took := time.Since(start); took > 3*time.Second {
				t.Errorf("waited %s for a page that does not read", took)
			}
			if received, err := io.ReadAll(d.Body); err == nil || d.ContentLength != large || len(received) >= large {
				t.Errorf("received %d of %d bytes, %v", len(received), d.ContentLength, err)
			}
			if lines := log(); strings.Contains(lines, "level=ERROR") || strings.Contains(lines, "is damaged") != (name == "after damage") {
				t.Errorf("logged\n%s", lines)
			}
		})
	}
}

func TestDamageAtTheStartOfAFileIsExplained(t *testing.T) {
	w := newWriter(t)
	address := w.addressesOf(w.addFile("lake.jpg", "", []byte("\xff\xd8\xff\xe0 lake")))[0]
	w.spoilAttachment()
	if response, answer := w.open(address); response.StatusCode != 409 || answer != `{"error":"damaged"}` {
		t.Errorf("status %d, %s", response.StatusCode, answer)
	}
}

func TestEntriesAreSavedDuringALongDownload(t *testing.T) {
	w := newWriter(t)
	content := bytes.Repeat([]byte("lake"), large/4)
	before := usedMemory()
	d := w.startDownload(w.addressesOf(w.addFile("lake.txt", "", content))[0])
	w.save(firstEntry, 1, `"text":"a"`)
	if !testing.Short() {
		time.Sleep(12 * time.Second) // longer than the server's time limit for a request
	}
	if used := usedMemory() - before; used > large/2 {
		t.Errorf("uses %d MiB of memory for a file of %d MiB", used>>20, large>>20)
	}
	if received, err := io.ReadAll(d.Body); err != nil || !bytes.Equal(received, content) {
		t.Errorf("received %d bytes, %v", len(received), err)
	}
}
