package leaktest

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/web"
)

const jsonType = "application/json"

func useServer(t *testing.T, folder string) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	data := filepath.Join(folder, "app")
	claim, err := app.ClaimFolder(data)
	must(err)
	a, err := app.Start(data, time.Now)
	must(err)
	addresses := make(chan string, 1)
	server, tabToken := web.New(a, func(address string) error { addresses <- address; return nil }, time.Now)
	ended := make(chan error, 1)
	go func() { ended <- a.Run(t.Context(), server, tabToken, server.OpenTab) }()
	address, launchToken, _ := strings.Cut(<-addresses, "/#")

	request := func(method, path, secret, site, mediaType, body string) *http.Response {
		request, err := http.NewRequest(method, address+path, strings.NewReader(body))
		must(err)
		request.Header.Set("Authorization", "Bearer "+secret)
		request.Header.Set("Sec-Fetch-Site", site)
		request.Header.Set("Content-Type", mediaType)
		for _, name := range []string{"Origin", "Referer", "User-Agent", "X-File-Name", "X-" + recognizable} {
			request.Header.Set(name, recognizable)
		}
		response, err := http.DefaultClient.Do(request)
		must(err)
		return response
	}
	send := func(method, path, secret, site, mediaType, body string) (status int, answer string) {
		response := request(method, path, secret, site, mediaType, body)
		content, err := io.ReadAll(response.Body)
		must(errors.Join(err, response.Body.Close()))
		return response.StatusCode, string(content)
	}
	ask := func(method, path, secret, body string, want int) (answer string) {
		t.Helper()
		status, answer := send(method, path, secret, "same-origin", jsonType, body)
		if status != want {
			t.Fatalf("%s: status %d, %s", path, status, answer)
		}
		return answer
	}
	secrets := []string{launchToken, tabToken.Reveal()}
	post := func(path, secret, body string, want int) {
		t.Helper()
		answer := ask("POST", path, secret, body, want)
		if want == http.StatusOK {
			var found map[string]string // a secret of the session, or a suggested passphrase or recovery key
			must(json.Unmarshal([]byte(answer), &found))
			for _, name := range slices.Sorted(maps.Keys(found)) { // so that newest finds the secret and not the server's proof
				secrets = append(secrets, found[name])
			}
		}
	}
	newest := func() string { return secrets[len(secrets)-1] }

	post("/api/session", launchToken, "", http.StatusOK)
	first := newest()
	must(web.AskForTab(t.Context(), a.Port(), tabToken))
	_, secondLaunchToken, _ := strings.Cut(<-addresses, "/#")
	secrets = append(secrets, secondLaunchToken)

	const (
		page       = `{"page":"0123456789abcdef0123456789abcdef"}`
		passphrase = `{"passphrase":"the quiet ` + recognizable + `"}`
		another    = `{"passphrase":"another ` + recognizable + `"}`
		wrong      = `{"passphrase":"not the ` + recognizable + `"}`
		firstKey   = `{"recoveryKey":"` + firstRecoveryKey + `"}`
		secondKey  = `{"recoveryKey":"` + secondRecoveryKey + `"}`
		typo       = `{"recoveryKey":"` + recognizable + `"}`
	)
	for _, path := range []string{"/api/passphrase/suggestion", "/api/recovery-key/suggestion"} {
		post(path, first, "", http.StatusOK)
	}
	post("/api/passphrase/check", first, passphrase, http.StatusNoContent)
	post("/api/passphrase/check", first, `{"passphrase":"`+recognizable+`"}`, http.StatusBadRequest)
	post("/api/recovery-key/read", first, typo, http.StatusBadRequest)
	post("/api/unlock", first, passphrase, http.StatusNotFound)
	post("/api/switch", first, `{"name":"../`+recognizable+`"}`, http.StatusNotFound)
	post("/api/journal", first, `{"passphrase":"the quiet `+recognizable+`","recoveryKey":"`+firstRecoveryKey+`"}`, http.StatusOK)
	second := newest()
	events := request("POST", "/api/events", second, "same-origin", jsonType, page)
	post("/api/activity", second, page, http.StatusNoContent)
	post("/api/contact", second, page, http.StatusOK)
	post("/api/journal", first, passphrase, http.StatusConflict)
	post("/api/set-aside", first, "", http.StatusConflict)
	post("/api/unlock", first, wrong, http.StatusForbidden)
	post("/api/unlock", first, typo, http.StatusBadRequest)
	post("/api/unlock", first, passphrase, http.StatusOK)

	post("/api/settings", second, `{"lockAfterMinutes":30,"writingFont":"serif","spellChecker":true}`, http.StatusNoContent)
	post("/api/settings", second, `{"writingFont":"`+recognizable+`"}`, http.StatusBadRequest)
	post("/api/theme", second, `{"theme":"dark"}`, http.StatusNoContent)
	post("/api/theme", second, `{"theme":"`+recognizable+`"}`, http.StatusBadRequest)
	drive := filepath.Join(folder, "chosen drive")
	must(os.Mkdir(drive, 0o700))
	for path, want := range map[string]int{recognizable: http.StatusBadRequest, filepath.Join(drive, recognizable): http.StatusConflict, drive: http.StatusNoContent} {
		post("/api/backups/folder", second, fmt.Sprintf(`{"folder":%q}`, path), want)
	}
	post("/api/backups/make", second, "", http.StatusNoContent)
	must(disk.MoveFolder(drive, drive+"-unplugged"))
	post("/api/backups/make", second, "", http.StatusConflict)
	ask("GET", "/api/backups", second, "", http.StatusOK)
	post("/api/recovery-key/check", second, firstKey, http.StatusNoContent)
	post("/api/recovery-key/check", second, secondKey, http.StatusForbidden)
	post("/api/recovery-key", second, `{"passphrase":"the quiet `+recognizable+`","recoveryKey":"`+secondRecoveryKey+`"}`, http.StatusNoContent)
	post("/api/passphrase", second, `{"passphrase":"the quiet `+recognizable+`","newPassphrase":"`+recognizable+`"}`, http.StatusBadRequest)
	post("/api/passphrase", second, `{"passphrase":"the quiet `+recognizable+`","newPassphrase":"another `+recognizable+`"}`, http.StatusNoContent)
	must(os.Mkdir(filepath.Join(folder, exportsFolder), 0o700))
	status, attachment := send("POST", "/api/attachments/add", second, "same-origin", "image/"+recognizable, strings.Repeat(recognizable, 200_000))
	if status != http.StatusOK {
		t.Errorf("status %d, %s", status, attachment)
	}
	identifier := regexp.MustCompile("[0-9a-f]{32}")
	attachmentID := identifier.FindString(attachment)
	useEntries(t, filepath.Join(folder, exportsFolder), attachmentID, func(method, path, body string, want int) string {
		t.Helper()
		return ask(method, path, second, body, want)
	})
	picture := "\xff\xd8\xff" + strings.Repeat(recognizable, 1000)
	_, image := send("POST", "/api/attachments/add", second, "same-origin", "", picture)
	imageID := identifier.FindString(image)
	var files []string
	must(json.Unmarshal([]byte(ask("POST", "/api/attachments/addresses", second, `{"ids":["`+attachmentID+`","`+imageID+`"]}`, http.StatusOK)), &files))
	for text, want := range map[string]int{
		`"text":"` + recognizable + `"`: http.StatusOK, `"text":"\"the ` + recognizable + `\""`: http.StatusOK, `"text":"\"the ` + recognizable + ` ` + recognizable[:4] + `","from":"2026-12-01"`: http.StatusOK,
		`"text":["` + recognizable + `"]`: http.StatusBadRequest, `"text":"` + recognizable + `","from":"` + recognizable + `"`: http.StatusBadRequest,
	} {
		ask("POST", "/api/entries/list", second, "{"+text+"}", want)
	}
	for _, path := range []string{files[0], files[0] + "/save"} {
		if status, content := send("GET", path, "", "same-origin", "", ""); status != http.StatusOK || !strings.HasPrefix(content, recognizable) {
			t.Errorf("status %d, %d bytes", status, len(content))
		}
	}
	for content, want := range map[string]int{recognizable: http.StatusBadRequest, picture: http.StatusNoContent} {
		if status, answer := send("POST", "/api/attachments/"+imageID+"/thumbnail", second, "same-origin", "", content); status != want {
			t.Errorf("status %d, %s", status, answer)
		}
	}
	if status, content := send("GET", files[1]+"/thumbnail", "", "same-origin", "", ""); status != http.StatusOK || content != picture {
		t.Errorf("status %d, %d bytes", status, len(content))
	}
	must(request("GET", files[0], "", "same-origin", "", "").Body.Close()) // the browser gives up
	useUploads(t, address, second, folder)

	// This entry stays, so that everything after this also has an attachment to copy, move and repair.
	ask("POST", "/api/entries/save", second, `{"entry":"1123456789abcdef0123456789abcdef","session":"fedcba9876543210fedcba9876543210","number":1,"date":"2026-12-24","text":"![A photo of `+recognizable+`](attachments/`+imageID+`.jpg)"}`, http.StatusOK)
	post("/api/backups/folder", second, `{"folder":""}`, http.StatusNoContent)
	post("/api/backups/make", second, "", http.StatusNoContent)
	must(disk.MoveFolder(drive+"-unplugged", drive))
	post("/api/backups/folder", second, fmt.Sprintf(`{"folder":%q}`, drive), http.StatusNoContent)
	must(disk.MoveFolder(drive, drive+"-unplugged"))
	for _, method := range []string{"POST", "GET"} {
		if answer := ask(method, "/api/check", second, "", http.StatusOK); strings.Contains(answer, "database") {
			t.Errorf("the check found %s", answer)
		}
	}
	secrets = slices.Insert(secrets, 0, files...) // newest must still find the secret of the session
	awaitSearch(t, folder)
	post("/api/goodbye", second, page, http.StatusNoContent)
	must(events.Body.Close())
	post("/api/lock", second, "", http.StatusNoContent)

	post("/api/unlock", first, firstKey, http.StatusForbidden)
	post("/api/unlock", first, secondKey, http.StatusOK)
	post("/api/passphrase", newest(), `{"newPassphrase":"the quiet `+recognizable+`"}`, http.StatusNoContent)
	post("/api/recovery-key/remove", newest(), passphrase, http.StatusNoContent)
	post("/api/lock", newest(), "", http.StatusNoContent)
	defer func(before func(from, to string) error) { moveFolder = before }(moveFolder)
	move := moveFolder
	moveFolder = func(from, to string) error {
		awaitSearch(t, folder)
		defer awaitSearch(t, folder)
		return move(from, to)
	}
	post("/api/set-aside", first, "", http.StatusNoContent)
	aside, err := a.JournalsAside()
	must(err)
	post("/api/journal", first, `{"passphrase":"a new `+recognizable+`"}`, http.StatusOK)
	post("/api/lock", newest(), "", http.StatusNoContent)
	post("/api/switch", first, `{"name":"`+aside[0]+`"}`, http.StatusNoContent)

	for path, want := range map[string]int{recognizable: http.StatusBadRequest, filepath.Join(drive, recognizable): http.StatusConflict} {
		post("/api/backups/list", first, fmt.Sprintf(`{"folder":%q}`, path), want)
	}
	inFolder := fmt.Sprintf(`{"folder":%q`, filepath.Join(data, "backups"))
	_, listed := send("POST", "/api/backups/list", first, "same-origin", jsonType, inFolder+"}")
	backups := regexp.MustCompile(`"journal":"[0-9a-f]+","made":"[^"]+"`).FindAllString(listed, -1)
	if backups == nil {
		t.Fatalf("listed %s", listed)
	}
	chosen := inFolder + "," + backups[len(backups)-1] + ","
	post("/api/restore", first, inFolder+`,"journal":"`+recognizable+`","made":"`+recognizable+`",`+passphrase[1:], http.StatusBadRequest)
	post("/api/restore", first, chosen+wrong[1:], http.StatusForbidden)
	backupStep = func() { awaitSearch(t, folder) }
	post("/api/restore", first, chosen+another[1:], http.StatusOK)
	backupStep = func() {}
	attachments, err := filepath.Glob(filepath.Join(data, "journal", "attachments", "*"))
	must(err)
	for _, path := range attachments {
		overwrite(t, path, []byte("damage"), func(size int64) int64 { return size - 100 })
	}
	must(json.Unmarshal([]byte(ask("POST", "/api/attachments/addresses", newest(), `{"ids":["`+attachmentID+`"]}`, http.StatusOK)), &files))
	secrets = slices.Insert(secrets, 0, files...)
	download := request("GET", files[0]+"/save", "", "same-origin", "", "")
	received, err := io.Copy(io.Discard, download.Body)
	_ = download.Body.Close()
	if download.StatusCode != http.StatusOK || received == 0 || err == nil {
		t.Errorf("the download of a damaged attachment ended with status %d, %d bytes and the error %v, want an interrupted download", download.StatusCode, received, err)
	}
	if answer := ask("POST", "/api/export", newest(), fmt.Sprintf(`{"folder":%q}`, filepath.Join(folder, exportsFolder)), http.StatusOK); !strings.Contains(answer, `"attachmentsMissing":true`) {
		t.Errorf("the export of a damaged attachment was answered with %s", answer)
	}
	overwrite(t, filepath.Join(data, "journal", "journal.db"), make([]byte, 4096), func(int64) int64 { return 4 * 32768 }) // the first page of the groups
	if answer := ask("POST", "/api/check", newest(), "", http.StatusOK); !strings.Contains(answer, `"database":true,"attachments":2`) {
		t.Errorf("the check found %s, want a damaged database and 2 damaged attachments", answer)
	}
	awaitSearch(t, folder)
	post("/api/lock", newest(), "", http.StatusNoContent)
	post("/api/unlock", first, another, http.StatusOK)
	working := moveFolder
	moveFolder = func(string, string) error { return errors.New("no folder can be moved to " + recognizable) }
	post("/api/repair", newest(), "{}", http.StatusInternalServerError)
	moveFolder = working
	storeStep = func() { awaitSearch(t, folder) }
	post("/api/repair", newest(), "{}", http.StatusNoContent)
	storeStep = func() {}
	if repaired := ask("POST", "/api/entries/read", newest(), `{"id":"1123456789abcdef0123456789abcdef"}`, http.StatusOK); strings.Contains(repaired, "damaged") {
		t.Errorf("after the repair: %s", repaired)
	}

	post("/api/backups/delete-older", newest(), "", http.StatusConflict) // the drive is not connected
	post("/api/backups/folder", newest(), `{"folder":""}`, http.StatusNoContent)
	older := ask("GET", "/api/backups/older", newest(), "", http.StatusOK)
	if !regexp.MustCompile(`"backups":[1-9]\d*,"setAside":[1-9]`).MatchString(older) {
		t.Errorf("older copies: %s", older)
	}
	backupStep = func() { awaitSearch(t, folder) }
	post("/api/backups/delete-older", newest(), "", http.StatusNoContent)
	backupStep = func() {}

	for _, secret := range []string{first, newest(), launchToken, recognizable} {
		for _, site := range []string{"same-origin", "cross-site", recognizable} {
			for _, path := range []string{"/", "/api/state", "/api/session", "/api/contact", "/api/" + recognizable, "/" + recognizable + "/../?" + recognizable} {
				send("GET", path, secret, site, recognizable, recognizable)
				for _, body := range []string{recognizable, `{"` + recognizable + `":1}`, `{"page":"` + recognizable + `"}`} {
					send("POST", path, secret, site, recognizable, body)
					send("POST", path, secret, site, jsonType, body)
				}
			}
		}
	}
	awaitSearch(t, folder)

	// The search for recognizable text does not find these: tokens, secrets and suggestions are random, and settings.json may have the
	// path of the backup folder.
	unwanted := regexp.MustCompile(strings.Join(append(secrets, filepath.Base(drive)), "|")) // none has special characters
	must(filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if found := unwanted.Find(content); found != nil && path != filepath.Join(data, "running") {
			t.Errorf("a token, a secret or the path of the backup folder is in %s", path)
		}
		return err
	}))
	post("/api/quit", first, "", http.StatusNoContent)
	must(errors.Join(<-ended, claim.Close()))
}

func useUploads(t *testing.T, address, secret, folder string) {
	send := func(name string, size int64, content io.Reader) (status int) {
		request, err := http.NewRequest("POST", address+"/api/attachments/add", content)
		if err != nil {
			t.Fatal(err)
		}
		request.ContentLength = size
		for name, value := range map[string]string{"Authorization": "Bearer " + secret, "Sec-Fetch-Site": "same-origin", "Content-Type": "image/" + recognizable, "X-File-Name": name} {
			request.Header.Set(name, value)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			return 0
		}
		_ = response.Body.Close()
		return response.StatusCode
	}
	long := strings.Repeat(recognizable, 200_000)
	stopping := io.MultiReader(strings.NewReader(long), atEnd(func() error {
		awaitSearch(t, folder)
		return errors.New("the page was closed")
	}))
	if status := send(recognizable+".jpg", int64(2*len(long)), stopping); status != 0 {
		t.Errorf("an upload that stopped was answered with status %d", status)
	}
	if status := send(recognizable+".jpg", journal.MaxAttachment+1, strings.NewReader(long)); status == http.StatusOK {
		t.Error("a file that is too large was accepted")
	}
	for _, name := range []string{recognizable + "%zz", recognizable + "%ff", strings.Repeat(recognizable, 200)} {
		if status := send(name, int64(len(long)), strings.NewReader(long)); status != http.StatusBadRequest {
			t.Errorf("a file with an unusable name was answered with status %d", status)
		}
	}
}

// exportsFolder is the only place where the text may be readable, because the writer chose it for an export.
const exportsFolder = "exports of " + recognizable

// useEntries uses every route for entries and tags, and exports them with an attachment.
func useEntries(t *testing.T, exports, attachment string, send func(method, path, body string, want int) string) {
	const (
		day     = `"date":"2026-12-24"`
		session = `"entry":"0123456789abcdef0123456789abcdef","session":"fedcba9876543210fedcba9876543210",` + day
		entry   = `{"id":"0123456789abcdef0123456789abcdef"}`
	)
	ok, noContent := http.StatusOK, http.StatusNoContent
	send("POST", "/api/entries/save", `{`+session+`,"number":1,"text":"The `+recognizable+`","newTags":["`+recognizable+`"],"addAttachments":["`+attachment+`"]}`, ok)
	send("POST", "/api/entries/save", `{`+session+`,"number":2,"text":"[a](file:`+recognizable+`)"}`, http.StatusBadRequest)
	send("POST", "/api/entries/save", `{"`+recognizable+`":"`+recognizable+`"}`, http.StatusBadRequest)
	send("POST", "/api/entries/save", `{`+strings.Replace(session, "fed", "abc", 1)+`,"number":1,"text":"The other `+recognizable+`"}`, ok) // out of date
	for path, body := range map[string]string{
		"/api/entries/read": entry, "/api/entries/list": `{"text":"` + recognizable + `"}`, "/api/day": `{` + day + `}`, "/api/recently-deleted": `{}`,
		"/api/calendar": `{"from":"2026-12-01","to":"2026-12-31"}`,
	} {
		send("POST", path, body, ok)
	}
	kept := send("GET", "/api/kept", "", ok)
	send("POST", "/api/kept/told", `{"kept":`+kept+`}`, noContent)

	idIn := func(answer string) string {
		found := regexp.MustCompile(`"id":"[0-9a-f]{32}"`).FindString(answer)
		if found == "" {
			t.Fatalf("there is no identifier in %s", answer)
		}
		return `{` + found + `}`
	}
	version := idIn(send("POST", "/api/past-versions/list", entry, ok))
	send("POST", "/api/past-versions/read", version, ok)
	send("POST", "/api/past-versions/restore", version, noContent)
	send("POST", "/api/past-versions/clear", entry, noContent)
	tag := idIn(send("GET", "/api/tags", "", ok))
	change := strings.TrimSuffix(tag, "}")
	send("POST", "/api/tags/change", change+`,"name":"The `+recognizable+`"}`, noContent)
	send("POST", "/api/tags/change", change+`,"emoji":"`+recognizable+`"}`, http.StatusBadRequest)
	send("POST", "/api/tags/merge", change+`,"into":"0123456789abcdef0123456789abcdef"}`, http.StatusNotFound)
	for chosen, want := range map[string]int{exports: ok, filepath.Join(exports, "missing"): http.StatusBadRequest} {
		body, err := json.Marshal(map[string]string{"folder": chosen, "text": recognizable})
		if err != nil {
			t.Fatal(err)
		}
		send("POST", "/api/export", string(body), want)
	}
	for _, path := range []string{"/api/tags/delete", "/api/tags/restore", "/api/tags/delete", "/api/tags/delete-for-good"} {
		send("POST", path, tag, noContent)
	}
	for _, path := range []string{"/api/entries/delete", "/api/entries/restore", "/api/entries/delete", "/api/entries/delete-for-good"} {
		send("POST", path, entry, noContent)
	}
}
