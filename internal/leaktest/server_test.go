package leaktest

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/web"
)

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
	a, err := app.Start(data)
	must(err)
	addresses := make(chan string, 1)
	server, tabToken := web.New(a, func(address string) error { addresses <- address; return nil }, time.Now)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- a.Run(ctx, server, tabToken, server.OpenTab) }()
	address, launchToken, _ := strings.Cut(<-addresses, "/#")

	send := func(method, path, secret, site string) string {
		request, err := http.NewRequest(method, address+path, strings.NewReader(recognizable))
		must(err)
		request.Header.Set("Authorization", "Bearer "+secret)
		request.Header.Set("Sec-Fetch-Site", site)
		for _, name := range []string{"Content-Type", "Origin", "Referer", "User-Agent", "X-" + recognizable} {
			request.Header.Set(name, recognizable)
		}
		response, err := http.DefaultClient.Do(request)
		must(err)
		content, err := io.ReadAll(response.Body)
		must(errors.Join(err, response.Body.Close()))
		return string(content)
	}
	var session struct {
		Secret string `json:"secret"`
	}
	must(json.Unmarshal([]byte(send("POST", "/api/session", launchToken, "same-origin")), &session))
	must(web.AskForTab(ctx, a.Port(), tabToken))
	_, secondLaunchToken, _ := strings.Cut(<-addresses, "/#")
	for _, secret := range []string{session.Secret, launchToken, recognizable} {
		for _, site := range []string{"same-origin", "cross-site", recognizable} {
			for _, path := range []string{"/", "/api/state", "/api/session", "/api/" + recognizable, "/" + recognizable + "/../?" + recognizable} {
				send("GET", path, secret, site)
				send("POST", path, secret, site)
			}
		}
	}
	awaitSearch(t, folder)

	// Tokens and secrets are random, so the search for recognizable text does not find them.
	secrets := regexp.MustCompile(strings.Join([]string{launchToken, secondLaunchToken, session.Secret, tabToken.Reveal()}, "|"))
	must(filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if found := secrets.Find(content); found != nil && path != filepath.Join(data, "running") {
			t.Errorf("a token or secret is in %s", path)
		}
		return err
	}))
	stop()
	must(errors.Join(<-ended, claim.Close()))
}
