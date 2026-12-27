package journal_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

func (d *desk) taggedOn(day journal.Date, text string, names ...string) *tab {
	d.Helper()
	tab := d.newEntry()
	tab.save.Date = day
	return tab.write(text).retag(names...)
}

func TestListsOfEntries(t *testing.T) {
	d := sitDown(t)
	d.taggedOn("2026-12-24", "# Eve", "Work")
	d.taggedOn("2025-01-01", "long ago", "Home")
	d.taggedOn("2026-12-24", "", "Work", "Home")
	d.taggedOn("2026-12-25", "Day\n\nmore")
	d.taggedOn("2027-01-01", "later", "Work", "Gone")
	d.must(d.Delete(t.Context(), d.taggedOn("2026-12-24", "deleted", "Work").save.Entry, d.time()))
	gone := d.tag("Gone")
	d.must(d.deleteTag("Gone"))
	work, home := d.tag("Work"), d.tag("Home")
	for name, test := range map[string]struct {
		within journal.Range
		days   int
		want   []string
	}{
		"everything":                         {journal.Range{}, 4, []string{"2027-01-01 later #Work", "2026-12-25 Day", "2026-12-24 Eve #Work", "2026-12-24  #Work #Home", "2025-01-01 long ago #Home"}},
		"a month":                            {journal.Range{From: "2026-12-01", To: "2026-12-31"}, 2, []string{"2026-12-25 Day", "2026-12-24 Eve #Work", "2026-12-24  #Work #Home"}},
		"a day":                              {journal.Range{From: "2026-12-25", To: "2026-12-25"}, 1, []string{"2026-12-25 Day"}},
		"until a day":                        {journal.Range{To: "2026-12-24"}, 2, []string{"2026-12-24 Eve #Work", "2026-12-24  #Work #Home", "2025-01-01 long ago #Home"}},
		"from a day":                         {journal.Range{From: "2026-12-25"}, 2, []string{"2027-01-01 later #Work", "2026-12-25 Day"}},
		"a tag":                              {journal.Range{Tags: ids(work)}, 2, []string{"2027-01-01 later #Work", "2026-12-24 Eve #Work", "2026-12-24  #Work #Home"}},
		"a tag in a month":                   {journal.Range{From: "2026-12-01", To: "2026-12-31", Tags: ids(work)}, 1, []string{"2026-12-24 Eve #Work", "2026-12-24  #Work #Home"}},
		"two tags":                           {journal.Range{Tags: ids(work, home)}, 1, []string{"2026-12-24  #Work #Home"}},
		"a deleted tag":                      {journal.Range{Tags: ids(gone)}, 0, nil},
		"an empty month":                     {journal.Range{From: "2026-11-01", To: "2026-11-30"}, 0, nil},
		"a range that ends before it starts": {journal.Range{From: "2026-12-31", To: "2026-12-01"}, 0, nil},
	} {
		found := must(d.List(t.Context(), test.within, nil))(t).Reveal()
		var got []string
		for _, e := range found.Entries {
			got = append(got, string(e.Date)+" "+e.FirstLine+d.marks(e.Tags))
		}
		if d.expect(name, got, test.want...); found.Total != len(test.want) || found.Days != test.days || found.Next != nil {
			t.Errorf("%s: %d entries on %d days, next %v", name, found.Total, found.Days, found.Next)
		}
	}
	var days []string
	for _, day := range must(d.Days("2026-12-01", "2027-01-02"))(t).Reveal() {
		days = append(days, fmt.Sprintf("%s: %d%s", string(day.Date), day.Entries, d.marks(day.Tags)))
	}
	d.expect("days", days, "2026-12-24: 2 #Work #Home", "2026-12-25: 1", "2027-01-01: 1 #Work")
	d.expect("days without entries", nil, make([]string, len(must(d.Days("2026-11-01", "2026-11-30"))(t).Reveal()))...)
	for day, want := range map[journal.Date][2]journal.Date{
		"2024-12-31": {"", "2025-01-01"},
		"2025-01-01": {"", "2026-12-24"},
		"2026-12-24": {"2025-01-01", "2026-12-25"},
		"2026-12-26": {"2026-12-25", "2027-01-01"},
		"2027-01-01": {"2026-12-25", ""},
	} {
		if found := must(d.Day(day, nil))(t).Reveal(); found.PreviousDay != want[0] || found.NextDay != want[1] {
			t.Errorf("%s is between %q and %q", string(day), string(found.PreviousDay), string(found.NextDay))
		}
	}
}

// Between two pages, entries are added, changed, deleted and restored. All others must appear exactly once.
func TestPagesFitTogetherAlthoughEntriesChange(t *testing.T) {
	const entries = 330
	days := []journal.Date{"2026-12-23", "2026-12-24", today}
	for name, test := range map[string]struct {
		days []journal.Date
		page func(d *desk, after *journal.Position) (ids []securestore.ID, next *journal.Position)
	}{
		"a day": {days[2:], func(d *desk, after *journal.Position) (ids []securestore.ID, next *journal.Position) {
			found := must(d.Day(today, after))(d.T).Reveal()
			for _, e := range found.Entries {
				ids = append(ids, e.ID)
			}
			return ids, found.Next
		}},
		"a range": {days, func(d *desk, after *journal.Position) ([]securestore.ID, *journal.Position) {
			return listed(d, d.List, after)
		}},
		"Recently deleted": {days, nil},
	} {
		t.Run(name, func(t *testing.T) {
			random := rand.New(rand.NewPCG(1, 2))
			d := sitDown(t)
			isDeleted := test.page == nil
			page := test.page
			if isDeleted {
				page = func(d *desk, after *journal.Position) (ids []securestore.ID, next *journal.Position) {
					return listed(d, func(_ context.Context, _ journal.Range, after *journal.Position) (securestore.Hidden[journal.ListPage], error) {
						return d.RecentlyDeleted(after)
					}, after)
				}
			}
			day := func() journal.Date { return test.days[random.IntN(len(test.days))] }
			var staying, changing []securestore.ID
			closeJournal(t, d.Journal)
			useStore(t, d.paths, func(store *securestore.Store) error {
				return store.Update(t.Context(), now, func(tx *securestore.Tx) (err error) {
					for i := range entries {
						id, date := securestore.NewID(), day()
						at := now.Add(time.Duration(random.IntN(100)) * time.Minute).Format(time.RFC3339) // several have the same time
						content := fmt.Sprintf(`{"kind":"entry","date":%q,"created":%[2]q,"text":"text","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":[],"attachments":[],"edited":%[2]q`, string(date), at)
						if isDeleted {
							content += fmt.Sprintf(`,"deleted":%q`, at)
						}
						err = errors.Join(err, tx.Put(id, string(date), []byte(content+"}")))
						if i%3 == 0 {
							changing = append(changing, id)
						} else {
							staying = append(staying, id)
						}
					}
					return err
				})
			})
			d.open()
			d.now = now.Add(50 * time.Minute)
			add := func() securestore.ID {
				tab := d.newEntry()
				tab.save.Date = day()
				tab.write("text")
				if isDeleted {
					d.must(d.Delete(t.Context(), tab.save.Entry, d.now))
				}
				return tab.save.Entry
			}
			seen := make(map[securestore.ID]int)
			pages := 0
			for next := (*journal.Position)(nil); pages == 0 || next != nil; pages++ {
				var ids []securestore.ID
				ids, next = page(d, next)
				for _, id := range ids {
					seen[id]++
				}
				if next != nil { // the entry on which the page ended must not be needed
					changing = append(changing, next.Entry)
					staying = slices.DeleteFunc(staying, func(id securestore.ID) bool { return id == next.Entry })
				}
				for _, id := range append(changing[len(changing)-1:], changing[random.IntN(len(changing))], changing[random.IntN(len(changing))]) {
					if e := d.entry(id); !e.Deleted.IsZero() {
						d.must(d.Restore(t.Context(), id, d.time()))
					} else if random.IntN(2) == 0 {
						d.edit(id).move("2026-12-22")
					} else {
						d.must(d.Delete(t.Context(), id, d.time()))
					}
				}
				for range 20 {
					changing = append(changing, add())
				}
			}
			if pages < 4 {
				t.Errorf("only %d pages", pages)
			}
			for _, id := range staying {
				if seen[id] != 1 {
					t.Errorf("an entry was listed %d times", seen[id])
				}
			}
		})
	}
}

func listed(d *desk, list func(context.Context, journal.Range, *journal.Position) (securestore.Hidden[journal.ListPage], error), after *journal.Position) (ids []securestore.ID, next *journal.Position) {
	d.Helper()
	found := must(list(d.Context(), journal.Range{}, after))(d.T).Reveal()
	for _, e := range found.Entries {
		ids = append(ids, e.ID)
	}
	return ids, found.Next
}

func TestPageEndsAfterMuchText(t *testing.T) {
	d := sitDown(t)
	for _, size := range []int{100_000, 100_000, 100_000, 100_000, 3_000_000, 10} {
		d.newEntry().write(strings.Repeat("a", size))
	}
	var sizes, listed []int
	for next, first := (*journal.Position)(nil), true; first || next != nil; first = false {
		found := must(d.Day(today, next))(t).Reveal()
		list := must(d.List(t.Context(), journal.Range{}, next))(t).Reveal()
		sizes, listed = append(sizes, len(found.Entries)), append(listed, len(list.Entries))
		if next = found.Next; found.Total != 6 || list.Total != 6 {
			t.Errorf("%d and %d entries in total", found.Total, list.Total)
		}
	}
	if want := []int{3, 2, 1}; !slices.Equal(sizes, want) || !slices.Equal(listed, want) {
		t.Errorf("entries on each page: %v and %v, want %v", sizes, listed, want)
	}
}

func TestEntriesAreReadOneByOneWhileTheJournalChanges(t *testing.T) {
	d := sitDown(t)
	d.taggedOn("2026-12-24", "second", "Work")
	d.taggedOn("2025-01-01", "first", "Home", "Gone")
	deletedMeanwhile := d.taggedOn("2026-12-25", "deleted meanwhile")
	last := d.taggedOn("2027-01-01", "last", "Work")
	d.must(d.Delete(t.Context(), d.taggedOn("2026-12-24", "deleted before").save.Entry, d.time()))
	d.must(d.deleteTag("Gone"))
	var got []string
	for found, err := range d.Entries(t.Context(), journal.Range{}) {
		d.must(err)
		if got = append(got, withTags(found.Reveal())); len(got) == 1 {
			d.mustAll(d.rename("Work", "Job"), d.Delete(t.Context(), deletedMeanwhile.save.Entry, d.time()))
			last.retag("New")
			d.taggedOn("2026-12-26", "added meanwhile")
		}
	}
	d.expect("entries", got, "2025-01-01 first #Home", "2026-12-24 second #Job", "2027-01-01 last #Job #New")

	got = nil
	for found, err := range d.Entries(t.Context(), journal.Range{From: "2026-12-01", Tags: ids(d.tag("Job"))}) {
		d.must(err)
		if got = append(got, withTags(found.Reveal())); len(got) == 1 {
			last.retag("-Job")
			d.taggedOn("2027-01-02", "added meanwhile", "Job")
		}
	}
	d.expect("entries with a tag, chosen at the start", got, "2026-12-24 second #Job", "2027-01-01 last #New")
}

func withTags(e journal.TaggedEntry) string {
	line := string(e.Date) + " " + e.Text
	for _, look := range e.Looks {
		line += " #" + look.Name
	}
	return line
}
