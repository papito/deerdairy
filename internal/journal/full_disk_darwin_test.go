package journal_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/securestore"
)

func TestSavingOnAFullDisk(t *testing.T) {
	database, err := empty()
	if err != nil {
		t.Fatal(err)
	}
	folder := disktest.SmallDisk(t, "4m")
	d := sitDownAt(t, journalWith(t, folder, database))
	s := setScene(d)
	free := disktest.Fill(t, folder)
	long := strings.Repeat("a long text ", 50_000)
	for _, tab := range []*tab{s.fresh, s.current, s.late, s.lateForDeleted} {
		if err := s.save(t.Context(), tab, long); !errors.Is(err, securestore.ErrDiskFull) {
			t.Errorf("got %v", err)
		}
		d.expectState("while the disk is full", beforeChange)
	}
	free()
	d.must(s.save(t.Context(), s.current, "third"))
	d.lock()
	d.expectState("afterwards", "third (second, first) | deleted: old (older)")
}
