package journal

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

// KeepFor is the shortest time that deleted entries, deleted tags and past versions are kept.
const KeepFor = 30 * 24 * time.Hour

// Entry is a whole entry. Methods return it hidden, because it is content.
type Entry struct {
	ID          securestore.ID   `json:"id"`
	Revision    int64            `json:"revision"`
	Text        string           `json:"text"`
	Date        Date             `json:"date"`
	Tags        []securestore.ID `json:"tags"` // without deleted ones
	Attachments []Attachment     `json:"attachments"`
	// Created and Edited are in the time zone where the writer was.
	Created time.Time `json:"created"`
	Edited  time.Time `json:"edited"`
	// WrittenOnAnotherDay means that the entry date is not the day on which the entry was created.
	WrittenOnAnotherDay bool `json:"writtenOnAnotherDay,omitzero"`
	inRecentlyDeleted
}

// inRecentlyDeleted is zero for an entry that is not there.
type inRecentlyDeleted struct {
	Deleted time.Time `json:"deleted,omitzero"`
	Until   time.Time `json:"until,omitzero"` // the entry can be restored at least until then
	// NeededTag is a deleted tag that is restored together with the entry, because the entry has nothing else.
	NeededTag securestore.ID `json:"neededTag,omitzero"`
}

type PastVersion struct {
	ID          securestore.ID   `json:"id"`
	Tags        []securestore.ID `json:"tags"`
	Attachments []Attachment     `json:"attachments"`
	Edited      time.Time        `json:"edited"`
	Kept        time.Time        `json:"kept"`  // when it became a past version
	Until       time.Time        `json:"until"` // it is kept at least until then
	// FromOutdatedTab means that this was never the current text of the entry: it became a past version as soon as it was saved.
	FromOutdatedTab bool `json:"fromOutdatedTab,omitzero"`
	// NeededTag is a deleted tag that is restored together with the past version, because that has nothing else.
	NeededTag securestore.ID `json:"neededTag,omitzero"`
}

// PastVersionText is a past version with its text.
type PastVersionText struct {
	PastVersion
	Text string `json:"text"`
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

func (j *Journal) read(id securestore.ID) (Entry, error) {
	e := j.entries[id]
	if e == nil {
		return Entry{}, securestore.ErrNotFound
	}
	found, err := readEntry(j.store.Record(id))
	return Entry{
		ID: id, Revision: e.revision, Text: found.Text, Date: found.Date, Tags: j.visible(found.Tags), Attachments: j.describeAttachments(found.Attachments),
		Created: found.Created, Edited: found.Edited, WrittenOnAnotherDay: Date(found.Created.Format(time.DateOnly)) != found.Date, inRecentlyDeleted: j.inRecentlyDeleted(e),
	}, err
}

func (v *view) inRecentlyDeleted(e *entry) (none inRecentlyDeleted) {
	if !e.isDeleted() {
		return none
	}
	return inRecentlyDeleted{e.Deleted, e.Deleted.Add(KeepFor), v.neededTagID(e.bare, e.Tags)}
}

// Delete moves an entry to Recently deleted. It does nothing if the entry is already there.
func (j *Journal) Delete(ctx context.Context, id securestore.ID, now time.Time) error {
	return j.setDeleted(ctx, id, now, now.UTC())
}

// Restore brings an entry back from Recently deleted, together with its NeededTag. It does nothing if the entry is not there.
func (j *Journal) Restore(ctx context.Context, id securestore.ID, now time.Time) error {
	return j.setDeleted(ctx, id, now, time.Time{})
}

func (j *Journal) setDeleted(ctx context.Context, id securestore.ID, now, deleted time.Time) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	e := j.entries[id]
	if e == nil {
		return securestore.ErrNotFound
	} else if e.isDeleted() != deleted.IsZero() {
		return nil
	}
	return j.update(ctx, now, func(tx *transaction) error {
		if deleted.IsZero() {
			if err := tx.restoreNeededTag(e.bare, e.Tags); err != nil {
				return err
			}
		}
		found, err := tx.entry(id)
		if err != nil {
			return err
		}
		found.Deleted, found.DeletedWithTag = deleted, false
		return tx.putEntry(id, tx.Version(), found)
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

// PastVersions lists the past versions of an entry, the latest first.
func (j *Journal) PastVersions(id securestore.ID) (none securestore.Hidden[[]PastVersion], _ error) {
	if err := j.begin(); err != nil {
		return none, err
	}
	defer j.mu.Unlock()
	versions := []PastVersion{}
	for _, p := range j.pastVersionsOf(id) {
		versions = append(versions, j.describePastVersion(p))
	}
	return securestore.Hide(versions), nil
}

func (v *view) describePastVersion(p *pastVersion) PastVersion {
	return PastVersion{
		p.id, v.visible(p.Tags), v.describeAttachments(p.Attachments),
		p.Edited, p.Kept, p.Kept.Add(KeepFor), p.Edited.Equal(p.Kept), v.neededTagID(p.bare, p.Tags),
	}
}

func (j *Journal) PastVersion(id securestore.ID) (none securestore.Hidden[PastVersionText], _ error) {
	if err := j.begin(); err != nil {
		return none, err
	}
	defer j.mu.Unlock()
	p := j.pastVersions[id]
	if p == nil {
		return none, securestore.ErrNotFound
	}
	found, err := readPastVersion(j.store.Record(id))
	if err != nil {
		return none, err
	}
	return securestore.Hide(PastVersionText{j.describePastVersion(p), found.Text}), nil
}

// RestorePastVersion makes a past version the current text of its entry, which must not be in Recently deleted. What was there
// becomes a past version too. The NeededTag of the past version is restored. The time must come from LocalTime.
func (j *Journal) RestorePastVersion(ctx context.Context, id securestore.ID, now time.Time) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	p := j.pastVersions[id]
	if p == nil || j.entries[p.Entry] == nil || j.entries[p.Entry].isDeleted() {
		return securestore.ErrNotFound
	}
	return j.update(ctx, now, func(tx *transaction) error {
		if err := tx.restoreNeededTag(p.bare, p.Tags); err != nil {
			return err
		}
		restored, err := tx.pastVersion(id)
		if err != nil {
			return err
		}
		current, err := tx.entry(p.Entry)
		if err != nil || current.sameAs(restored.written) {
			return err
		}
		current.WriterNotTold, restored.WriterNotTold = false, false
		if err := tx.putPastVersion(securestore.NewID(), pastVersionRecord{pastVersionKind, p.Entry, now.UTC(), current.written}); err != nil {
			return err
		}
		current.written = restored.written
		current.Edited = now
		return tx.putEntry(p.Entry, tx.Version(), current)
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
				if err := tx.putPastVersion(p.id, found); err != nil {
					return err
				}
			} else if k.PastVersion == (securestore.ID{}) && e != nil && e.WriterNotTold {
				found, err := tx.entry(e.id)
				if err != nil {
					return err
				}
				found.WriterNotTold = false
				if err := tx.putEntry(e.id, e.revision, found); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// cleanUp removes what was deleted or replaced at least KeepFor ago, except text from an out-of-date tab that the writer has not
// been told about yet. If that fails, it is tried again at the next unlock.
func (j *Journal) cleanUp(ctx context.Context, now time.Time) {
	if j.Damage() != (Damage{}) {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	entries, pastVersions, tags := 0, 0, 0
	err := j.update(ctx, time.Time{}, func(tx *transaction) error {
		waiting := make(map[securestore.ID]bool) // entries with a past version that has to stay
		for id, p := range j.pastVersions {
			if p.WriterNotTold || now.Sub(p.Kept) < KeepFor {
				waiting[p.Entry] = true
				continue
			}
			pastVersions++
			if err := tx.deletePastVersion(id); err != nil {
				return err
			}
		}
		for id, e := range j.entries {
			if !e.isDeleted() || e.WriterNotTold || now.Sub(e.Deleted) < KeepFor || waiting[id] {
				continue
			}
			entries++
			if err := tx.deleteEntry(id); err != nil {
				return err
			}
		}
		for _, t := range slices.SortedFunc(maps.Values(j.tags), func(a, b *tag) int { return a.Deleted.Compare(b.Deleted) }) {
			if !t.isDeleted() || now.Sub(t.Deleted) < KeepFor {
				continue
			}
			// An entry or past version that has to stay may have nothing but this tag.
			if isLast, err := tx.isLastOf(t.id); err != nil {
				return err
			} else if isLast {
				continue
			}
			tags++
			if err := tx.deleteTagForGood(t.id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		slog.Error("could not remove what was deleted or replaced long ago", "error", err)
	} else if entries+pastVersions+tags > 0 {
		slog.Debug("removed what was deleted or replaced long ago", "entries", entries, "past versions", pastVersions, "tags", tags)
	}
}
