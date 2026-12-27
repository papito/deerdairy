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

// describe says what a writer can see: the entries with their tags, each with its past versions, and the tags.
func (d *desk) describe() string {
	d.Helper()
	needs := func(tag securestore.ID) string {
		if text := d.needs(tag); text != "" {
			return " " + text
		}
		return ""
	}
	with := func(id securestore.ID, text string) string {
		var past []string
		for _, p := range must(d.PastVersions(id))(d.T).Reveal() {
			past = append(past, must(d.PastVersion(p.ID))(d.T).Reveal().Text+d.marks(p.Tags)+needs(p.NeededTag))
		}
		if past != nil {
			return fmt.Sprintf("%s (%s)", text, strings.Join(past, ", "))
		}
		return text
	}
	var live, deleted []string
	for _, e := range must(d.Day(today, nil))(d.T).Reveal().Entries {
		live = append(live, with(e.ID, e.Text+d.marks(e.Tags)))
	}
	for _, e := range must(d.RecentlyDeleted(nil))(d.T).Reveal().Entries {
		deleted = append(deleted, with(e.ID, e.FirstLine+d.marks(e.Tags)+needs(e.NeededTag)))
	}
	found := strings.Join(live, ", ") + " | deleted: " + strings.Join(deleted, ", ") + d.describeTags()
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

	tags map[string]securestore.ID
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

// tagScene is the same for all tests, because making it takes many saves. It also has deleted tags: "Trip", which an entry and
// a past version need, and "Old", whose name is in use again.
var tagScene struct {
	once     sync.Once
	database []byte
	scene    scene
	now      time.Time
}

func setTagScene(d *desk) *scene {
	d.Helper()
	tagScene.once.Do(func() {
		fillDrawer(d)
		s := scene{d: d, old: d.tagged("", "Trip").save.Entry, id: d.tagged("", "Trip").save.Entry}
		d.edit(s.id).write("trip").retag("-Trip")
		s.past = must(d.PastVersions(s.id))(d.T).Reveal()[0].ID
		d.tagged("old", "Old")
		d.mustAll(d.deleteTag("Trip"), d.deleteTag("Old"))
		s.current = d.edit(d.tagged("new", "old").save.Entry)
		s.tags = make(map[string]securestore.ID)
		for _, name := range []string{"Work", "Home", "-Trip", "-Old"} {
			s.tags[name] = d.tag(name)
		}
		d.time()
		closeJournal(d.T, d.Journal)
		tagScene.database, tagScene.scene, tagScene.now = must(os.ReadFile(d.paths.Database))(d.T), s, d.now
		d.open()
	})
	s := tagScene.scene
	closeJournal(d.T, d.Journal)
	d.must(os.WriteFile(d.paths.Database, tagScene.database, 0o600))
	d.now = tagScene.now
	d.open()
	s.d, s.current = d, &tab{d, s.current.save}
	return &s
}

// kind is one kind of change, and what the writer sees after it.
type kind struct {
	do    func(ctx context.Context, s *scene) error
	after string // empty for changes to tags, which begin with setTagScene
}

func (k kind) set(d *desk) *scene {
	d.Helper()
	if k.after != "" {
		return setScene(d)
	}
	return setTagScene(d)
}

// states returns what the writer sees before and after the change.
func (k kind) states(t *testing.T) (before, after string) {
	t.Helper()
	d := sitDown(t)
	s := k.set(d)
	before = d.describe()
	d.must(k.do(t.Context(), s))
	if after = d.describe(); before == after || k.after != "" && after != k.after {
		t.Errorf("changed %s\n   into %s\n   want %s", before, after, k.after)
	}
	return before, after
}

var changes = map[string]kind{
	"saving a new tag": {do: func(ctx context.Context, s *scene) error {
		s.current.save.NewTags = hideAll("New", "Newer")
		return s.save(ctx, s.current, "newest")
	}},
	"renaming a tag": {do: func(ctx context.Context, s *scene) error {
		return s.d.ChangeTag(ctx, journal.TagChange{ID: s.tags["Work"], Name: hide("Job")}, s.d.now)
	}},
	"merging tags": {do: func(ctx context.Context, s *scene) error {
		return s.d.MergeTags(ctx, s.tags["Work"], s.tags["Home"], s.d.now)
	}},
	"deleting a tag":  {do: func(ctx context.Context, s *scene) error { return s.d.DeleteTag(ctx, s.tags["Work"], s.d.now) }},
	"restoring a tag": {do: func(ctx context.Context, s *scene) error { return s.d.RestoreTag(ctx, s.tags["-Trip"], s.d.now) }},
	"restoring a tag whose name is in use": {do: func(ctx context.Context, s *scene) error {
		err := s.d.RestoreTag(ctx, s.tags["-Old"], s.d.now)
		if errors.Is(err, securestore.ErrNotFound) {
			return nil // it was replaced before
		}
		return err
	}},
	"deleting a tag for good":               {do: func(ctx context.Context, s *scene) error { return s.d.DeleteTagForGood(ctx, s.tags["-Trip"], s.d.now) }},
	"restoring an entry with its tag":       {do: func(ctx context.Context, s *scene) error { return s.d.Restore(ctx, s.old, s.d.now) }},
	"restoring a past version with its tag": {do: func(ctx context.Context, s *scene) error { return s.d.RestorePastVersion(ctx, s.past, s.d.now) }},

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
		before, after := change.states(t)
		for saved, want := range map[bool]string{true: after, false: before} {
			t.Run(fmt.Sprintf("%s, saved: %v", name, saved), func(t *testing.T) {
				d := sitDown(t)
				s := change.set(d)
				letRead := failAtTheEnd(t, d.paths, saved)
				if err := change.do(t.Context(), s); !errors.Is(err, securestore.ErrUnsure) {
					t.Errorf("got %v", err)
				}
				if _, err := d.Day(today, nil); err == nil {
					t.Error("the journal answered although it cannot know the answer")
				}
				letRead()
				d.expectState("afterwards", want)
				d.must(change.do(t.Context(), s))
				d.expectState("after trying again", after)
				d.lock()
				d.expectState("after locking", after)
			})
		}
	}
}

func TestOneRecordIsKeptIfTheResultOfASaveIsUnknown(t *testing.T) {
	for description, save := range map[string]func(*desk) error{
		"settings":    func(d *desk) error { return d.ChangeSettings(d.Context(), setLockTime(30)) },
		"last backup": func(d *desk) error { return d.NoteBackup(d.Context(), now) },
	} {
		for _, saved := range []bool{true, false} {
			d := sitDown(t)
			letRead := failAtTheEnd(t, d.paths, saved)
			if err := save(d); !errors.Is(err, securestore.ErrUnsure) {
				t.Errorf("%s: %v", description, err)
			}
			letRead()
			d.must(save(d))
			useStoreAfter(d, func(records map[string]int) {
				if records[description] != 1 {
					t.Errorf("records: %v", records)
				}
			})
		}
	}
}

func TestChangeStoppedByLocking(t *testing.T) {
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			failed := 0
			before, after := change.states(t)
			for step := 1; ; step++ {
				d := sitDown(t)
				s := change.set(d)
				ctx, stop := context.WithCancel(t.Context())
				reached := false
				doAtStep(t, step, func() { reached = true; stop() })
				err := change.do(ctx, s)
				stop()
				switch {
				case err == nil:
					d.expectState("saved", after)
				case errors.Is(err, context.Canceled):
					failed++
					d.expectState(fmt.Sprintf("stopped at step %d", step), before)
					d.must(change.do(t.Context(), s))
					d.expectState("after trying again", after)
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
			_, after := change.states(t)
			d := sitDown(t)
			s := change.set(d)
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
			d.expectState("after opening again", after)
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
	tests["cleaning up"] = kind{
		func(_ context.Context, s *scene) error {
			s.d.now = s.d.now.Add(journal.KeepFor)
			s.d.lock()
			return nil
		},
		"second | deleted: ",
	}
	tests["cleaning up tags"] = kind{do: tests["cleaning up"].do}
	if folder := os.Getenv(folderVariable); folder != "" {
		test := tests[os.Getenv("JOURNAL_TEST_CHANGE")]
		s := test.set(sitDownAt(t, pathsIn(folder)))
		doAtStep(t, must(strconv.Atoi(os.Getenv(stepVariable)))(t), func() { os.Exit(stoppingCode) })
		s.d.must(test.do(t.Context(), s))
		return
	}
	if testing.Short() {
		t.Skip("starts a process for each step")
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			before, after := test.states(t)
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
				if got := d.describe(); got != after && (finished || got != before) {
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
				for _, e := range must(d.Day(today, nil))(t).Reveal().Entries {
					ids = append(ids, e.ID)
				}
				for _, e := range must(d.RecentlyDeleted(nil))(t).Reveal().Entries {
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
				if _, err := d.Day(today, nil); err != nil {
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
