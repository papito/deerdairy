package journal

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

// KeepFor is the shortest time that deleted entries and past versions are kept.
const KeepFor = 30 * 24 * time.Hour

// Entry is a whole entry. Methods return it hidden, because it is content.
type Entry struct {
	ID       securestore.ID   `json:"id"`
	Revision int64            `json:"revision"`
	Text     string           `json:"text"`
	Date     Date             `json:"date"`
	Tags     []securestore.ID `json:"tags"`
	// Created and Edited are in the time zone where the writer was.
	Created time.Time `json:"created"`
	Edited  time.Time `json:"edited"`
	// WrittenOnAnotherDay means that the entry date is not the day on which the entry was created.
	WrittenOnAnotherDay bool `json:"writtenOnAnotherDay,omitzero"`
	// Deleted is zero unless the entry is in Recently deleted.
	Deleted time.Time `json:"deleted,omitzero"`
}

// ListedEntry is what a list shows of an entry.
type ListedEntry struct {
	ID        securestore.ID   `json:"id"`
	FirstLine string           `json:"firstLine"`
	Date      Date             `json:"date"`
	Tags      []securestore.ID `json:"tags"`
	Deleted   time.Time        `json:"deleted,omitzero"`
}

type PastVersion struct {
	ID     securestore.ID   `json:"id"`
	Text   string           `json:"text"`
	Tags   []securestore.ID `json:"tags"`
	Edited time.Time        `json:"edited"`
	Kept   time.Time        `json:"kept"` // when it became a past version
}

// Entry returns one entry, which can be in Recently deleted.
func (j *Journal) Entry(id securestore.ID) (none securestore.Hidden[Entry], _ error) {
	if err := j.begin(); err != nil {
		return none, err
	}
	defer j.mu.Unlock()
	found, err := j.read(id)
	if err != nil {
		return none, err
	}
	return securestore.Hide(found), nil
}

// Day returns the entries of a day in the order in which they were created.
func (j *Journal) Day(day Date) (none securestore.Hidden[[]Entry], _ error) {
	if err := j.begin(); err != nil {
		return none, err
	}
	defer j.mu.Unlock()
	entries := []Entry{}
	for _, e := range j.on(day) {
		found, err := j.read(e.id)
		if err != nil {
			return none, err
		}
		entries = append(entries, found)
	}
	return securestore.Hide(entries), nil
}

func (j *Journal) read(id securestore.ID) (Entry, error) {
	e := j.entries[id]
	if e == nil {
		return Entry{}, securestore.ErrNotFound
	}
	found, err := readEntry(j.store.Record(id))
	return Entry{
		ID: id, Revision: e.revision, Text: found.Text, Date: found.Date, Tags: found.Tags, Created: found.Created, Edited: found.Edited,
		WrittenOnAnotherDay: Date(found.Created.Format(time.DateOnly)) != found.Date, Deleted: found.Deleted,
	}, err
}

// RecentlyDeleted lists the deleted entries, the latest first.
func (j *Journal) RecentlyDeleted() (none securestore.Hidden[[]ListedEntry], _ error) {
	if err := j.begin(); err != nil {
		return none, err
	}
	defer j.mu.Unlock()
	entries := []ListedEntry{}
	for id, e := range j.entries {
		if !e.isDeleted() {
			continue
		}
		found, err := readEntry(j.store.Record(id))
		if err != nil {
			return none, err
		}
		entries = append(entries, ListedEntry{id, firstLine(found.Text), found.Date, found.Tags, found.Deleted})
	}
	slices.SortFunc(entries, func(a, b ListedEntry) int { return cmp.Or(b.Deleted.Compare(a.Deleted), compareIDs(a.ID, b.ID)) })
	return securestore.Hide(entries), nil
}

// Delete moves an entry to Recently deleted.
func (j *Journal) Delete(ctx context.Context, id securestore.ID, now time.Time) error {
	return j.setDeleted(ctx, id, now, now.UTC())
}

// Restore brings an entry back from Recently deleted.
func (j *Journal) Restore(ctx context.Context, id securestore.ID, now time.Time) error {
	return j.setDeleted(ctx, id, now, time.Time{})
}

// setDeleted does nothing if the entry is already where it should be, so that a request can be repeated.
func (j *Journal) setDeleted(ctx context.Context, id securestore.ID, now, deleted time.Time) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	return j.update(ctx, now, func(tx *transaction) error {
		found, err := tx.entry(id)
		if err != nil || found.Deleted.IsZero() == deleted.IsZero() {
			return err
		}
		found.Deleted = deleted
		return tx.putEntry(entry{id, tx.Version(), found})
	})
}

// DeleteForGood deletes an entry that is in Recently deleted, and its past versions. If the entry was restored meanwhile, it
// returns securestore.ErrNotFound.
func (j *Journal) DeleteForGood(ctx context.Context, id securestore.ID, now time.Time) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	if e := j.entries[id]; e == nil {
		return nil // this can be a repeated request
	} else if !e.isDeleted() {
		return securestore.ErrNotFound
	}
	return j.update(ctx, now, func(tx *transaction) error {
		if err := tx.deletePastVersions(j.pastVersionsOf(id)); err != nil {
			return err
		}
		return tx.deleteEntry(id)
	})
}

func (tx *transaction) deletePastVersions(versions []*pastVersion) error {
	for _, p := range versions {
		if err := tx.deletePastVersion(p.id); err != nil {
			return err
		}
	}
	return nil
}

// PastVersions returns the past versions of an entry, the latest first.
func (j *Journal) PastVersions(id securestore.ID) (none securestore.Hidden[[]PastVersion], _ error) {
	if err := j.begin(); err != nil {
		return none, err
	}
	defer j.mu.Unlock()
	versions := []PastVersion{}
	for _, p := range j.pastVersionsOf(id) {
		found, err := readPastVersion(j.store.Record(p.id))
		if err != nil {
			return none, err
		}
		versions = append(versions, PastVersion{p.id, found.Text, found.Tags, found.Edited, found.Kept})
	}
	return securestore.Hide(versions), nil
}

// RestorePastVersion makes a past version the current text of its entry, which must not be in Recently deleted. What was there
// becomes a past version too. The time must come from LocalTime.
func (j *Journal) RestorePastVersion(ctx context.Context, id securestore.ID, now time.Time) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	return j.update(ctx, now, func(tx *transaction) error {
		restored, err := tx.pastVersion(id)
		if err != nil {
			return err
		}
		current, err := tx.entry(restored.Entry)
		if err != nil {
			return err
		} else if !current.Deleted.IsZero() {
			return securestore.ErrNotFound
		} else if current.sameAs(restored.written) {
			return nil
		}
		current.WriterNotTold, restored.WriterNotTold = false, false
		if err := tx.putPastVersion(pastVersion{securestore.NewID(), pastVersionRecord{pastVersionKind, restored.Entry, now.UTC(), current.written}}); err != nil {
			return err
		}
		current.written = restored.written
		current.Edited = now
		return tx.putEntry(entry{restored.Entry, tx.Version(), current})
	})
}

// ClearPastVersions deletes the past versions of an entry for good.
func (j *Journal) ClearPastVersions(ctx context.Context, id securestore.ID, now time.Time) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	return j.update(ctx, now, func(tx *transaction) error { return tx.deletePastVersions(j.pastVersionsOf(id)) })
}

// NotYetTold lists where the texts of out-of-date saves were kept, if the writer has not been told yet.
func (j *Journal) NotYetTold() (kept []KeptAt, _ error) {
	if err := j.begin(); err != nil {
		return nil, err
	}
	defer j.mu.Unlock()
	for id, e := range j.entries {
		if e.WriterNotTold {
			kept = append(kept, KeptAt{Entry: id})
		}
	}
	for id, p := range j.pastVersions {
		if p.WriterNotTold {
			kept = append(kept, KeptAt{p.Entry, id})
		}
	}
	return kept, nil
}

// MarkTold notes that the writer has been told about these texts. This does not count as a change by the writer.
func (j *Journal) MarkTold(ctx context.Context, kept []KeptAt) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	return j.update(ctx, time.Time{}, func(tx *transaction) error {
		for _, k := range kept {
			if e, p := j.entries[k.Entry], j.pastVersions[k.PastVersion]; p != nil && p.WriterNotTold {
				found, err := tx.pastVersion(p.id)
				if err != nil {
					return err
				}
				found.WriterNotTold = false
				if err := tx.putPastVersion(pastVersion{p.id, found}); err != nil {
					return err
				}
			} else if k.PastVersion == (securestore.ID{}) && e != nil && e.WriterNotTold {
				found, err := tx.entry(e.id)
				if err != nil {
					return err
				}
				found.WriterNotTold = false
				if err := tx.putEntry(entry{e.id, e.revision, found}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// cleanUp removes what was deleted or replaced at least KeepFor ago. If that fails, it is tried again at the next unlock.
func (j *Journal) cleanUp(ctx context.Context, now time.Time) {
	if j.Damage() != (Damage{}) {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	entries, pastVersions := 0, 0
	err := j.update(ctx, time.Time{}, func(tx *transaction) error {
		waiting := make(map[securestore.ID]bool) // entries with a past version that has to stay
		for id, p := range j.pastVersions {
			if now.Sub(p.Kept) < KeepFor {
				waiting[p.Entry] = true
				continue
			}
			pastVersions++
			if err := tx.deletePastVersion(id); err != nil {
				return err
			}
		}
		for id, e := range j.entries {
			if !e.isDeleted() || now.Sub(e.Deleted) < KeepFor || waiting[id] {
				continue
			}
			entries++
			if err := tx.deleteEntry(id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		slog.Error("could not remove old deleted entries and past versions", "error", err)
	} else if entries+pastVersions > 0 {
		slog.Debug("removed old deleted entries and past versions", "entries", entries, "past versions", pastVersions)
	}
}
