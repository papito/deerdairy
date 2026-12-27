package web

import (
	"encoding/json/v2"
	"net/http"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
)

func TestCheckSaysWhatItHasFound(t *testing.T) {
	w := newWriter(t)
	first := w.startSession()
	ask := func(method string) (found app.Checked) {
		t.Helper()
		status, answer := w.send(method, "/api/check", w.secret, "")
		if err := json.Unmarshal([]byte(answer), &found, json.MatchCaseInsensitiveNames(true)); status != http.StatusOK || err != nil {
			t.Fatalf("status %d, %q, %v", status, answer, err)
		}
		return found
	}
	w.addFile("lake.jpg", "", []byte("photo"))
	start := time.Now()
	if found := ask("POST"); found.Finished.Before(start.Truncate(time.Second)) || found.Database || found.Attachments != 0 {
		t.Errorf("a check of an intact journal found %+v", found)
	}

	w.spoilAttachment()
	for _, method := range []string{"POST", "GET"} {
		if found := ask(method); found.Attachments != 1 || found.Database {
			t.Errorf("%s: %+v", method, found)
		}
	}
	w.expect("POST", "/api/backups/make", w.secret, "", 409, `{"error":"damaged"}`)
	w.expect("POST", "/api/check", first, "", 401, `{"error":"locked"}`)
	w.app.Lock(app.ReasonLock)
	w.expect("GET", "/api/check", w.secret, "", 401, `{"error":"unauthorized"}`)
}
