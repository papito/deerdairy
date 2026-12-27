package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/securestore"
	"github.com/papito/deerdairy/ui"
)

// server runs the whole app without a browser.
type server struct {
	*Server
	t      *testing.T
	folder string // with the data
	port   int
	tab    secret

	mu     sync.Mutex
	clock  time.Time     // for tokens and wrong tries
	slept  time.Duration // how much the app's clock is ahead
	opened []string      // addresses

	stop  func()
	ended <-chan struct{} // closed when the app has ended
}

func newServer(t *testing.T, prepare func(*Server)) *server {
	return newServerIn(t, t.TempDir(), prepare)
}

func newServerIn(t *testing.T, folder string, prepare func(*Server)) *server {
	t.Helper()
	s := &server{t: t, folder: folder, clock: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	a, err := app.Start(folder, func() time.Time {
		s.mu.Lock()
		defer s.mu.Unlock()
		return time.Now().Add(s.slept)
	})
	if err != nil {
		t.Fatal(err)
	}
	s.port = a.Port()
	s.Server, s.tab = New(a, func(address string) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.opened = append(s.opened, address)
		return nil
	}, func() time.Time {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.clock
	})
	if prepare != nil {
		prepare(s.Server)
	}
	ctx, stop := context.WithCancel(t.Context())
	started, ended := make(chan struct{}), make(chan struct{})
	s.stop, s.ended = stop, ended
	go func() {
		defer close(ended)
		if err := a.Run(ctx, s, s.tab, func() error { close(started); return nil }); err != nil {
			t.Error(err)
		}
	}()
	t.Cleanup(func() {
		stop()
		<-ended
	})
	<-started
	return s
}

func (s *server) wait(duration time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = s.clock.Add(duration)
}

// openTab returns the token in the address that the browser got.
func (s *server) openTab() secret {
	s.t.Helper()
	if err := s.OpenTab(); err != nil {
		s.t.Fatal(err)
	}
	return s.lastToken()
}

func (s *server) lastToken() secret {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	token, found := strings.CutPrefix(s.opened[len(s.opened)-1], fmt.Sprintf("http://127.0.0.1:%d/#", s.port))
	if !found || len(token) != 43 {
		s.t.Fatalf("opened %q", s.opened)
	}
	return securestore.Hide(token)
}

func (s *server) startSession() secret {
	s.t.Helper()
	return s.getSecret("/api/session", s.openTab(), "")
}

func (s *server) getSecret(path string, secret secret, body string) secret {
	s.t.Helper()
	status, content := s.send("POST", path, secret, body)
	var answer struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal([]byte(content), &answer); status != http.StatusOK || err != nil || len(answer.Secret) != 43 {
		s.t.Fatalf("got status %d and %q", status, content)
	}
	return securestore.Hide(answer.Secret)
}

// send makes a request as the page does. A body is sent as JSON.
func (s *server) send(method, path string, secret secret, body string) (status int, answer string) {
	s.t.Helper()
	headers := []string{s.hostHeader(), sameOrigin, "Authorization: Bearer " + secret.Reveal()}
	if body != "" {
		headers = append(headers, "Content-Type: application/json", fmt.Sprint("Content-Length: ", len(body)))
	}
	response, answer := s.sendRaw(method+" "+path+" HTTP/1.1", headers, body)
	return response.StatusCode, answer
}

func (s *server) hostHeader() string { return fmt.Sprint("Host: 127.0.0.1:", s.port) }

const sameOrigin = "Sec-Fetch-Site: same-origin"

// sendRaw sends exactly these lines on a new connection. It is used from several goroutines.
func (s *server) sendRaw(start string, headers []string, body string) (*http.Response, string) {
	s.t.Helper()
	connection, err := net.Dial("tcp4", fmt.Sprint("127.0.0.1:", s.port))
	if err != nil {
		s.t.Error(err)
		return &http.Response{}, ""
	}
	defer func() { _ = connection.Close() }()
	lines := slices.Concat([]string{start}, headers, []string{"Connection: close", "", body})
	_, writeErr := connection.Write([]byte(strings.Join(lines, "\r\n")))
	method, _, _ := strings.Cut(start, " ")
	response, err := http.ReadResponse(bufio.NewReader(connection), &http.Request{Method: method})
	if err != nil {
		s.t.Errorf("%s: %v, %v", start, writeErr, err)
		return &http.Response{}, ""
	}
	answer, err := io.ReadAll(response.Body)
	if err != nil {
		s.t.Errorf("%s: %v", start, err)
	}
	return response, string(answer)
}

// captureLog uses the app's log, and returns a function that returns what was logged so far.
func captureLog(t *testing.T) func() string {
	t.Helper()
	log, folder := app.StartLog(slog.LevelDebug), t.TempDir()
	if err := log.Open(folder); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	return func() string {
		content, err := os.ReadFile(filepath.Join(folder, "000001.log"))
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
}

func checkHeaders(t *testing.T, response *http.Response) {
	t.Helper()
	checkHeadersOfFile(t, response, "no-store")
}

func checkHeadersOfFile(t *testing.T, response *http.Response, caching string) {
	t.Helper()
	for name, want := range map[string]string{
		"Content-Security-Policy":      "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; font-src 'self'; form-action 'none'; base-uri 'none'; frame-ancestors 'none'",
		"Cache-Control":                caching,
		"X-Content-Type-Options":       "nosniff",
		"Referrer-Policy":              "no-referrer",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Permissions-Policy":           "microphone=(self), camera=(), geolocation=()",
		"X-Dns-Prefetch-Control":       "off",
	} {
		if got := response.Header[name]; !slices.Equal(got, []string{want}) {
			t.Errorf("%s is %q", name, got)
		}
	}
	known := []string{"Allow", "Connection", "Content-Length", "Content-Type", "Date"}
	for name := range response.Header {
		if _, expected := headers[name]; !expected && !slices.Contains(known, name) {
			t.Errorf("unexpected header %s: %q", name, response.Header[name])
		}
	}
}

func TestRequestsThatOtherSitesOrProgramsCanCauseAreRefused(t *testing.T) {
	s := newServer(t, nil)
	host := s.hostHeader()
	authorization := "Authorization: Bearer " + s.startSession().Reveal()
	otherPort := fmt.Sprint(s.port%60000 + 1025)

	anyMethod := []string{"GET", "HEAD", "OPTIONS", "POST", "PUT", "DELETE"}
	script := "/" + find(t, "assets/*.js")
	pages := []string{"/", script}
	others := []string{
		"/api/state", "/api/session", "/api/tab", "/api/unknown", "/unknown", "/index.html", "/api", "/api/", "/api/state/", "/api/state?a=b", "/assets", "/assets/", script + "/",
		// The router would redirect or clean these.
		"//api/state", "/" + script, "/." + script, "/api/.." + script, "/api/../api/state", "/api//state", "/api/%2e%2e" + script, "/api%2Fstate", "/%61pi/state", "/..", "//",
	}
	for name, test := range map[string]struct {
		headers []string
		target  func(path string) string
		methods []string
		paths   []string
		want    int
	}{
		"name localhost":                      {headers: []string{fmt.Sprint("Host: localhost:", s.port), sameOrigin}},
		"IPv6 address":                        {headers: []string{fmt.Sprint("Host: [::1]:", s.port), sameOrigin}},
		"IPv4 address in IPv6":                {headers: []string{fmt.Sprint("Host: [::ffff:127.0.0.1]:", s.port), sameOrigin}},
		"another port":                        {headers: []string{"Host: 127.0.0.1:" + otherPort, sameOrigin}},
		"no port":                             {headers: []string{"Host: 127.0.0.1", sameOrigin}},
		"empty port":                          {headers: []string{"Host: 127.0.0.1:", sameOrigin}},
		"port with a zero":                    {headers: []string{fmt.Sprint("Host: 127.0.0.1:0", s.port), sameOrigin}},
		"trailing dot":                        {headers: []string{fmt.Sprintf("Host: 127.0.0.1.:%d", s.port), sameOrigin}},
		"short address":                       {headers: []string{fmt.Sprint("Host: 127.1:", s.port), sameOrigin}},
		"another website":                     {headers: []string{"Host: evil.example", sameOrigin}},
		"rebound website":                     {headers: []string{fmt.Sprint("Host: evil.example:", s.port)}},
		"name in capitals":                    {headers: []string{fmt.Sprint("Host: LOCALHOST:", s.port), sameOrigin}},
		"user before the host":                {headers: []string{fmt.Sprint("Host: 127.0.0.1@127.0.0.1:", s.port), sameOrigin}, want: http.StatusBadRequest},
		"two hosts in one":                    {headers: []string{host + ", evil.example", sameOrigin}, want: http.StatusBadRequest},
		"empty host":                          {headers: []string{"Host:", sameOrigin}},
		"repeated host":                       {headers: []string{host, host, sameOrigin}, want: http.StatusBadRequest},
		"two different hosts":                 {headers: []string{host, "Host: evil.example", sameOrigin}, want: http.StatusBadRequest},
		"no host":                             {headers: []string{sameOrigin}, want: http.StatusBadRequest},
		"absolute address":                    {headers: []string{host, sameOrigin}, target: func(path string) string { return fmt.Sprintf("http://127.0.0.1:%d%s", s.port, path) }},
		"absolute address of another website": {headers: []string{host, sameOrigin}, target: func(path string) string { return "http://evil.example" + path }},
		"absolute address, no host":           {headers: []string{host, sameOrigin}, target: func(path string) string { return "http://" + path }},
		"asterisk":                            {headers: []string{host, sameOrigin}, target: func(string) string { return "*" }, methods: []string{"OPTIONS"}},

		"no site":                    {headers: []string{host}, paths: others},
		"empty site":                 {headers: []string{host, "Sec-Fetch-Site:"}, paths: others},
		"cross-site":                 {headers: []string{host, "Sec-Fetch-Site: cross-site"}, paths: others},
		"same-site":                  {headers: []string{host, "Sec-Fetch-Site: same-site"}, paths: others},
		"none":                       {headers: []string{host, "Sec-Fetch-Site: none"}, paths: others},
		"site in capitals":           {headers: []string{host, "Sec-Fetch-Site: SAME-ORIGIN"}, paths: others},
		"two sites in one":           {headers: []string{host, "Sec-Fetch-Site: same-origin, cross-site"}, paths: others},
		"repeated site":              {headers: []string{host, sameOrigin, sameOrigin}, paths: others},
		"two different sites":        {headers: []string{host, sameOrigin, "Sec-Fetch-Site: cross-site"}, paths: others},
		"only an origin":             {headers: []string{host, fmt.Sprint("Origin: http://127.0.0.1:", s.port)}, paths: others},
		"changing the page's files":  {headers: []string{host, "Sec-Fetch-Site: cross-site"}, paths: pages, methods: []string{"POST", "PUT", "DELETE", "OPTIONS"}},
		"preflight of another site":  {headers: []string{host, "Sec-Fetch-Site: cross-site", "Origin: https://evil.example", "Access-Control-Request-Method: POST", "Access-Control-Request-Headers: authorization"}, paths: others, methods: []string{"OPTIONS"}},
		"preflight of another port":  {headers: []string{host, "Sec-Fetch-Site: same-site", "Origin: http://127.0.0.1:" + otherPort, "Access-Control-Request-Method: GET", "Access-Control-Request-Private-Network: true"}, paths: others, methods: []string{"OPTIONS"}},
		"starting a WebSocket":       {headers: []string{host, "Sec-Fetch-Site: cross-site", "Upgrade: websocket"}, paths: others, methods: []string{"GET"}},
		"navigation to an API route": {headers: []string{host, "Sec-Fetch-Site: none", "Sec-Fetch-Mode: navigate"}, paths: others, methods: []string{"GET"}},
	} {
		t.Run(name, func(t *testing.T) {
			if test.methods == nil {
				test.methods = anyMethod
			}
			if test.paths == nil {
				test.paths = slices.Concat(pages, others)
			}
			if test.want == 0 {
				test.want = http.StatusForbidden
			}
			for _, method := range test.methods {
				for _, path := range test.paths {
					if test.target != nil {
						path = test.target(path)
					}
					response, body := s.sendRaw(method+" "+path+" HTTP/1.1", append(test.headers, authorization), "")
					if response.StatusCode != test.want {
						t.Errorf("%s %s: status %d, %q", method, path, response.StatusCode, body)
					}
					if test.want == http.StatusBadRequest {
						continue // Go refuses these before it asks the app
					}
					checkHeaders(t, response)
					if method != "HEAD" && body != `{"error":"refused"}` {
						t.Errorf("%s %s: got %q", method, path, body)
					}
				}
			}
		})
	}
}

func TestAnswersToThePage(t *testing.T) {
	s := newServer(t, nil)
	host := s.hostHeader()
	authorization := "Authorization: Bearer " + s.startSession().Reveal()
	const (
		html, JSON                         = "text/html; charset=utf-8", "application/json"
		notFound, wrongMethod, noSuchTrust = `{"error":"not_found"}`, `{"error":"wrong_method"}`, `{"error":"unauthorized"}`
	)
	page, script := file(t, "index.html"), "/"+find(t, "assets/*.js")

	for _, test := range []struct {
		request   string
		headers   []string
		status    int
		mediaType string
		body      string
		allow     string
	}{
		{"GET /", nil, 200, html, page, ""},
		{"GET /", []string{"Sec-Fetch-Site: none"}, 200, html, page, ""},
		{"GET /?a=b", []string{"Sec-Fetch-Site: cross-site"}, 200, html, page, ""},
		{"HEAD /", nil, 200, html, "", ""},
		{"POST /", []string{sameOrigin}, 405, JSON, wrongMethod, "GET"},
		{"POST " + script, []string{sameOrigin}, 405, JSON, wrongMethod, "GET"},
		{"OPTIONS /", []string{sameOrigin}, 405, JSON, wrongMethod, "GET"},
		{"GET /api/state", []string{sameOrigin}, 401, JSON, noSuchTrust, ""},
		{"GET /api/state", []string{sameOrigin, authorization}, 200, JSON, `{"journal":"none"}`, ""},
		{"GET /api/state", []string{sameOrigin, authorization, authorization}, 401, JSON, noSuchTrust, ""},
		{"GET /api/state", []string{sameOrigin, strings.Replace(authorization, "Bearer ", "", 1)}, 401, JSON, noSuchTrust, ""},
		{"GET /api/state", []string{sameOrigin, "Authorization: Bearer "}, 401, JSON, noSuchTrust, ""},
		{"GET /%61pi/state", []string{sameOrigin, authorization}, 200, JSON, `{"journal":"none"}`, ""},
		{"HEAD /api/state", []string{sameOrigin, authorization}, 200, JSON, "", ""},
		{"POST /api/state", []string{sameOrigin, authorization}, 405, JSON, wrongMethod, "GET"},
		{"OPTIONS /api/state", []string{sameOrigin, authorization}, 405, JSON, wrongMethod, "GET"},
		{"GET /api/session", []string{sameOrigin, authorization}, 405, JSON, wrongMethod, "POST"},
		{"GET /index.html", []string{sameOrigin}, 404, JSON, notFound, ""},
		{"GET /api/unknown", []string{sameOrigin, authorization}, 404, JSON, notFound, ""},
		{"GET /api/state/", []string{sameOrigin, authorization}, 404, JSON, notFound, ""},
		{"GET //api/state", []string{sameOrigin, authorization}, 404, JSON, notFound, ""},
		{"GET /api/../api/state", []string{sameOrigin, authorization}, 404, JSON, notFound, ""},
		{"GET /api/.." + script, []string{sameOrigin}, 404, JSON, notFound, ""},
		{"GET /../../../../etc/passwd", []string{sameOrigin}, 404, JSON, notFound, ""},
		{"GET /..%2f..%2fui.go", []string{sameOrigin}, 404, JSON, notFound, ""},
	} {
		t.Run(test.request, func(t *testing.T) {
			response, body := s.sendRaw(test.request+" HTTP/1.1", append(test.headers, host), "")
			if response.StatusCode != test.status || body != test.body || response.Header.Get("Content-Type") != test.mediaType || response.Header.Get("Allow") != test.allow {
				t.Errorf("got status %d, headers %v, body %q", response.StatusCode, response.Header, body)
			}
			checkHeaders(t, response)
		})
	}
}

func TestFilesWithAHashInTheirNameAreCached(t *testing.T) {
	s := newServer(t, nil)
	for pattern, mediaType := range map[string]string{
		"assets/*.js":  "text/javascript; charset=utf-8",
		"assets/*.css": "text/css; charset=utf-8",
	} {
		name := find(t, pattern)
		response, body := s.sendRaw("GET /"+name+" HTTP/1.1", []string{s.hostHeader(), sameOrigin}, "")
		if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != mediaType || body != file(t, name) {
			t.Errorf("%s: got status %d, headers %v, body %q", name, response.StatusCode, response.Header, body)
		}
		checkHeadersOfFile(t, response, "private, max-age=31536000, immutable")
	}
}

func TestPageHasTheLanguageAndThemeFromTheSettings(t *testing.T) {
	for name, test := range map[string]struct{ settings, want string }{
		"nothing chosen":    {`{}`, `<html lang="en">`},
		"dark":              {`{"theme":"dark"}`, `<html lang="en" data-theme="dark">`},
		"language":          {`{"language":"en-XA","theme":"light"}`, `<html lang="en-XA" data-theme="light">`},
		"unknown language":  {`{"language":"tlh"}`, `<html lang="en">`},
		"HTML as language":  {`{"language":"en\"><script>alert(1)</script>"}`, `<html lang="en">`},
		"HTML as the theme": {`{"theme":"\"><script>alert(1)</script>"}`, `<html lang="en">`},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			if err := os.WriteFile(filepath.Join(folder, "settings.json"), []byte(test.settings), 0o600); err != nil {
				t.Fatal(err)
			}
			s := newServerIn(t, folder, nil)
			_, body := s.sendRaw("GET / HTTP/1.1", []string{s.hostHeader()}, "")
			if want := strings.Replace(file(t, "index.html"), `<html lang="en">`, test.want, 1); body != want {
				t.Errorf("got %q", body)
			}
		})
	}
}

// The page shows a general message for codes that it does not know, so nobody would notice a missing one.
func TestPageExplainsEveryKnownProblem(t *testing.T) {
	texts, err := os.ReadFile("../../ui/src/errors.ts")
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{
		"gone", "image_not_allowed", "link_not_allowed", "newer", "recovery_key_typo", "tag_name_taken", "too_early", "too_large",
		"wrong_passphrase", "wrong_recovery_key",
	}
	for _, k := range known {
		if k.answer != errBadRequest {
			codes = append(codes, k.answer.Code)
		}
	}
	for _, code := range codes {
		if !regexp.MustCompile(`\t` + code + `: (m\.|typoText|\()`).Match(texts) {
			t.Errorf("the page has no text for %s", code)
		}
	}
}

// find returns the name of the only file that matches the pattern.
func find(t *testing.T, pattern string) string {
	t.Helper()
	names, err := fs.Glob(ui.Files(), pattern)
	if err != nil || len(names) != 1 {
		t.Fatalf("%s: found %q, error %v", pattern, names, err)
	}
	return names[0]
}

func file(t *testing.T, name string) string {
	t.Helper()
	file, err := ui.Files().Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	content, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// This covers new routes by itself. It uses the app's own list of routes and its own checks, but not the handlers.
func TestEveryRouteAcceptsOnlyTheRightSecret(t *testing.T) {
	const reached = http.StatusTeapot
	var routes []route
	s := newServer(t, func(s *Server) {
		// These make sure that every kind of access is tested.
		routes = append(s.routes(),
			route{"PUT /test/launch/{id}", withLaunchToken(nil)},
			route{"PUT /test/tab", withTabToken(nil)},
			route{"GET /test/session", inSession(nil)},
			route{"GET /test/limited", withLimitedJournal(nil)},
			route{"GET /test/journal/{id}", withOpenJournal(nil)},
		)
		for i := range routes {
			routes[i].guard.handle = func(w http.ResponseWriter, _ *http.Request, handle *app.Handle) error {
				if needed := routes[i].guard.access; needed >= limitedJournal && (handle == nil || handle.Ended()) {
					t.Errorf("%s has no open journal", routes[i].pattern)
				}
				w.WriteHeader(reached)
				return nil
			}
		}
		s.setRoutes(routes)
	})
	first := s.sessions.start()
	ended := s.sessions.unlock(s.createJournal(), nil)
	s.app.Lock(app.ReasonLock)
	handle := s.unlock()
	open, limited := s.sessions.unlock(handle, nil), s.sessions.unlock(handle, &recoveryKey)

	secrets := map[string]struct {
		get    func() secret
		access []access // where it is accepted
	}{
		"no secret":                       {func() secret { return securestore.Hide("") }, nil},
		"wrong secret":                    {newSecret, nil},
		"shortened secret":                {func() secret { return securestore.Hide(first.Reveal()[:42]) }, nil},
		"launch token":                    {s.openTab, []access{launchToken}},
		"used launch token":               {func() secret { token := s.openTab(); s.send("POST", "/api/session", token, ""); return token }, nil},
		"expired launch token":            {func() secret { token := s.openTab(); s.wait(time.Minute); return token }, nil},
		"launch token at the last moment": {func() secret { token := s.openTab(); s.wait(time.Minute - 1); return token }, []access{launchToken}},
		"token of the running file":       {func() secret { return s.tab }, []access{tabToken}},
		"first secret":                    {func() secret { return first }, []access{session}},
		"second secret":                   {func() secret { return open }, []access{session, limitedJournal, openJournal}},
		"second secret by recovery key":   {func() secret { return limited }, []access{session, limitedJournal}},
		"second secret after locking":     {func() secret { return ended }, nil},
	}
	for _, route := range routes {
		method, path, _ := strings.Cut(route.pattern, " ")
		path = strings.NewReplacer("{", "", "}", "").Replace(path)
		for name, test := range secrets {
			want, wantBody := http.StatusUnauthorized, `{"error":"unauthorized"}`
			if slices.Contains(test.access, route.guard.access) {
				want, wantBody = reached, ""
			} else if route.guard.access >= limitedJournal && name == "first secret" {
				wantBody = `{"error":"locked"}`
			} else if route.guard.access == openJournal && name == "second secret by recovery key" {
				want, wantBody = http.StatusForbidden, `{"error":"new_passphrase_needed"}`
			}
			if status, body := s.send(method, path, test.get(), ""); status != want || body != wantBody && method != "HEAD" {
				t.Errorf("%s with %s: status %d, %q", route.pattern, name, status, body)
			}
		}
	}
}

// Add a new route here only if a session with these limits may use it.
func TestWhatASessionWithLimitsCanDo(t *testing.T) {
	routes := newServer(t, nil).routes()
	for needed, want := range map[access][]string{
		// A locked session, or one that has used the recovery key and needs a new passphrase
		session: {
			"GET /api/state", "POST /api/backups/list", "POST /api/contact", "POST /api/events", "POST /api/goodbye", "POST /api/journal",
			"POST /api/passphrase/check", "POST /api/passphrase/suggestion", "POST /api/quit",
			"POST /api/recovery-key/read", "POST /api/recovery-key/suggestion", "POST /api/restore", "POST /api/set-aside", "POST /api/switch",
			"POST /api/unlock",
		},
		// Only a session that needs a new passphrase
		limitedJournal: {"POST /api/activity", "POST /api/lock", "POST /api/passphrase", "POST /api/repair"},
	} {
		var got []string
		for _, route := range routes {
			if route.guard.access == needed {
				got = append(got, route.pattern)
			}
		}
		if slices.Sort(got); !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestRouteWithoutAGuardIsRefused(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("a route without a guard was accepted")
		}
	}()
	new(Server).setRoutes([]route{{pattern: "GET /test"}})
}

func TestLockingEndsOnlyTheSecondSecrets(t *testing.T) {
	s := newServer(t, nil)
	first := s.startSession()
	check := func(secret secret, want int) {
		t.Helper()
		if status, body := s.send("GET", "/api/state", secret, ""); status != want {
			t.Errorf("status %d, want %d, %q", status, want, body)
		}
	}
	before := s.createJournal()
	// A duplicated tab has the same first secret, and is unlocked on its own.
	tab, duplicate := s.sessions.unlock(before, nil), s.sessions.unlock(before, nil)
	check(tab, http.StatusOK)
	check(duplicate, http.StatusOK)

	s.app.Lock(app.ReasonLock)
	check(tab, http.StatusUnauthorized)
	check(duplicate, http.StatusUnauthorized)
	check(first, http.StatusOK)

	after := s.sessions.unlock(s.unlock(), nil)
	check(after, http.StatusOK)
	check(tab, http.StatusUnauthorized)
	check(duplicate, http.StatusUnauthorized)
	if count := len(s.sessions.unlocked); count != 1 {
		t.Errorf("remembers %d second secrets", count)
	}
}

func TestLaunchTokenWorksOnceEvenAtTheSameMoment(t *testing.T) {
	s := newServer(t, nil)
	for range 20 {
		token := s.openTab()
		results := make(chan int, 8)
		for range cap(results) {
			go func() {
				status, _ := s.send("POST", "/api/session", token, "")
				results <- status
			}()
		}
		counts := make(map[int]int)
		for range cap(results) {
			counts[<-results]++
		}
		if want := map[int]int{http.StatusOK: 1, http.StatusUnauthorized: cap(results) - 1}; !maps.Equal(counts, want) {
			t.Fatalf("got %v, want %v", counts, want)
		}
	}
}

func TestUnusedLaunchTokensAreForgotten(t *testing.T) {
	s := newServer(t, nil)
	for range 3 {
		s.openTab()
		s.wait(time.Minute)
	}
	if s.openTab(); len(s.sessions.launches) != 1 {
		t.Errorf("remembers %d launch tokens", len(s.sessions.launches))
	}
}

func TestSecondStartOpensATab(t *testing.T) {
	s := newServer(t, nil)
	if err := AskForTab(t.Context(), s.port, s.tab); err != nil {
		t.Fatal(err)
	}
	if status, body := s.send("POST", "/api/session", s.lastToken(), ""); status != http.StatusOK {
		t.Errorf("status %d, %q", status, body)
	}
	if err := AskForTab(t.Context(), s.port, newSecret()); err == nil || len(s.opened) != 1 {
		t.Errorf("with a wrong token: %v, opened %d tabs", err, len(s.opened))
	}
}

func TestSecondStartIsNotFooledByAnotherProgram(t *testing.T) {
	for name, answer := range map[string]func(w http.ResponseWriter, r *http.Request){
		"a website": func(http.ResponseWriter, *http.Request) {},
		"a redirect": func(w http.ResponseWriter, _ *http.Request) {
			http.Redirect(w, new(http.Request), "http://127.0.0.1:1/", http.StatusTemporaryRedirect)
		},
		"a refusal":           http.NotFound,
		"no answer":           func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		"a closed connection": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
	} {
		t.Run(name, func(t *testing.T) {
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			other := http.Server{Handler: http.HandlerFunc(answer), ReadHeaderTimeout: time.Minute}
			go func() { _ = other.Serve(listener) }()
			t.Cleanup(func() { _ = other.Close() })
			ctx, stop := context.WithTimeout(t.Context(), 500*time.Millisecond)
			defer stop()
			if err := AskForTab(ctx, listener.Addr().(*net.TCPAddr).Port, newSecret()); err == nil {
				t.Error("got no error")
			}
		})
	}
}

func TestStateExplainsProblems(t *testing.T) {
	sample, err := os.ReadFile("../../docs/format/sample-journals/1/journal/journal.db")
	if err != nil {
		t.Fatal(err)
	}
	withoutKeySlots := bytes.Clone(sample)
	for _, page := range []int{2, 3} {
		copy(withoutKeySlots[page*32768-6:], "damage")
	}
	for name, test := range map[string]struct {
		journal, settings []byte
		want              string
	}{
		"nothing yet":          {nil, nil, `{"journal":"none"}`},
		"a locked journal":     {sample, nil, `{"journal":"locked"}`},
		"an unreadable one":    {[]byte("x"), nil, `{"journal":"problem","problem":"unreadable"}`},
		"without key slots":    {withoutKeySlots, nil, `{"journal":"problem","problem":"key_slots_damaged"}`},
		"half a journal":       {sample[:len(sample)/2], nil, `{"journal":"problem","problem":"unreadable"}`},
		"with broken settings": {sample, []byte("{"), `{"journal":"locked","settings":"damaged"}`},
		"with a chosen backup folder that is missing": {nil, []byte(`{"backupFolder":"/unplugged"}`), `{"journal":"none","backupFolder":"/unplugged"}`},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			if err := os.Mkdir(filepath.Join(folder, "journal"), 0o700); err != nil {
				t.Fatal(err)
			}
			for path, content := range map[string][]byte{"journal/journal.db": test.journal, "settings.json": test.settings} {
				if content == nil {
					continue
				}
				if err := os.WriteFile(filepath.Join(folder, path), content, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s := newServerIn(t, folder, nil)
			if status, body := s.send("GET", "/api/state", s.startSession(), ""); status != http.StatusOK || body != test.want {
				t.Errorf("status %d, %s", status, body)
			}
		})
	}
}

func TestReceivedJSON(t *testing.T) {
	s := newServer(t, func(s *Server) {
		s.setRoutes(append(s.routes(), route{"POST /test", inSession(func(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
			var body struct{ Text string }
			if err := receive(w, r, &body); err != nil {
				return err
			}
			return send(w, http.StatusOK, body.Text)
		})}))
	})
	first := s.startSession()
	for name, test := range map[string]struct {
		mediaType, body string
		status          int
		want            string
	}{
		"valid":               {"application/json", `{"Text":"ü"}`, 200, `"ü"`},
		"as large as allowed": {"application/json", `{"Text":"` + strings.Repeat("x", maxJSON-11) + `"}`, 200, `"` + strings.Repeat("x", maxJSON-11) + `"`},
		"too large":           {"application/json", `{"Text":"` + strings.Repeat("x", maxJSON-10) + `"}`, 413, `{"error":"too_large"}`},
		"another type":        {"text/plain", `{"Text":"x"}`, 415, `{"error":"not_json"}`},
		"a form":              {"application/x-www-form-urlencoded", `{"Text":"x"}`, 415, `{"error":"not_json"}`},
		"broken":              {"application/json", `{"Text":"x"`, 400, `{"error":"bad_request"}`},
		"unknown field":       {"application/json", `{"Text":"x","Other":1}`, 400, `{"error":"bad_request"}`},
		"different capitals":  {"application/json", `{"text":"x"}`, 400, `{"error":"bad_request"}`},
		"repeated field":      {"application/json", `{"Text":"x","Text":"y"}`, 400, `{"error":"bad_request"}`},
		"wrong type":          {"application/json", `{"Text":1}`, 400, `{"error":"bad_request"}`},
		"two values":          {"application/json", `{"Text":"x"}{}`, 400, `{"error":"bad_request"}`},
		"invalid UTF-8":       {"application/json", "{\"Text\":\"\xff\"}", 400, `{"error":"bad_request"}`},
	} {
		t.Run(name, func(t *testing.T) {
			response, body := s.sendRaw("POST /test HTTP/1.1", []string{
				s.hostHeader(), sameOrigin, "Authorization: Bearer " + first.Reveal(), "Content-Type: " + test.mediaType, fmt.Sprint("Content-Length: ", len(test.body)),
			}, test.body)
			if response.StatusCode != test.status || body != test.want {
				t.Errorf("status %d, %.100q", response.StatusCode, body)
			}
		})
	}
}

func TestAnswerCanTakeLongerThanARequest(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for longer than the server's time limit")
	}
	s := newServer(t, func(s *Server) {
		s.setRoutes(append(s.routes(), route{"POST /test", inSession(func(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
			if _, err := io.ReadAll(r.Body); err != nil {
				return err
			}
			select {
			case <-r.Context().Done():
				return context.Cause(r.Context())
			case <-time.After(12 * time.Second):
				return send(w, http.StatusOK, "done")
			}
		})}))
	})
	if status, body := s.send("POST", "/test", s.startSession(), "{}"); status != http.StatusOK {
		t.Errorf("status %d, %q", status, body)
	}
}

func TestFailuresAreLoggedByRouteAndHidden(t *testing.T) {
	const private = "Zugspitze"
	log := captureLog(t)

	s := newServer(t, func(s *Server) {
		s.setRoutes([]route{
			{"POST /api/session", withLaunchToken(s.startSession)},
			{"GET /test/panic/{id}", inSession(func(http.ResponseWriter, *http.Request, *app.Handle) error { panic(private) })},
			{"GET /test/late/{id}", inSession(func(w http.ResponseWriter, _ *http.Request, _ *app.Handle) error {
				_, _ = w.Write([]byte("half"))
				_ = http.NewResponseController(w).Flush()
				panic(private)
			})},
		})
	})
	first := s.startSession()
	if status, body := s.send("GET", "/test/panic/"+private, first, ""); status != http.StatusInternalServerError || body != `{"error":"internal"}` {
		t.Errorf("status %d, %q", status, body)
	}
	request, err := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/test/late/%s", s.port, private), nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	request.Header.Set("Authorization", "Bearer "+first.Reveal())
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if body, err := io.ReadAll(response.Body); err == nil {
		t.Errorf("half an answer looks complete: %q", body)
	}
	_ = response.Body.Close()
	s.send("GET", "/"+private+"?"+private, first, "")

	lines := log()
	for _, want := range []string{`level=ERROR msg=panic type=string`, `route="GET /test/panic/{id}" status=500`, `route="GET /test/late/{id}" status=200`, `route="" status=404`} {
		if !strings.Contains(lines, want) {
			t.Errorf("%s is not in the log", want)
		}
	}
	if strings.Contains(lines, private) || strings.Contains(lines, first.Reveal()) || t.Failed() {
		t.Errorf("logged\n%s", lines)
	}
}
