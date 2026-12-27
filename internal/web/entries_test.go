package web

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/securestore"
)

// writer is an unlocked tab.
type writer struct {
	*server
	secret secret
}

func newWriter(t *testing.T) writer {
	s := newServer(t, nil)
	return writer{s, s.sessions.unlock(s.createJournal(), nil)}
}

const firstEntry, secondEntry = "0123456789abcdef0123456789abcdef", "abcdef0123456789abcdef0123456789"

// post returns the answer, in which times, revisions and identifiers of tags and past versions have fixed values.
func (w writer) post(path, body string, wantStatus int) string {
	w.t.Helper()
	method := "POST"
	if body == "" {
		method = "GET"
	}
	status, answer := w.send(method, path, w.secret, body)
	if status != wantStatus {
		w.t.Fatalf("%s %s: status %d, %s", path, body, status, answer)
	}
	return answer
}

var (
	anyTime     = regexp.MustCompile(`"\d{4}-\d\d-\d\dT[^"]+"`)
	anyRevision = regexp.MustCompile(`"revision":[1-9]\d*`)
	anyID       = regexp.MustCompile(`"[0-9a-f]{32}"`)
)

func (w writer) expectAnswer(path, body, want string) {
	w.t.Helper()
	answer := anyRevision.ReplaceAllString(anyTime.ReplaceAllString(w.post(path, body, 200), "TIME"), `"revision":7`)
	answer = anyID.ReplaceAllStringFunc(answer, func(id string) string {
		if id == `"`+firstEntry+`"` || id == `"`+secondEntry+`"` {
			return id[:6] + `"`
		}
		return "ID"
	})
	if answer != want {
		w.t.Errorf("%s %s:\n got %s\nwant %s", path, body, answer, want)
	}
}

func (w writer) save(entry string, number int, fields string) string {
	w.t.Helper()
	return w.post("/api/entries/save", w.saveBody(entry, number, fields), 200)
}

func (w writer) saveBody(entry string, number int, fields string) string {
	return fmt.Sprintf(`{"entry":%q,"session":%q,"number":%d,"date":"2026-12-24","offset":-300,%s}`, entry, entry, number, fields)
}

// id returns the first identifier in the answer to a question.
func (w writer) id(path, body, after string) string {
	w.t.Helper()
	_, answer, _ := strings.Cut(w.post(path, body, 200), after)
	found := anyID.FindString(answer)
	if found == "" {
		w.t.Fatalf("%s: no identifier after %s", path, after)
	}
	return found
}

func TestEntriesTagsAttachmentsAndDays(t *testing.T) {
	w := newWriter(t)
	attachment := w.addFile("lake.jpg", "", []byte("\xff\xd8\xff\xe0.")).ID.String()
	const photo = `{"id":ID,"name":"lake.jpg","type":"image/jpeg","size":5,"image":true}`
	w.expectAnswer("/api/entries/save", w.saveBody(firstEntry, 1, `"base":0,"text":"# One\n\nmore","newTags":["Work"],"addAttachments":["`+attachment+`"]`),
		`{"revision":7,"tags":[ID],"attachments":[ID]}`)
	w.expectAnswer("/api/entries/save", w.saveBody(secondEntry, 1, `"newTags":["work"]`), `{"revision":7,"tags":[ID],"attachments":[]}`)
	w.expectAnswer("/api/entries/save", w.saveBody(firstEntry, 2, `"text":"# Two\n\nmore","removeTags":[],"addTags":[]`), `{"revision":7,"tags":[ID],"attachments":[ID]}`)
	w.expectAnswer("/api/entries/save", strings.Replace(w.saveBody(firstEntry, 1, `"text":"late"`), `"session":"0`, `"session":"1`, 1),
		`{"revision":0,"outOfDate":true,"kept":{"entry":"01234","pastVersion":ID}}`)

	const first = `{"id":"01234","revision":7,"text":"# Two\n\nmore","date":"2026-12-24","tags":[ID],"attachments":[` + photo + `],"created":TIME,"edited":TIME,"writtenOnAnotherDay":true}`
	one := fmt.Sprintf(`{"id":%q}`, firstEntry)
	w.expectAnswer("/api/entries/read", one, first)
	w.expectAnswer("/api/day", `{"date":"2026-12-24"}`,
		`{"entries":[`+first+`,{"id":"abcde","revision":7,"text":"","date":"2026-12-24","tags":[ID],"attachments":[],"created":TIME,"edited":TIME,"writtenOnAnotherDay":true}],"total":2}`)
	w.expectAnswer("/api/day", `{"date":"2026-12-25"}`, `{"entries":[],"total":0,"previousDay":"2026-12-24"}`)
	w.expectAnswer("/api/entries/list", `{}`,
		`{"entries":[{"id":"01234","firstLine":"Two","date":"2026-12-24","tags":[ID],"attachments":[`+photo+`]},{"id":"abcde","firstLine":"","date":"2026-12-24","tags":[ID],"attachments":[]}],"total":2,"days":1}`)
	w.expectAnswer("/api/entries/list", `{"from":"2026-12-25","to":"2026-12-31","tags":[`+w.id("/api/tags", "", "")+`]}`, `{"entries":[],"total":0}`)
	w.expectAnswer("/api/entries/list", `{"text":"mor \"lake\"","tags":[`+w.id("/api/tags", "", "")+`]}`,
		`{"entries":[],"total":0}`)
	w.expectAnswer("/api/entries/list", `{"text":"two lake mor","tags":[`+w.id("/api/tags", "", "")+`]}`,
		`{"entries":[{"id":"01234","firstLine":"Two","date":"2026-12-24","tags":[ID],"attachments":[`+photo+`],"firstLineMarks":[{"start":0,"end":3}],`+
			`"excerpt":{"text":"more","marks":[{"start":0,"end":4}]},"matchingNames":[{"text":"lake.jpg","marks":[{"start":0,"end":4}]}]}],"total":1,"days":1}`)
	w.expectAnswer("/api/calendar", `{"from":"2026-11-29","to":"2027-01-02"}`, `[{"date":"2026-12-24","entries":2,"tags":[ID]}]`)
	w.expectAnswer("/api/tags", "", `{"tags":[{"id":ID,"name":"Work","entries":2,"withNothingElse":1}],"deleted":[]}`)
	w.expectAnswer("/api/kept", "", `[{"entry":"01234","pastVersion":ID}]`)
	w.post("/api/kept/told", `{"kept":`+w.post("/api/kept", "", 200)+`,"offset":0}`, 204)
	w.expectAnswer("/api/kept", "", `[]`)

	version := `{"id":` + w.id("/api/past-versions/list", one, "") + `}`
	w.expectAnswer("/api/past-versions/list", one, `[{"id":ID,"tags":[ID],"attachments":[`+photo+`],"edited":TIME,"kept":TIME,"until":TIME,"fromOutdatedTab":true}]`)
	w.expectAnswer("/api/past-versions/read", version, `{"id":ID,"tags":[ID],"attachments":[`+photo+`],"edited":TIME,"kept":TIME,"until":TIME,"fromOutdatedTab":true,"text":"late"}`)
	w.post("/api/past-versions/restore", version, 204)
	w.expectAnswer("/api/entries/list", `{"to":"2026-12-24"}`,
		`{"entries":[{"id":"01234","firstLine":"late","date":"2026-12-24","tags":[ID],"attachments":[`+photo+`]},{"id":"abcde","firstLine":"","date":"2026-12-24","tags":[ID],"attachments":[]}],"total":2,"days":1}`)
	w.post("/api/past-versions/clear", one, 204)
	w.expectAnswer("/api/past-versions/list", one, `[]`)

	tag := w.id("/api/tags", "", "")
	w.post("/api/tags/change", `{"id":`+tag+`,"color":"teal","emoji":"🏃","offset":60}`, 204)
	w.expectAnswer("/api/tags", "", `{"tags":[{"id":ID,"name":"Work","color":"teal","emoji":"🏃","entries":2,"withNothingElse":1}],"deleted":[]}`)
	w.post("/api/tags/delete", `{"id":`+tag+`}`, 204)
	w.expectAnswer("/api/tags", "", `{"tags":[],"deleted":[{"id":ID,"name":"Work","color":"teal","emoji":"🏃","deleted":TIME,"until":TIME,"entries":2,"returning":1,"entriesGone":1,"pastVersionsGone":0}]}`)
	w.expectAnswer("/api/recently-deleted", `{}`, `{"entries":[{"id":"abcde","firstLine":"","date":"2026-12-24","tags":[],"attachments":[],"deleted":TIME,"until":TIME,"neededTag":ID}],"total":1}`)
	w.post("/api/entries/restore", fmt.Sprintf(`{"id":%q}`, secondEntry), 204)

	revision := anyRevision.FindString(w.post("/api/entries/read", fmt.Sprintf(`{"id":%q}`, secondEntry), 200))
	w.save(secondEntry, 2, strings.Replace(revision, "revision", "base", 1)+`,"text":"b","newTags":["Home"],"addAttachments":["`+attachment+`"]`)
	w.expectAnswer("/api/entries/save", w.saveBody(secondEntry, 3, `"removeAttachments":["`+attachment+`"]`), `{"revision":7,"tags":[ID,ID],"attachments":[]}`)
	w.expect("POST", "/api/tags/change", w.secret, `{"id":`+tag+`,"name":"HOME"}`, 409, `{"error":"tag_name_taken","tag":`+w.id("/api/tags", "", "")+`}`)
	w.post("/api/tags/merge", `{"id":`+tag+`,"into":`+w.id("/api/tags", "", "")+`}`, 204)
	w.post("/api/tags/delete-for-good", `{"id":`+tag+`}`, 204)
	w.expectAnswer("/api/tags", "", `{"tags":[{"id":ID,"name":"Home","entries":2,"withNothingElse":0}],"deleted":[]}`)
	w.post("/api/entries/delete", one, 204)
	w.post("/api/entries/delete-for-good", one, 204)
	w.expect("POST", "/api/entries/read", w.secret, one, 404, `{"error":"gone"}`)
}

func TestPagesOfADayAndAList(t *testing.T) {
	w := newWriter(t)
	for i := range 101 {
		w.save(securestore.NewID().String(), 1, fmt.Sprintf(`"text":"%d"`, i))
	}
	for path, start := range map[string]string{"/api/day": `{"date":"2026-12-24"`, "/api/entries/list": `{"from":"2026-12-24"`} {
		var page struct {
			Entries []struct {
				ID        string `json:"id"`
				Text      string `json:"text"`
				FirstLine string `json:"firstLine"`
			} `json:"entries"`
			Next map[string]any `json:"next"`
		}
		if err := json.Unmarshal([]byte(w.post(path, start+`}`, 200)), &page); err != nil || len(page.Entries) != 100 || page.Next == nil {
			t.Fatalf("%s: %d entries, next %v, %v", path, len(page.Entries), page.Next, err)
		}
		next, err := json.Marshal(page.Next)
		if err != nil {
			t.Fatal(err)
		}
		page.Entries, page.Next = nil, nil
		if err := json.Unmarshal([]byte(w.post(path, start+`,"after":`+string(next)+`}`, 200)), &page); err != nil || len(page.Entries) != 1 || page.Next != nil {
			t.Fatalf("%s: %d entries, next %v, %v", path, len(page.Entries), page.Next, err)
		}
		if last := page.Entries[0]; last.Text+last.FirstLine != "100" {
			t.Errorf("%s: the last entry is %+v", path, last)
		}
	}
}

func TestSavesThatThePageHasToExplain(t *testing.T) {
	w := newWriter(t)
	for fields, want := range map[string]string{
		`"text":"[a](JavaScript&colon;x)"`:                         `{"error":"link_not_allowed","address":"JavaScript:x"}`,
		`"text":"![a](https://example.com/1.png)"`:                 `{"error":"image_not_allowed","address":"https://example.com/1.png"}`,
		`"text":"a","newTags":[" "]`:                               `{"error":"tag_name_unusable"}`,
		`"text":"a","newTags":["` + strings.Repeat("a", 51) + `"]`: `{"error":"tag_name_too_long"}`,
		`"text":"a","newTags":[1]`:                                 `{"error":"bad_request"}`,
		`"text":"a","tags":[]`:                                     `{"error":"bad_request"}`,
	} {
		w.expect("POST", "/api/entries/save", w.secret, w.saveBody(firstEntry, 1, fields), 400, want)
	}
	w.expect("POST", "/api/entries/save", w.secret, strings.Replace(w.saveBody(firstEntry, 1, `"text":"a"`), "-300", "900", 1), 400, `{"error":"bad_request"}`)
	w.expect("POST", "/api/day", w.secret, `{}`, 400, `{"error":"bad_request"}`)

	fits := func(length int) string {
		empty := w.saveBody(firstEntry, 1, `"text":""`)
		return w.saveBody(firstEntry, 1, `"text":"`+strings.Repeat("a", length-len(empty))+`"`)
	}
	for _, size := range []int{maxEntry + 1, 3 * maxEntry} {
		w.expect("POST", "/api/entries/save", w.secret, fits(size), 413, `{"error":"too_large"}`)
	}
	w.expectAnswer("/api/entries/list", `{}`, `{"entries":[],"total":0}`)
	w.expectAnswer("/api/entries/save", fits(maxEntry), `{"revision":7,"tags":[],"attachments":[]}`)
	w.id("/api/entries/list", `{}`, "")
	w.save(secondEntry, 1, `"newTags":["Work"]`)
	w.expect("POST", "/api/tags/change", w.secret, `{"id":`+w.id("/api/tags", "", "")+`,"emoji":"no"}`, 400, `{"error":"not_an_emoji"}`)
}

func TestPartsOfTheJournalThatAreNotThere(t *testing.T) {
	w := newWriter(t)
	const none = `{"id":"` + firstEntry + `"}`
	for _, path := range []string{
		"/api/entries/read", "/api/entries/delete", "/api/entries/restore", "/api/past-versions/read", "/api/past-versions/restore",
		"/api/tags/change", "/api/tags/merge", "/api/tags/delete", "/api/tags/restore",
	} {
		w.expect("POST", path, w.secret, none, 404, `{"error":"gone"}`)
	}
	for _, path := range []string{"/api/entries/delete-for-good", "/api/tags/delete-for-good", "/api/past-versions/clear"} {
		w.expect("POST", path, w.secret, none, 204, "")
	}
	w.expectAnswer("/api/past-versions/list", none, `[]`)
}

func TestTimesHaveTheTimeZoneOfTheWriter(t *testing.T) {
	w := newWriter(t)
	w.save(firstEntry, 1, `"text":"a"`)
	if answer := w.post("/api/entries/read", `{"id":"`+firstEntry+`"}`, 200); strings.Count(answer, `-05:00"`) != 2 {
		t.Errorf("got %s", answer)
	}
	w.post("/api/entries/delete", `{"id":"`+firstEntry+`","offset":330}`, 204)
	if state := w.post("/api/state", "", 200); !strings.Contains(state, `+05:30"`) {
		t.Errorf("got %s", state)
	}
}

// The writer has already decided, and the page can be closed right after its last save.
func TestChangesFinishWithoutThePage(t *testing.T) {
	w := newWriter(t)
	w.save(firstEntry, 1, `"text":"a","newTags":["Work"]`)
	tag := w.id("/api/tags", "", "")
	w.sendAndLeave("/api/entries/save", w.secret, w.saveBody(firstEntry, 2, `"text":"b"`))
	w.sendAndLeave("/api/tags/delete", w.secret, `{"id":`+tag+`}`)
	const want = `{"entries":[{"id":"` + firstEntry + `","firstLine":"b","date":"2026-12-24","tags":[],"attachments":[]}],"total":1,"days":1}`
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if got := w.post("/api/entries/list", `{}`, 200); got == want {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("got %s", got)
		}
	}
}

func TestEntriesOfALockedJournal(t *testing.T) {
	w := newWriter(t)
	w.save(firstEntry, 1, `"text":"a"`)
	first := w.startSession()
	w.app.Lock(app.ReasonLock)
	for secret, code := range map[string]string{first.Reveal(): "locked", w.secret.Reveal(): "unauthorized"} {
		for _, path := range []string{"/api/entries/save", "/api/entries/list", "/api/tags/delete"} {
			w.expect("POST", path, securestore.Hide(secret), `{}`, http.StatusUnauthorized, fmt.Sprintf(`{"error":%q}`, code))
		}
	}
}
