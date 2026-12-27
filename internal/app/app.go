package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
	"github.com/papito/deerdairy/internal/settings"
)

var errCrashed = errors.New("the server has crashed")

// App is the running copy of the app.
type App struct {
	folder   string
	settings *settings.File
	listener net.Listener
	now      func() time.Time

	quitting   chan struct{} // closed when the app begins to quit
	quitReason Reason        // set before that
	quitAt     time.Time     // set before that too

	mu sync.Mutex
	// handle is set while the journal is open or is being locked.
	handle *Handle
	// busy is set while the journal is being opened, inspected or locked, and is closed at the end.
	busy chan struct{}
	// attempts is the context of all attempts to unlock the journal. It ends when locking or quitting begins.
	attempts     context.Context
	stopAttempts context.CancelCauseFunc

	streams  int    // to all pages, unlocked or not
	lastTab  moment // start of the time without a tab. It counts only while the journal is locked and there are no streams
	lastTick moment

	stoppable counter // what quitting waits for, because it removes its files when it is stopped

	repairing sync.Mutex // is locked during a repair
}

// Now returns the time on the wall clock.
func (a *App) Now() time.Time { return a.now() }

// Start reads the settings, takes a port, and removes what a stopped repair, restore or deletion has left. The folder must be claimed. now returns the time on the wall clock.
func Start(folder string, now func() time.Time) (*App, error) {
	file := settings.Open(folder)
	listener, err := listen(file)
	if err != nil {
		return nil, err
	}
	for _, unfinished := range []string{repairingFolder, restoringFolder, deletingFolder} {
		_ = os.RemoveAll(filepath.Join(folder, unfinished))
	}
	a := &App{folder: folder, settings: file, listener: listener, now: now, quitting: make(chan struct{})}
	a.attempts, a.stopAttempts = context.WithCancelCause(context.Background())
	a.lastTab, a.lastTick = a.moment(), a.moment()
	return a, nil
}

func (a *App) Port() int { return portOf(a.listener) }

func (a *App) Settings() *settings.File { return a.settings }

const (
	// A handler that receives a large file must extend this with http.ResponseController. There is no limit for answers,
	// because a stream of events stays open.
	readLimit = 10 * time.Second
	// Browsers close idle connections earlier. If the server did it, a page could lose a request that it sends at that moment.
	idleLimit     = 10 * time.Minute
	shutdownLimit = 300 * time.Millisecond
)

// Run answers requests until the context ends or Quit is called. It always locks the journal before it returns. While it
// runs, other copies of the app can use the token to ask for a tab. It opens the first tab itself, and fails if that does not
// work.
func (a *App) Run(ctx context.Context, handler http.Handler, tabToken securestore.Hidden[string], openTab func() error) error {
	server := &http.Server{
		Handler:                      handler,
		ReadTimeout:                  readLimit,
		IdleTimeout:                  idleLimit,
		DisableGeneralOptionsHandler: true, // it would answer without asking the handler
	}
	failed := make(chan error, 1)
	go func() {
		err := errCrashed
		defer func() { failed <- err }()
		defer Recover()
		err = server.Serve(a.listener)
	}()
	defer func() {
		_ = a.listener.Close() // the server does not know it yet if Run ends right away
		_ = server.Close()
	}()

	defer removeRunning(a.folder)
	if err := writeRunning(a.folder, a.Port(), tabToken); err != nil {
		slog.Error("other copies of the app cannot ask this one for a tab", "error", err)
	}
	go a.watchTheTime()
	// The server still answers while the journal is being locked, because the pages save what is waiting.
	defer a.Lock(ReasonFailed)
	defer a.Quit(ReasonFailed)
	slog.Info("started")
	if err := openTab(); err != nil {
		return err
	}
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		a.Quit(ReasonSystem)
	case <-a.quitting:
	}
	a.Lock(a.quitReason)
	a.mu.Lock()
	removed := a.stoppable.whenNone()
	a.mu.Unlock()
	waitFor(removed, time.Until(a.quitAt.Add(removingLimit)))
	stopping, stop := context.WithTimeout(context.WithoutCancel(ctx), shutdownLimit)
	defer stop()
	_ = server.Shutdown(stopping) // Close ends what is still running
	slog.Info("quit", "reason", a.quitReason)
	return nil
}

func (a *App) watchTheTime() {
	ticker := time.NewTicker(tickEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			a.tick()
		case <-a.quitting:
			return
		}
	}
}
