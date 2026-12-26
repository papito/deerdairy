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
	damage := j.store.Damage()
	return j.store.Repair(ctx, func(tx *securestore.Tx) error {
		for _, d := range damage {
			switch d.Part {
			case securestore.PartRecord, securestore.PartFile, securestore.PartOlderKeys:
				if err := tx.Delete(d.ID); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// Duplicate copies the journal as it is, even if it is damaged: see [securestore.Store.Duplicate].
func (j *Journal) Duplicate(ctx context.Context, to securestore.Paths) error {
	return j.store.Duplicate(ctx, to)
}
