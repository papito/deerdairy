package main

import "testing"

func TestFullSizeJournalStaysWithinTheSpeedLimits(t *testing.T) {
	if testing.Short() {
		t.Skip("saves 60,000 records several times")
	}
	found, err := measure(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("\n%s", found)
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
