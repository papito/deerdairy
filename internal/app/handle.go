package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

var ErrLocked = errors.New("the journal is locked")

// Handle gives access to the journal from one unlocking until the next locking. After that, it refuses everything.
type Handle struct {
	app     *App
	journal *journal.Journal
	id      securestore.ID // of the journal

	// These are closed one after the other.
	locking chan struct{} // the pages have to save what is waiting
	ended   chan struct{} // nothing new can use the journal
	locked  chan struct{} // the journal is closed

	triedBackup chan struct{} // is closed when the backup after unlocking has succeeded or failed, or was not due

	checks     *checks
	stopChecks context.CancelFunc // those that run in the background

	stopped context.Context // ends when everything that uses the journal has to stop
	stop    context.CancelCauseFunc

	// app.mu guards these.
	awaited, uses counter // the pages that locking waits for, and what uses the journal
	jobs          int
	active        moment                   // when the writer last did something
	pages         map[securestore.ID]*page // those that the journal was unlocked in
}

func newHandle(app *App, j *journal.Journal) *Handle {
	now := app.moment()
	h := &Handle{
		app: app, journal: j, id: j.ID(),
		locking: make(chan struct{}), ended: make(chan struct{}), locked: make(chan struct{}), triedBackup: make(chan struct{}),
		checks: newChecks(app, j),
		active: now,
		// This stands for the page that unlocks the journal, until it makes contact.
		pages: map[securestore.ID]*page{{}: {last: now}},
	}
	h.stopped, h.stop = context.WithCancelCause(context.Background())
	return h
}

func (h *Handle) Ended() bool { return isClosed(h.ended) }

// End returns a channel that is closed when the handle ends.
func (h *Handle) End() <-chan struct{} { return h.ended }

// Open tells whether the journal is open and is not being locked.
func (h *Handle) Open() bool {
	h.app.mu.Lock()
	defer h.app.mu.Unlock()
	h.app.lockIfDue(h.app.moment())
	return !isClosed(h.locking)
}

// Use is the only way to the journal, which must not be kept after the function returns. Locking waits up to a second for the
// function, then ends its context and closes the journal. If the function fails because of that, Use returns ErrLocked.
//
// The function must not wait for locking, and should not wait for a page, for example by sending it an answer.
func (h *Handle) Use(ctx context.Context, use func(context.Context, *journal.Journal) error) error {
	if err := h.begin(); err != nil {
		return err
	}
	defer h.end()
	using, stop := context.WithCancelCause(h.stopped)
	defer stop(nil)
	defer context.AfterFunc(ctx, func() { stop(context.Cause(ctx)) })()
	err := use(using, h.journal)
	if err != nil && h.stopped.Err() != nil {
		return fmt.Errorf("%w: %w", ErrLocked, err)
	}
	return err
}

func (h *Handle) begin() error {
	h.app.mu.Lock()
	defer h.app.mu.Unlock()
	// Locking may begin here, but calls are accepted until the pages have saved.
	h.app.lockIfDue(h.app.moment())
	if h.Ended() {
		return ErrLocked
	}
	h.uses.count++
	return nil
}

func (h *Handle) end() {
	h.app.mu.Lock()
	defer h.app.mu.Unlock()
	h.uses.leave()
}

// Job is Use for work that the writer started and that can take long. It counts as activity until it ends.
func (h *Handle) Job(ctx context.Context, do func(context.Context, *journal.Journal) error) error {
	return h.Use(ctx, func(ctx context.Context, j *journal.Journal) error {
		h.countJob(1)
		defer h.countJob(-1)
		return do(ctx, j)
	})
}

// StoppableJob is Job for work that removes what it has made when it is stopped, such as an export. Its context ends as soon
// as locking begins, which leaves the time that locking takes for the removal. Quitting waits until it has returned, for up to
// removingLimit.
func (h *Handle) StoppableJob(ctx context.Context, do func(context.Context, *journal.Journal) error) error {
	ctx, stop := h.untilLocking(ctx)
	defer stop()
	defer h.app.countStoppable()()
	return h.Job(ctx, do)
}

// untilLocking returns a context that ends as soon as locking begins.
func (h *Handle) untilLocking(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, stop := context.WithCancelCause(ctx)
	go func() {
		select {
		case <-h.locking:
			stop(ErrLocked)
		case <-ctx.Done():
		}
	}()
	return ctx, func() { stop(nil) }
}

func (a *App) countStoppable() (done func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stoppable.count++
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.stoppable.leave()
	}
}

// keepIndex returns as soon as locking begins, even if the search index is not finished.
func (h *Handle) keepIndex() {
	defer Recover()
	ctx, stop := h.untilLocking(context.Background())
	defer stop()
	_ = h.Use(ctx, func(ctx context.Context, j *journal.Journal) error { return j.KeepIndex(ctx) })
}

func (h *Handle) countJob(change int) {
	h.app.mu.Lock()
	defer h.app.mu.Unlock()
	h.jobs += change
	h.touch()
}

// Active notes that the writer did something in an unlocked page.
func (h *Handle) Active() error {
	h.app.mu.Lock()
	defer h.app.mu.Unlock()
	if h.Ended() {
		return ErrLocked
	}
	h.touch()
	return nil
}

// touch cannot prevent locking when it is already time for that. app.mu must be locked.
func (h *Handle) touch() {
	now := h.app.moment()
	h.app.lockIfDue(now)
	h.active = now
}

// counter counts what is running. App.mu guards it.
type counter struct {
	count int
	none  chan struct{} // is closed at 0, if someone waits for that
}

func (c *counter) leave() {
	c.count--
	if c.count == 0 && c.none != nil {
		close(c.none)
		c.none = nil
	}
}

func (c *counter) whenNone() <-chan struct{} {
	none := make(chan struct{})
	if c.count == 0 {
		close(none)
	} else {
		c.none = none
	}
	return none
}

func isClosed(channel <-chan struct{}) bool {
	select {
	case <-channel:
		return true
	default:
		return false
	}
}
