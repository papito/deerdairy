package journal

import (
	"cmp"
	"iter"
	"slices"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

// One answer has at most this many entries, and ends after the entry whose text goes over pageText.
const (
	pageEntries = 100
	pageText    = 256 << 10 // bytes
)

// Position is the place of an entry in a list. It still works after the entry has been changed or deleted.
type Position struct {
	Entry   securestore.ID `json:"entry"`
	Date    Date           `json:"date"`
	Created time.Time      `json:"created"`
	Deleted time.Time      `json:"deleted,omitzero"`
}

// page calls add for each entry that comes after a position, until the answer is full. add returns the size of the text. The
// list must be sorted with compare. next is nil after the last entry.
func page(list []*entry, compare func(a, b *entry) int, after *Position, add func(*entry) (int, error)) (next *Position, _ error) {
	start := 0
	if after != nil {
		last := &entry{id: after.Entry, entryRecord: entryRecord{Date: after.Date, Created: after.Created, Deleted: after.Deleted}}
		var found bool
		if start, found = slices.BinarySearchFunc(list, last, compare); found {
			start++
		}
	}
	size := 0
	for i, e := range list[start:] {
		added, err := add(e)
		if err != nil {
			return nil, err
		}
		if size += added; size >= pageText || i+1 == pageEntries {
			if start+i+1 == len(list) {
				return nil, nil
			}
			return &Position{e.id, e.Date, e.Created, e.Deleted}, nil
		}
	}
	return nil, nil
}

type DayPage struct {
	Entries []Entry   `json:"entries"`
	Total   int       `json:"total"`         // of the whole day
	Next    *Position `json:"next,omitzero"` // missing on the last page
	// The nearest days that have entries. If there is none, the field is missing.
	PreviousDay Date `json:"previousDay,omitzero"`
	NextDay     Date `json:"nextDay,omitzero"`
}

// Day returns the entries of a day in the order in which they were created. after is nil, or the Next of the previous page.
func (j *Journal) Day(day Date, after *Position) (none securestore.Hidden[DayPage], _ error) {
	if err := j.begin(); err != nil {
		return none, err
	}
	defer j.mu.Unlock()
	list := j.between(day, day)
	found := DayPage{Entries: []Entry{}, Total: len(list)}
	end := len(j.between("", day))
	if end > len(list) {
		found.PreviousDay = j.live[end-len(list)-1].Date
	}
	if end < len(j.live) {
		found.NextDay = j.live[end].Date
	}
	var err error
	found.Next, err = page(list, compareEntries, after, func(e *entry) (int, error) {
		read, err := j.read(e.id)
		found.Entries = append(found.Entries, read)
		return len(read.Text), err
	})
	if err != nil {
		return none, err
	}
	return securestore.Hide(found), nil
}

// ListedEntry is what a list shows of an entry.
type ListedEntry struct {
	ID          securestore.ID   `json:"id"`
	FirstLine   string           `json:"firstLine"`
	Date        Date             `json:"date"`
	Tags        []securestore.ID `json:"tags"` // without deleted ones
	Attachments []Attachment     `json:"attachments"`
	inRecentlyDeleted
}

type ListPage struct {
	Entries []ListedEntry `json:"entries"`
	Total   int           `json:"total"`         // of the whole list
	Days    int           `json:"days,omitzero"` // with entries in the whole list. Only for a range
	Next    *Position     `json:"next,omitzero"` // missing on the last page
}

func (j *Journal) listPage(list []*entry, compare func(a, b *entry) int, after *Position) (found ListPage, err error) {
	found = ListPage{Entries: []ListedEntry{}, Total: len(list)}
	found.Next, err = page(list, compare, after, func(e *entry) (int, error) {
		listed := ListedEntry{ID: e.id, Date: e.Date, Tags: j.visible(e.Tags), Attachments: j.describeAttachments(e.Attachments), inRecentlyDeleted: j.inRecentlyDeleted(e)}
		size := 0
		if !e.bare {
			read, err := readEntry(j.store.Record(e.id))
			if err != nil {
				return 0, err
			}
			listed.FirstLine, size = firstLine(read.Text), len(read.Text)
		}
		found.Entries = append(found.Entries, listed)
		return size, nil
	})
	return found, err
}

// Range limits a list of entries. A field that is zero sets no limit.
type Range struct {
	From Date           `json:"from"`
	To   Date           `json:"to"`
	Tag  securestore.ID `json:"tag"`
}

// List returns the entries of a range, the newest day first. after is nil, or the Next of the previous page.
func (j *Journal) List(within Range, after *Position) (none securestore.Hidden[ListPage], _ error) {
	if err := j.begin(); err != nil {
		return none, err
	}
	defer j.mu.Unlock()
	var list []*entry
	days := 0
	for rest := j.between(within.From, within.To); len(rest) > 0; {
		start, _ := slices.BinarySearchFunc(rest, rest[len(rest)-1].Date, func(e *entry, day Date) int { return cmp.Compare(e.Date, day) })
		before := len(list)
		for _, e := range rest[start:] {
			if within.Tag == (securestore.ID{}) || j.isVisible(within.Tag) && slices.Contains(e.Tags, within.Tag) {
				list = append(list, e)
			}
		}
		if len(list) > before {
			days++
		}
		rest = rest[:start]
	}
	newestDayFirst := func(a, b *entry) int { return cmp.Or(cmp.Compare(b.Date, a.Date), compareInDay(a, b)) }
	found, err := j.listPage(list, newestDayFirst, after)
	if err != nil {
		return none, err
	}
	found.Days = days
	return securestore.Hide(found), nil
}

// RecentlyDeleted lists the deleted entries, the latest first. after is nil, or the Next of the previous page.
func (j *Journal) RecentlyDeleted(after *Position) (none securestore.Hidden[ListPage], _ error) {
	if err := j.begin(); err != nil {
		return none, err
	}
	defer j.mu.Unlock()
	found, err := j.listPage(j.deleted, latestDeletedFirst, after)
	if err != nil {
		return none, err
	}
	return securestore.Hide(found), nil
}

// DaySummary is what the calendar shows of a day.
type DaySummary struct {
	Date    Date             `json:"date"`
	Entries int              `json:"entries"`
	Tags    []securestore.ID `json:"tags"` // of all its entries, without deleted ones
}

// Days returns only the days that have entries.
func (j *Journal) Days(from, to Date) (none securestore.Hidden[[]DaySummary], _ error) {
	if err := j.begin(); err != nil {
		return none, err
	}
	defer j.mu.Unlock()
	days := []DaySummary{}
	var seen map[securestore.ID]bool
	for _, e := range j.between(from, to) {
		if len(days) == 0 || days[len(days)-1].Date != e.Date {
			days, seen = append(days, DaySummary{Date: e.Date, Tags: []securestore.ID{}}), make(map[securestore.ID]bool)
		}
		day := &days[len(days)-1]
		day.Entries++
		for _, id := range e.Tags {
			if !seen[id] && j.isVisible(id) {
				day.Tags = append(day.Tags, id)
			}
			seen[id] = true
		}
	}
	return securestore.Hide(days), nil
}

// TaggedEntry is an entry with the looks of its tags, in the order of Tags.
type TaggedEntry struct {
	Entry
	Looks []Look
}

// Entries goes through the entries that are outside Recently deleted when it is called, the oldest entry date first. The journal
// can be used meanwhile: each entry is read when its turn comes, and is left out if it has been deleted by then.
func (j *Journal) Entries() iter.Seq2[securestore.Hidden[TaggedEntry], error] {
	return func(yield func(securestore.Hidden[TaggedEntry], error) bool) {
		var none securestore.Hidden[TaggedEntry]
		if err := j.begin(); err != nil {
			yield(none, err)
			return
		}
		live := slices.Clone(j.live)
		j.mu.Unlock()
		for _, e := range live {
			found, isThere, err := j.tagged(e.id)
			if err != nil {
				yield(none, err)
				return
			}
			if isThere && !yield(securestore.Hide(found), nil) {
				return
			}
		}
	}
}

func (j *Journal) tagged(id securestore.ID) (found TaggedEntry, isThere bool, err error) {
	if err := j.begin(); err != nil {
		return found, false, err
	}
	defer j.mu.Unlock()
	if e := j.entries[id]; e == nil || e.isDeleted() {
		return found, false, nil
	}
	found.Entry, err = j.read(id)
	for _, tag := range found.Tags {
		found.Looks = append(found.Looks, j.tags[tag].Look)
	}
	return found, true, err
}
