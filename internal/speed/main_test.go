package main

import "testing"

func TestFullSizeJournalStaysWithinTheSpeedLimits(t *testing.T) {
	if testing.Short() {
		t.Skip("saves 60,000 records")
	}
	found, err := measure(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("\n%s", found)
	if found.check > checkLimit || found.save > saveLimit {
		t.Error("checking all records or saving an entry took longer than its limit")
	}
}
