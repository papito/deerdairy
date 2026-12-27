package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/securestore"
	"github.com/papito/deerdairy/internal/settings"
)

var (
	tabToken = securestore.Hide("a-token")
	ok       = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
)

func TestStartRemovesWhatACrashHasLeft(t *testing.T) {
	folder := t.TempDir()
	for _, name := range []string{"repairing", "restoring", "deleting"} {
		if err := os.Mkdir(filepath.Join(folder, name), 0o700); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(folder, name, "journal.db"), "a journal")
	}
	startApp(t, folder)
	for name := range filesIn(t, folder) {
		if filepath.Base(name) == "journal.db" {
			t.Errorf("left %s", name)
		}
	}
}

func TestPort(t *testing.T) {
	// These ports stay taken until a test needs one of them. Otherwise another test could get it.
	take := func() (net.Listener, int) {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = listener.Close() })
		return listener, listener.Addr().(*net.TCPAddr).Port
	}
	_, takenPort := take()
	free, freePort := take()
	otherFree, otherFreePort := take()

	for name, test := range map[string]struct {
		settings      string
		release       net.Listener
		want          int // 0 for a new port
		wantKept      int // 0 for the port that is used
		wantUnchanged bool
	}{
		"on the first start":           {settings: ""},
		"without a port":               {settings: `{"theme":"dark"}`},
		"kept":                         {settings: fmt.Sprintf(`{"port":%d}`, freePort), release: free, want: freePort, wantUnchanged: true},
		"taken by another program":     {settings: fmt.Sprintf(`{"port":%d}`, takenPort), wantKept: takenPort, wantUnchanged: true},
		"too high":                     {settings: `{"port":65536}`},
		"negative":                     {settings: `{"port":-1}`},
		"a text":                       {settings: `{"port":"51234"}`},
		"the default of HTTP":          {settings: `{"port":80}`},
		"only for administrators":      {settings: `{"port":1023}`},
		"refused by browsers":          {settings: `{"port":6000}`},
		"the last one that is refused": {settings: `{"port":10080}`},
		"in settings that are cut off": {settings: fmt.Sprintf(`{"port":%d,`, otherFreePort), release: otherFree, want: otherFreePort},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			path := filepath.Join(folder, "settings.json")
			if test.settings != "" {
				write(t, path, test.settings)
			}
			if test.release != nil {
				_ = test.release.Close()
			}
			a := startApp(t, folder)
			if test.want == 0 && a.Port() < 1024 || test.want != 0 && a.Port() != test.want {
				t.Errorf("uses port %d, want %d", a.Port(), test.want)
			}
			if test.wantKept == 0 {
				test.wantKept = a.Port()
			}
			if got := settings.Open(folder).Settings().Port; int(got) != test.wantKept {
				t.Errorf("keeps port %d, want %d", got, test.wantKept)
			}
			if test.wantUnchanged && read(t, path) != test.settings {
				t.Errorf("settings.json is now %s", read(t, path))
			}
		})
	}
}

func TestPortIsUsedAgainAfterServing(t *testing.T) {
	folder := t.TempDir()
	port := 0
	for number := range 3 {
		a := startApp(t, folder)
		if number > 0 && a.Port() != port {
			t.Fatalf("start %d uses port %d instead of %d", number+1, a.Port(), port)
		}
		port = a.Port()
		stop := run(t, a, ok, openNoTab)
		get(t, port)
		stop()
	}
}

func TestStartsWithSettingsThatCannotBeSaved(t *testing.T) {
	folder := t.TempDir()
	// A folder with this name can be neither read nor replaced.
	if err := os.Mkdir(filepath.Join(folder, "settings.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	a := startApp(t, folder)
	if a.Settings().Problem() != settings.Unreadable {
		t.Errorf("problem %q", a.Settings().Problem())
	}
	run(t, a, ok, openNoTab)
	get(t, a.Port())
}

func TestOnlyThisComputerCanConnect(t *testing.T) {
	a := startApp(t, t.TempDir())
	run(t, a, ok, openNoTab)
	get(t, a.Port())
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range addresses {
		ip := address.(*net.IPNet).IP
		if ip.String() == "127.0.0.1" || ip.IsLinkLocalUnicast() {
			continue
		}
		connection, err := net.DialTimeout("tcp", net.JoinHostPort(ip.String(), strconv.Itoa(a.Port())), time.Second)
		if err == nil {
			_ = connection.Close()
			t.Errorf("answers at %v", ip)
		}
	}
}

func TestSlowRequestsAreCutOff(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the server's time limit")
	}
	a := startApp(t, t.TempDir())
	run(t, a, ok, openNoTab)
	for name, request := range map[string]string{
		"nothing":       "",
		"a slow header": "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n",
		"a slow body":   "POST / HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Length: 10\r\n\r\nx",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			connection := dial(t, a.Port())
			if _, err := connection.Write([]byte(request)); err != nil {
				t.Fatal(err)
			}
			if err := connection.SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err := io.Copy(io.Discard, connection); errors.Is(err, os.ErrDeadlineExceeded) {
				t.Error("the connection stays open")
			}
		})
	}
}

func TestRunningFile(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "running")
	write(t, path, "1 left by a crash")
	claimFolder(t, folder)
	a := startApp(t, folder)
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the file from before the crash is still there, error: %v", err)
	}
	stop := run(t, a, ok, func() error {
		disktest.CheckOnlyForUser(t, path)
		if got, want := read(t, path), fmt.Sprint(a.Port(), " ", tabToken.Reveal()); got != want {
			t.Errorf("contains %q, want %q", got, want)
		}
		get(t, a.Port())
		return nil
	})
	stop()
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the file is still there, error: %v", err)
	}
	if _, err := app.ClaimFolder(folder); !errors.Is(err, app.ErrRunning) {
		t.Errorf("the lock was released first, error: %v", err)
	}
}

func TestFailureToOpenTheFirstTabEndsTheApp(t *testing.T) {
	a := startApp(t, t.TempDir())
	want := errors.New("no browser")
	if err := a.Run(t.Context(), http.NotFoundHandler(), tabToken, func() error { return want }); !errors.Is(err, want) {
		t.Errorf("got %v", err)
	}
	if connection, err := net.Dial("tcp", fmt.Sprint("127.0.0.1:", a.Port())); err == nil {
		_ = connection.Close()
		t.Error("the server still answers")
	}
}

// A claimed folder stands for a running copy. Each of these copies does something different.
func TestSecondStart(t *testing.T) {
	refused := errors.New("connection refused")
	for name, test := range map[string]struct {
		running string // the content of the running file
		// change is called one second after the second copy starts.
		change func(t *testing.T, folder string, claim io.Closer)
		// ask is what the running copy does with a request for a tab.
		ask      func(ctx context.Context, port int, token string) error
		want     error
		wantTime time.Duration
	}{
		"while the first is running": {
			running: "51234 token",
			ask:     func(context.Context, int, string) error { return nil },
			want:    app.ErrTabOpened,
		},
		"while the first is starting": {
			change: func(t *testing.T, folder string, _ io.Closer) {
				write(t, filepath.Join(folder, "running"), "51234 token")
			},
			ask:      func(context.Context, int, string) error { return nil },
			want:     app.ErrTabOpened,
			wantTime: time.Second,
		},
		"while the first is quitting": {
			running: "51234 token",
			change: func(t *testing.T, _ string, claim io.Closer) {
				if err := claim.Close(); err != nil {
					t.Error(err)
				}
			},
			ask:      func(context.Context, int, string) error { return refused },
			wantTime: time.Second,
		},
		"while the first refuses": {
			running:  "51234 token",
			ask:      func(context.Context, int, string) error { return refused },
			want:     app.ErrRunning,
			wantTime: 10 * time.Second,
		},
		"while the first does not answer": {
			running:  "51234 token",
			ask:      func(ctx context.Context, _ int, _ string) error { <-ctx.Done(); return ctx.Err() },
			want:     app.ErrRunning,
			wantTime: 10 * time.Second,
		},
		"with a damaged running file": {
			running:  "token",
			ask:      func(context.Context, int, string) error { t.Error("asked"); return nil },
			want:     app.ErrRunning,
			wantTime: 10 * time.Second,
		},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			claim := claimFolder(t, folder)
			if test.running != "" {
				write(t, filepath.Join(folder, "running"), test.running)
			}
			synctest.Test(t, func(t *testing.T) {
				if test.change != nil {
					go func() {
						time.Sleep(time.Second)
						test.change(t, folder, claim)
					}()
				}
				start := time.Now()
				second, err := app.ClaimFolderOrOpenTab(t.Context(), folder, func(ctx context.Context, port int, token securestore.Hidden[string]) error {
					if port != 51234 || token.Reveal() != "token" {
						t.Errorf("asked at port %d with %q", port, token.Reveal())
					}
					return test.ask(ctx, port, token.Reveal())
				})
				if !errors.Is(err, test.want) || (err == nil) != (second != nil) {
					t.Errorf("got %v, %v", second, err)
				}
				if took := time.Since(start); took < test.wantTime || took > test.wantTime+time.Second {
					t.Errorf("took %v, want about %v", took, test.wantTime)
				}
				if second != nil {
					_ = second.Close()
				}
				synctest.Wait()
			})
		})
	}
}

func TestSecondStartCanBeInterrupted(t *testing.T) {
	folder := t.TempDir()
	claimFolder(t, folder)
	synctest.Test(t, func(t *testing.T) {
		interrupt := errors.New("interrupted")
		ctx, stop := context.WithCancelCause(t.Context())
		time.AfterFunc(time.Second, func() { stop(interrupt) })
		start := time.Now()
		_, err := app.ClaimFolderOrOpenTab(ctx, folder, nil)
		if !errors.Is(err, interrupt) || time.Since(start) != time.Second {
			t.Errorf("got %v after %v", err, time.Since(start))
		}
	})
}

func TestJournalBeforeItIsUnlocked(t *testing.T) {
	const sample = "../../docs/format/sample-journals/1/journal/journal.db"
	for name, test := range map[string]struct {
		prepare func(t *testing.T, path string)
		want    error
	}{
		"none":              {func(*testing.T, string) {}, securestore.ErrNotFound},
		"an empty database": {func(t *testing.T, path string) { write(t, path, "") }, securestore.ErrNotFound},
		"locked":            {func(t *testing.T, path string) { write(t, path, read(t, sample)) }, nil},
		"not a database":    {func(t *testing.T, path string) { write(t, path, "x") }, securestore.ErrUnreadable},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			if err := os.Mkdir(filepath.Join(folder, "journal"), 0o700); err != nil {
				t.Fatal(err)
			}
			test.prepare(t, filepath.Join(folder, "journal", "journal.db"))
			if _, err := startApp(t, folder).InspectJournal(t.Context()); !errors.Is(err, test.want) {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestMessagesOfOtherPackagesAreLoggedWithoutTheirText(t *testing.T) {
	log, folder := app.StartLog(slog.LevelInfo), t.TempDir()
	open(t, log, folder)
	a := startApp(t, t.TempDir())
	run(t, a, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(private) }), openNoTab)
	connection := dial(t, a.Port())
	if _, err := connection.Write([]byte("GET /" + private + " HTTP/1.0\r\n\r\n")); err != nil {
		t.Fatal(err)
	}
	_, _ = new(bytes.Buffer).ReadFrom(connection)
	lines := readLog(t, folder)
	if !strings.Contains(lines, "level=ERROR") || !strings.Contains(lines, "net/http.(*conn).serve") || strings.Contains(lines, private) {
		t.Errorf("logged\n%s", lines)
	}
}

// startApp does not claim the folder, so a test can start the app in it again.
func startApp(t *testing.T, folder string) *app.App {
	t.Helper()
	a, err := app.Start(folder, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func claimFolder(t *testing.T, folder string) io.Closer {
	t.Helper()
	claim, err := app.ClaimFolder(folder)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = claim.Close() })
	return claim
}

func openNoTab() error { return nil }

// run returns when the app has opened its first tab. The app ends when the returned function is called, or with the test.
func run(t *testing.T, a *app.App, handler http.Handler, openTab func() error) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	started, ended := make(chan struct{}), make(chan error, 1)
	go func() {
		ended <- a.Run(ctx, handler, tabToken, func() error {
			defer close(started)
			return openTab()
		})
	}()
	select {
	case <-started:
	case err := <-ended:
		t.Fatal("the app ended:", err)
	}
	stop = sync.OnceFunc(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(stop)
	return stop
}

// get is used from several goroutines, so it does not end the test.
func get(t *testing.T, port int) {
	t.Helper()
	response, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d", port))
	if err != nil {
		t.Error(err)
		return
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Errorf("status %d", response.StatusCode)
	}
}

func dial(t *testing.T, port int) net.Conn {
	t.Helper()
	connection, err := net.Dial("tcp4", fmt.Sprint("127.0.0.1:", port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	return connection
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
