package journal

import (
	"cmp"
	"context"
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
	// These are only for a search.
	FirstLineMarks     []Mark   `json:"firstLineMarks,omitempty"`
	Excerpt            Marked   `json:"excerpt,omitzero"`        // around the first match that the first line does not show
	MatchingNames      []Marked `json:"matchingNames,omitempty"` // of attachments, at most three
	OtherMatchingNames int      `json:"otherMatchingNames,omitzero"`
	inRecentlyDeleted
}

type ListPage struct {
	Entries []ListedEntry `json:"entries"`
	Total   int           `json:"total"`         // of the whole list
	Days    int           `json:"days,omitzero"` // with entries in the whole list. Only for a range
	Next    *Position     `json:"next,omitzero"` // missing on the last page
}

// listPage also returns the text of each entry on the page.
func (j *Journal) listPage(list []*entry, compare func(a, b *entry) int, after *Position) (found ListPage, texts []string, err error) {
	found = ListPage{Entries: []ListedEntry{}, Total: len(list)}
	found.Next, err = page(list, compare, after, func(e *entry) (int, error) {
		listed := ListedEntry{ID: e.id, Date: e.Date, Tags: j.visible(e.Tags), Attachments: j.describeAttachments(e.Attachments), inRecentlyDeleted: j.inRecentlyDeleted(e)}
		text := ""
		if !e.bare {
			read, err := readEntry(j.store.Record(e.id))
			if err != nil {
				return 0, err
			}
			text = read.Text
			listed.FirstLine = firstLine(text)
		}
		found.Entries, texts = append(found.Entries, listed), append(texts, text)
		return len(text), nil
	})
	return found, texts, err
}

// Range limits a list of entries. A field that is zero sets no limit.
type Range struct {
	From Date             `json:"from"`
	To   Date             `json:"to"`
	Tags []securestore.ID `json:"tags"` // an entry must have all of them
	// Text is what the writer searches for. Every word must match, and the last one can be the beginning of a longer word. Quotes find
	// an exact phrase. Text without any word sets no limit. Only the first 500 characters count.
	Text securestore.Hidden[string] `json:"text"`
}

// List returns the entries of a range, the newest day first. after is nil, or the Next of the previous page. It needs the search index
// only for a text. It then waits a moment for the latest changes, and returns ErrNotSearchable if they are still missing.
func (j *Journal) List(ctx context.Context, within Range, after *Position) (none securestore.Hidden[ListPage], _ error) {
	wanted := soughtIn(within.Text.Reveal())
	matches, x, err := j.find(ctx, wanted)
	if err != nil {
		return none, err
	}
	found, texts, err := j.list(within, after, matches)
	if err != nil {
		return none, err
	}
	if x != nil {
		if err := x.mark(ctx, wanted, found.Entries, texts); err != nil {
			return none, j.explain(ctx, x, err)
		}
	}
	return securestore.Hide(found), nil
}

func (j *Journal) list(within Range, after *Position, matches func(*entry) bool) (found ListPage, texts []string, err error) {
	if err := j.begin(); err != nil {
		return found, nil, err
	}
	defer j.mu.Unlock()
	var list []*entry
	days := 0
	for rest := j.chosen(within, matches); len(rest) > 0; days++ {
		start, _ := slices.BinarySearchFunc(rest, rest[len(rest)-1].Date, func(e *entry, day Date) int { return cmp.Compare(e.Date, day) })
		list = append(list, rest[start:]...)
		rest = rest[:start]
	}
	newestDayFirst := func(a, b *entry) int { return cmp.Or(cmp.Compare(b.Date, a.Date), compareInDay(a, b)) }
	found, texts, err = j.listPage(list, newestDayFirst, after)
	found.Days = days
	return found, texts, err
}

// chosen needs j.mu. The entries are sorted with compareEntries.
func (j *Journal) chosen(within Range, matches func(*entry) bool) (found []*entry) {
	for _, e := range j.between(within.From, within.To) {
		if j.hasTags(e, within.Tags) && matches(e) {
			found = append(found, e)
		}
	}
	return found
}

// RecentlyDeleted lists the deleted entries, the latest first. after is nil, or the Next of the previous page.
func (j *Journal) RecentlyDeleted(after *Position) (none securestore.Hidden[ListPage], _ error) {
	if err := j.begin(); err != nil {
		return none, err
	}
	defer j.mu.Unlock()
	found, _, err := j.listPage(j.deleted, latestDeletedFirst, after)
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

// Entries goes through the entries of a range, the oldest entry date first. It chooses them at the start, and like List, it can return
// ErrNotSearchable then. The journal can be used meanwhile: each entry is read when its turn comes, even if it does not belong to the
// range anymore, and is left out if it has been deleted by then.
func (j *Journal) Entries(ctx context.Context, within Range) iter.Seq2[securestore.Hidden[TaggedEntry], error] {
	return func(yield func(securestore.Hidden[TaggedEntry], error) bool) {
		var none securestore.Hidden[TaggedEntry]
		chosen, err := j.choose(ctx, within)
		if err != nil {
			yield(none, err)
			return
		}
		for _, e := range chosen {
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

func (j *Journal) choose(ctx context.Context, within Range) ([]*entry, error) {
	matches, _, err := j.find(ctx, soughtIn(within.Text.Reveal()))
	if err != nil {
		return nil, err
	}
	if err := j.begin(); err != nil {
		return nil, err
	}
	defer j.mu.Unlock()
	return j.chosen(within, matches), nil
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
