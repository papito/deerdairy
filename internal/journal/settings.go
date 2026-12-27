package journal

import (
	"context"
	"encoding/json/jsontext"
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
	LockAfterMinutes  int    `json:"lockAfterMinutes"`
	InterfaceFont     string `json:"interfaceFont"`
	WritingFont       string `json:"writingFont"`
	InterfaceTextSize string `json:"interfaceTextSize"`
	WritingTextSize   string `json:"writingTextSize"`
	FirstDayOfWeek    string `json:"firstDayOfWeek"`
	SpellChecker      bool   `json:"spellChecker"` // the browser's own
	Shortcuts         bool   `json:"shortcuts"`    // only those that are a single key
}

// LockAfter is how long the journal stays open while the writer does nothing.
func (s Settings) LockAfter() time.Duration { return time.Duration(s.LockAfterMinutes) * time.Minute }

var (
	defaultSettings = Settings{
		LockAfterMinutes: 10, InterfaceFont: "automatic", WritingFont: "automatic", InterfaceTextSize: "normal", WritingTextSize: "normal",
		FirstDayOfWeek: "automatic", Shortcuts: true,
	}
	lockChoices = []int{5, 10, 30, 60}
	fonts       = []string{"automatic", "humanist", "serif", "old-style", "monospace"}
	textSizes   = []string{"small", "normal", "large", "very large"}
	firstDays   = []string{"automatic", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}
)

// LockChoices are the values that LockAfterMinutes can have.
func LockChoices() []int { return slices.Clone(lockChoices) }

func (s Settings) valid() bool {
	return slices.Contains(lockChoices, s.LockAfterMinutes) &&
		slices.Contains(fonts, s.InterfaceFont) && slices.Contains(fonts, s.WritingFont) &&
		slices.Contains(textSizes, s.InterfaceTextSize) && slices.Contains(textSizes, s.WritingTextSize) &&
		slices.Contains(firstDays, s.FirstDayOfWeek)
}

const settingsKind = "settings"

type settingsRecord struct {
	Kind string `json:"kind"`
	Settings
}

// learnSettings keeps the default of each setting that makes no sense, so that settings never keep the writer out.
func (j *Journal) learnSettings(record securestore.Record) error {
	j.settingsID = record.ID()
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(record.Content(), &fields); err != nil {
		return err
	}
	found, ignored := defaultSettings, 0
	for name, value := range fields {
		next := found
		field, err := json.Marshal(map[string]jsontext.Value{name: value})
		if err == nil {
			err = json.Unmarshal(field, &next)
		}
		// JSON's null would set a field to zero.
		if err != nil || value.Kind() == jsontext.KindNull || !next.valid() {
			ignored++
			continue
		}
		found = next
	}
	if ignored > 0 {
		slog.Info("using the defaults for settings that are not valid", "count", ignored)
	}
	j.settings.Store(&found)
	return nil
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
