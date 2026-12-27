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
	secrets := []string{launchToken, tabToken.Reveal()}
	post := func(path, secret, body string, want int) {
		t.Helper()
		status, answer := send("POST", path, secret, "same-origin", jsonType, body)
		if status != want {
			t.Fatalf("%s: status %d, %s", path, status, answer)
		}
		if status == http.StatusOK {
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
	if status, answer := send("GET", "/api/backups", second, "same-origin", jsonType, ""); status != http.StatusOK {
		t.Errorf("status %d, %s", status, answer)
	}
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
	useEntries(t, filepath.Join(folder, exportsFolder), regexp.MustCompile("[0-9a-f]{32}").FindString(attachment), func(method, path, body string, want int) string {
		t.Helper()
		status, answer := send(method, path, second, "same-origin", jsonType, body)
		if status != want {
			t.Fatalf("%s: status %d, %s", path, status, answer)
		}
		return answer
	})
	_, answer := send("POST", "/api/attachments/addresses", second, "same-origin", jsonType, `{"ids":[`+regexp.MustCompile(`"[0-9a-f]{32}"`).FindString(attachment)+`]}`)
	var files []string
	must(json.Unmarshal([]byte(answer), &files))
	for _, path := range []string{files[0], files[0] + "/save"} {
		if status, content := send("GET", path, "", "same-origin", "", ""); status != http.StatusOK || !strings.HasPrefix(content, recognizable) {
			t.Errorf("status %d, %d bytes", status, len(content))
		}
	}
	picture := "\xff\xd8\xff" + strings.Repeat(recognizable, 1000)
	_, image := send("POST", "/api/attachments/add", second, "same-origin", "", picture)
	thumbnail := "/api/attachments/" + regexp.MustCompile(`[0-9a-f]{32}`).FindString(image) + "/thumbnail"
	if status, answer := send("POST", thumbnail, second, "same-origin", "", picture); status != http.StatusNoContent {
		t.Errorf("status %d, %s", status, answer)
	}
	for _, method := range []string{"POST", "GET"} {
		if status, answer := send(method, "/api/check", second, "same-origin", jsonType, ""); status != http.StatusOK || strings.Contains(answer, "database") {
			t.Errorf("status %d, %s", status, answer)
		}
	}
	secrets = slices.Insert(secrets, 0, files[0]) // newest must still find the secret of the session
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
	post("/api/restore", first, chosen+passphrase[1:], http.StatusOK)
	backupStep = func() {}
	post("/api/lock", newest(), "", http.StatusNoContent)
	overwrite(t, filepath.Join(data, "journal", "journal.db"), make([]byte, 4096), func(int64) int64 { return 4 * 32768 }) // the first page of the groups
	post("/api/unlock", first, passphrase, http.StatusOK)
	storeStep = func() { awaitSearch(t, folder) }
	post("/api/repair", newest(), "{}", http.StatusNoContent)
	storeStep = func() {}

	post("/api/backups/delete-older", newest(), "", http.StatusConflict) // the drive is not connected
	post("/api/backups/folder", newest(), `{"folder":""}`, http.StatusNoContent)
	status, older := send("GET", "/api/backups/older", newest(), "same-origin", jsonType, "")
	if !regexp.MustCompile(`"backups":[1-9]\d*,"setAside":[1-9]`).MatchString(older) {
		t.Errorf("older copies: status %d, %s", status, older)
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
