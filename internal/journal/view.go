package journal

import (
	"bytes"
	"cmp"
	"slices"

	"github.com/papito/deerdairy/internal/securestore"
)

// view is what the journal keeps in memory: everything but the texts. Its entries and past versions are replaced, not
// changed.
type view struct {
	entries      map[securestore.ID]*entry
	live         []*entry // all that are not deleted, by entry date, and then by when they were created
	pastVersions map[securestore.ID]*pastVersion
}

type entry struct {
	id securestore.ID
	// revision is the number of the save that last edited, deleted or restored the entry.
	revision int64
	entryRecord
}

type pastVersion struct {
	id securestore.ID
	pastVersionRecord
}

func newView() *view {
	return &view{entries: make(map[securestore.ID]*entry), pastVersions: make(map[securestore.ID]*pastVersion)}
}

func (e *entry) isDeleted() bool { return !e.Deleted.IsZero() }

func compareIDs(a, b securestore.ID) int { return bytes.Compare(a[:], b[:]) }

func compareEntries(a, b *entry) int {
	return cmp.Or(cmp.Compare(a.Date, b.Date), a.Created.Compare(b.Created), compareIDs(a.id, b.id))
}

func (v *view) putEntry(e entry) {
	v.removeEntry(e.id)
	e.Text = ""
	v.entries[e.id] = &e
	if !e.isDeleted() {
		position, _ := slices.BinarySearchFunc(v.live, &e, compareEntries)
		v.live = slices.Insert(v.live, position, &e)
	}
}

func (v *view) removeEntry(id securestore.ID) {
	old := v.entries[id]
	if old != nil && !old.isDeleted() {
		position, _ := slices.BinarySearchFunc(v.live, old, compareEntries)
		v.live = slices.Delete(v.live, position, position+1)
	}
	delete(v.entries, id)
}

func (v *view) putPastVersion(p pastVersion) {
	p.Text = ""
	v.pastVersions[p.id] = &p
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

// on returns the entries of a day in the order in which they were created.
func (v *view) on(day Date) []*entry {
	start, _ := slices.BinarySearchFunc(v.live, day, func(e *entry, day Date) int { return cmp.Compare(e.Date, day) })
	end := start
	for end < len(v.live) && v.live[end].Date == day {
		end++
	}
	return v.live[start:end]
}
