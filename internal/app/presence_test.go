package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// tab is a loaded page. It answers events at once.
type tab struct {
	a      *testApp
	h      *app.Handle
	id     securestore.ID
	hide   func() // ends the stream
	hidden <-chan struct{}
}

func (a *testApp) openTab(h *app.Handle) *tab {
	ctx, stop := context.WithCancel(a.t.Context())
	hidden := make(chan struct{})
	opened := &tab{a, h, securestore.NewID(), func() { stop(); <-hidden }, hidden}
	go func() {
		defer close(hidden)
		defer stop()
		_ = a.Follow(ctx, opened.id, h, func() {}, exceptSearchable(func(app.Event) {
			_ = a.Goodbye(opened.id, h)
			stop()
		}))
	}()
	synctest.Wait()
	return opened
}

func exceptSearchable(tell func(app.Event)) func(app.Event) {
	return func(event app.Event) {
		if event != app.EventSearchable {
			tell(event)
		}
	}
}

func (p *tab) goodbye() {
	p.a.t.Helper()
	if err := p.a.Goodbye(p.id, p.h); err != nil {
		p.a.t.Error(err)
	}
}

// contact is refused only once the journal is being locked.
func (p *tab) contact() error { return p.a.Contact(p.id, p.h) }

func (a *testApp) act(h *app.Handle) {
	a.t.Helper()
	if err := h.Active(); err != nil {
		a.t.Error(err)
	}
}

func (a *testApp) every(interval, length time.Duration, do func()) {
	for end := time.Now().Add(length); time.Now().Before(end) && a.t.Context().Err() == nil; {
		do()
		select {
		case <-time.After(interval):
		case <-a.t.Context().Done():
		}
	}
}

func TestJournalLocksWhenNobodyIsThere(t *testing.T) {
	const (
		idle  = "did nothing"
		noTab = "no unlocked tab"
	)
	for name, test := range map[string]struct {
		use  func(a *testApp, h *app.Handle)
		want time.Duration // from the start of use
		why  string
	}{
		"a visible page": {func(a *testApp, h *app.Handle) { a.openTab(h) }, 10 * time.Minute, idle},
		"a hidden page": {func(a *testApp, h *app.Handle) {
			p := a.openTab(h)
			p.hide()
			go a.every(time.Minute, time.Hour, func() { _ = p.contact() })
		}, 10 * time.Minute, idle},
		"a page that is only looked at for a time": {func(a *testApp, h *app.Handle) { p := a.openTab(h); time.Sleep(4 * time.Minute); p.hide() }, 7 * time.Minute, noTab},
		"activity": {func(a *testApp, h *app.Handle) {
			a.openTab(h)
			a.every(30*time.Second, time.Hour, func() { a.act(h) })
		}, 70*time.Minute - 30*time.Second, idle},
		"unlocking in a second tab": {func(a *testApp, h *app.Handle) {
			a.openTab(h)
			time.Sleep(9 * time.Minute)
			a.openTab(a.unlock())
		}, 19 * time.Minute, idle},
		"a wrong passphrase in a second tab": {func(a *testApp, h *app.Handle) {
			a.openTab(h)
			time.Sleep(9 * time.Minute)
			if _, err := a.Unlock(a.t.Context(), securestore.NewRecoveryKey()); !errors.Is(err, securestore.ErrWrongSecret) {
				a.t.Error(err)
			}
		}, 10 * time.Minute, idle},
		"a shorter time": {func(a *testApp, h *app.Handle) { a.openTab(h); a.setLockTime(h, 5) }, 5 * time.Minute, idle},
		"a longer time":  {func(a *testApp, h *app.Handle) { a.openTab(h); a.setLockTime(h, 60) }, 60 * time.Minute, idle},
		"a shorter time chosen later": {func(a *testApp, h *app.Handle) {
			a.openTab(h)
			time.Sleep(7 * time.Minute)
			a.setLockTime(h, 5)
		}, 7 * time.Minute, idle},

		"a tab that was never opened":           {func(*testApp, *app.Handle) {}, 3 * time.Minute, noTab},
		"only a locked page":                    {func(a *testApp, _ *app.Handle) { a.openTab(nil) }, 3 * time.Minute, noTab},
		"a closed tab":                          {func(a *testApp, h *app.Handle) { a.openTab(h).goodbye() }, time.Minute, noTab},
		"a closed tab, with a locked page left": {func(a *testApp, h *app.Handle) { a.openTab(nil); p := a.openTab(h); p.hide(); p.goodbye() }, time.Minute, noTab},
		"a tab that disappears":                 {func(a *testApp, h *app.Handle) { a.openTab(h).hide() }, 3 * time.Minute, noTab},
		"a hidden tab that disappears": {func(a *testApp, h *app.Handle) {
			p := a.openTab(h)
			p.hide()
			a.every(time.Minute, 5*time.Minute, func() { _ = p.contact() })
		}, 7 * time.Minute, noTab},
		"a goodbye from a hidden tab": {func(a *testApp, h *app.Handle) { p := a.openTab(h); p.hide(); time.Sleep(time.Minute); p.goodbye() }, 2 * time.Minute, noTab},
		"contact that arrives after the goodbye": {func(a *testApp, h *app.Handle) {
			p := a.openTab(h)
			p.goodbye()
			time.Sleep(10 * time.Second)
			p.hide()
			_ = p.contact()
		}, time.Minute, noTab},
		"a reload": {func(a *testApp, h *app.Handle) {
			p := a.openTab(h)
			p.hide()
			p.goodbye()
			time.Sleep(5 * time.Second)
			a.openTab(h)
		}, 10 * time.Minute, idle},
		"one of two tabs closed": {func(a *testApp, h *app.Handle) { a.openTab(h); a.openTab(h).goodbye() }, 10 * time.Minute, idle},
		"two tabs closed one after the other": {func(a *testApp, h *app.Handle) {
			p, duplicate := a.openTab(h), a.openTab(h)
			p.goodbye()
			time.Sleep(50 * time.Second)
			duplicate.goodbye()
		}, 110 * time.Second, noTab},
		"one tab closed, and one that disappears": {func(a *testApp, h *app.Handle) {
			p, other := a.openTab(h), a.openTab(h)
			other.hide()
			time.Sleep(time.Minute)
			p.goodbye()
		}, 3 * time.Minute, noTab},

		"a clock that is set back": {func(a *testApp, h *app.Handle) {
			a.openTab(h)
			time.Sleep(time.Minute)
			a.change(-24 * time.Hour)
		}, 10 * time.Minute, idle},
		"a clock that is set back, with a closed tab": {func(a *testApp, h *app.Handle) { a.openTab(h).goodbye(); a.change(-24 * time.Hour) }, time.Minute, noTab},
		"a clock that is set forward a little":        {func(a *testApp, h *app.Handle) { a.openTab(h); a.change(4 * time.Minute) }, 6 * time.Minute, idle},
		"a clock that is set forward a lot":           {func(a *testApp, h *app.Handle) { a.openTab(h); a.change(time.Hour) }, 0, idle},
		"a night asleep": {func(a *testApp, h *app.Handle) {
			a.openTab(h)
			time.Sleep(2 * time.Minute)
			a.change(8 * time.Hour)
		}, 2 * time.Minute, idle},
		"a short sleep with a hidden tab": {func(a *testApp, h *app.Handle) { a.openTab(h).hide(); a.change(4 * time.Minute) }, 0, noTab},

		"a job": {func(a *testApp, h *app.Handle) {
			a.openTab(h)
			if err := h.Job(a.t.Context(), func(context.Context, *journal.Journal) error { time.Sleep(3 * time.Hour); return nil }); err != nil {
				a.t.Error(err)
			}
		}, 3*time.Hour + 10*time.Minute, idle},
		"a backup": {func(a *testApp, h *app.Handle) {
			a.openTab(h)
			atBackupStep(a.t, 1, func() { time.Sleep(3 * time.Hour) })
			if err := h.BackUp(a.t.Context()); err != nil {
				a.t.Error(err)
			}
		}, 3*time.Hour + 10*time.Minute, idle},
		"a job without a tab": {func(a *testApp, h *app.Handle) { a.openTab(h).goodbye(); go a.endlessJob(h) }, time.Minute, noTab},
		"a night asleep during a job": {func(a *testApp, h *app.Handle) {
			a.openTab(h)
			go a.endlessJob(h)
			time.Sleep(time.Hour)
			a.change(8 * time.Hour)
		}, time.Hour, idle},
		"a job that ends right after a night asleep": {func(a *testApp, h *app.Handle) {
			a.openTab(h)
			time.Sleep(time.Second / 2) // between two ticks
			if err := h.Job(a.t.Context(), func(context.Context, *journal.Journal) error { a.change(8 * time.Hour); return nil }); err != nil {
				a.t.Error(err)
			}
		}, 0, idle},
	} {
		t.Run(name, func(t *testing.T) {
			log := captureLog(t)
			inBubble(t, func(t *testing.T, a *testApp) {
				h, start := a.unlock(), time.Now()
				test.use(a, h)
				for !h.Ended() {
					time.Sleep(100 * time.Millisecond)
				}
				// The tick can come a second late, and running work can take another second.
				if took := time.Since(start); took < test.want || took > test.want+2200*time.Millisecond {
					t.Errorf("locked after %v, want %v", took, test.want)
				}
				a.Lock(app.ReasonLock) // waits for the message
				if text := log(); strings.Count(text, `msg="locked the journal"`) != 1 || !strings.Contains(text, test.why) {
					t.Errorf("want one message with %q:\n%s", test.why, text)
				}
				a.checkNothingOpen()
			})
		})
	}
}

func (a *testApp) setLockTime(h *app.Handle, minutes int) {
	a.t.Helper()
	if err := h.Use(a.t.Context(), setLockTime(minutes)); err != nil {
		a.t.Error(err)
	}
}

// endlessJob must be stopped by locking.
func (a *testApp) endlessJob(h *app.Handle) {
	if err := h.Job(a.t.Context(), func(ctx context.Context, _ *journal.Journal) error { <-ctx.Done(); return ctx.Err() }); !errors.Is(err, app.ErrLocked) {
		a.t.Errorf("the job returned %v", err)
	}
}

// Without ticks, only a request can make the app notice that it is time to lock.
func TestFirstRequestAfterASleepLocksTheJournal(t *testing.T) {
	for name, request := range map[string]func(a *testApp, h *app.Handle, p *tab){
		"a use":    func(a *testApp, h *app.Handle, _ *tab) { _ = h.Use(a.t.Context(), nothing) },
		"activity": func(_ *testApp, h *app.Handle, _ *tab) { _ = h.Active() },
		"contact":  func(_ *testApp, _ *app.Handle, p *tab) { _ = p.contact() },
		"contact of a locked page": func(a *testApp, _ *app.Handle, _ *tab) {
			if err := a.Contact(securestore.NewID(), nil); err != nil {
				a.t.Error(err)
			}
		},
		"a goodbye":    func(a *testApp, h *app.Handle, p *tab) { _ = a.Goodbye(p.id, h) },
		"a new stream": func(a *testApp, h *app.Handle, _ *tab) { a.openTab(h) },
		"the state of a tab": func(a *testApp, h *app.Handle, _ *tab) {
			if h.Open() {
				a.t.Error("still open")
			}
		},
		"the end of a stream and activity": func(_ *testApp, h *app.Handle, p *tab) {
			p.hide()
			_ = h.Active()
			time.Sleep(2 * time.Second) // while locking waits for the page
		},
		"unlocking": func(a *testApp, h *app.Handle, _ *tab) {
			if a.unlock() == h {
				a.t.Error("the old handle still works")
			}
		},
		"a job": func(a *testApp, h *app.Handle, _ *tab) { _ = h.Job(a.t.Context(), nothing) },
	} {
		t.Run(name, func(t *testing.T) {
			must(sampleJournal())
			synctest.Test(t, func(t *testing.T) {
				a := appWithJournal(t)
				h := a.unlock()
				p := a.openTab(h)
				a.act(h)
				a.change(8 * time.Hour)
				request(a, h, p)
				synctest.Wait()
				if !h.Ended() {
					t.Error("the journal is open")
				}
				a.Lock(app.ReasonLock)
			})
		})
	}
}

func TestAppQuitsWhenItIsNotUsed(t *testing.T) {
	const never = 5 * time.Hour
	for name, test := range map[string]struct {
		use  func(a *testApp)
		want time.Duration
	}{
		"without a tab":       {func(*testApp) {}, 30 * time.Minute},
		"with a visible page": {func(a *testApp) { a.openTab(nil) }, never},
		"after a closed tab":  {func(a *testApp) { p := a.openTab(nil); time.Sleep(time.Hour); p.hide(); p.goodbye() }, 90 * time.Minute},
		"with a hidden page": {func(a *testApp) {
			p := a.openTab(nil)
			p.hide()
			go a.every(time.Minute, never, func() { _ = p.contact() })
		}, never},
		"after a second start":  {func(a *testApp) { time.Sleep(29 * time.Minute); _ = a.ExpectTab() }, 59 * time.Minute},
		"after an open journal": {func(a *testApp) { p := a.openTab(a.unlock()); time.Sleep(5 * time.Minute); p.hide(); p.goodbye() }, 36 * time.Minute},
		"with a journal that stays open": {func(a *testApp) {
			h := a.unlock()
			a.openTab(h)
			go a.every(30*time.Second, never, func() { _ = h.Active() })
		}, never},
		"after a night asleep": {func(a *testApp) {
			p := a.openTab(nil)
			p.hide()
			time.Sleep(time.Minute)
			a.change(8 * time.Hour)
		}, 31 * time.Minute},
		"after a clock is set back": {func(a *testApp) { a.change(-24 * time.Hour) }, 30 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T, a *testApp) {
				start := time.Now()
				test.use(a)
				select {
				case <-a.Quitting():
				case <-time.After(never - time.Since(start) - time.Minute):
					if test.want != never {
						t.Error("still running")
					}
					return
				}
				if took := time.Since(start); took < test.want || took > test.want+3*time.Second {
					t.Errorf("quit after %v, want %v", took, test.want)
				}
			})
		})
	}
}

func TestPageIsToldWhenTheJournalIsSearchable(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		h := a.unlock()
		for _, page := range []string{"a page that waits for the index", "a page that comes later"} {
			told := make(chan app.Event, 2)
			ctx, stop := context.WithTimeout(t.Context(), time.Second)
			if err := a.Follow(ctx, securestore.NewID(), h, func() {}, func(event app.Event) { told <- event }); err != nil {
				t.Error(err)
			}
			stop()
			if len(told) != 1 || <-told != app.EventSearchable {
				t.Errorf("%s was not told exactly once that the journal is searchable", page)
			}
		}
	})
}

func TestLockedPageIsToldNothingAboutTheJournal(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		told := make(chan []app.Event, 1)
		go func() { told <- a.showPage(nil, time.Hour) }()
		h := a.unlock()
		a.act(h)
		if _, err := a.InspectJournal(t.Context()); err != nil {
			t.Errorf("while the journal is open: %v", err)
		}
		a.Lock(app.ReasonLock)
		if _, err := a.InspectJournal(t.Context()); err != nil {
			t.Errorf("while it is locked: %v", err)
		}
		synctest.Wait()
		if len(told) != 0 {
			t.Errorf("told %q", <-told)
			return
		}
		a.Quit(app.ReasonQuit)
		if got := <-told; len(got) != 1 || got[0] != app.EventQuit {
			t.Errorf("told %q", got)
		}
	})
}
