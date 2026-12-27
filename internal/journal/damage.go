package journal

import (
	"context"
	"slices"

	"github.com/papito/deerdairy/internal/securestore"
)

// Damage counts what is damaged. While it is not zero, the journal can only be read.
type Damage struct {
	Items, Attachments int
	// Structure means that something else in the journal's files is damaged.
	Structure bool
	// Summary means that items can also be missing or older without being counted. Structure is true then too.
	Summary bool
}

func (j *Journal) Damage() (found Damage) {
	for _, d := range j.store.Damage() {
		switch d.Part {
		case securestore.PartRecord:
			found.Items++
		case securestore.PartFile:
			found.Attachments++
		case securestore.PartSummary:
			found.Structure, found.Summary = true, true
		default:
			found.Structure = true
		}
	}
	return found
}

// DamagedItems says what the items that Damage counts are, as far as that is known.
type DamagedItems struct {
	Entries      []Date `json:"entries,omitzero"` // the entry dates in order. A date is there once for each entry
	PastVersions int    `json:"pastVersions,omitzero"`
	Tags         int    `json:"tags,omitzero"`
	Settings     bool   `json:"settings,omitzero"`
	LastBackup   bool   `json:"lastBackup,omitzero"` // when it was made
	Unknown      int    `json:"unknown,omitzero"`
}

func (j *Journal) DamagedItems() (found DamagedItems) {
	for _, d := range j.store.Damage() {
		if d.Part != securestore.PartRecord {
			continue
		}
		switch description := d.Description(); description {
		case pastVersionKind:
			found.PastVersions++
		case tagKind:
			found.Tags++
		case settingsKind:
			found.Settings = true
		case lastBackupKind:
			found.LastBackup = true
		default:
			if date := Date(description); date.check() == nil {
				found.Entries = append(found.Entries, date)
			} else {
				found.Unknown++
			}
		}
	}
	slices.Sort(found.Entries)
	return found
}

// DropDamaged deletes everything that is damaged for good, and repairs the rest of the journal's files. It changes nothing that is
// intact. After that, the journal can be changed again.
func (j *Journal) DropDamaged(ctx context.Context) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	damage := j.store.Damage()
	return j.commit(func(tx *transaction) error {
		for _, d := range damage {
			switch d.Part {
			case securestore.PartRecord, securestore.PartFile:
				if err := tx.delete(d.ID, func() {
					delete(j.attachments, d.ID)
					for id, e := range j.entries {
						if slices.Contains(e.Attachments, d.ID) {
							j.indexAgain(id) // without the name of the file
						}
					}
				}); err != nil {
					return err
				}
			}
		}
		return nil
	}, func(change func(*securestore.Tx) error) error { return j.store.Repair(ctx, change) })
}

// DamagedAttachments returns the identifiers of the attachments that Damage counts.
func (j *Journal) DamagedAttachments() (ids []securestore.ID) {
	for _, d := range j.store.Damage() {
		if d.Part == securestore.PartFile {
			ids = append(ids, d.ID)
		}
	}
	return ids
}

// CheckDatabase reads everything but the attachments again: see [securestore.Store.CheckDatabase].
func (j *Journal) CheckDatabase(ctx context.Context) error { return j.store.CheckDatabase(ctx) }

// CheckAttachments reads all attachments completely: see [securestore.Store.CheckFiles]. After each, it calls checked with whether it
// is damaged. It also does this for thumbnails, but never says that one is damaged.
func (j *Journal) CheckAttachments(ctx context.Context, after securestore.ID, pace securestore.Pace, checked func(id securestore.ID, damaged bool)) error {
	return j.store.CheckFiles(ctx, after, pace, func(id securestore.ID, d *securestore.Damage) {
		checked(id, d != nil && d.Part == securestore.PartFile)
	})
}

// CheckCopies reads the copies of all attachments in another folder: see [securestore.Store.CheckCopies].
func (j *Journal) CheckCopies(ctx context.Context, folder string, after securestore.ID, checked func(securestore.ID, securestore.Problem) error) error {
	return j.store.CheckCopies(ctx, folder, after, checked)
}

// CopyAgain replaces the damaged or missing copy of an attachment in another folder: see [securestore.Store.CopyAgain].
func (j *Journal) CopyAgain(ctx context.Context, id securestore.ID, folder string) error {
	return j.store.CopyAgain(ctx, id, folder)
}

// RecoverAttachments brings back damaged and missing attachments from a folder with copies of them: see
// [securestore.Store.RecoverFiles].
func (j *Journal) RecoverAttachments(ctx context.Context, folder string) (recovered int, _ error) {
	recovered, err := j.store.RecoverFiles(ctx, folder)
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.view != nil {
		j.learnDamage()
	}
	return recovered, err
}

// Duplicate copies the journal as it is, even if it is damaged: see [securestore.Store.Duplicate].
func (j *Journal) Duplicate(ctx context.Context, to securestore.Paths) error {
	return j.store.Duplicate(ctx, to)
}
