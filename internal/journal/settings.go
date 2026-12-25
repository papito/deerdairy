package journal

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

var ErrInvalidSettings = errors.New("a setting has a value that is not offered")

// Settings holds the settings that are kept in the journal.
type Settings struct {
	LockAfterMinutes int `json:"lockAfterMinutes"`
}

// LockAfter is how long the journal stays open while the writer does nothing.
func (s Settings) LockAfter() time.Duration { return time.Duration(s.LockAfterMinutes) * time.Minute }

var (
	defaultSettings = Settings{LockAfterMinutes: 10}
	lockChoices     = []int{5, 10, 30, 60}
)

// LockChoices are the values that LockAfterMinutes can have.
func LockChoices() []int { return slices.Clone(lockChoices) }

func (s Settings) valid() bool { return slices.Contains(lockChoices, s.LockAfterMinutes) }

const settingsKind = "settings"

type settingsRecord struct {
	Kind string `json:"kind"`
	Settings
}

// readSettings keeps the defaults if the settings make no sense, so that they never keep the writer out.
func (j *Journal) readSettings(record securestore.Record) {
	var found settingsRecord
	if err := json.Unmarshal(record.Content(), &found); err != nil || !found.valid() {
		slog.Info("using default settings, because those in the journal are not valid", "error", err)
	} else {
		j.settings.Store(&found.Settings)
	}
}

func (j *Journal) Settings() Settings { return *j.settings.Load() }

// ChangeSettings saves what the function changes. This does not count as a change by the writer.
func (j *Journal) ChangeSettings(ctx context.Context, change func(*Settings)) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	changed := j.Settings()
	if change(&changed); !changed.valid() {
		return ErrInvalidSettings
	}
	id := j.settingsID
	if id == (securestore.ID{}) {
		id = securestore.NewID()
	}
	return j.update(ctx, time.Time{}, func(tx *transaction) error {
		return tx.put(id, settingsKind, settingsRecord{settingsKind, changed}, func() {
			j.settings.Store(&changed)
			j.settingsID = id
		})
	})
}
