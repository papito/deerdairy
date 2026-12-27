package journal

import (
	"bytes"
	"cmp"
	"slices"

	"github.com/papito/deerdairy/internal/securestore"
)

// view is what the journal keeps in memory: everything but the texts. What it points to is replaced, not changed.
type view struct {
	entries      map[securestore.ID]*entry
	live         []*entry // sorted with compareEntries
	deleted      []*entry // sorted with latestDeletedFirst
	pastVersions map[securestore.ID]*pastVersion
	tags         map[securestore.ID]*tag
	attachments  map[securestore.ID]*Attachment
	thumbnails   map[securestore.ID][]thumbnail // by their original
	// notUnderstood has the content of the records that were ignored.
	notUnderstood []string
}

type entry struct {
	id securestore.ID
	// revision is the number of the save that last edited, deleted or restored the entry.
	revision int64
	bare     bool // see [written.isBare]
	entryRecord
}

type pastVersion struct {
	id   securestore.ID
	bare bool
	pastVersionRecord
}

type tag struct {
	id  securestore.ID
	key string // see nameKey
	tagRecord
}

func newView() *view {
	return &view{
		entries: make(map[securestore.ID]*entry), pastVersions: make(map[securestore.ID]*pastVersion), tags: make(map[securestore.ID]*tag),
		attachments: make(map[securestore.ID]*Attachment), thumbnails: make(map[securestore.ID][]thumbnail),
	}
}

func newEntry(id securestore.ID, revision int64, record entryRecord) *entry {
	e := &entry{id, revision, record.isBare(), record}
	e.Text = ""
	return e
}

func newPastVersion(id securestore.ID, record pastVersionRecord) *pastVersion {
	p := &pastVersion{id, record.isBare(), record}
	p.Text = ""
	return p
}

func newTag(id securestore.ID, record tagRecord) *tag { return &tag{id, nameKey(record.Name), record} }

func (e *entry) isDeleted() bool { return !e.Deleted.IsZero() }

func (t *tag) isDeleted() bool { return !t.Deleted.IsZero() }

func compareIDs(a, b securestore.ID) int { return bytes.Compare(a[:], b[:]) }

// compareEntries orders entries by day, and those of a day by when they were created.
func compareEntries(a, b *entry) int {
	return cmp.Or(cmp.Compare(a.Date, b.Date), compareInDay(a, b))
}

func compareInDay(a, b *entry) int {
	return cmp.Or(a.Created.Compare(b.Created), compareIDs(a.id, b.id))
}

func latestDeletedFirst(a, b *entry) int {
	return cmp.Or(b.Deleted.Compare(a.Deleted), compareEntries(b, a))
}

// listOf returns the list that an entry belongs to, and how it is sorted.
func (v *view) listOf(e *entry) (list *[]*entry, compare func(a, b *entry) int) {
	if e.isDeleted() {
		return &v.deleted, latestDeletedFirst
	}
	return &v.live, compareEntries
}

func (v *view) putEntry(e *entry) {
	list, compare := v.listOf(e)
	if old := v.entries[e.id]; old != nil && old.isDeleted() == e.isDeleted() && compare(old, e) == 0 {
		position, _ := slices.BinarySearchFunc(*list, old, compare)
		(*list)[position], v.entries[e.id] = e, e
		return
	}
	v.removeEntry(e.id)
	v.entries[e.id] = e
	position, _ := slices.BinarySearchFunc(*list, e, compare)
	*list = slices.Insert(*list, position, e)
}

func (v *view) removeEntry(id securestore.ID) {
	if old := v.entries[id]; old != nil {
		list, compare := v.listOf(old)
		position, _ := slices.BinarySearchFunc(*list, old, compare)
		*list = slices.Delete(*list, position, position+1)
		delete(v.entries, id)
	}
}

// pastVersionsOf returns the newest first.
func (v *view) pastVersionsOf(entry securestore.ID) (found []*pastVersion) {
	for _, p := range v.pastVersions {
		if p.Entry == entry {
			found = append(found, p)
		}
	}
	slices.SortFunc(found, func(a, b *pastVersion) int { return cmp.Or(b.Kept.Compare(a.Kept), compareIDs(a.id, b.id)) })
	return found
}

// between returns the entries from one day to another, both included, sorted with compareEntries. An empty date means no limit.
func (v *view) between(from, to Date) []*entry {
	start, _ := slices.BinarySearchFunc(v.live, from, func(e *entry, day Date) int { return cmp.Compare(e.Date, day) })
	found := v.live[start:]
	if to != "" {
		end, _ := slices.BinarySearchFunc(found, to, func(e *entry, day Date) int {
			if e.Date <= day {
				return -1
			}
			return 1
		})
		found = found[:end]
	}
	return found
}

// isVisible is false for a deleted tag and for an unknown one. Entries keep such tags, but never show them.
func (v *view) isVisible(id securestore.ID) bool {
	t := v.tags[id]
	return t != nil && !t.isDeleted()
}

func (v *view) hasTags(e *entry, tags []securestore.ID) bool {
	for _, id := range tags {
		if !slices.Contains(e.Tags, id) || !v.isVisible(id) {
			return false
		}
	}
	return true
}

func (v *view) visible(tags []securestore.ID) []securestore.ID {
	found := make([]securestore.ID, 0, len(tags))
	for _, id := range tags {
		if v.isVisible(id) {
			found = append(found, id)
		}
	}
	return found
}

// neededTag returns the tag that has to be restored too, because something would be empty without it. If several were deleted,
// the one deleted last is enough, because the others may have been merged into it.
func (v *view) neededTag(bare bool, tags []securestore.ID) (needed *tag) {
	if !bare {
		return nil
	}
	for _, id := range tags {
		t := v.tags[id]
		if t == nil {
			continue
		} else if !t.isDeleted() {
			return nil
		} else if needed == nil || t.Deleted.After(needed.Deleted) {
			needed = t
		}
	}
	return needed
}

func (v *view) neededTagID(bare bool, tags []securestore.ID) securestore.ID {
	if t := v.neededTag(bare, tags); t != nil {
		return t.id
	}
	return securestore.ID{}
}
