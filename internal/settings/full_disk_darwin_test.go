package settings_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/settings"
)

func TestSettingsOnAReallyFullDisk(t *testing.T) {
	folder := disktest.SmallDisk(t, "1m")
	file := settings.Open(folder)
	change(t, file, chosen)
	filler, err := os.Create(filepath.Join(folder, "filler"))
	if err != nil {
		t.Fatal(err)
	}
	for size := 1 << 16; size > 0; {
		if _, err := filler.Write(make([]byte, size)); disk.IsFull(err) {
			size /= 2
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Change(func(changed *settings.Settings) { changed.Port = 1 }); !disk.IsFull(err) {
		t.Errorf("got %v", err)
	}
	check(t, file, chosen, "")

	if err := filler.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filler.Name()); err != nil {
		t.Fatal(err)
	}
	check(t, settings.Open(folder), chosen, "")
	change(t, file, settings.Settings{})
	check(t, settings.Open(folder), settings.Settings{}, "")
}
