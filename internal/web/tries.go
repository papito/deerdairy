package web

import (
	"context"
	"errors"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

const (
	freeTries   = 5
	longestWait = 30 * time.Second
)

// tries makes guessing a passphrase or recovery key slow. All sessions share it.
type tries struct {
	now  func() time.Time
	turn chan struct{} // has room for the one try that is running

	// These change only during a turn.
	wrong int
	next  time.Time // when the next try is allowed
}

func newTries(now func() time.Time) *tries { return &tries{now: now, turn: make(chan struct{}, 1)} }

// wrongTry is ErrWrongSecret with the time until the next try is allowed.
type wrongTry struct{ wait time.Duration }

func (*wrongTry) Error() string { return "a wrong try" }
func (*wrongTry) Unwrap() error { return securestore.ErrWrongSecret }

// try calls check, one call at a time, unless it is too early for another try. Only ErrWrongSecret counts as a wrong try.
func (t *tries) try(ctx context.Context, check func() error) error {
	select {
	case t.turn <- struct{}{}:
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	defer func() { <-t.turn }()

	if wait := t.next.Sub(t.now()); wait > 0 {
		return tooEarly(wait)
	}
	err := check()
	if err == nil {
		t.wrong, t.next = 0, time.Time{}
	} else if errors.Is(err, securestore.ErrWrongSecret) {
		if t.wrong++; t.wrong >= freeTries {
			wait := min(time.Second<<min(t.wrong-freeTries, 5), longestWait)
			t.next = t.now().Add(wait)
			return &wrongTry{wait}
		}
	}
	return err
}
