package web

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

const (
	freeTries   = 5
	longestWait = 30 * time.Second
)

// tries makes guessing a passphrase or recovery key slow. All sessions share it.
type tries struct {
	now     func() time.Time
	current func(context.Context) (securestore.ID, error) // identifies the journal that is in use
	turn    chan struct{}                                 // has room for the one try that is running

	// journals changes only during a turn. Opening one journal must not allow more tries for another one.
	journals map[securestore.ID]wrongTries
}

type wrongTries struct {
	count int
	next  time.Time // when the next try is allowed
}

func newTries(now func() time.Time, current func(context.Context) (securestore.ID, error)) *tries {
	return &tries{now: now, current: current, turn: make(chan struct{}, 1), journals: make(map[securestore.ID]wrongTries)}
}

// wrongTry is ErrWrongSecret with the time until the next try is allowed.
type wrongTry struct{ wait time.Duration }

func (*wrongTry) Error() string { return "a wrong try" }
func (*wrongTry) Unwrap() error { return securestore.ErrWrongSecret }

// try calls check, one call at a time, unless it is too early for another try. Only ErrWrongSecret counts as a wrong try.
func (t *tries) try(ctx context.Context, check func() error) error {
	return t.between(ctx, func() error {
		journal, err := t.current(ctx)
		if err != nil {
			slog.Info("did not check a passphrase or recovery key", "error", err)
			return err
		}
		return t.count(journal, check)
	})
}

func (t *tries) tryFor(ctx context.Context, journal securestore.ID, check func() error) error {
	return t.between(ctx, func() error { return t.count(journal, check) })
}

func (t *tries) count(journal securestore.ID, check func() error) error {
	wrong := t.journals[journal]
	if wait := wrong.next.Sub(t.now()); wait > 0 {
		return tooEarly(wait)
	}
	err := check()
	if err == nil {
		delete(t.journals, journal)
	} else if errors.Is(err, securestore.ErrWrongSecret) {
		if wrong.count++; wrong.count >= freeTries {
			wait := min(time.Second<<min(wrong.count-freeTries, 5), longestWait)
			wrong.next = t.now().Add(wait)
			err = &wrongTry{wait}
		}
		t.journals[journal] = wrong
	}
	return err
}

// between calls do while no try is running. Everything that puts another journal in use needs it, because a wrong try would
// otherwise count for the other journal.
func (t *tries) between(ctx context.Context, do func() error) error {
	select {
	case t.turn <- struct{}{}:
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	defer func() { <-t.turn }()
	return do()
}
