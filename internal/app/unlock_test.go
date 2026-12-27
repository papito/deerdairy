package app_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// Making a key from a passphrase is slow, so most tests use copies of one journal and open it with this recovery key.
var (
	recoveryKey   = securestore.NewRecoveryKey()
	chosen        = must(journal.ChoosePassphrase("a quiet passphrase"))
	passphrase    = must(securestore.NewPassphrase("a quiet passphrase"))
	sampleJournal = sync.OnceValues(func() ([]byte, error) {
		folder, err := os.MkdirTemp("", "")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(folder) }()
		paths := securestore.Paths{Database: filepath.Join(folder, "journal.db"), Attachments: filepath.Join(folder, "attachments")}
		created := time.Date(2026, 12, 24, 12, 0, 0, 0, time.Local)
		j, err := journal.Create(context.Background(), paths, chosen, &recoveryKey, created)
		if err != nil {
			return nil, err
		}
		// Unlocking does not make a backup until the writer has changed something.
		if err := errors.Join(j.NoteBackup(context.Background(), created), j.Close()); err != nil {
			return nil, err
		}
		return os.ReadFile(paths.Database)
	})
)

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

// clock can be changed, but otherwise runs like the usual one.
type clock struct{ offset atomic.Int64 }

func (c *clock) now() time.Time { return time.Now().Add(time.Duration(c.offset.Load())) }

func (c *clock) change(by time.Duration) { c.offset.Add(int64(by)) }

type testApp struct {
	*app.App
	*clock
	t      *testing.T
	folder string // of the journal
}

func appWithJournal(t *testing.T) *testApp {
	t.Helper()
	database := must(sampleJournal())
	data := t.TempDir()
	folder := filepath.Join(data, "journal")
	if err := os.MkdirAll(filepath.Join(folder, "attachments"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(folder, "journal.db"), string(database))
	c := new(clock)
	return &testApp{must(app.Start(data, c.now)), c, t, folder}
}

// inBubble runs a test with a clock that jumps ahead when nothing is left to do. The app's ticks run, but it has no server.
func inBubble(t *testing.T, test func(t *testing.T, a *testApp)) {
	t.Helper()
	must(sampleJournal()) // outside of the bubble, because several tests share it
	synctest.Test(t, func(t *testing.T) {
		a := appWithJournal(t)
		a.at("2026-12-24") // the day of the last backup, because the clock of a bubble starts in 2000
		go a.WatchTheTime()
		defer func() {
			a.Quit(app.ReasonSystem)
			a.Lock(app.ReasonSystem)
		}()
		test(t, a)
	})
}

func (a *testApp) unlock() *app.Handle {
	a.t.Helper()
	h, err := a.Unlock(a.t.Context(), recoveryKey)
	if err != nil {
		a.t.Fatal(err)
	}
	return h
}

func (a *testApp) checkNothingOpen() {
	a.t.Helper()
	disktest.CheckNothingOpen(a.t, a.folder)
}

func nothing(context.Context, *journal.Journal) error { return nil }

// checkUnlocks makes sure that what a test did has not kept the journal from being unlocked and used.
func (a *testApp) checkUnlocks() {
	a.t.Helper()
	h := a.unlock()
	if err := h.Use(a.t.Context(), nothing); err != nil {
		a.t.Error(err)
	}
	a.Lock(app.ReasonLock)
	if err := h.Use(a.t.Context(), nothing); !errors.Is(err, app.ErrLocked) {
		a.t.Errorf("using the locked journal: %v", err)
	}
	a.checkNothingOpen()
}

// captureLog returns a function that returns what was logged so far.
func captureLog(t *testing.T) func() string {
	t.Helper()
	log, folder := app.StartLog(slog.LevelDebug), t.TempDir()
	open(t, log, folder)
	return func() string { return readLog(t, folder) }
}

func setLockTime(minutes int) func(ctx context.Context, j *journal.Journal) error {
	return func(ctx context.Context, j *journal.Journal) error {
		return j.ChangeSettings(ctx, func(settings *journal.Settings) { settings.LockAfterMinutes = minutes })
	}
}

func (a *testApp) lockTime() (minutes int) {
	a.t.Helper()
	if err := a.unlock().Use(a.t.Context(), func(_ context.Context, j *journal.Journal) error {
		minutes = j.Settings().LockAfterMinutes
		return nil
	}); err != nil {
		a.t.Error(err)
	}
	a.Lock(app.ReasonLock)
	return minutes
}

func TestCreatedJournalIsOpen(t *testing.T) {
	log := captureLog(t)
	data := t.TempDir()
	a := &testApp{must(app.Start(data, time.Now)), nil, t, filepath.Join(data, "journal")}
	h, err := a.CreateJournal(t.Context(), chosen, &recoveryKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Use(t.Context(), setLockTime(30)); err != nil {
		t.Error(err)
	}
	for range 2 {
		if _, err := a.CreateJournal(t.Context(), chosen, nil); !errors.Is(err, securestore.ErrJournalExists) {
			t.Errorf("creating another journal: %v", err)
		}
		a.Lock(app.ReasonLock)
		a.checkNothingOpen()
	}
	if got := a.lockTime(); got != 30 {
		t.Errorf("locks after %d minutes", got)
	}
	if text := log(); strings.Contains(text, "quiet") || strings.Contains(text, recoveryKey.Reveal()) || strings.Contains(text, data) {
		t.Errorf("logged\n%s", text)
	}
}

func TestFailedUnlockingLeavesNothingOpen(t *testing.T) {
	log := captureLog(t)
	stopped, stop := context.WithCancel(t.Context())
	stop()
	unlock := func(ctx context.Context, secret securestore.Secret) func(a *testApp) error {
		return func(a *testApp) error {
			h, err := a.Unlock(ctx, secret)
			if h != nil {
				a.t.Error("got a handle")
			}
			return err
		}
	}
	for name, test := range map[string]struct {
		prepare func(t *testing.T, a *testApp) (undo func())
		try     func(a *testApp) error
		want    error
	}{
		"a wrong recovery key": {try: unlock(t.Context(), securestore.NewRecoveryKey()), want: securestore.ErrWrongSecret},
		"a wrong passphrase":   {try: unlock(t.Context(), must(securestore.NewPassphrase("a loud passphrase"))), want: securestore.ErrWrongSecret},
		"stopped before":       {try: unlock(stopped, recoveryKey), want: context.Canceled},
		"a panic before":       {try: unlock(t.Context(), nil), want: errPanic},
		// The empty recovery key panics when it is used, and by then the database is open.
		"a panic in the middle": {try: unlock(t.Context(), securestore.RecoveryKey{}), want: errPanic},
		"no journal": {
			prepare: func(t *testing.T, a *testApp) func() { return moveAway(t, filepath.Join(a.folder, "journal.db")) },
			try:     unlock(t.Context(), recoveryKey), want: securestore.ErrNotFound,
		},
		"a database that cannot be read": {
			prepare: func(t *testing.T, a *testApp) func() {
				path := filepath.Join(a.folder, "journal.db")
				undo := moveAway(t, path)
				write(t, path, "x")
				return undo
			},
			try: unlock(t.Context(), recoveryKey), want: securestore.ErrUnreadable,
		},
		"a database without permission": {
			prepare: func(t *testing.T, a *testApp) func() {
				path := filepath.Join(a.folder, "journal.db")
				disktest.SetRights(t, path, disktest.NoRights)
				return func() { disktest.SetRights(t, path, disktest.AllRights) }
			},
			try: unlock(t.Context(), recoveryKey), want: securestore.ErrNoPermission,
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := appWithJournal(t)
			undo := func() {}
			if test.prepare != nil {
				undo = test.prepare(t, a)
			}
			for range 2 {
				if err := catch(func() error { return test.try(a) }); !errors.Is(err, test.want) {
					t.Errorf("got %v, want %v", err, test.want)
				}
			}
			undo()
			a.checkNothingOpen()
			a.checkUnlocks()
		})
	}
	if strings.Contains(log(), "loud") || !strings.Contains(log(), "did not unlock") {
		t.Errorf("logged\n%s", log())
	}
}

var errPanic = errors.New("panic")

func catch(do func() error) (err error) {
	defer func() {
		if recover() != nil {
			err = errPanic
		}
	}()
	return do()
}

func moveAway(t *testing.T, path string) (undo func()) {
	t.Helper()
	other := filepath.Join(t.TempDir(), "moved")
	if err := disk.MoveFolder(path, other); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if err := disk.MoveFolder(other, path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnlockingCanBeStoppedAtAnyMoment(t *testing.T) {
	a := appWithJournal(t)
	for range repeat(200) {
		ctx, stop := context.WithTimeout(t.Context(), rand.N(6*time.Millisecond))
		h, err := a.Unlock(ctx, recoveryKey)
		stop()
		if (err == nil) != (h != nil) || err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v, %v", h, err)
		}
		if h == nil {
			if _, err := a.InspectJournal(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		a.Lock(app.ReasonLock)
	}
	a.checkNothingOpen()
	a.checkUnlocks()
}

func repeat(times int) int {
	if testing.Short() {
		return times / 10
	}
	return times
}

func TestLockOrQuitDuringUnlockingWins(t *testing.T) {
	for name, test := range map[string]struct {
		do   func(a *testApp)
		want error
	}{
		"lock": {func(a *testApp) { a.Lock(app.ReasonLock) }, app.ErrLocked},
		"quit": {func(a *testApp) { a.Quit(app.ReasonQuit); a.Lock(app.ReasonQuit) }, app.ErrQuitting},
	} {
		t.Run(name, func(t *testing.T) {
			stopped := 0
			for number := range repeat(150) {
				a := appWithJournal(t)
				var secret securestore.Secret = recoveryKey
				if number == 0 {
					secret = passphrase // takes so long that it cannot finish first
				}
				type result struct {
					h   *app.Handle
					err error
				}
				results := make(chan result, 1)
				go func() {
					h, err := a.Unlock(t.Context(), secret)
					results <- result{h, err}
				}()
				for !a.Opening() && len(results) == 0 {
					runtime.Gosched()
				}
				time.Sleep(rand.N(3 * time.Millisecond))
				test.do(a)
				r := <-results
				if r.err != nil {
					stopped++
				}
				if r.err != nil && !errors.Is(r.err, test.want) || r.err == nil && !r.h.Ended() {
					t.Fatalf("got %v, %v", r.h, r.err)
				}
				a.checkUnlocksUnlessQuitting()
			}
			if stopped == 0 {
				t.Error("no attempt was stopped")
			}
		})
	}
}

// Keys are made from passphrases one at a time, and making one cannot be stopped. A long queue stands in for a slow computer.
func TestLockingDoesNotWaitForASlowKey(t *testing.T) {
	if testing.Short() {
		t.Skip("makes many keys from passphrases")
	}
	a := appWithJournal(t)
	var others sync.WaitGroup
	defer others.Wait()
	var isMeasured atomic.Bool
	defer isMeasured.Store(true)
	for range 20 {
		other := appWithJournal(t)
		other.unlock()
		others.Go(func() { other.queueForKeys(&isMeasured) })
	}
	awaitKeys("queueForKeys", 18)
	unlocked := make(chan error, 1)
	go a.unlockInQueue(unlocked)
	awaitKeys("unlockInQueue", 1)
	start := time.Now()
	a.Lock(app.ReasonLock)
	if took := time.Since(start); took < 900*time.Millisecond || took > 1500*time.Millisecond {
		t.Errorf("took %v", took)
	}
	isMeasured.Store(true)
	stopped, stop := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer stop()
	if _, err := a.InspectJournal(stopped); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("inspected during unlocking: %v", err)
	}
	if err := <-unlocked; !errors.Is(err, app.ErrLocked) {
		t.Errorf("unlocking during locking: %v", err)
	}
	a.checkUnlocks()
}

func (a *testApp) unlockInQueue(unlocked chan<- error) {
	_, err := a.Unlock(a.t.Context(), passphrase)
	unlocked <- err
}

func (a *testApp) queueForKeys(isEnough *atomic.Bool) {
	for !isEnough.Load() {
		_, _ = a.Unlock(a.t.Context(), passphrase)
	}
	a.Lock(app.ReasonLock) // Windows does not delete open files
}

// awaitKeys waits until so many calls of a function are making a key or waiting for their turn, which only the stacks show.
func awaitKeys(function string, calls int) {
	for stacks := make([]byte, 1<<20); ; time.Sleep(time.Millisecond) {
		found := 0
		for stack := range strings.SplitSeq(string(stacks[:runtime.Stack(stacks, true)]), "\n\n") {
			if strings.Contains(stack, "."+function+"(") && strings.Contains(stack, "securestore.Passphrase.key(") {
				found++
			}
		}
		if found >= calls {
			return
		}
	}
}

func (a *testApp) checkUnlocksUnlessQuitting() {
	a.t.Helper()
	select {
	case <-a.Quitting():
		_, unlockErr := a.Unlock(a.t.Context(), recoveryKey)
		_, createErr := a.CreateJournal(a.t.Context(), chosen, nil)
		if !errors.Is(unlockErr, app.ErrQuitting) || !errors.Is(createErr, app.ErrQuitting) || !errors.Is(a.ExpectTab(), app.ErrQuitting) {
			a.t.Errorf("unlocking: %v, creating: %v", unlockErr, createErr)
		}
	default:
		a.unlock()
		a.Lock(app.ReasonLock)
	}
}

func TestUnlockingInSeveralTabsAtOnceOpensTheJournalOnce(t *testing.T) {
	log := captureLog(t)
	a := appWithJournal(t)
	handles := make(chan *app.Handle, 12)
	for number := range cap(handles) {
		go func() {
			var secret securestore.Secret = recoveryKey
			if number%3 == 0 {
				secret = securestore.NewRecoveryKey()
			}
			h, err := a.Unlock(t.Context(), secret)
			if wrong := number%3 == 0; wrong != errors.Is(err, securestore.ErrWrongSecret) || wrong != (h == nil) {
				t.Errorf("wrong: %v, got %v, %v", wrong, h, err)
			}
			handles <- h
		}()
	}
	var first *app.Handle
	for range cap(handles) {
		if h := <-handles; first == nil {
			first = h
		} else if h != nil && h != first {
			t.Error("got different handles")
		}
	}
	if err := first.Use(t.Context(), nothing); err != nil {
		t.Error(err)
	}
	if h, err := a.Unlock(t.Context(), passphrase); h != first || err != nil {
		t.Errorf("with the passphrase: %v, %v", h, err)
	}
	if count := strings.Count(log(), `msg="opened the journal"`); count != 1 {
		t.Errorf("opened the journal %d times", count)
	}
	a.Lock(app.ReasonLock)
	a.checkNothingOpen()
}

func TestOpenJournalIsNotInspected(t *testing.T) {
	for name, late := range map[string]bool{"nothing is running": false, "stopped work returns late": true} {
		t.Run(name, func(t *testing.T) {
			a := appWithJournal(t)
			h := a.unlock()
			write(t, filepath.Join(a.folder, "journal.db"), "x")
			if _, err := a.InspectJournal(t.Context()); err != nil {
				t.Errorf("while it is open: %v", err)
			}
			locked, returned := make(chan struct{}), make(chan struct{})
			if late {
				started := make(chan struct{})
				go func() {
					defer close(returned)
					_ = h.Use(t.Context(), func(context.Context, *journal.Journal) error {
						close(started)
						<-locked
						time.Sleep(100 * time.Millisecond)
						return nil
					})
				}()
				<-started
			} else {
				close(returned)
			}
			a.Lock(app.ReasonLock)
			close(locked)
			if _, err := a.InspectJournal(t.Context()); !errors.Is(err, securestore.ErrUnreadable) {
				t.Errorf("while it is locked: %v", err)
			}
			<-returned
		})
	}
}

func TestHandleStaysEndedAfterUnlockingAgain(t *testing.T) {
	a := appWithJournal(t)
	before := a.unlock()
	a.Lock(app.ReasonLock)
	after := a.unlock()
	if !before.Ended() || before.Open() || after.Ended() || !after.Open() {
		t.Error("the wrong handle has ended")
	}
	used := func(context.Context, *journal.Journal) error { t.Error("used the journal"); return nil }
	for name, err := range map[string]error{
		"use": before.Use(t.Context(), used), "job": before.Job(t.Context(), used), "activity": before.Active(),
		"contact": a.Contact(securestore.NewID(), before), "goodbye": a.Goodbye(securestore.NewID(), before),
	} {
		if !errors.Is(err, app.ErrLocked) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := a.Follow(t.Context(), securestore.NewID(), before, func() { t.Error("accepted") }, nil); !errors.Is(err, app.ErrLocked) {
		t.Errorf("a new stream: %v", err)
	}
	if err := after.Use(t.Context(), nothing); err != nil {
		t.Error(err)
	}
	a.Lock(app.ReasonLock)
}

func TestLockingSeveralTimesAtOnce(t *testing.T) {
	log := captureLog(t)
	a := appWithJournal(t)
	a.Lock(app.ReasonLock) // when it is already locked
	rounds := repeat(50)
	for range rounds {
		h := a.unlock()
		var locks sync.WaitGroup
		for range 5 {
			locks.Go(func() {
				a.Lock(app.ReasonLock)
				if !h.Ended() {
					t.Error("returned before the journal was locked")
				}
			})
		}
		locks.Wait()
	}
	if count := strings.Count(log(), `msg="locked the journal"`); count != rounds {
		t.Errorf("locked %d times, want %d", count, rounds)
	}
}

// grace is how long locking waits for running work before it stops it.
const grace = time.Second

func TestSaveDuringLockingIsFinishedOrRefused(t *testing.T) {
	var saved, refused atomic.Int32
	var running sync.WaitGroup
	apps, rounds := 16, repeat(10)
	for first := range apps {
		a := appWithJournal(t)
		running.Go(func() {
			kept := a.lockTime()
			h, start := a.unlock(), time.Now()
			if err := h.Use(t.Context(), setLockTime(kept)); err != nil {
				t.Error(err)
			}
			oneSave := time.Since(start)
			a.Lock(app.ReasonLock)
			for number := range rounds {
				h, next, result, started := a.unlock(), 15-kept, make(chan error, 1), make(chan struct{}) // 5 or 10 minutes
				go func() {
					result <- h.Use(t.Context(), func(ctx context.Context, j *journal.Journal) error {
						close(started)
						// The first save is always too late, and the second one always in time. The others begin at different moments,
						// from long enough before they are stopped until after that.
						if first == 0 {
							<-ctx.Done()
						} else if first > 1 {
							time.Sleep(grace + oneSave - 5*oneSave*time.Duration(number*apps+first)/time.Duration(rounds*apps))
						}
						if first > 0 && number%2 == 0 {
							ctx = t.Context() // only closing the journal stops this save
						}
						return setLockTime(next)(ctx, j)
					})
				}()
				<-started
				a.Lock(app.ReasonLock)
				err := <-result
				if err == nil {
					kept = next
					saved.Add(1)
				} else if errors.Is(err, app.ErrLocked) {
					refused.Add(1)
				} else {
					t.Error(err)
				}
				if got := a.lockTime(); got != kept {
					t.Errorf("the save returned %v, but the journal has %d, want %d", err, got, kept)
					return
				}
			}
		})
	}
	running.Wait()
	if t.Logf("saved: %d, refused: %d", saved.Load(), refused.Load()); saved.Load() == 0 || refused.Load() == 0 {
		t.Error("want some saves finished and some refused")
	}
}

func TestPassphraseChangeDuringLockingIsFinishedOrRefused(t *testing.T) {
	if testing.Short() {
		t.Skip("makes many keys from passphrases")
	}
	right, other := "a quiet passphrase", "another passphrase"
	a := appWithJournal(t)
	h, start := a.unlock(), time.Now()
	if err := h.Use(t.Context(), func(ctx context.Context, j *journal.Journal) error { return j.CheckSecret(ctx, passphrase) }); err != nil {
		t.Fatal(err)
	}
	oneKey := time.Since(start) // the change needs two
	a.Lock(app.ReasonLock)

	const rounds = 10
	counts := make(map[bool]int)
	for number := 0; number < rounds || counts[true] == 0; number++ { // more if keys now take longer than the first one
		h, result, started := a.unlock(), make(chan error, 1), make(chan struct{})
		// Locking stops the change after this time. If that is more than the grace, locking has to begin later.
		stopAfter := oneKey * 3 * time.Duration(number) / rounds
		go func() {
			result <- h.Job(t.Context(), func(ctx context.Context, j *journal.Journal) error {
				close(started)
				time.Sleep(grace - stopAfter)
				return j.ChangePassphrase(ctx, must(securestore.NewPassphrase(right)), must(journal.ChoosePassphrase(other)))
			})
		}()
		<-started
		time.Sleep(stopAfter - grace)
		a.Lock(app.ReasonLock)
		err := <-result
		if err == nil {
			right, other = other, right
		} else if !errors.Is(err, app.ErrLocked) {
			t.Error(err)
		}
		counts[err == nil]++
		_, otherErr := a.Unlock(t.Context(), must(securestore.NewPassphrase(other)))
		if _, err := a.Unlock(t.Context(), must(securestore.NewPassphrase(right))); err != nil || !errors.Is(otherErr, securestore.ErrWrongSecret) {
			t.Fatalf("the right passphrase: %v, the other one: %v", err, otherErr)
		}
		a.Lock(app.ReasonLock)
	}
	if counts[false] == 0 {
		t.Error("no change was refused")
	}
	a.checkNothingOpen()
}

func TestLockingTakesNoLongerThanNeeded(t *testing.T) {
	const ignored = time.Hour
	for name, test := range map[string]struct {
		pages []time.Duration // how long each page takes to end its stream
		uses  []time.Duration // how long each use runs unless its context ends
		want  time.Duration
		// deaf uses ignore their context.
		deaf bool
	}{
		"nothing is running":              {nil, nil, 0, false},
		"pages that answer at once":       {[]time.Duration{0, 0}, nil, 0, false},
		"a page that saves first":         {[]time.Duration{0, 1500 * time.Millisecond}, nil, 1500 * time.Millisecond, false},
		"a page that never answers":       {[]time.Duration{0, ignored}, nil, 2 * time.Second, false},
		"a use that ends in time":         {nil, []time.Duration{0, 700 * time.Millisecond}, 700 * time.Millisecond, false},
		"a use that ends when it is told": {nil, []time.Duration{ignored}, time.Second, false},
		"a use that cannot be stopped":    {nil, []time.Duration{10 * time.Second}, time.Second, true},
		"everything hangs":                {[]time.Duration{ignored}, []time.Duration{ignored, 10 * time.Second}, 3 * time.Second, true},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T, a *testApp) {
				h := a.unlock()
				var running sync.WaitGroup
				for _, delay := range test.pages {
					running.Go(func() { a.showPage(h, delay) })
				}
				for _, length := range test.uses {
					running.Go(func() {
						err := h.Use(t.Context(), func(ctx context.Context, j *journal.Journal) error {
							stopped := ctx.Done()
							if test.deaf && length != ignored {
								stopped = nil
							}
							select {
							case <-stopped:
							case <-time.After(length):
							}
							return setLockTime(5)(ctx, j)
						})
						if length > test.want != errors.Is(err, app.ErrLocked) {
							t.Errorf("a use of %v returned %v", length, err)
						}
					})
				}
				synctest.Wait()
				start := time.Now()
				a.Lock(app.ReasonLock)
				if took := time.Since(start); took != test.want {
					t.Errorf("took %v, want %v", took, test.want)
				}
				if !h.Ended() {
					t.Error("the journal is open")
				}
				a.unlock()
				if took := time.Since(start) - test.want; took > time.Second {
					t.Errorf("unlocking again had to wait for %v", took)
				}
				a.Lock(app.ReasonLock)
				a.checkNothingOpen()
				running.Wait()
			})
		})
	}
}

func TestWorkIsStoppedWhenTheJournalIsLocked(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1)) // the work then goes on before any goroutine that locking starts without waiting for it
	inBubble(t, func(t *testing.T, a *testApp) {
		h, locked, result := a.unlock(), make(chan struct{}), make(chan error, 1)
		go func() {
			result <- h.Use(t.Context(), func(ctx context.Context, _ *journal.Journal) error {
				<-locked
				return ctx.Err()
			})
		}()
		synctest.Wait()
		a.Lock(app.ReasonLock)
		close(locked)
		if err := <-result; !errors.Is(err, app.ErrLocked) {
			t.Errorf("after locking, the work returned %v", err)
		}
	})
}

func TestStoppableJobLearnsAtOnceThatLockingBegins(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		const removal = 800 * time.Millisecond // how long the job takes to remove what it has made
		h, start, result := a.unlock(), time.Now(), make(chan error, 1)
		var stoppedAfter time.Duration
		go func() {
			result <- h.StoppableJob(t.Context(), func(ctx context.Context, _ *journal.Journal) error {
				<-ctx.Done()
				stoppedAfter = time.Since(start)
				time.Sleep(removal)
				return context.Cause(ctx)
			})
		}()
		synctest.Wait()
		a.Lock(app.ReasonLock)
		took := time.Since(start)
		if err := <-result; !errors.Is(err, app.ErrLocked) || stoppedAfter != 0 || took != removal {
			t.Errorf("the job was stopped after %v and returned %v, and locking took %v", stoppedAfter, err, took)
		}
	})
}

// showPage follows the app as a visible page does, and says goodbye some time after it is told to.
func (a *testApp) showPage(h *app.Handle, delay time.Duration) (told []app.Event) {
	ctx, stop := context.WithCancel(a.t.Context())
	defer stop()
	id := securestore.NewID()
	if err := a.Follow(ctx, id, h, func() {}, exceptSearchable(func(event app.Event) {
		told = append(told, event)
		time.AfterFunc(delay, func() {
			_ = a.Goodbye(id, h) // fails if the page was too slow
			stop()
		})
	})); err != nil {
		a.t.Error(err)
	}
	return told
}

func TestLockingWaitsForAPageThatWasJustAccepted(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		h := a.unlock()
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		var told []app.Event
		var start time.Time
		if err := a.Follow(ctx, securestore.NewID(), h, func() {
			start = time.Now()
			go a.Lock(app.ReasonLock)
			synctest.Wait()
			if h.Ended() {
				t.Error("locking did not wait")
			}
		}, exceptSearchable(func(event app.Event) {
			told = append(told, event)
			time.AfterFunc(500*time.Millisecond, stop)
		})); err != nil {
			t.Error(err)
		}
		if took := time.Since(start); len(told) != 1 || told[0] != app.EventLock || took != 500*time.Millisecond {
			t.Errorf("told %q, left after %v", told, took)
		}
	})
}

func TestLockingWaitsForAPageThatIsConnectingAgain(t *testing.T) {
	for name, test := range map[string]struct {
		before func(*tab)    // what happens after the stream has ended, and before locking begins
		back   time.Duration // when the page follows again after locking has begun, or never
		want   time.Duration
	}{
		"a page that comes back":          {func(*tab) {}, 400 * time.Millisecond, 900 * time.Millisecond},
		"a page that does not come back":  {func(*tab) {}, 0, 2 * time.Second},
		"a page that said goodbye":        {(*tab).goodbye, 0, 0},
		"a page that is hidden":           {func(p *tab) { _ = p.contact() }, 0, 0},
		"a page that ended some time ago": {func(*tab) { time.Sleep(2 * time.Second) }, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T, a *testApp) {
				h := a.unlock()
				p := a.openTab(h)
				p.hide()
				test.before(p)
				start := time.Now()
				if test.back > 0 {
					time.AfterFunc(test.back, func() {
						ctx, stop := context.WithCancel(t.Context())
						defer stop()
						if err := a.Follow(ctx, p.id, h, func() {}, exceptSearchable(func(app.Event) {
							time.AfterFunc(500*time.Millisecond, func() { _ = a.Goodbye(p.id, h); stop() })
						})); err != nil {
							t.Error(err)
						}
					})
				}
				a.Lock(app.ReasonLock)
				if took := time.Since(start); took != test.want {
					t.Errorf("took %v, want %v", took, test.want)
				}
			})
		})
	}
}

func TestLockingWaitsForAPageThatLosesItsConnectionMeanwhile(t *testing.T) {
	for name, test := range map[string]struct {
		after time.Duration // from the start of locking until the connection breaks
		back  bool
		want  time.Duration
	}{
		"at the same moment":     {0, true, 400 * time.Millisecond},
		"while it saves":         {300 * time.Millisecond, true, 700 * time.Millisecond},
		"if it never comes back": {0, false, 2 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T, a *testApp) {
				h, id := a.unlock(), securestore.NewID()
				follow := func(ctx context.Context, tell func(app.Event)) {
					if err := a.Follow(ctx, id, h, func() {}, exceptSearchable(tell)); err != nil {
						t.Error(err)
					}
				}
				ctx, breakConnection := context.WithCancel(t.Context())
				var saved error
				go func() {
					follow(ctx, func(app.Event) { time.AfterFunc(test.after, breakConnection) })
					if !test.back {
						return
					}
					time.Sleep(400 * time.Millisecond)
					ctx, stop := context.WithCancel(t.Context())
					defer stop()
					follow(ctx, func(app.Event) {
						saved = errors.Join(h.Use(ctx, nothing), a.Goodbye(id, h))
						stop()
					})
				}()
				synctest.Wait()
				start := time.Now()
				a.Lock(app.ReasonLock)
				took := time.Since(start)
				synctest.Wait() // for saved, because locking may finish just before it is set
				if saved != nil || took != test.want {
					t.Errorf("saving: %v, locking took %v, want %v", saved, took, test.want)
				}
			})
		})
	}
}

func TestJournalCanBeUsedUntilThePagesHaveSaved(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		h := a.unlock()
		go a.showPage(h, 1500*time.Millisecond)
		synctest.Wait()
		go a.Lock(app.ReasonLock)
		synctest.Wait()
		if err := h.Use(t.Context(), setLockTime(60)); err != nil || h.Ended() || h.Open() {
			t.Errorf("a save while the page answers: %v", err)
		}
		if _, err := a.InspectJournal(t.Context()); err != nil {
			t.Errorf("another tab sees %v", err)
		}
		start := time.Now()
		if told := a.showPage(h, 0); len(told) != 1 || told[0] != app.EventLock || time.Since(start) != 0 {
			t.Errorf("a page that opens now is told %q", told)
		}
		again, err := a.Unlock(t.Context(), recoveryKey)
		if took := time.Since(start); err != nil || again == h || took != 1500*time.Millisecond {
			t.Errorf("unlocking during locking: %v after %v", err, took)
		}
		if err := h.Use(t.Context(), nothing); !errors.Is(err, app.ErrLocked) {
			t.Errorf("a save after locking: %v", err)
		}
		a.Lock(app.ReasonLock)
		if got := a.lockTime(); got != 60 {
			t.Errorf("the save is lost: %d", got)
		}
	})
}

func TestUseIsRefusedWhileOthersFinish(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		h := a.unlock()
		finished := make(chan error, 1)
		go func() {
			finished <- h.Use(t.Context(), func(ctx context.Context, j *journal.Journal) error {
				time.Sleep(900 * time.Millisecond)
				return setLockTime(60)(ctx, j)
			})
		}()
		synctest.Wait()
		go a.Lock(app.ReasonLock)
		synctest.Wait()
		if err := h.Use(t.Context(), nothing); !errors.Is(err, app.ErrLocked) {
			t.Errorf("a new use: %v", err)
		}
		if err := <-finished; err != nil {
			t.Errorf("the running use: %v", err)
		}
		if got := a.lockTime(); got != 60 {
			t.Errorf("the save is lost: %d", got)
		}
	})
}

func TestUnlockingWaitsUntilAnIdleJournalIsLocked(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		h := a.unlock()
		go a.showPage(h, time.Hour) // does not answer, so locking takes several ticks
		time.Sleep(time.Minute)
		a.change(8 * time.Hour)
		for h.Open() {
			time.Sleep(time.Millisecond)
		}
		if again := a.unlock(); again == h || !again.Open() || !h.Ended() {
			t.Error("the journal was not locked and unlocked again")
		}
	})
}

func TestPanicOfAUseDoesNotDelayLocking(t *testing.T) {
	inBubble(t, func(t *testing.T, a *testApp) {
		h := a.unlock()
		for _, use := range []func(context.Context, func(context.Context, *journal.Journal) error) error{h.Use, h.Job} {
			if err := catch(func() error {
				return use(t.Context(), func(context.Context, *journal.Journal) error { panic("a panic") })
			}); !errors.Is(err, errPanic) {
				t.Errorf("got %v", err)
			}
		}
		start := time.Now()
		a.Lock(app.ReasonLock)
		if took := time.Since(start); took != 0 {
			t.Errorf("locking took %v", took)
		}
	})
}

func TestUsesAndLocksInAnyOrder(t *testing.T) {
	a := appWithJournal(t)
	var running sync.WaitGroup
	for number := range 8 {
		running.Go(func() {
			for range repeat(100) {
				h, err := a.Unlock(t.Context(), recoveryKey)
				if errors.Is(err, app.ErrLocked) {
					continue
				} else if err != nil {
					t.Error(err)
					return
				}
				stop := func() {}
				if number%2 == 0 {
					var ctx context.Context
					ctx, stop = context.WithCancel(t.Context())
					running.Go(func() {
						told := false
						err := a.Follow(ctx, securestore.NewID(), h, func() {}, exceptSearchable(func(app.Event) { told = true; stop() }))
						if err != nil && !errors.Is(err, app.ErrLocked) || err == nil && !told && ctx.Err() == nil {
							t.Errorf("the stream ended with %v, told: %v", err, told)
						}
					})
				}
				for range 5 {
					err := h.Use(t.Context(), func(_ context.Context, j *journal.Journal) error {
						if h.Ended() && j.Settings().LockAfterMinutes == 0 {
							return errors.New("no settings")
						}
						return nil
					})
					if err != nil && !errors.Is(err, app.ErrLocked) {
						t.Error(err)
					}
				}
				if number == 1 {
					a.Lock(app.ReasonLock)
				}
				stop()
			}
		})
	}
	running.Wait()
	a.Lock(app.ReasonLock)
	a.checkNothingOpen()
	a.checkUnlocks()
}

func TestQuitTellsPagesAndLocks(t *testing.T) {
	for name, lockFirst := range map[string]bool{"an open journal": false, "while it is being locked": true} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T, a *testApp) {
				h := a.unlock()
				told := make(chan string, 2)
				for name, handle := range map[string]*app.Handle{"unlocked": h, "locked": nil} {
					go func() { told <- fmt.Sprint(name, a.showPage(handle, 500*time.Millisecond)) }()
				}
				synctest.Wait()
				if lockFirst {
					go a.Lock(app.ReasonLock)
					synctest.Wait()
				}
				for range 2 {
					a.Quit(app.ReasonQuit)
				}
				start := time.Now()
				a.Lock(app.ReasonQuit)
				if took := time.Since(start); took != 500*time.Millisecond || !h.Ended() {
					t.Errorf("took %v", took)
				}
				want := map[string]bool{"unlocked[quit]": true, "locked[quit]": true}
				if lockFirst {
					want = map[string]bool{"unlocked[lock quit]": true, "locked[quit]": true}
				}
				if first, second := <-told, <-told; !want[first] || !want[second] {
					t.Errorf("told %q and %q", first, second)
				}
				if got := a.showPage(nil, 0); len(got) != 1 || got[0] != app.EventQuit {
					t.Errorf("a new page is told %q", got)
				}
				a.checkUnlocksUnlessQuitting()
				a.checkNothingOpen()
			})
		})
	}
}

func TestRunLocksBeforeItReturns(t *testing.T) {
	failure := errors.New("no browser")
	for name, test := range map[string]struct {
		end        func(a *testApp, stop func())
		openTab    error
		want       error
		wantLogged []string
	}{
		"the writer quits": {func(a *testApp, _ func()) { a.Quit(app.ReasonQuit) }, nil, nil, []string{"msg=quit reason=", "chose Quit"}},
		"a signal":         {func(_ *testApp, stop func()) { stop() }, nil, nil, []string{"msg=quit reason=", "system"}},
		"both":             {func(a *testApp, stop func()) { a.Quit(app.ReasonQuit); stop() }, nil, nil, []string{"msg=quit reason=", "chose Quit"}},
		"no browser":       {func(*testApp, func()) {}, failure, failure, []string{"locked the journal"}},
	} {
		t.Run(name, func(t *testing.T) {
			log := captureLog(t)
			a := appWithJournal(t)
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			var h *app.Handle
			err := a.Run(ctx, ok, tabToken, func() error {
				h = a.unlock()
				test.end(a, stop)
				return test.openTab
			})
			if !errors.Is(err, test.want) || !h.Ended() {
				t.Errorf("got %v, ended: %v", err, h.Ended())
			}
			a.checkNothingOpen()
			for _, want := range test.wantLogged {
				if !strings.Contains(log(), want) {
					t.Errorf("%q is not in the log:\n%s", want, log())
				}
			}
		})
	}
}
