package journal_test

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

const jpeg = "\xff\xd8\xff\xe0 "

// photograph adds a photo to the journal. It returns the photo and the name of its file on disk.
func (d *desk) photograph(what string) (id securestore.ID, file string) {
	d.Helper()
	before, content := d.filesOnDisk(), jpeg+what
	id = must(d.AddAttachment(d.Context(), what+".jpg", "", int64(len(content)), strings.NewReader(content)))(d.T).Reveal().ID
	return id, d.newFile(before)
}

// shrink stores a thumbnail and returns the name of its file on disk.
func (d *desk) shrink(photo securestore.ID, what string) (file string) {
	d.Helper()
	before := d.filesOnDisk()
	d.must(d.AddThumbnail(d.Context(), photo, []byte(jpeg+what)))
	return d.newFile(before)
}

func (d *desk) newFile(before []string) string {
	d.Helper()
	added := slices.DeleteFunc(d.filesOnDisk(), func(name string) bool { return slices.Contains(before, name) })
	if len(added) != 1 {
		d.Fatalf("there are %d new files", len(added))
	}
	return added[0]
}

func (d *desk) thumbnailOf(photo securestore.ID) (string, error) {
	return readAll(d.OpenThumbnail(photo))
}

// expectThumbnail compares what the entry says about its only photo with what can be read. An empty content means that there is none.
func (d *desk) expectThumbnail(what string, entry securestore.ID, want string) {
	d.Helper()
	photo := d.entry(entry).Attachments[0]
	got, err := d.thumbnailOf(photo.ID)
	if want == "" && !errors.Is(err, securestore.ErrNotFound) || want != "" && (err != nil || got != jpeg+want) {
		d.Errorf("%s: the thumbnail is %q, %v", what, got, err)
	}
	if !photo.Image || photo.Damaged || photo.Thumbnail != (want != "") {
		d.Errorf("%s: the entry has %+v", what, photo)
	}
}

// expectStored counts everything that is stored for photos and thumbnails, with what is damaged.
func (d *desk) expectStored(what string, want int) {
	d.Helper()
	closeJournal(d.T, d.Journal)
	records := 0
	useStore(d.T, d.paths, func(store *securestore.Store) error {
		for _, err := range store.Files() {
			if err != nil {
				return err
			}
			records++
		}
		if damage := store.ReplaceableDamage(); damage != nil {
			d.Errorf("%s: %d thumbnails are damaged", what, len(damage))
		}
		return nil
	})
	d.open()
	if files := len(d.filesOnDisk()); records != want || files != want {
		d.Errorf("%s: %d records and %d files, want %d of each", what, records, files, want)
	}
}

func TestDamagedThumbnailIsReplacedInAJournalThatStaysOpenForWriting(t *testing.T) {
	for name, damage := range map[string]func(d *desk, file string){
		"missing file": func(d *desk, file string) { d.must(os.Remove(file)) },
		"shorter file": func(d *desk, file string) { d.must(os.Truncate(file, 10)) },
		"damaged record": func(d *desk, _ string) {
			var id securestore.ID
			useStore(d.T, d.paths, func(store *securestore.Store) error {
				for file, err := range store.Files() {
					if err != nil {
						return err
					}
					if file.Replaceable() {
						id = file.ID()
					}
				}
				return nil
			})
			change(d.T, d.paths, fmt.Sprintf(`UPDATE records SET data = x'00' WHERE id = x'%s'`, id))
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			photo, _ := d.photograph("lake")
			tab := d.newEntry()
			tab.attachments(ids(photo), nil)
			entry := tab.save.Entry
			d.expectThumbnail("before", entry, "")
			file := d.shrink(photo, "small lake")
			d.unlockAgain()
			d.expectThumbnail("stored", entry, "small lake")

			closeJournal(t, d.Journal)
			damage(d, file)
			d.open()
			if found := d.Damage(); found != (journal.Damage{}) {
				t.Errorf("the journal is damaged: %+v", found)
			}
			d.expectThumbnail("damaged", entry, "")
			d.edit(entry).write("The journal is open for writing.")
			d.must(d.AddThumbnail(t.Context(), photo, []byte(jpeg+"small lake again")))
			d.expectThumbnail("made again", entry, "small lake again")
			d.unlockAgain()
			d.expectThumbnail("made again, after unlocking", entry, "small lake again")
			d.expectStored("made again", 2)
		})
	}
}

func TestThumbnailsGoWithTheirOriginal(t *testing.T) {
	d := sitDown(t)
	used, _ := d.photograph("used")
	unused, _ := d.photograph("unused")
	other, _ := d.photograph("other")
	tab := d.newEntry()
	tab.attachments(ids(used), nil)
	d.shrink(used, "small")
	d.shrink(unused, "small")
	damaged := d.shrink(other, "small")
	closeJournal(t, d.Journal)
	d.must(os.Remove(damaged))
	d.open()
	d.must(d.RemoveUnusedAttachments(t.Context()))
	d.expectThumbnail("in use", tab.save.Entry, "small")
	d.expectStored("in use", 2)

	closeJournal(t, d.Journal)
	useStore(t, d.paths, func(store *securestore.Store) error { // as after a repair that has deleted the damaged original
		return store.Update(t.Context(), now, func(tx *securestore.Tx) error { return tx.Delete(used) })
	})
	d.open()
	d.must(d.RemoveUnusedAttachments(t.Context()))
	d.expectStored("without an original", 0)
}

func TestThumbnailIsNotAChangeByTheWriter(t *testing.T) {
	d := sitDown(t)
	photo, _ := d.photograph("lake")
	tab := d.newEntry()
	tab.attachments(ids(photo), nil)
	id, changed := tab.save.Entry, d.LastChange()
	revision := d.entry(id).Revision

	done := make(chan error, 2)
	for range 2 { // two tabs
		go func() { done <- d.AddThumbnail(t.Context(), photo, []byte(jpeg+"small")) }()
	}
	d.must(errors.Join(<-done, <-done))
	d.expectThumbnail("from two tabs", id, "small")
	if !d.LastChange().Equal(changed) || d.entry(id).Revision != revision || len(must(d.PastVersions(id))(t).Reveal()) > 0 {
		t.Error("the thumbnail counts as a change")
	}
	d.expectStored("from two tabs", 2)
}

func TestThumbnailsThatAreRefused(t *testing.T) {
	d := sitDown(t)
	photo, _ := d.photograph("lake")
	text := d.attach("shopping.txt")
	entry := d.newEntry().write("text").save.Entry
	expect := func(what string, id securestore.ID, content string, want error) {
		t.Helper()
		before := len(d.filesOnDisk())
		if err := d.AddThumbnail(t.Context(), id, []byte(content)); !errors.Is(err, want) {
			t.Errorf("%s: %v", what, err)
		}
		if files := len(d.filesOnDisk()); files != before {
			t.Errorf("%s: %d files, there were %d", what, files, before)
		}
	}
	expect("for a text file", text, jpeg, securestore.ErrNotFound)
	expect("for nothing", securestore.NewID(), jpeg, securestore.ErrNotFound)
	expect("for an entry", entry, jpeg, securestore.ErrNotFound)
	for _, content := range []string{"", "<svg/>", "GIF89a", "\x00\x00\x00\x18ftypheic", jpeg + strings.Repeat("a", journal.MaxThumbnail)} {
		expect(fmt.Sprintf("%.10q", content), photo, content, journal.ErrNotAThumbnail)
	}

	d.shrink(photo, "small")
	closeJournal(t, d.Journal)
	change(t, d.paths, fmt.Sprintf(`UPDATE records SET data = x'00' WHERE id = x'%s'`, entry))
	d.open()
	expect("in a damaged journal", photo, jpeg, securestore.ErrDamaged)
	if content, err := d.thumbnailOf(photo); err != nil || content != jpeg+"small" {
		t.Errorf("in a damaged journal, the thumbnail is %q, %v", content, err)
	}
}
