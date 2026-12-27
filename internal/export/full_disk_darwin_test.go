package export

import (
	"bytes"
	"testing"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
)

func TestAttachmentThatDoesNotFitOnTheDiskStopsTheExport(t *testing.T) {
	d := sitDown(t)
	d.folder = disktest.SmallDisk(t, "4m")
	before := d.files(d.folder)
	content := make([]byte, 5<<20)
	file, err := d.AddAttachment(t.Context(), "film.mp4", "video/mp4", int64(len(content)), bytes.NewReader(content))
	d.must(err)
	d.writeWith("2026-12-24", "", file.Reveal().ID)
	if exported, err := Write(t.Context(), d.Journal, journal.Range{}, d.folder, d.now); exported.Folder != "" || !disk.IsFull(err) {
		t.Errorf("got %+v and the error %v", exported, err)
	}
	d.expect("the disk", d.files(d.folder), before...)
}
