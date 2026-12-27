package journal_test

import (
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

func (d *desk) tags() journal.Tags {
	d.Helper()
	return must(d.Tags())(d.T).Reveal()
}

// tag finds a tag by its name. A deleted one has a "-" before it.
func (d *desk) tag(name string) securestore.ID {
	d.Helper()
	for _, t := range d.tags().Tags {
		if t.Name == name {
			return t.ID
		}
	}
	for _, t := range d.tags().Deleted {
		if "-"+t.Name == name {
			return t.ID
		}
	}
	d.Fatalf("there is no tag %q", name)
	return securestore.ID{}
}

func hideAll(names ...string) securestore.Hidden[[]string] { return securestore.Hide(names) }

// retag saves an entry without its text. A name with a "-" before it removes the tag.
func (tab *tab) retag(names ...string) *tab {
	tab.desk.Helper()
	tab.save.Number++
	tab.save.Text = securestore.Hidden[*string]{}
	tab.save.RemoveTags = nil
	var added []string
	for _, name := range names {
		if removed, found := strings.CutPrefix(name, "-"); found {
			tab.save.RemoveTags = append(tab.save.RemoveTags, tab.desk.tag(removed))
		} else {
			added = append(added, name)
		}
	}
	tab.save.NewTags = hideAll(added...)
	saved, err := tab.send()
	if err != nil || saved.OutOfDate {
		tab.desk.Fatalf("changing tags to %q: %+v, %v", names, saved, err)
	}
	tab.save.RemoveTags, tab.save.NewTags = nil, hideAll()
	return tab
}

func (d *desk) tagged(text string, names ...string) *tab {
	d.Helper()
	return d.newEntry().write(text).retag(names...)
}

// marks shows tags as "#Work #Home".
func (d *desk) marks(ids []securestore.ID) (found string) {
	d.Helper()
	names := make(map[securestore.ID]string)
	for _, t := range d.tags().Tags {
		names[t.ID] = t.Name
	}
	for _, id := range ids {
		if names[id] == "" {
			d.Errorf("a list has the tag %s, which the writer cannot see", id)
		}
		found += " #" + names[id]
	}
	return found
}

func (d *desk) needs(tag securestore.ID) string {
	d.Helper()
	for _, t := range d.tags().Deleted {
		if t.ID == tag {
			return "needs " + t.Name
		}
	}
	return ""
}

// describeTags says how many entries each tag has, and what the journal says in advance about deleting and restoring it.
func (d *desk) describeTags() (found string) {
	d.Helper()
	tags := d.tags()
	for _, t := range tags.Tags {
		found += fmt.Sprintf(" | #%s on %d", t.Name, t.Entries)
		if t.WithNothingElse > 0 {
			found += fmt.Sprintf(", alone on %d", t.WithNothingElse)
		}
	}
	for _, t := range tags.Deleted {
		found += fmt.Sprintf(" | deleted #%s: on %d", t.Name, t.Entries)
		if t.Returning > 0 {
			found += fmt.Sprintf(", %d return", t.Returning)
		}
		if t.ReplacedBy != (securestore.ID{}) {
			found += ", replaced by" + d.marks([]securestore.ID{t.ReplacedBy})
		}
		if t.EntriesGone+t.PastVersionsGone > 0 {
			found += fmt.Sprintf(", %d+%d gone", t.EntriesGone, t.PastVersionsGone)
		}
	}
	return found
}

func (d *desk) id(text string) securestore.ID {
	d.Helper()
	for _, e := range slices.Concat(must(d.List(d.Context(), journal.Range{}, nil))(d.T).Reveal().Entries, must(d.RecentlyDeleted(nil))(d.T).Reveal().Entries) {
		if e.FirstLine+d.marks(e.Tags) == text {
			return e.ID
		}
	}
	d.Fatalf("there is no entry %q", text)
	return securestore.ID{}
}

func (d *desk) past(entry string) securestore.ID {
	d.Helper()
	return must(d.PastVersions(d.id(entry)))(d.T).Reveal()[0].ID
}

func (d *desk) mustAll(errs ...error) {
	d.Helper()
	d.must(errors.Join(errs...))
}

func (d *desk) merge(name, into string) error {
	return d.MergeTags(d.Context(), d.tag(name), d.tag(into), d.time())
}
func (d *desk) deleteTag(name string) error {
	return d.DeleteTag(d.Context(), d.tag(name), d.time())
}
func (d *desk) restoreTag(name string) error {
	return d.RestoreTag(d.Context(), d.tag("-"+name), d.time())
}
func (d *desk) deleteTagForGood(name string) error {
	return d.DeleteTagForGood(d.Context(), d.tag("-"+name), d.time())
}
func (d *desk) rename(name, to string) error {
	return d.ChangeTag(d.Context(), journal.TagChange{ID: d.tag(name), Name: hide(to)}, d.time())
}

// fillDrawer makes entries, past versions and deleted entries that have the tags in every combination.
func fillDrawer(d *desk) {
	d.Helper()
	d.tagged("both", "Work", "Home")
	d.edit(d.tagged("one", "Work").save.Entry).write("two").retag("-Work")
	d.tagged("", "Work")
	d.tagged("", "Work", "Home")
	d.edit(d.tagged("", "Work").save.Entry).write("text").retag("-Work")
	for _, tab := range []*tab{d.tagged("old", "Work"), d.tagged("", "Work"), d.tagged("", "Home", "Work")} {
		d.must(d.Delete(d.Context(), tab.save.Entry, d.time()))
	}
}

const fullDrawer = "both #Work #Home, two (one #Work),  #Work,  #Work #Home, text ( #Work) | deleted:  #Home #Work,  #Work, old #Work" +
	" | #Home on 2 | #Work on 3, alone on 1"

func TestMergingDeletingAndRestoringTags(t *testing.T) {
	for name, test := range map[string]struct {
		do   func(d *desk) error
		want string
	}{
		"nothing": {func(*desk) error { return nil }, fullDrawer},
		"renaming": {
			func(d *desk) error { return d.rename("Work", " Job ") },
			strings.ReplaceAll("both #Work #Home, two (one #Work),  #Work,  #Work #Home, text ( #Work) | deleted:  #Home #Work,  #Work, old #Work"+
				" | #Home on 2 | #Work on 3, alone on 1", "Work", "Job"),
		},
		"merging": {
			func(d *desk) error { return d.merge("Work", "Home") },
			"both #Home, two (one #Home),  #Home,  #Home, text ( #Home) | deleted:  #Home,  #Home, old #Home" +
				" | #Home on 3, alone on 2 | deleted #Work: on 3",
		},
		"merging twice": {
			func(d *desk) error {
				work := d.tag("Work")
				return errors.Join(d.merge("Work", "Home"), d.MergeTags(d.Context(), work, d.tag("Home"), d.time()))
			},
			"both #Home, two (one #Home),  #Home,  #Home, text ( #Home) | deleted:  #Home,  #Home, old #Home" +
				" | #Home on 3, alone on 2 | deleted #Work: on 3",
		},
		"merging and restoring": {
			func(d *desk) error { return errors.Join(d.merge("Work", "Home"), d.restoreTag("Work")) },
			"both #Work #Home, two (one #Home #Work),  #Home #Work,  #Work #Home, text ( #Home #Work) | deleted:  #Home #Work,  #Home #Work, old #Home #Work" +
				" | #Home on 3 | #Work on 3",
		},
		"merging and restoring under a name that is in use again": {
			func(d *desk) error {
				return errors.Join(d.merge("Work", "Home"), d.rename("Home", "WORK"), d.restoreTag("Work"))
			},
			"both #WORK, two (one #WORK),  #WORK,  #WORK, text ( #WORK) | deleted:  #WORK,  #WORK, old #WORK | #WORK on 3, alone on 2",
		},
		"merging and deleting the old tag for good": {
			func(d *desk) error { return errors.Join(d.merge("Work", "Home"), d.deleteTagForGood("Work")) },
			"both #Home, two (one #Home),  #Home,  #Home, text ( #Home) | deleted:  #Home,  #Home, old #Home | #Home on 3, alone on 2",
		},
		"merging, deleting the other tag, and restoring an entry that needs it": {
			func(d *desk) error {
				d.mustAll(d.merge("Work", "Home"), d.deleteTag("Home"))
				return d.Restore(d.Context(), must(d.RecentlyDeleted(nil))(d.T).Reveal().Entries[0].ID, d.time())
			},
			"both #Home, two (one #Home),  #Home,  #Home, text ( #Home) | deleted:  #Home,  #Home, old #Home" +
				" | #Home on 3, alone on 2 | deleted #Work: on 3",
		},
		"merging a tag that another tab has deleted": {
			func(d *desk) error { return errors.Join(d.deleteTag("Work"), d.merge("-Work", "Home")) },
			"both #Home, two (one #Home),  #Home,  #Home, text ( #Home) | deleted:  #Home,  #Home, old #Home" +
				" | #Home on 3, alone on 2 | deleted #Work: on 3",
		},
		"deleting": {
			func(d *desk) error { return d.deleteTag("Work") },
			"both #Home, two (one),  #Home, text ( needs Work) | deleted:  needs Work,  #Home,  needs Work, old" +
				" | #Home on 2, alone on 1 | deleted #Work: on 3, 1 return, 2+1 gone",
		},
		"deleting twice": {
			func(d *desk) error {
				work := d.tag("Work")
				return errors.Join(d.deleteTag("Work"), d.DeleteTag(d.Context(), work, d.time()))
			},
			"both #Home, two (one),  #Home, text ( needs Work) | deleted:  needs Work,  #Home,  needs Work, old" +
				" | #Home on 2, alone on 1 | deleted #Work: on 3, 1 return, 2+1 gone",
		},
		"deleting and restoring": {
			func(d *desk) error {
				work := d.tag("Work")
				return errors.Join(d.deleteTag("Work"), d.restoreTag("Work"), d.RestoreTag(d.Context(), work, d.time()))
			},
			fullDrawer,
		},
		"deleting for good": {
			func(d *desk) error {
				work := d.tag("Work")
				return errors.Join(d.deleteTag("Work"), d.deleteTagForGood("Work"), d.DeleteTagForGood(d.Context(), work, d.time()))
			},
			"both #Home, two (one),  #Home, text | deleted:  #Home, old | #Home on 2, alone on 1",
		},
		"deleting both": {
			func(d *desk) error { return errors.Join(d.deleteTag("Work"), d.deleteTag("Home")) },
			"both, two (one), text ( needs Work) | deleted:  needs Home,  needs Work,  needs Home,  needs Work, old" +
				" | deleted #Home: on 2, 1 return | deleted #Work: on 3, 2 return, 2+1 gone",
		},
		"deleting both and restoring the first": {
			func(d *desk) error {
				return errors.Join(d.deleteTag("Work"), d.deleteTag("Home"), d.restoreTag("Work"))
			},
			"both #Work, two (one #Work),  #Work,  #Work, text ( #Work) | deleted:  #Work,  #Work, old #Work" +
				" | #Work on 3, alone on 2 | deleted #Home: on 2",
		},
		"deleting both and restoring the last": {
			func(d *desk) error {
				return errors.Join(d.deleteTag("Work"), d.deleteTag("Home"), d.restoreTag("Home"))
			},
			"both #Home, two (one),  #Home, text ( needs Work) | deleted:  needs Work,  #Home,  needs Work, old" +
				" | #Home on 2, alone on 1 | deleted #Work: on 3, 1 return, 2+1 gone",
		},
		"deleting both, and one of them for good": {
			func(d *desk) error {
				return errors.Join(d.deleteTag("Work"), d.deleteTag("Home"), d.deleteTagForGood("Work"))
			},
			"both, two (one), text | deleted:  needs Home,  needs Home, old | deleted #Home: on 2, 1 return, 2+0 gone",
		},
		"restoring under a name that is in use again": {
			func(d *desk) error {
				d.must(d.deleteTag("Work"))
				d.tagged("new", "wORK")
				return d.restoreTag("Work")
			},
			strings.ReplaceAll("both #Work #Home, two (one #Work),  #Work,  #Work #Home, text ( #Work), new #Work | deleted:  #Home #Work,  #Work, old #Work"+
				" | #Home on 2 | #Work on 4, alone on 1", "Work", "wORK"),
		},
		"deleting a tag and using its name again": {
			func(d *desk) error {
				d.must(d.deleteTag("Work"))
				d.edit(d.id("both #Home")).retag("work", "-Home")
				return nil
			},
			"both #work (both #Home), two (one),  #Home, text ( needs Work) | deleted:  needs Work,  #Home,  needs Work, old" +
				" | #Home on 1, alone on 1 | #work on 1 | deleted #Work: on 3, 1 return, replaced by #work, 2+1 gone",
		},
		"restoring under a name that is in use again on the same entry": {
			func(d *desk) error {
				d.must(d.deleteTag("Work"))
				d.edit(d.id("both #Home")).retag("work", "-Home")
				return d.restoreTag("Work")
			},
			"both #work (both #work #Home), two (one #work),  #work,  #work #Home, text ( #work) | deleted:  #Home #work,  #work, old #work" +
				" | #Home on 1 | #work on 3, alone on 1",
		},
		"two deleted tags with the same name": {
			func(d *desk) error {
				work := d.tag("Work")
				d.must(d.deleteTag("Work"))
				d.tagged("new", "Work")
				d.mustAll(d.deleteTag("Work"), d.RestoreTag(d.Context(), work, d.time()))
				return d.restoreTag("Work")
			},
			"both #Work #Home, two (one #Work),  #Work,  #Work #Home, text ( #Work), new #Work | deleted:  #Home #Work,  #Work, old #Work" +
				" | #Home on 2 | #Work on 4, alone on 1",
		},
		"restoring an entry with text and a deleted tag": {
			func(d *desk) error {
				d.must(d.deleteTag("Work"))
				return d.Restore(d.Context(), d.id("old"), d.time())
			},
			"both #Home, two (one),  #Home, text ( needs Work), old | deleted:  needs Work,  #Home,  needs Work" +
				" | #Home on 2, alone on 1 | deleted #Work: on 4, 1 return, 2+1 gone",
		},
		"restoring an entry that was deleted with its tag": {
			func(d *desk) error {
				d.must(d.deleteTag("Work"))
				return d.Restore(d.Context(), must(d.RecentlyDeleted(nil))(d.T).Reveal().Entries[0].ID, d.time())
			},
			fullDrawer,
		},
		"restoring an entry that was deleted before its tag": {
			func(d *desk) error {
				d.must(d.deleteTag("Work"))
				return d.Restore(d.Context(), must(d.RecentlyDeleted(nil))(d.T).Reveal().Entries[2].ID, d.time())
			},
			"both #Work #Home, two (one #Work),  #Work,  #Work #Home, text ( #Work),  #Work | deleted:  #Home #Work, old #Work" +
				" | #Home on 2 | #Work on 4, alone on 2",
		},
		"restoring an entry that needs a tag whose name is in use again": {
			func(d *desk) error {
				d.must(d.deleteTag("Work"))
				d.edit(d.id("both #Home")).retag("work", "-Home")
				return d.Restore(d.Context(), must(d.RecentlyDeleted(nil))(d.T).Reveal().Entries[2].ID, d.time())
			},
			"both #work (both #work #Home), two (one #work),  #work,  #work #Home, text ( #work),  #work | deleted:  #Home #work, old #work" +
				" | #Home on 1 | #work on 4, alone on 2",
		},
		"restoring a past version with text and a deleted tag": {
			func(d *desk) error {
				d.must(d.deleteTag("Work"))
				return d.RestorePastVersion(d.Context(), d.past("two"), d.time())
			},
			"both #Home, one (two, one),  #Home, text ( needs Work) | deleted:  needs Work,  #Home,  needs Work, old" +
				" | #Home on 2, alone on 1 | deleted #Work: on 4, 1 return, 2+1 gone",
		},
		"restoring a past version with text, and then its deleted tag": {
			func(d *desk) error {
				d.mustAll(d.deleteTag("Work"), d.RestorePastVersion(d.Context(), d.past("two"), d.time()))
				return d.restoreTag("Work")
			},
			"both #Work #Home, one #Work (two, one #Work),  #Work,  #Work #Home, text ( #Work) | deleted:  #Home #Work,  #Work, old #Work" +
				" | #Home on 2 | #Work on 4, alone on 1",
		},
		"restoring a past version that needs its tag": {
			func(d *desk) error {
				d.must(d.deleteTag("Work"))
				return d.RestorePastVersion(d.Context(), d.past("text"), d.time())
			},
			"both #Work #Home, two (one #Work),  #Work,  #Work #Home,  #Work (text,  #Work) | deleted:  #Home #Work,  #Work, old #Work" +
				" | #Home on 2 | #Work on 4, alone on 2",
		},
		"restoring a past version that needs a tag whose name is in use again": {
			func(d *desk) error {
				d.must(d.deleteTag("Work"))
				d.edit(d.id("both #Home")).retag("work")
				return d.RestorePastVersion(d.Context(), d.past("text"), d.time())
			},
			"both #Home #work (both #work #Home), two (one #work),  #work,  #work #Home,  #work (text,  #work) | deleted:  #Home #work,  #work, old #work" +
				" | #Home on 2 | #work on 4, alone on 2",
		},
		"changing the other tags of an entry with a deleted tag": {
			func(d *desk) error {
				d.must(d.deleteTag("Work"))
				d.edit(d.id("both #Home")).retag("-Home", "New")
				return d.restoreTag("Work")
			},
			"both #Work #New (both #Work #Home), two (one #Work),  #Work,  #Work #Home, text ( #Work) | deleted:  #Home #Work,  #Work, old #Work" +
				" | #Home on 1 | #New on 1 | #Work on 3, alone on 1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			fillDrawer(d)
			d.must(test.do(d))
			d.expectState("at once", test.want)
			d.lock()
			d.expectState("after locking", test.want)
		})
	}
}

func TestTagsKeepTheTimesAndRevisionsOfEntries(t *testing.T) {
	d := sitDown(t)
	id, bare := d.tagged("text", "Work").save.Entry, d.tagged("", "Work").save.Entry
	d.tagged("other", "Home")
	before, bareBefore := d.entry(id), d.entry(bare)
	for name, change := range map[string]func() error{
		"renaming":  func() error { return errors.Join(d.rename("Work", "Job"), d.rename("Job", "Work")) },
		"deleting":  func() error { return errors.Join(d.deleteTag("Work"), d.restoreTag("Work")) },
		"merging":   func() error { return errors.Join(d.merge("Work", "Home"), d.restoreTag("Work")) },
		"replacing": func() error { return errors.Join(d.deleteTag("Work"), d.rename("Home", "Work"), d.restoreTag("Work")) },
	} {
		d.must(change())
		for _, before := range []journal.Entry{before, bareBefore} {
			after := d.entry(before.ID)
			if after.Revision != before.Revision || !after.Edited.Equal(before.Edited) || !after.Deleted.IsZero() {
				t.Errorf("%s: got %+v, want %+v", name, after, before)
			}
		}
		d.expect(name+": past versions", append(d.pastTexts(id), d.pastTexts(bare)...))
		if !d.LastChange().Equal(d.now) {
			t.Errorf("%s: the last change was at %v, want %v", name, d.LastChange(), d.now)
		}
		if name == "replacing" {
			break
		}
	}
}

func TestTextInAnotherTabSurvivesChangesToItsTags(t *testing.T) {
	for name, test := range map[string]struct {
		change func(d *desk) error
		want   string
	}{
		"merging":  {func(d *desk) error { return d.merge("Work", "Home") }, "text and more #Home (text #Home), other #Home"},
		"renaming": {func(d *desk) error { return d.rename("Work", "Job") }, "text and more #Job (text #Job), other #Home"},
		"deleting": {func(d *desk) error { return d.deleteTag("Work") }, "text and more (text), other #Home"},
		"deleting and restoring": {
			func(d *desk) error { return errors.Join(d.deleteTag("Work"), d.restoreTag("Work")) }, "text and more #Work (text #Work), other #Home",
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			open := d.edit(d.tagged("text", "Work").save.Entry)
			d.tagged("other", "Home")
			d.must(test.change(d))
			open.write("text and").write("text and more")
			if got, _, _ := strings.Cut(d.describe(), " |"); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

// The entry had only a tag when the other tab opened it, so it went to Recently deleted with the tag.
func TestTextWrittenIntoAnEntryThatWasDeletedWithItsTagIsKept(t *testing.T) {
	d := sitDown(t)
	open := d.edit(d.tagged("", "Work").save.Entry)
	d.must(d.deleteTag("Work"))
	open.writeTooLate("text")
	d.expectState("after deleting", "text | deleted:  needs Work | deleted #Work: on 2, 1 return, 1+0 gone | 1 that the writer was not told about")
	d.must(d.restoreTag("Work"))
	d.expectState("after restoring", " #Work, text #Work | deleted:  | #Work on 2, alone on 1 | 1 that the writer was not told about")
}

func TestTagsOfAnEntryAreSavedAsChanges(t *testing.T) {
	d := sitDown(t)
	d.tagged("another", "Work", "Home")
	id := d.newEntry().write("text").save.Entry
	tab := d.edit(id)
	send := func(want string) journal.Saved {
		t.Helper()
		tab.save.Number++
		saved := must(tab.send())(t)
		if got := d.marks(saved.Tags); got != want || got != d.marks(d.entry(id).Tags) {
			t.Errorf("got %q and %q, want %q", got, d.marks(d.entry(id).Tags), want)
		}
		return saved
	}
	tab.save.AddTags = []securestore.ID{d.tag("Work"), d.tag("Work"), securestore.NewID()}
	first := send(" #Work")
	d.expect("past versions", d.pastTexts(id), "text")
	if again := send(" #Work"); again.Revision != first.Revision {
		t.Error("a save that changed nothing got a new revision")
	}
	tab.save.AddTags, tab.save.NewTags = nil, hideAll(" WORK ", "Trip", "trip", "Cafe\u0301", "CAF\u00c9")
	send(" #Work #Trip #Cafe\u0301")
	tab.save.NewTags, tab.save.RemoveTags = hideAll(), []securestore.ID{d.tag("Work"), securestore.NewID()}
	send(" #Trip #Cafe\u0301")
	tab.save.RemoveTags = append(tab.save.RemoveTags, d.tag("Trip"))
	tab.save.NewTags = hideAll("trip")
	send(" #Cafe\u0301 #Trip")
	d.expect("past versions", d.pastTexts(id), "text")
	if e := d.entry(id); !e.Edited.Equal(d.now) {
		t.Errorf("edited %v, want %v", e.Edited, d.now)
	}
	if got := len(d.tags().Tags); got != 4 {
		t.Errorf("%d tags", got)
	}
}

func TestEntryWithOnlyATagIsNotEmpty(t *testing.T) {
	d := sitDown(t)
	tab := d.newEntry().retag("Work")
	d.expectState("new", " #Work | deleted:  | #Work on 1, alone on 1")
	tab.retag("-Work")
	d.expectState("emptied", " | deleted:  | #Work on 0")
	id := tab.retag("Home").save.Entry
	d.lock()
	tab = d.edit(id).retag("-Home")
	d.expectState("emptied in another session", " | deleted:  #Home | #Home on 0 | #Work on 0")
	tab.retag("Work")
	d.expectState("written again", " #Work ( #Home) | deleted:  | #Home on 0 | #Work on 1, alone on 1")
	d.must(d.deleteTag("Work"))
	d.expectState("without its tag", " | deleted:  needs Work ( #Home) | #Home on 0 | deleted #Work: on 1, 1 return, 1+1 gone")
}

func TestRefusedSaveCreatesNoTag(t *testing.T) {
	d := sitDown(t)
	id := d.newEntry().write("text").save.Entry
	late := d.edit(id)
	d.edit(id).write("newer")
	late.save.Number, late.save.NewTags = 1, hideAll("Work")
	if saved := must(late.send())(t); !saved.OutOfDate || saved.Kept != (journal.KeptAt{}) || saved.Tags != nil {
		t.Errorf("got %+v", saved)
	}
	d.expectState("only a tag", "newer (text) | deleted: ")
	late.writeTooLate("mine")
	late.save.NewTags = hideAll()
	late.writeTooLate("mine, continued")
	d.expectState("a tag and text", "newer (mine, continued #Work, text) | deleted:  | #Work on 0 | 1 that the writer was not told about")
}

func TestNamesOfTags(t *testing.T) {
	d := sitDown(t)
	named := func(name string) bool {
		return slices.ContainsFunc(d.tags().Tags, func(t journal.Tag) bool { return t.Name == name })
	}
	d.tagged("text", "Straße")
	id := d.tag("Straße")
	family := "👨‍👩‍👧‍👦"
	for name, want := range map[string]error{
		"  Rain  ":                          nil,
		"STRASSE":                           nil, // the same name in capitals
		"#1: \"50 %\" & more":               nil,
		"יום שקט":                           nil,
		strings.Repeat("é", 50):             nil,
		strings.Repeat("e\u0301", 50):       nil,
		strings.Repeat(family, 50):          nil,
		strings.Repeat("a", 51):             journal.ErrTagNameTooLong,
		strings.Repeat(family, 51):          journal.ErrTagNameTooLong,
		"a" + strings.Repeat("\u0301", 1e4): journal.ErrTagNameTooLong,
		"":                                  journal.ErrTagNameUnusable,
		" \t\u00a0":                         journal.ErrTagNameUnusable,
		"\u200b\u200d":                      journal.ErrTagNameUnusable,
		"two\nlines":                        journal.ErrTagNameUnusable,
		"two\u2028lines":                    journal.ErrTagNameUnusable,
		"NUL\x00":                           journal.ErrTagNameUnusable,
		"half a letter \xc3":                journal.ErrTagNameUnusable,
	} {
		if err := d.ChangeTag(t.Context(), journal.TagChange{ID: id, Name: hide(name)}, d.time()); !errors.Is(err, want) {
			t.Errorf("%.20q: got %v, want %v", name, err, want)
		} else if err == nil && !named(strings.TrimSpace(name)) {
			t.Errorf("no tag is named %.20q", name)
		}
		tab := d.newEntry()
		tab.save.NewTags = hideAll(name)
		if _, err := tab.try("text"); !errors.Is(err, want) {
			t.Errorf("a new tag %.20q: got %v, want %v", name, err, want)
		}
	}
}

func TestNameThatIsTaken(t *testing.T) {
	d := sitDown(t)
	d.tagged("text", "Work", "Café")
	for _, name := range []string{"cafe\u0301", " CAFÉ"} {
		var taken *journal.TagNameTakenError
		if err := d.rename("Work", name); !errors.As(err, &taken) || taken.Tag != d.tag("Café") {
			t.Errorf("%q: %v", name, err)
		}
	}
	d.mustAll(d.rename("Café", "CAFÉ"), d.deleteTag("CAFÉ"), d.rename("Work", "Café"))
	d.expectState("afterwards", "text #Café | deleted:  | #Café on 1 | deleted #CAFÉ: on 1, replaced by #Café")
}

func TestLookOfATag(t *testing.T) {
	d := sitDown(t)
	d.tagged("text", "Work")
	id := d.tag("Work")
	look := func(want journal.Look) {
		t.Helper()
		if got := d.tags().Tags[0].Look; got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
	for _, emoji := range []string{"🏃", " ☀️ ", "❤", "👩🏽‍🚀", "🇳🇴", "🏴\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f", "#️⃣", "7⃣", "\U0001faea", "\U0001fadd"} {
		d.must(d.ChangeTag(t.Context(), journal.TagChange{ID: id, Emoji: hide(emoji)}, d.time()))
		look(journal.Look{Name: "Work", Emoji: strings.TrimSpace(emoji)})
	}
	d.must(d.ChangeTag(t.Context(), journal.TagChange{ID: id, Emoji: hide("🏃")}, d.time()))
	for _, wrong := range []string{"a", "7", "é", "日", "🏃🏃", "🏃a", "🇳", "a\ufe0f", "\u200d", "\u20e3", ":-)", "🏃" + strings.Repeat("\ufe0f", 1e5)} {
		if err := d.ChangeTag(t.Context(), journal.TagChange{ID: id, Emoji: hide(wrong)}, d.time()); !errors.Is(err, journal.ErrNotAnEmoji) {
			t.Errorf("%.20q: %v", wrong, err)
		}
	}
	for _, color := range strings.Fields("red orange yellow lime green teal sky blue indigo purple pink brown") {
		d.must(d.ChangeTag(t.Context(), journal.TagChange{ID: id, Color: hide(color)}, d.time()))
		look(journal.Look{Name: "Work", Color: color, Emoji: "🏃"})
	}
	if err := d.ChangeTag(t.Context(), journal.TagChange{ID: id, Color: hide("beige")}, d.time()); !errors.Is(err, journal.ErrNoSuchColor) {
		t.Error(err)
	}
	d.lock()
	look(journal.Look{Name: "Work", Color: "brown", Emoji: "🏃"})
	d.must(d.ChangeTag(t.Context(), journal.TagChange{ID: id, Color: hide(""), Emoji: hide("")}, d.time()))
	look(journal.Look{Name: "Work"})
	changed := d.LastChange()
	d.must(d.ChangeTag(t.Context(), journal.TagChange{ID: id, Name: hide("Work")}, d.time()))
	if !d.LastChange().Equal(changed) {
		t.Error("a change without a difference was saved")
	}
}

func TestChangesToTagsThatAreNotThere(t *testing.T) {
	d := sitDown(t)
	d.tagged("text", "Live", "Deleted")
	d.must(d.deleteTag("Deleted"))
	live, deleted, gone := d.tag("Live"), d.tag("-Deleted"), securestore.NewID()
	for name, err := range map[string]error{
		"renaming a deleted tag":            d.ChangeTag(t.Context(), journal.TagChange{ID: deleted, Name: hide("x")}, d.time()),
		"renaming an unknown tag":           d.ChangeTag(t.Context(), journal.TagChange{ID: gone, Name: hide("x")}, d.time()),
		"deleting an unknown tag":           d.DeleteTag(t.Context(), gone, d.time()),
		"restoring an unknown tag":          d.RestoreTag(t.Context(), gone, d.time()),
		"deleting a live tag for good":      d.DeleteTagForGood(t.Context(), live, d.time()),
		"merging an unknown tag":            d.MergeTags(t.Context(), gone, live, d.time()),
		"merging into a deleted tag":        d.MergeTags(t.Context(), live, deleted, d.time()),
		"merging a tag into itself":         d.MergeTags(t.Context(), live, live, d.time()),
		"restoring an unknown past version": d.RestorePastVersion(t.Context(), gone, d.time()),
	} {
		if !errors.Is(err, securestore.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	d.expectState("afterwards", "text #Live | deleted:  | #Live on 1 | deleted #Deleted: on 1")
}

func TestNothingWithATagGoesBefore30Days(t *testing.T) {
	const day = 24 * time.Hour
	for name, test := range map[string]struct {
		do   func(d *desk)
		want map[int]string // by how many days after the start the journal is opened
	}{
		"a tag alone": {
			func(d *desk) { d.tagged("text", "Work"); d.must(d.deleteTag("Work")) },
			map[int]string{29: "text | deleted:  | deleted #Work: on 1", 31: "text | deleted: "},
		},
		"a tag with its entry": {
			func(d *desk) { d.tagged("", "Work"); d.must(d.deleteTag("Work")) },
			map[int]string{29: " | deleted:  needs Work | deleted #Work: on 1, 1 return, 1+0 gone", 31: " | deleted: "},
		},
		"a past version that was kept later": {
			func(d *desk) {
				d.tagged("", "Work")
				d.now = d.now.Add(10 * day)
				d.edit(d.id(" #Work")).write("text")
				d.now = d.now.Add(-10 * day) // the clock was wrong
				d.must(d.deleteTag("Work"))
			},
			map[int]string{
				31: "text ( needs Work) | deleted:  | deleted #Work: on 1, 0+1 gone",
				39: "text ( needs Work) | deleted:  | deleted #Work: on 1, 0+1 gone",
				41: "text | deleted: ",
			},
		},
		"two tags of the same past version": {
			func(d *desk) {
				d.tagged("", "Work", "Home")
				d.now = d.now.Add(10 * day)
				d.edit(d.id(" #Work #Home")).write("text")
				d.now = d.now.Add(-10 * day)
				d.mustAll(d.deleteTag("Work"), d.deleteTag("Home"))
			},
			map[int]string{
				31: "text ( needs Home) | deleted:  | deleted #Home: on 1, 0+1 gone",
				41: "text | deleted: ",
			},
		},
		"an entry that waits for its past versions": {
			func(d *desk) {
				d.edit(d.tagged("text", "Work").save.Entry).write("")
				d.now = d.now.Add(10 * day)
				d.edit(d.id(" #Work")).retag("Home", "-Work")
				d.now = d.now.Add(-10 * day)
				d.must(d.deleteTag("Home"))
			},
			map[int]string{
				31: " | deleted:  needs Home ( #Work) | #Work on 0 | deleted #Home: on 1, 1 return, 1+1 gone",
				41: " | deleted:  | #Work on 0",
			},
		},
		"an entry that was restored and deleted again": {
			func(d *desk) {
				id := d.tagged("", "Work").save.Entry
				d.mustAll(d.deleteTag("Work"), d.Restore(d.Context(), id, d.time()))
				d.now = d.now.Add(10 * day)
				d.must(d.deleteTag("Work"))
			},
			map[int]string{39: " | deleted:  needs Work | deleted #Work: on 1, 1 return, 1+0 gone", 41: " | deleted: "},
		},
	} {
		t.Run(name, func(t *testing.T) {
			for days, want := range test.want {
				d := sitDown(t)
				start := d.now
				test.do(d)
				changed := d.LastChange()
				d.now = start.Add(time.Duration(days) * day)
				for range 2 {
					d.lock()
					d.expectState(fmt.Sprintf("after %d days", days), want)
				}
				if !d.LastChange().Equal(changed) {
					t.Error("cleaning up counted as a change by the writer")
				}
			}
		})
	}
}

// Random changes to tags must leave the same in memory as on the disk, and do what the journal says in advance.
func TestTagsStayConsistent(t *testing.T) {
	const seeds, steps = 4, 150
	for seed := range uint64(seeds) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			random := rand.New(rand.NewPCG(seed, 1))
			d := sitDown(t)
			names := strings.Fields("Work Home Trip Rain")
			for step := range steps {
				tags := d.tags()
				list, deleted := must(d.List(t.Context(), journal.Range{}, nil))(t).Reveal(), must(d.RecentlyDeleted(nil))(t).Reveal()
				var problem error
				action := random.IntN(20)
				switch {
				case action < 5 || len(tags.Tags) == 0 || len(list.Entries) == 0:
					text := []string{"", "text"}[random.IntN(2)]
					d.newEntry().retag(names[random.IntN(4)], names[random.IntN(4)]).write(text)
				case action < 9:
					id := list.Entries[random.IntN(len(list.Entries))].ID
					tab := d.edit(id).write([]string{"", "changed"}[random.IntN(2)])
					tab.save.RemoveTags = d.entry(id).Tags[:random.IntN(len(d.entry(id).Tags)+1)]
					tab.save.Number++
					_, problem = tab.send()
				case action < 10:
					problem = d.Delete(t.Context(), list.Entries[random.IntN(len(list.Entries))].ID, d.time())
				case action < 12:
					chosen := tags.Tags[random.IntN(len(tags.Tags))]
					problem = d.DeleteTag(t.Context(), chosen.ID, d.time())
					if got := must(d.RecentlyDeleted(nil))(t).Reveal().Total; got != deleted.Total+chosen.WithNothingElse {
						t.Errorf("step %d: %d entries went with the tag, not %d", step, got-deleted.Total, chosen.WithNothingElse)
					}
				case action < 13:
					problem = d.MergeTags(t.Context(), tags.Tags[0].ID, tags.Tags[len(tags.Tags)-1].ID, d.time())
					if len(tags.Tags) == 1 && errors.Is(problem, securestore.ErrNotFound) {
						problem = nil
					}
				case action < 15 && len(tags.Deleted) > 0:
					chosen := tags.Deleted[random.IntN(len(tags.Deleted))]
					problem = d.RestoreTag(t.Context(), chosen.ID, d.time())
					if got := must(d.List(t.Context(), journal.Range{}, nil))(t).Reveal().Total; got != list.Total+chosen.Returning {
						t.Errorf("step %d: %d entries returned, not %d", step, got-list.Total, chosen.Returning)
					}
				case action < 16 && len(tags.Deleted) > 0:
					chosen := tags.Deleted[random.IntN(len(tags.Deleted))]
					problem = d.DeleteTagForGood(t.Context(), chosen.ID, d.time())
					if got := must(d.RecentlyDeleted(nil))(t).Reveal().Total; got != deleted.Total-chosen.EntriesGone {
						t.Errorf("step %d: %d entries are gone, not %d", step, deleted.Total-got, chosen.EntriesGone)
					}
				case action < 18 && len(deleted.Entries) > 0:
					problem = d.Restore(t.Context(), deleted.Entries[random.IntN(len(deleted.Entries))].ID, d.time())
				case action < 20:
					if past := must(d.PastVersions(list.Entries[random.IntN(len(list.Entries))].ID))(t).Reveal(); len(past) > 0 {
						problem = d.RestorePastVersion(t.Context(), past[random.IntN(len(past))].ID, d.time())
					}
				}
				if problem != nil {
					t.Fatalf("step %d, action %d: %v", step, action, problem)
				}
				for _, e := range must(d.List(t.Context(), journal.Range{}, nil))(t).Reveal().Entries {
					if e.FirstLine == "" && len(e.Tags) == 0 {
						t.Fatalf("step %d, action %d: an entry is empty", step, action)
					}
				}
				if step%10 == 0 {
					before := d.describe()
					d.lock()
					d.expectState(fmt.Sprintf("step %d, after locking", step), before)
				}
			}
		})
	}
}
