package main

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
)

// These variables make the test program behave like the app in a second process.
const (
	runVariable   = "DEERDAIRY_TEST_RUN"
	crashVariable = "DEERDAIRY_TEST_CRASH" // holds the value of a panic
	hangVariable  = "DEERDAIRY_TEST_HANG"  // makes opening the browser hang
)

func TestMain(m *testing.M) {
	if os.Getenv(runVariable) == "" {
		os.Exit(m.Run())
	}
	// No test may open the real browser.
	os.Exit(run(os.Args[1:], func(address string) error {
		if value := os.Getenv(crashVariable); value != "" {
			panic(value)
		}
		_, err := fmt.Println("opened", address)
		if os.Getenv(hangVariable) != "" {
			select {}
		}
		return err
	}))
}

type process struct {
	*exec.Cmd
	output output
	ended  chan struct{}
}

type output struct {
	mu   sync.Mutex
	text strings.Builder
}

func (o *output) Write(text []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.Write(text)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.String()
}

func start(t *testing.T, environment []string, arguments ...string) *process {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := &process{Cmd: exec.CommandContext(t.Context(), program, arguments...), ended: make(chan struct{})}
	p.Stdout, p.Stderr = &p.output, &p.output
	// Even a test that fails must not use the real data folder.
	home := t.TempDir()
	p.Env = append(os.Environ(), runVariable+"=1", "HOME="+home, "XDG_DATA_HOME=", "LOCALAPPDATA="+home)
	p.Env = append(p.Env, environment...)
	allowInterrupt(p.Cmd)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = p.Wait()
		close(p.ended)
	}()
	t.Cleanup(func() {
		_ = p.Process.Kill()
		<-p.ended
		if names, err := os.ReadDir(home); err != nil || len(names) > 0 {
			t.Errorf("the default data folder was used: %v, error: %v", names, err)
		}
	})
	return p
}

func (p *process) running() bool {
	select {
	case <-p.ended:
		return false
	default:
		return true
	}
}

func (p *process) exitCode(t *testing.T) int {
	t.Helper()
	await(t, "the process to end", func() bool { return !p.running() })
	return p.ProcessState.ExitCode()
}

var openedAddress = regexp.MustCompile(`(?m)^opened (http://127\.0\.0\.1:\d+)/#([\w-]{43})$`)

// address returns the server's address and the token of the first tab.
func (p *process) address(t *testing.T) (server, token string) {
	t.Helper()
	await(t, "the first tab", func() bool { return openedAddress.MatchString(p.output.String()) })
	found := openedAddress.FindStringSubmatch(p.output.String())
	return found[1], found[2]
}

func TestOnlyOneOfSeveralStartsAtOnceKeepsRunning(t *testing.T) {
	const starts = 6
	folder := filepath.Join(t.TempDir(), "data")
	var copies []*process
	for range starts {
		copies = append(copies, start(t, nil, "--data-dir", folder))
	}
	await(t, "all but one to end", func() bool {
		copies = slices.DeleteFunc(copies, func(p *process) bool {
			if p.running() {
				return false
			}
			if code := p.ProcessState.ExitCode(); code != 0 || openedAddress.MatchString(p.output.String()) {
				t.Errorf("exit code %d\n%s", code, &p.output)
			}
			return true
		})
		return len(copies) <= 1
	})
	if len(copies) == 0 {
		t.Fatal("no copy is running")
	}
	awaitStarts(t, folder, 1)
	if tabs := openedAddress.FindAllString(copies[0].output.String(), -1); len(tabs) != starts {
		t.Errorf("%d starts opened %q", starts, tabs)
	}
}

func TestStartAfterACrash(t *testing.T) {
	folder := t.TempDir()
	first := start(t, nil, "--data-dir", folder)
	address, _ := first.address(t)
	if err := first.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	<-first.ended
	if _, err := os.Stat(filepath.Join(folder, "running")); err != nil {
		t.Errorf("the crash left no running file, so this test is useless: %v", err)
	}
	second := start(t, nil, "--data-dir", folder)
	if got, _ := second.address(t); got != address {
		t.Errorf("the address changed from %s to %s", address, got)
	}
	third := start(t, nil, "--data-dir", folder)
	if code := third.exitCode(t); code != 0 || len(openedAddress.FindAllString(second.output.String(), -1)) != 2 {
		t.Errorf("exit code %d\n%s", code, &third.output)
	}
}

func TestSecondStartWhileTheFirstIsQuitting(t *testing.T) {
	folder := t.TempDir()
	first := start(t, nil, "--data-dir", folder)
	address, _ := first.address(t)
	// The server waits a moment for this request before it stops.
	connection, err := net.Dial("tcp4", strings.TrimPrefix(address, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	if _, err := connection.Write([]byte("GET / HTTP/1.1\r\n")); err != nil {
		t.Fatal(err)
	}
	interrupt(t, first.Cmd)
	second := start(t, nil, "--data-dir", folder)
	if code := first.exitCode(t); code != 0 {
		t.Errorf("exit code %d\n%s", code, &first.output)
	}
	if got, _ := second.address(t); got != address {
		t.Errorf("the address changed from %s to %s", address, got)
	}
}

func TestSecondStartOnlyAsksForATab(t *testing.T) {
	folder := t.TempDir()
	first := start(t, nil, "--data-dir", folder, "--no-browser", "--log-level", "debug")
	printed := regexp.MustCompile(`(?m)^http://127\.0\.0\.1:\d+/#([\w-]{43})\r?$`)
	await(t, "the first address", func() bool { return printed.MatchString(first.output.String()) })

	second := start(t, nil, "--data-dir", folder)
	if code := second.exitCode(t); code != 0 {
		t.Errorf("exit code %d\n%s", code, &second.output)
	}
	tabs := printed.FindAllStringSubmatch(first.output.String(), -1)
	if len(tabs) != 2 || tabs[0][1] == tabs[1][1] || openedAddress.MatchString(first.output.String()) {
		t.Errorf("the first copy printed\n%s", &first.output)
	}
	running, err := os.ReadFile(filepath.Join(folder, "running"))
	if err != nil {
		t.Fatal(err)
	}
	_, tabToken, _ := strings.Cut(string(running), " ")
	log := readLog(t, folder)
	for _, secret := range []string{tabToken, tabs[0][1], tabs[1][1]} {
		if strings.Contains(log+second.output.String(), secret) {
			t.Errorf("a token was logged, or printed by the second copy:\n%s\n%s", log, &second.output)
		}
	}
}

func TestSecondStartWhileTheFirstDoesNotAnswer(t *testing.T) {
	folder := t.TempDir()
	claim, err := app.ClaimFolder(folder)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = claim.Close() }()

	interrupted := start(t, nil, "--data-dir", folder)
	impatient := start(t, nil, "--data-dir", folder)
	time.Sleep(time.Second)
	interrupt(t, interrupted.Cmd)
	await(t, "the interrupted copy to end", func() bool { return !interrupted.running() })
	if !impatient.running() {
		t.Error("gave up too early")
	}
	for _, p := range []*process{interrupted, impatient} {
		if code := p.exitCode(t); code != 1 || openedAddress.MatchString(p.output.String()) {
			t.Errorf("exit code %d\n%s", code, &p.output)
		}
	}
}

func TestInterruptEndsTheAppCleanly(t *testing.T) {
	folder := t.TempDir()
	settings := filepath.Join(folder, "settings.json")
	if err := os.WriteFile(settings, []byte(`{"port":51234,}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for number := range 2 {
		process := start(t, nil, "--data-dir", folder, "--log-level", "debug", "--no-browser")
		awaitStarts(t, folder, number+1)
		interrupt(t, process.Cmd)
		if code := process.exitCode(t); code != 0 {
			t.Errorf("exit code %d\n%s", code, &process.output)
		}
		if log := readLog(t, folder); strings.Count(log, "msg=quit") != number+1 || strings.Contains(log, folder) {
			t.Errorf("logged\n%s", log)
		}
	}
	if content, err := os.ReadFile(filepath.Join(folder, "settings.damaged.json")); err != nil || string(content) != `{"port":51234,}` {
		t.Errorf("kept %q, error: %v", content, err)
	}
}

// checkEndsInTime must be called right after the app was told to quit.
func (p *process) checkEndsInTime(t *testing.T, wantCode int) {
	t.Helper()
	start := time.Now()
	code := p.exitCode(t)
	if took := time.Since(start); code != wantCode || took > 4*time.Second {
		t.Errorf("ended with exit code %d after %v, want %d\n%s", code, took, wantCode, &p.output)
	}
}

func TestAppEndsInTimeEvenIfSomethingHangs(t *testing.T) {
	folder := t.TempDir()
	hanging := start(t, []string{hangVariable + "=1"}, "--data-dir", folder)
	hanging.address(t)
	interrupt(t, hanging.Cmd)
	hanging.checkEndsInTime(t, 1)
	if log := readLog(t, folder); !strings.Contains(log, "level=ERROR") {
		t.Errorf("logged\n%s", log)
	}
	start(t, nil, "--data-dir", folder).address(t)
}

func TestEveryWayOfQuittingLocksTheJournal(t *testing.T) {
	quit := map[string]func(t *testing.T, p *process, page *page){
		"the button": func(t *testing.T, _ *process, page *page) { page.post(t, "/api/quit", "", http.StatusNoContent) },
		"the button after a lock": func(t *testing.T, _ *process, page *page) {
			page.post(t, "/api/lock", "", http.StatusNoContent)
			page.secret = page.first
			page.post(t, "/api/quit", "", http.StatusNoContent)
		},
	}
	for name, signal := range quitSignals {
		quit[name] = func(t *testing.T, p *process, _ *page) { send(t, p.Cmd, signal) }
		quit[name+" several times"] = func(t *testing.T, p *process, _ *page) {
			for range 3 {
				if p.running() {
					send(t, p.Cmd, signal)
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
	}
	for name, quit := range quit {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			process := start(t, nil, "--data-dir", folder)
			address, token := process.address(t)
			page := &page{address: address, secret: token}
			page.secret = page.getSecret(t, "/api/session", "")
			page.first = page.secret
			page.secret = page.getSecret(t, "/api/journal", `{"passphrase":"a quiet passphrase"}`)
			// This page does not answer, so quitting takes a while.
			events := page.do(t, "/api/events", `{"page":"0123456789abcdef0123456789abcdef"}`)
			defer func() { _ = events.Body.Close() }()

			quit(t, process, page)
			process.checkEndsInTime(t, 0)
			log := readLog(t, folder)
			if strings.Count(log, `msg="locked the journal" reason=`) != 1 || strings.Count(log, "msg=quit reason=") != 1 || strings.Contains(log, "level=ERROR") {
				t.Errorf("logged\n%s", log)
			}
			for _, left := range []string{"running", "journal/journal.db-journal"} {
				if _, err := os.Stat(filepath.Join(folder, left)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("%s is still there, error: %v", left, err)
				}
			}
		})
	}
}

// page sends requests as the page in the browser does.
type page struct{ address, first, secret string }

func (p *page) do(t *testing.T, path, body string) *http.Response {
	t.Helper()
	request, err := http.NewRequest("POST", p.address+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header = http.Header{"Authorization": {"Bearer " + p.secret}, "Sec-Fetch-Site": {"same-origin"}, "Content-Type": {"application/json"}}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func (p *page) post(t *testing.T, path, body string, want int) string {
	t.Helper()
	response := p.do(t, path, body)
	content, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil || response.StatusCode != want {
		t.Fatalf("%s: status %d, %s, %v", path, response.StatusCode, content, err)
	}
	return string(content)
}

func (p *page) getSecret(t *testing.T, path, body string) string {
	t.Helper()
	var answer struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal([]byte(p.post(t, path, body, http.StatusOK)), &answer); err != nil {
		t.Fatal(err)
	}
	return answer.Secret
}

func TestCrashIsLoggedWithoutItsValue(t *testing.T) {
	const private = "Zugspitze"
	folder := t.TempDir()
	process := start(t, []string{crashVariable + "=" + private}, "--data-dir", folder)
	if code := process.exitCode(t); code != 2 {
		t.Errorf("exit code %d", code)
	}
	log := readLog(t, folder)
	if !strings.Contains(log, "level=ERROR msg=panic") || !strings.Contains(log, "TestMain") || strings.Contains(log+process.output.String(), private) {
		t.Errorf("logged\n%s\nprinted\n%s", log, &process.output)
	}
}

func TestWrongFlagsAreRefused(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "data")
	for name, arguments := range map[string][]string{
		"unknown flag":      {"--data-dir", folder, "--unknown"},
		"unknown log level": {"--data-dir", folder, "--log-level", "loud"},
		"empty folder":      {"--data-dir="},
		"an argument":       {"--data-dir", folder, "journal"},
	} {
		process := start(t, nil, arguments...)
		if code := process.exitCode(t); code != 2 || process.output.String() == "" {
			t.Errorf("%s: exit code %d\n%s", name, code, &process.output)
		}
	}
	if _, err := os.Stat(folder); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the data folder exists, or cannot be examined: %v", err)
	}
}

func TestFolderThatCannotBeUsedIsExplained(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	process := start(t, nil, "--data-dir", file)
	if code := process.exitCode(t); code != 1 || !strings.Contains(process.output.String(), file) {
		t.Errorf("exit code %d\n%s", code, &process.output)
	}
}

func await(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}
	}
}

func awaitStarts(t *testing.T, folder string, count int) {
	t.Helper()
	await(t, "a start in the log", func() bool { return strings.Count(readLog(t, folder), "msg=started") == count })
}

func readLog(t *testing.T, folder string) string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(folder, "logs"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var log strings.Builder
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(folder, "logs", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		log.Write(content)
	}
	return log.String()
}
