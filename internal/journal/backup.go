package journal

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

const lastBackupKind = "last backup"

type lastBackupRecord struct {
	Kind string    `json:"kind"`
	Made time.Time `json:"made"`
}

func (j *Journal) learnLastBackup(record securestore.Record) error {
	j.lastBackupID = record.ID()
	var found lastBackupRecord
	if err := json.Unmarshal(record.Content(), &found); err != nil {
		return err
	}
	if found.Made.IsZero() {
		return errNotUnderstood
	}
	j.lastBackup = found.Made
	return nil
}

// LastBackup is when the last good backup was made. It is zero if there was none.
func (j *Journal) LastBackup() time.Time {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.lastBackup
}

// NoteBackup saves when the last good backup was made. This does not count as a change by the writer.
func (j *Journal) NoteBackup(ctx context.Context, made time.Time) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	made = made.UTC().Round(0) // otherwise Go compares times by a clock that can stop while the computer sleeps
	id := cmp.Or(j.lastBackupID, securestore.NewID())
	return j.update(ctx, time.Time{}, func(tx *transaction) error {
		return tx.put(id, lastBackupKind, lastBackupRecord{lastBackupKind, made}, func() {
			j.lastBackup, j.lastBackupID = made, id
		})
	})
}
