package web

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

func oneJournal(context.Context) (securestore.ID, error) { return securestore.ID{1}, nil }

func TestWrongTriesHaveToWaitLonger(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	tries := newTries(func() time.Time { return now }, oneJournal)
	check := func(result error) (checked bool, seconds int) {
		t.Helper()
		err := tries.try(t.Context(), func() error { checked = true; return result })
		var answer *problem
		if errors.As(err, &answer) && answer.Code == "too_early" {
			seconds = answer.Seconds
		} else if !errors.Is(err, result) {
			t.Errorf("got %v, want %v", err, result)
		}
		return checked, seconds
	}
	expect := func(result error, wantChecked bool, wantSeconds int) {
		t.Helper()
		if checked, seconds := check(result); checked != wantChecked || seconds != wantSeconds {
			t.Errorf("checked: %v, seconds: %d, want %v, %d", checked, seconds, wantChecked, wantSeconds)
		}
	}
	guess := func() {
		t.Helper()
		for range 4 {
			expect(securestore.ErrWrongSecret, true, 0)
		}
		for _, seconds := range []int{1, 2, 4, 8, 16, 30, 30, 30} {
			expect(securestore.ErrWrongSecret, true, 0)
			expect(nil, false, seconds) // even the right secret is not checked
			now = now.Add(time.Duration(seconds)*time.Second - time.Millisecond)
			expect(nil, false, 1)
			now = now.Add(time.Millisecond)
		}
	}
	guess()
	expect(errors.New("something else"), true, 0)
	expect(securestore.ErrWrongSecret, true, 0)
	expect(nil, false, 30)
	now = now.Add(30 * time.Second)
	expect(nil, true, 0)
	guess() // all over again
}

func TestTriesAtTheSameMomentGainNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tries := newTries(time.Now, oneJournal)
		var checked, running atomic.Int32
		guess := func(count int) (refused int) {
			results := make(chan error, count)
			for range count {
				go func() {
					results <- tries.try(t.Context(), func() error {
						checked.Add(1)
						if running.Add(1) > 1 {
							t.Error("two secrets are checked at once")
						}
						time.Sleep(300 * time.Millisecond)
						running.Add(-1)
						return securestore.ErrWrongSecret
					})
				}()
			}
			for range count {
				if !errors.Is(<-results, securestore.ErrWrongSecret) {
					refused++
				}
			}
			return refused
		}
		if refused := guess(100); refused != 95 || checked.Load() != 5 {
			t.Errorf("checked %d, refused %d", checked.Load(), refused)
		}
		for range 8 {
			time.Sleep(longestWait)
			checked.Store(0)
			if refused := guess(100); refused != 99 || checked.Load() != 1 {
				t.Errorf("after waiting: checked %d, refused %d", checked.Load(), refused)
			}
		}
	})
}

func TestTryCanBeGivenUpWhileItWaitsForItsTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tries := newTries(time.Now, oneJournal)
		go func() { _ = tries.try(t.Context(), func() error { time.Sleep(time.Hour); return nil }) }()
		synctest.Wait()
		ctx, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		if err := tries.try(ctx, func() error { t.Error("checked"); return nil }); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v", err)
		}
		time.Sleep(time.Hour)
	})
}
