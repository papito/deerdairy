package app

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

var ErrQuitting = errors.New("the app is quitting")

// Reason is why the journal is locked or the app quits. It is for the log.
type Reason string

const (
	ReasonLock   Reason = "the writer chose Lock"
	ReasonQuit   Reason = "the writer chose Quit"
	ReasonIdle   Reason = "the writer did nothing for some time"
	ReasonNoTab  Reason = "no unlocked tab is left"
	ReasonUnused Reason = "the journal was locked and no tab was open for some time"
	ReasonSystem Reason = "a signal from the terminal or the system"
	ReasonFailed Reason = "the app failed"
)

const (
	pagesLimit = 2 * time.Second // for the pages to save
	usesLimit  = time.Second     // for running work to finish
	strayLimit = time.Second     // for work that was stopped to return
	// removingLimit is for stopped jobs to remove what they have made. It starts when the app begins to quit.
	removingLimit = pagesLimit + usesLimit
)

func (a *App) journalFolder() string { return filepath.Join(a.folder, "journal") }

func (a *App) journalPaths() securestore.Paths { return pathsIn(a.journalFolder()) }

func pathsIn(folder string) securestore.Paths {
	return securestore.Paths{Database: filepath.Join(folder, "journal.db"), Attachments: filepath.Join(folder, "attachments")}
}

// InspectJournal identifies the journal. It fails with securestore.ErrNotFound if there is none, or with the reason why the
// journal cannot be unlocked if that is already known. It does not look at the files of an open journal, and reports no problem.
func (a *App) InspectJournal(ctx context.Context) (securestore.ID, error) {
	a.mu.Lock()
	h := a.handle
	a.mu.Unlock()
	if h == nil || isClosed(h.locked) { // it stays a.handle until stopped work has returned
		var err error
		if h, err = a.claim(ctx); err != nil {
			return securestore.ID{}, err
		}
	}
	if h != nil {
		return h.id, nil
	}
	defer a.release()
	header, err := securestore.Inspect(a.journalPaths())
	return header.JournalID, err
}

// claim waits while the journal is being opened, inspected or locked. If the journal is open then, claim returns its handle.
// Otherwise nobody else can use the journal's files until release is called.
func (a *App) claim(ctx context.Context) (*Handle, error) {
	for {
		a.mu.Lock()
		h, busy := a.handle, a.busy
		if h == nil && busy == nil {
			a.busy = make(chan struct{})
		}
		a.mu.Unlock()
		if busy == nil {
			return h, nil
		}
		select {
		case <-busy:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
}

func (a *App) release() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.settle()
}

func (a *App) settle() {
	close(a.busy)
	a.busy = nil
}

// CreateJournal makes a new journal and unlocks it. The recovery key can be nil.
func (a *App) CreateJournal(ctx context.Context, passphrase journal.ChosenPassphrase, recoveryKey *securestore.RecoveryKey) (_ *Handle, err error) {
	defer func() { logNotUnlocked(err) }()
	return a.open(ctx, func(ctx context.Context) (*journal.Journal, error) {
		return journal.Create(ctx, a.journalPaths(), passphrase, recoveryKey, a.now())
	}, func(context.Context, *Handle) error { return securestore.ErrJournalExists })
}

// Unlock opens the journal. If it is already open, Unlock only checks the passphrase or recovery key. If locking or
// quitting begins meanwhile, it fails with ErrLocked or ErrQuitting.
func (a *App) Unlock(ctx context.Context, secret securestore.Secret) (_ *Handle, err error) {
	defer func() { logNotUnlocked(err) }()
	return a.open(ctx, func(ctx context.Context) (*journal.Journal, error) {
		j, err := journal.Open(ctx, a.journalPaths(), secret, a.now(), a.readCheckState().Damaged...)
		if err == nil && !a.repairedLately(j.ID()) {
			_ = j.RemoveUnusedAttachments(ctx) // the next unlock tries again
		}
		return j, err
	}, func(ctx context.Context, h *Handle) error {
		if err := h.Use(ctx, func(ctx context.Context, j *journal.Journal) error { return j.CheckSecret(ctx, secret) }); err != nil {
			return err
		}
		return h.Active()
	})
}

func logNotUnlocked(err error) {
	if err != nil {
		slog.Info("did not unlock the journal", "error", err)
	}
}

func (a *App) open(ctx context.Context, open func(context.Context) (*journal.Journal, error), whenOpen func(context.Context, *Handle) error) (h *Handle, err error) {
	a.mu.Lock()
	a.lockIfDue(a.moment())
	attempts := a.attempts
	a.mu.Unlock()
	if attempts.Err() != nil {
		return nil, context.Cause(attempts)
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	defer context.AfterFunc(attempts, func() { stop(context.Cause(attempts)) })()

	h, err = a.claim(ctx)
	if err == nil && h != nil {
		err = whenOpen(ctx, h)
	} else if err == nil {
		return a.build(ctx, attempts, open)
	}
	if stopped := context.Cause(attempts); stopped != nil {
		err = stopped
	}
	if err != nil {
		return nil, err
	}
	slog.Info("unlocked the open journal in another tab")
	return h, nil
}

// build opens the journal, and shows it to the rest of the app only when that has succeeded.
func (a *App) build(ctx, attempts context.Context, open func(context.Context) (*journal.Journal, error)) (h *Handle, err error) {
	var j *journal.Journal
	defer func() { // also after a panic
		if h != nil {
			return
		}
		defer a.release()
		if j != nil {
			_ = j.Close()
		}
	}()
	j, err = open(ctx)

	a.mu.Lock()
	defer a.mu.Unlock()
	if stopped := context.Cause(attempts); stopped != nil {
		err = stopped
	} else if err == nil {
		err = context.Cause(ctx)
	}
	if err != nil {
		return nil, err
	}
	a.handle = newHandle(a, j)
	a.settle()
	slog.Info("unlocked the journal")
	go a.handle.backUpIfDue()
	a.handle.startChecks()
	go a.handle.keepIndex()
	return a.handle, nil
}

// Lock locks the journal and returns when it is closed. Every attempt to unlock it that is still running fails. Nothing that
// runs in Handle.Use may call Lock.
func (a *App) Lock(reason Reason) {
	a.mu.Lock()
	a.startLocking(reason)
	h, busy := a.handle, a.busy
	a.mu.Unlock()
	if h != nil {
		<-h.locked
	} else if busy != nil {
		waitFor(busy, usesLimit)
	}
}

// startLocking needs a.mu.
func (a *App) startLocking(reason Reason) {
	if !isClosed(a.quitting) {
		a.stopAttempts(ErrLocked)
		a.attempts, a.stopAttempts = context.WithCancelCause(context.Background())
	}
	if a.handle != nil && a.busy == nil {
		a.busy = make(chan struct{})
		close(a.handle.locking)
		a.handle.awaitPages(a.moment())
		go a.lock(a.handle, reason)
	}
}

func (a *App) lock(h *Handle, reason Reason) {
	start := time.Now()
	defer Recover()
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.handle, a.lastTab = nil, a.moment()
		a.settle()
	}()

	a.mu.Lock()
	noPages := h.awaited.whenNone()
	a.mu.Unlock()
	waitFor(noPages, pagesLimit)

	a.mu.Lock()
	close(h.ended)
	noUses := h.uses.whenNone()
	a.mu.Unlock()
	waitFor(noUses, usesLimit)

	h.stop(ErrLocked)
	// This does not wait for work that ignores its context, such as making a key from a passphrase.
	if err := h.journal.Close(); err != nil {
		slog.Error("could not close the journal properly", "error", err)
	}
	h.checks.close()
	slog.Info("locked the journal", "reason", reason, "took", time.Since(start))
	close(h.locked)
	waitFor(noUses, strayLimit)
}

func waitFor(event <-chan struct{}, limit time.Duration) {
	select {
	case <-event:
	case <-time.After(limit):
	}
}

// Quit makes Run lock the journal and end. It returns immediately, so that whoever asked for it can still be answered.
func (a *App) Quit(reason Reason) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.quit(reason)
}

func (a *App) quit(reason Reason) {
	if isClosed(a.quitting) {
		return
	}
	a.quitReason, a.quitAt = reason, time.Now()
	close(a.quitting)
	a.stopAttempts(ErrQuitting)
	a.startLocking(reason)
}

// Quitting returns a channel that is closed when the app begins to quit.
func (a *App) Quitting() <-chan struct{} { return a.quitting }
