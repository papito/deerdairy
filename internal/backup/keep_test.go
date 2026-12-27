package backup

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/securestore"
)

// Every backup in this test is a real one.
func TestBackupsOfAYearAreKeptByDayWeekAndMonth(t *testing.T) {
	if testing.Short() {
		t.Skip("makes hundreds of backups")
	}
	j := open(t, newJournal(t, t.TempDir()))
	root := filepath.Join(t.TempDir(), "backups")
	rules := []struct {
		count  int
		period func(day time.Time) string
	}{
		{7, func(day time.Time) string { return "day " + day.Format("2006-01-02") }},
		{4, func(day time.Time) string {
			for day.Weekday() != time.Monday {
				day = day.AddDate(0, 0, -1)
			}
			return "week from " + day.Format("2006-01-02")
		}},
		{3, func(day time.Time) string { return "month " + day.Format("2006-01") }},
	}
	newest := map[string]time.Time{} // backup of each day, week and month
	first := time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)

	for number := range 370 {
		day := first.AddDate(0, 0, number)
		if number%5 == 3 || number/7%6 == 4 || day.Month() == time.April {
			continue
		}
		// Where the writer is, the first of these is still the day before.
		times := []time.Time{day.Add(time.Hour), day.Add(23*time.Hour + 59*time.Minute), day.Add(23*time.Hour + 59*time.Minute)}
		for i, now := range times[:[]int{1, 1, 2, 1, 1, 1, 3, 1}[number%8]] {
			made, err := Make(t.Context(), j, root, now.In(time.FixedZone("", -5*60*60)))
			if err != nil {
				t.Fatal(err)
			}
			if i == 2 {
				now = now.Add(time.Second) // the name was taken
			}
			if !made.Made.Equal(now) {
				t.Errorf("made a backup of %v, want %v", made.Made, now)
			}
			kept := map[string]bool{}
			for _, rule := range rules {
				newest[rule.period(day)] = now
				found := map[string]bool{}
				for past := day; !past.Before(first) && len(found) < rule.count; past = past.AddDate(0, 0, -1) {
					if made, ok := newest[rule.period(past)]; ok {
						found[rule.period(past)] = true
						kept[j.ID().String()+" "+made.Format(time.RFC3339)] = true
					}
				}
			}
			want := slices.Sorted(maps.Keys(kept))
			slices.Reverse(want)
			listed, err := List(root)
			if err != nil {
				t.Fatal(err)
			}
			if got := describe(listed); !slices.Equal(got, want) {
				t.Fatalf("after the backup of %v, kept\n%q, want\n%q", now, got, want)
			}
			if i > 0 { // opening them after every backup would take too long
				checkBackups(t, root, j, recoveryKey)
			}
		}
	}
}

func TestBackupsOfAnotherComputerAreKeptByTheSameRules(t *testing.T) {
	j := open(t, newJournal(t, t.TempDir()))
	for name, test := range map[string]struct {
		now           string
		kept, deleted []string
	}{
		"from a week that is in two years": {
			now: "2026-01-12T12-00-00Z.db",
			kept: []string{
				"2026-01-11T12-00-00Z.db", "2026-01-10T12-00-00Z.db", "2026-01-09T12-00-00Z.db", "2026-01-08T12-00-00Z.db",
				"2026-01-07T12-00-00Z.db", "2026-01-06T12-00-00Z.db",
				"2026-01-01T12-00-00Z.db", "2025-12-28T12-00-00Z.db", // weeks
				"2025-12-31T12-00-00Z.db", "2025-11-30T12-00-00Z.db", // months
			},
			deleted: []string{
				"2026-01-05T12-00-00Z.db", "2025-12-30T12-00-00Z.db", "2025-12-29T12-00-00Z.db", "2025-12-27T12-00-00Z.db",
				"2025-12-21T12-00-00Z.db", "2025-11-29T12-00-00Z.db", "2025-10-31T12-00-00Z.db",
			},
		},
		"from months of different lengths": {
			now: "2026-05-31T12-00-00Z.db",
			kept: []string{
				"2026-05-30T12-00-00Z.db", "2026-05-29T12-00-00Z.db", "2026-05-28T12-00-00Z.db", "2026-05-27T12-00-00Z.db",
				"2026-05-26T12-00-00Z.db", "2026-05-25T12-00-00Z.db",
				"2026-05-24T12-00-00Z.db", "2026-05-17T12-00-00Z.db", "2026-05-10T12-00-00Z.db", // weeks
				"2026-04-30T12-00-00Z.db", "2026-03-01T12-00-00Z.db", // months
			},
			deleted: []string{"2026-05-01T12-00-00Z.db", "2026-04-29T12-00-00Z.db", "2026-02-28T12-00-00Z.db"},
		},
		"dated later on the same day": {
			now:     "2026-06-15T12-00-00Z.db",
			kept:    []string{"2026-06-15T18-00-00Z.db", "2026-06-14T12-00-00Z.db"},
			deleted: []string{"2026-06-15T08-00-00Z.db"},
		},
		"dated next year": {
			now: "2026-06-15T12-00-00Z.db",
			kept: []string{
				"2027-03-07T12-00-00Z.db", "2027-03-06T12-00-00Z.db", "2027-03-05T12-00-00Z.db", "2027-03-04T12-00-00Z.db",
				"2027-03-03T12-00-00Z.db", "2027-03-02T12-00-00Z.db", "2027-03-01T12-00-00Z.db",
				"2027-02-28T12-00-00Z.db", "2027-02-21T12-00-00Z.db", "2027-02-14T12-00-00Z.db", // weeks
				"2027-01-31T12-00-00Z.db", // month
			},
			deleted: []string{"2027-01-30T12-00-00Z.db", "2026-06-14T12-00-00Z.db"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "backups")
			place(t, filepath.Join(root, j.ID().String()), slices.Concat(test.kept, test.deleted)...)
			now, err := time.Parse(nameLayout, test.now)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Make(t.Context(), j, root, now); err != nil {
				t.Fatal(err)
			}
			want := append(test.kept, test.now, listName(test.now), "attachments")
			slices.Sort(want)
			if got := everythingIn(t, filepath.Join(root, j.ID().String())); !slices.Equal(got, want) {
				t.Errorf("kept\n%q, want\n%q", got, want)
			}
		})
	}
}

func TestOnlyBackupsOfTheSameJournalAreDeleted(t *testing.T) {
	j := open(t, newJournal(t, t.TempDir()))
	root := filepath.Join(t.TempDir(), "backups")
	own, other := j.ID().String(), securestore.ID{1}.String()
	place(t, root,
		other+"/2020-01-01T00-00-01Z.db",
		other+"/2020-01-01T00-00-02Z.db",
		other+"/2020-01-01T00-00-03Z.db.tmp",
		"2020-01-01T00-00-01Z.db",
		own+"/2020-01-01T00-00-02Z.db",
		own+"/2020-01-01T00-00-01Z.db-journal",
		own+"/2020-01-01T00-00-00Z.DB",
		own+"/2020-01-01 00-00-00Z.db",
		own+"/attachments/2020-01-01T00-00-01Z.db",
		own+"/copy of 2020-01-01T00-00-01Z.db",
		own+"/notes.txt",
		own+"/2019-01-01T00-00-01Z.db/notes.txt",
	)
	want := append(everythingIn(t, root), own+"/"+names[0], own+"/"+listName(names[0]))
	slices.Sort(want)
	place(t, root, own+"/2020-01-01T00-00-01Z.db")

	if _, err := Make(t.Context(), j, root, now); err != nil {
		t.Fatal(err)
	}
	got := everythingIn(t, root)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("the root holds\n%q, want\n%q", got, want)
	}
}

func TestBackupIsMadeEvenIfAnOlderOneCannotBeDeleted(t *testing.T) {
	j := open(t, newJournal(t, t.TempDir()))
	root := filepath.Join(t.TempDir(), "backups")
	folder := filepath.Join(root, j.ID().String())
	older := "2026-12-26T08-00-00Z.db"
	place(t, folder, older)
	doAtSteps(t, func(step int) {
		if step == 10 { // the new backup has its name
			disktest.SetRights(t, folder, disktest.ReadingOnly)
		}
	})
	made, err := Make(t.Context(), j, root, now)
	disktest.SetRights(t, folder, disktest.AllRights)
	if err != nil || filepath.Base(made.Paths().Database) != names[0] {
		t.Errorf("made %v, %v", made.Made, err)
	}
	if got, want := everythingIn(t, folder), []string{older, names[0], listName(names[0]), "attachments"}; !slices.Equal(got, want) {
		t.Errorf("the folder holds %q, want %q", got, want)
	}
}
