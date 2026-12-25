package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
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
}

// Start reads the settings and takes a port. The folder must be claimed.
func Start(folder string) (*App, error) {
	file := settings.Open(folder)
	listener, err := listen(file)
	if err != nil {
		return nil, err
	}
	return &App{folder, file, listener}, nil
}

func (a *App) Port() int { return portOf(a.listener) }

func (a *App) Settings() *settings.File { return a.settings }

// InspectJournal tells whether there is a journal, and why it cannot be unlocked if that is already known.
func (a *App) InspectJournal() (exists bool, problem error) {
	_, err := securestore.Inspect(a.journalPaths())
	if errors.Is(err, securestore.ErrNotFound) {
		return false, nil
	}
	return true, err
}

func (a *App) journalPaths() securestore.Paths {
	folder := filepath.Join(a.folder, "journal")
	return securestore.Paths{Database: filepath.Join(folder, "journal.db"), Attachments: filepath.Join(folder, "attachments")}
}

const (
	// A handler that receives a large file must extend this with http.ResponseController. There is no limit for answers,
	// because a stream of events stays open.
	readLimit = 10 * time.Second
	// Browsers close idle connections earlier. If the server did it, a page could lose a request that it sends at that moment.
	idleLimit     = 10 * time.Minute
	shutdownLimit = time.Second
)

// Run answers requests until the context ends. While it does, other copies of the app can use the token to ask for a tab.
// It opens the first tab itself, and fails if that does not work.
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
	defer func() { _ = server.Close() }()

	defer removeRunning(a.folder)
	if err := writeRunning(a.folder, a.Port(), tabToken); err != nil {
		slog.Error("other copies of the app cannot ask this one for a tab", "error", err)
	}
	slog.Info("started")
	if err := openTab(); err != nil {
		return err
	}
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	stopping, stop := context.WithTimeout(context.WithoutCancel(ctx), shutdownLimit)
	defer stop()
	_ = server.Shutdown(stopping) // Close ends what is still running
	slog.Info("quit")
	return nil
}
