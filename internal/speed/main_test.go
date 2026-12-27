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
	limit := max(saveLimit, 2*flushesPerSave*found.flush.average)
	for _, save := range append(measurements{{"save an entry directly in the storage", found.save}}, found.inUse.saves...) {
		if save.median > limit {
			t.Errorf("%q took longer than %v", save.name, limit)
		}
	}
	// If saves waited for the search index, only the first one would be slow, and the median would not show it.
	if saves := found.inUse.saves[len(found.inUse.saves)-1]; saves.slowest > found.inUse.buildIndex.median/2 {
		t.Error("a save waited until the search index was built")
	}
	if found.inUse.open.median > checkLimit {
		t.Error("opening a journal with attachments took longer than the limit")
	}
	for _, search := range found.inUse.searches {
		if search.median > searchLimit {
			t.Errorf("searching for %s took longer than %v", search.name, searchLimit)
		}
	}
	for _, found := range found.inDays {
		for _, q := range found.questions {
			if q.median > questionLimit {
				t.Errorf("entries %s: %s took longer than %v", found.shape.name, q.name, questionLimit)
			}
		}
	}
}
