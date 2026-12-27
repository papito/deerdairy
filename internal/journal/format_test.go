package journal

import (
	"testing"

	"github.com/papito/deerdairy/internal/formattest"
	"github.com/papito/deerdairy/internal/securestore"
)

func TestStoredFieldsAreThoseOfTheContentVersion(t *testing.T) {
	sample := formattest.NewestSample(t)
	if sample.Version != ContentVersion.Number {
		t.Fatalf("the newest sample journal has the content version %d, want %d", sample.Version, ContentVersion.Number)
	}
	stored := formattest.Fields{
		entryKind:       formattest.OfStruct(entryRecord{}),
		pastVersionKind: formattest.OfStruct(pastVersionRecord{}),
		tagKind:         formattest.OfStruct(tagRecord{}),
		settingsKind:    formattest.OfStruct(settingsRecord{}),
		lastBackupKind:  formattest.OfStruct(lastBackupRecord{}),
	}
	formattest.Check(t, stored, sample.Content)
	for kind := range kinds {
		if stored[kind] == nil {
			t.Errorf("this test does not check the fields of %q", kind)
		}
	}

	recoveryKey, err := securestore.ParseRecoveryKey("VT9C-960W-YZZG-D1QQ-NQBC-8KF0-DZ0N")
	if err != nil {
		t.Fatal(err)
	}
	// The sample never changes, so a field cannot be added to the list of an old version unnoticed.
	store, err := securestore.OpenCopy(t.Context(), securestore.Paths{Database: sample.Database, Attachments: t.TempDir()}, recoveryKey, ContentVersion)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	found := make(formattest.Fields)
	for record, err := range store.Records() {
		if err != nil {
			t.Fatal(err)
		}
		if kind, err := kindOf(record); err == nil && kinds[kind] != nil {
			found[kind] = append(found[kind], formattest.OfJSON(t, record.Content())...)
		}
	}
	formattest.Check(t, found, sample.Content)
}
