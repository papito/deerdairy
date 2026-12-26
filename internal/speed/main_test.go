package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFullSizeJournalStaysWithinTheSpeedLimits(t *testing.T) {
	if testing.Short() {
		t.Skip("saves 60,000 records several times")
	}
	folder := t.TempDir()
	found, err := measure(t.Context(), folder)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("\n%s", found)
	exports := filepath.Join(folder, "storage", exportsFolder)
	exported, _ := filepath.Glob(filepath.Join(exports, "Deer Dairy export *", "*", "*.md"))
	if all, err := os.ReadDir(exports); err != nil || len(all) != 1 || len(exported) != entries {
		t.Errorf("after one whole export and one that was stopped, there are %d folders and %d entries, want 1 and %d: %v", len(all), len(exported), entries, err)
	}
	if found.check.median > checkLimit {
		t.Error("checking all records took longer than its limit")
	}
	// A save mostly waits for the disk. On a shared computer, the disk can stop for a moment after every few flushes, so
	// only their average shows how slow it is.
	if limit := max(saveLimit, 2*flushesPerSave*found.flush.average); found.save.median > limit {
		t.Errorf("saving an entry took longer than %v", limit)
	}
	for _, found := range found.inDays {
		for _, q := range found.questions {
			if q.median > questionLimit {
				t.Errorf("entries %s: %s took longer than %v", found.shape.name, q.name, questionLimit)
			}
		}
	}
}
