package journal_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// describe says what a writer can see: the entries, each with its past versions.
func (d *desk) describe() string {
	d.Helper()
	with := func(id securestore.ID, text string) string {
		if past := d.pastTexts(id); past != nil {
			return fmt.Sprintf("%s (%s)", text, strings.Join(past, ", "))
		}
		return text
	}
	var live, deleted []string
	for _, e := range must(d.Day(today))(d.T).Reveal() {
		live = append(live, with(e.ID, e.Text))
	}
	for _, e := range must(d.RecentlyDeleted())(d.T).Reveal() {
		deleted = append(deleted, with(e.ID, e.FirstLine))
	}
	found := strings.Join(live, ", ") + " | deleted: " + strings.Join(deleted, ", ")
	if notTold := must(d.NotYetTold())(d.T); notTold != nil {
		found += fmt.Sprintf(" | %d that the writer was not told about", len(notTold))
	}
	return found
}

// scene is a journal with an entry that was changed once, a deleted one, and several open tabs.
type scene struct {
	d                                    *desk
	id, old, past                        securestore.ID
	fresh, current, late, lateForDeleted *tab
}

const beforeChange = "second (first) | deleted: old (older)"

func setScene(d *desk) *scene {
	d.Helper()
	s := &scene{d: d, fresh: d.newEntry()}
	s.id = d.newEntry().write("first").save.Entry
	s.late = d.edit(s.id)
	d.edit(s.id).write("second")
	s.current = d.edit(s.id)
	s.past = must(d.PastVersions(s.id))(d.T).Reveal()[0].ID
	s.old = d.newEntry().write("older").save.Entry
	s.lateForDeleted = d.edit(s.old)
	d.edit(s.old).write("old")
	d.must(d.Delete(d.Context(), s.old, d.time()))
	d.time()
	return s
}

func (s *scene) save(ctx context.Context, tab *tab, text string) error {
	tab.save.Number, tab.save.Text = 1, hide(text)
	_, err := s.d.Save(ctx, tab.save, s.d.now)
	return err
}

// changes has one change of each kind, and what the writer sees after it.
var changes = map[string]struct {
	do    func(ctx context.Context, s *scene) error
	after string
}{
	"saving a new entry": {
		func(ctx context.Context, s *scene) error { return s.save(ctx, s.fresh, "new") },
		"second (first), new | deleted: old (older)",
	},
	"editing": {
		func(ctx context.Context, s *scene) error { return s.save(ctx, s.current, "third") },
		"third (second, first) | deleted: old (older)",
	},
	"emptying": {
		func(ctx context.Context, s *scene) error { return s.save(ctx, s.current, "") },
		" | deleted: second (first), old (older)",
	},
	"saving in an out-of-date tab": {
		func(ctx context.Context, s *scene) error { return s.save(ctx, s.late, "late") },
		"second (late, first) | deleted: old (older) | 1 that the writer was not told about",
	},
	"saving in an out-of-date tab of a deleted entry": {
		func(ctx context.Context, s *scene) error { return s.save(ctx, s.lateForDeleted, "late") },
		"second (first), late | deleted: old (older) | 1 that the writer was not told about",
	},
	"deleting": {
		func(ctx context.Context, s *scene) error { return s.d.Delete(ctx, s.id, s.d.now) },
		" | deleted: second (first), old (older)",
	},
	"restoring": {
		func(ctx context.Context, s *scene) error { return s.d.Restore(ctx, s.old, s.d.now) },
		"second (first), old (older) | deleted: ",
	},
	"deleting for good": {
		func(ctx context.Context, s *scene) error { return s.d.DeleteForGood(ctx, s.old, s.d.now) },
		"second (first) | deleted: ",
	},
	"restoring a past version": {
		func(ctx context.Context, s *scene) error { return s.d.RestorePastVersion(ctx, s.past, s.d.now) },
		"first (second, first) | deleted: old (older)",
	},
	"clearing past versions": {
		func(ctx context.Context, s *scene) error { return s.d.ClearPastVersions(ctx, s.id, s.d.now) },
		"second | deleted: old (older)",
	},
}

func (d *desk) expectState(when, want string) {
	d.Helper()
	if got := d.describe(); got != want {
		d.Errorf("%s:\n got %s\nwant %s", when, got, want)
	}
}

func TestChangeWithAnUnknownResult(t *testing.T) {
	for name, change := range changes {
		for saved, want := range map[bool]string{true: change.after, false: beforeChange} {
			t.Run(fmt.Sprintf("%s, saved: %v", name, saved), func(t *testing.T) {
				d := sitDown(t)
				s := setScene(d)
				letRead := failAtTheEnd(t, d.paths, saved)
				if err := change.do(t.Context(), s); !errors.Is(err, securestore.ErrUnsure) {
					t.Errorf("got %v", err)
				}
				if _, err := d.Day(today); err == nil {
					t.Error("the journal answered although it cannot know the answer")
				}
				letRead()
				d.expectState("afterwards", want)
				d.must(change.do(t.Context(), s))
				d.expectState("after trying again", change.after)
				d.lock()
				d.expectState("after locking", change.after)
			})
		}
	}
}

func TestSettingsStayInOneRecordIfTheResultOfASaveIsUnknown(t *testing.T) {
	for _, saved := range []bool{true, false} {
		d := sitDown(t)
		letRead := failAtTheEnd(t, d.paths, saved)
		if err := d.ChangeSettings(t.Context(), setLockTime(30)); !errors.Is(err, securestore.ErrUnsure) {
			t.Errorf("got %v", err)
		}
		letRead()
		d.must(d.ChangeSettings(t.Context(), setLockTime(60)))
		useStoreAfter(d, func(records map[string]int) {
			if records["settings"] != 1 {
				t.Errorf("records: %v", records)
			}
		})
	}
}

func TestChangeStoppedByLocking(t *testing.T) {
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			failed := 0
			for step := 1; ; step++ {
				d := sitDown(t)
				s := setScene(d)
				ctx, stop := context.WithCancel(t.Context())
				reached := false
				doAtStep(t, step, func() { reached = true; stop() })
				err := change.do(ctx, s)
				stop()
				switch {
				case err == nil:
					d.expectState("saved", change.after)
				case errors.Is(err, context.Canceled):
					failed++
					d.expectState(fmt.Sprintf("stopped at step %d", step), beforeChange)
					d.must(change.do(t.Context(), s))
					d.expectState("after trying again", change.after)
				default:
					t.Fatal(err)
				}
				if !reached {
					break
				}
			}
			if failed == 0 {
				t.Error("the change was never stopped")
			}
		})
	}
}

func TestClosingDuringAChange(t *testing.T) {
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			s := setScene(d)
			closed := make(chan error)
			doAtStep(t, 1, func() { go func() { closed <- d.Close() }() })
			err := change.do(t.Context(), s)
			if err := errors.Join(err, <-closed); err != nil {
				t.Fatal(err)
			}
			_, entryErr := d.Entry(s.id)
			_, listErr := d.NotYetTold()
			for action, err := range map[string]error{"changing": change.do(t.Context(), s), "reading": entryErr, "listing": listErr} {
				if !errors.Is(err, securestore.ErrClosed) {
					t.Errorf("%s after closing: %v", action, err)
				}
			}
			d.open()
			d.expectState("after opening again", change.after)
		})
	}
}

func TestFailureToCleanUpDoesNotStopTheJournalFromOpening(t *testing.T) {
	d := sitDown(t)
	setScene(d)
	closeJournal(t, d.Journal)
	d.now = d.now.Add(journal.KeepFor)
	folder := filepath.Dir(d.paths.Database)
	disktest.SetRights(t, folder, disktest.ReadingOnly)
	d.open()
	d.expectState("after failing to clean up", beforeChange)
	closeJournal(t, d.Journal)
	disktest.SetRights(t, folder, disktest.AllRights)
	d.open()
	d.expectState("after cleaning up", "second | deleted: ")
}

// The next test starts itself again as a second process, which stops without any chance to clean up, as in a crash. These
// environment variables are set in that process.
const (
	folderVariable = "JOURNAL_TEST_FOLDER"
	stepVariable   = "JOURNAL_TEST_STEP"
	stoppingCode   = 86
)

func TestChangeStoppedAtAnyStepIsKeptCompletelyOrNotAtAll(t *testing.T) {
	tests := maps.Clone(changes)
	tests["cleaning up"] = struct {
		do    func(ctx context.Context, s *scene) error
		after string
	}{
		func(_ context.Context, s *scene) error {
			s.d.now = s.d.now.Add(journal.KeepFor)
			s.d.lock()
			return nil
		},
		"second | deleted: ",
	}
	if folder := os.Getenv(folderVariable); folder != "" {
		s := setScene(sitDownAt(t, pathsIn(folder)))
		doAtStep(t, must(strconv.Atoi(os.Getenv(stepVariable)))(t), func() { os.Exit(stoppingCode) })
		s.d.must(tests[os.Getenv("JOURNAL_TEST_CHANGE")].do(t.Context(), s))
		return
	}
	if testing.Short() {
		t.Skip("starts a process for each step")
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for step, finished := 1, false; !finished; step++ {
				d := &desk{T: t, paths: newJournal(t), now: now.Add(time.Hour)}
				command := exec.CommandContext(t.Context(), must(os.Executable())(t), "-test.run", "^TestChangeStoppedAtAnyStepIsKeptCompletelyOrNotAtAll$")
				folder := filepath.Dir(filepath.Dir(d.paths.Database))
				command.Env = append(os.Environ(), folderVariable+"="+folder, stepVariable+"="+strconv.Itoa(step), "JOURNAL_TEST_CHANGE="+name)
				output, err := command.CombinedOutput()
				if finished = err == nil; !finished && command.ProcessState.ExitCode() != stoppingCode {
					t.Fatalf("step %d: %v\n%s", step, err, output)
				}
				d.open()
				if got := d.describe(); got != test.after && (finished || got != beforeChange) {
					t.Errorf("stopped at step %d: %s", step, got)
				}
				closeJournal(t, d.Journal)
				if finished && step < 4 {
					t.Errorf("only %d steps", step-1)
				}
			}
		})
	}
}

// Several tabs change the same few entries in a random order. Whatever a tab was told is saved or kept must still be
// somewhere, unless the same tab has replaced it.
func TestNothingWrittenIsEverLost(t *testing.T) {
	const seeds, steps = 6, 150
	for seed := range uint64(seeds) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			random := rand.New(rand.NewPCG(seed, 0))
			d := sitDown(t)
			var tabs []*tab
			last := make(map[*tab]string) // what each tab wrote last
			everyone := func() (ids []securestore.ID) {
				for _, e := range must(d.Day(today))(t).Reveal() {
					ids = append(ids, e.ID)
				}
				for _, e := range must(d.RecentlyDeleted())(t).Reveal() {
					ids = append(ids, e.ID)
				}
				return ids
			}
			for step := range steps {
				ids := everyone()
				action := random.IntN(20)
				var problem error
				switch {
				case action < 2 || len(tabs) == 0:
					tabs = append(tabs, d.newEntry())
				case action < 11 || len(ids) == 0:
					tab, text := tabs[random.IntN(len(tabs))], fmt.Sprintf("text %d", step)
					if random.IntN(8) == 0 {
						text = ""
					}
					letRead := func() {}
					if random.IntN(8) == 0 {
						letRead = failAtTheEnd(t, d.paths, random.IntN(2) == 0)
					}
					saved, err := tab.try(text)
					if letRead(); err != nil {
						saved, err = tab.send() // with the same number
					}
					switch problem = err; {
					case text != "":
						last[tab] = text
					case !saved.OutOfDate:
						delete(last, tab)
					}
				case action < 14:
					if id := ids[random.IntN(len(ids))]; d.entry(id).Deleted.IsZero() {
						tabs = append(tabs, d.edit(id))
					}
				case action < 16:
					problem = d.Delete(t.Context(), ids[random.IntN(len(ids))], d.time())
				case action < 18:
					problem = d.Restore(t.Context(), ids[random.IntN(len(ids))], d.time())
				case action == 18:
					if past := must(d.PastVersions(ids[random.IntN(len(ids))]))(t).Reveal(); len(past) > 0 {
						if problem = d.RestorePastVersion(t.Context(), past[random.IntN(len(past))].ID, d.time()); errors.Is(problem, securestore.ErrNotFound) {
							problem = nil // its entry is deleted
						}
					}
				case random.IntN(4) == 0:
					d.lock()
					tabs = nil // the pages clear themselves
				}
				if problem != nil {
					t.Fatalf("step %d: %v", step, problem)
				}
				there := make(map[string]bool)
				for _, id := range everyone() {
					there[d.entry(id).Text] = true
					for _, text := range d.pastTexts(id) {
						there[text] = true
					}
				}
				for _, text := range last {
					if !there[text] {
						t.Fatalf("step %d, action %d: %q is lost", step, action, text)
					}
				}
			}
		})
	}
}

func TestTabsCanSaveAtTheSameTime(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("before").save.Entry
	var tabs []journal.Save
	for range 4 {
		tabs = append(tabs, d.edit(id).save)
	}
	at := d.time()
	var work sync.WaitGroup
	accepted := make([]int, len(tabs))
	for i, save := range tabs {
		work.Go(func() {
			for number := range 10 {
				save.Number, save.Text = int64(number+1), hide(fmt.Sprintf("tab %d, save %d", i, number))
				saved, err := d.Save(t.Context(), save, at)
				if err != nil {
					t.Error(err)
				} else if !saved.OutOfDate {
					accepted[i]++
				}
				if _, err := d.Day(today); err != nil {
					t.Error(err)
				}
				_ = d.Settings()
			}
		})
	}
	work.Wait()
	slices.Sort(accepted)
	if !slices.Equal(accepted, []int{0, 0, 0, 10}) {
		t.Errorf("saves accepted for each tab: %v", accepted)
	}
	got := append(d.pastTexts(id), d.texts(today)...)
	slices.Sort(got)
	d.expect("texts", got, "before", "tab 0, save 9", "tab 1, save 9", "tab 2, save 9", "tab 3, save 9")
}
