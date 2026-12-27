package web

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/journal"
)

const smallPNG = "\x89PNG\r\n\x1a\n small lake"

func (w writer) addThumbnail(photo journal.Attachment, content string, wantStatus int, want string) {
	w.t.Helper()
	w.expect("POST", "/api/attachments/"+photo.ID.String()+"/thumbnail", w.secret, content, wantStatus, want)
}

func TestThumbnailIsShownAtTheAddressOfItsOriginal(t *testing.T) {
	log := captureLog(t)
	w := newWriter(t)
	photo := w.addFile("lake.jpg", "", []byte("\xff\xd8\xff\xe0 lake"))
	w.save(firstEntry, 1, `"addAttachments":["`+photo.ID.String()+`"]`)
	entry := func() string { return w.post("/api/entries/read", `{"id":"`+firstEntry+`"}`, 200) }
	address := w.addressesOf(photo)[0]
	expect := func(want int, wantContent string) {
		t.Helper()
		response, content := w.open(address + "/thumbnail")
		if response.StatusCode != want || content != wantContent {
			t.Errorf("status %d, %q", response.StatusCode, content)
		}
		if checkHeaders(t, response); want == 200 && response.Header.Get("Content-Type") != "image/png" {
			t.Errorf("headers %q", response.Header)
		}
		if has := strings.Contains(entry(), `"image":true,"thumbnail":true`); has != (want == 200) {
			t.Errorf("the entry has a thumbnail: %v", has)
		}
	}
	expect(404, `{"error":"not_found"}`)
	w.addThumbnail(photo, smallPNG, 204, "")
	expect(200, smallPNG)
	w.addThumbnail(photo, smallPNG+" again", 204, "")
	expect(200, smallPNG+" again")
	if response, content := w.open(address); response.StatusCode != 200 || content != "\xff\xd8\xff\xe0 lake" {
		t.Errorf("the original: status %d, %q", response.StatusCode, content)
	}

	for _, file := range w.attachmentFiles() {
		if info, err := os.Stat(file); err != nil || info.Size() == photo.Size+28 {
			continue
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	if response, answer := w.open(address + "/thumbnail"); response.StatusCode != 409 || answer != `{"error":"damaged"}` {
		t.Errorf("without its file: status %d, %s", response.StatusCode, answer)
	}
	w.addThumbnail(photo, smallPNG, 204, "")
	expect(200, smallPNG)

	lines := log()
	for _, private := range []string{"lake", "image/", photo.ID.String(), address} {
		if strings.Contains(lines, private) {
			t.Errorf("%s is in the log", private)
		}
	}
	if !strings.Contains(lines, `route="POST /api/attachments/{id}/thumbnail" status=204`) {
		t.Errorf("logged\n%s", lines)
	}
}

func TestThumbnailsThatAreRefused(t *testing.T) {
	w := newWriter(t)
	photo, text := w.addFile("lake.jpg", "", []byte("\xff\xd8\xff\xe0 lake")), w.addFile("false.jpg", "image/jpeg", []byte("lake"))
	const badRequest, gone = `{"error":"bad_request"}`, `{"error":"gone"}`
	w.addThumbnail(text, smallPNG, 404, gone)
	w.addThumbnail(journal.Attachment{ID: photo.ID}, "<svg/>", 400, badRequest)
	w.addThumbnail(journal.Attachment{}, smallPNG, 404, gone)
	w.addThumbnail(photo, smallPNG+strings.Repeat("a", 2<<20), 413, `{"error":"too_large"}`)
	w.expect("POST", "/api/attachments/lake/thumbnail", w.secret, smallPNG, 400, badRequest)
	if files := len(w.attachmentFiles()); files != 2 {
		t.Errorf("there are %d files", files)
	}
}

// The page can make thumbnails while nobody is at the computer.
func TestThumbnailDoesNotCountAsActivity(t *testing.T) {
	w := newWriter(t)
	photo := w.addFile("lake.jpg", "", []byte("\xff\xd8\xff\xe0 lake"))
	w.follow(w.secret)
	sleep := func(duration time.Duration) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.slept += duration
	}
	sleep(9 * time.Minute)
	w.addThumbnail(photo, smallPNG, 204, "")
	w.expectOpen(w.secret)
	sleep(2 * time.Minute)
	w.expect("GET", "/api/state", w.secret, "", 200, w.stateLocked())
}
