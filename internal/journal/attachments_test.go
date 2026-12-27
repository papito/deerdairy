package journal_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// attach adds a file whose content is its name to the journal, but not to an entry.
func (d *desk) attach(name string) securestore.ID {
	d.Helper()
	added := must(d.AddAttachment(d.Context(), name, "text/plain", int64(len(name)), strings.NewReader(name)))(d.T).Reveal()
	if added.Name != name || added.Type != "text/plain" || added.Size != int64(len(name)) {
		d.Errorf("added %+v", added)
	}
	return added.ID
}

func (tab *tab) attachments(add, remove []securestore.ID) journal.Saved {
	tab.desk.Helper()
	tab.save.Number++
	tab.save.AddAttachments, tab.save.RemoveAttachments = add, remove
	saved := must(tab.send())(tab.desk.T)
	tab.save.AddAttachments, tab.save.RemoveAttachments = nil, nil
	return saved
}

func ids(ids ...securestore.ID) []securestore.ID { return ids }

// unlockAgain also deletes unused attachments, as the app does when it unlocks the journal.
func (d *desk) unlockAgain() {
	d.Helper()
	d.lock()
	d.must(d.RemoveUnusedAttachments(d.Context()))
}

func (d *desk) contentOf(id securestore.ID) (string, error) { return readAll(d.OpenAttachment(id)) }

func readAll(file *securestore.FileReader, err error) (string, error) {
	if err != nil {
		return "", err
	}
	content, err := io.ReadAll(file)
	return string(content), errors.Join(err, file.Close())
}

func (d *desk) expectAttachments(what string, got []journal.Attachment, want ...string) {
	d.Helper()
	var names []string
	for _, a := range got {
		names = append(names, a.Name)
		if content, err := d.contentOf(a.ID); err != nil || content != a.Name || a.Damaged {
			d.Errorf("%s: %q has the content %q, damaged: %v, %v", what, a.Name, content, a.Damaged, err)
		}
	}
	d.expect(what, names, want...)
}

func (d *desk) filesOnDisk() []string {
	d.Helper()
	return must(filepath.Glob(filepath.Join(d.paths.Attachments, "*")))(d.T)
}

func TestPastVersionsKeepTheirAttachments(t *testing.T) {
	d := sitDown(t)
	photo, list := d.attach("lake.jpg"), d.attach("shopping.txt")
	tab := d.newEntry()
	if saved := tab.attachments(ids(photo, list, photo), nil); saved.Revision == 0 || len(saved.Attachments) != 2 {
		t.Fatalf("saving an entry with only attachments: %+v", saved)
	}
	id := tab.save.Entry
	d.edit(id).attachments(nil, ids(photo))
	d.unlockAgain()
	d.expectAttachments("the entry", d.entry(id).Attachments, "shopping.txt")
	past := must(d.PastVersions(id))(t).Reveal()
	if len(past) != 1 {
		t.Fatalf("there are %d past versions", len(past))
	}
	d.expectAttachments("the past version", past[0].Attachments, "lake.jpg", "shopping.txt")

	d.must(d.RestorePastVersion(t.Context(), past[0].ID, d.time()))
	d.unlockAgain()
	d.expectAttachments("the entry with its past version", d.entry(id).Attachments, "lake.jpg", "shopping.txt")
	d.expectAttachments("the list", must(d.List(t.Context(), journal.Range{}, nil))(t).Reveal().Entries[0].Attachments, "lake.jpg", "shopping.txt")

	late := d.edit(id)
	d.edit(id).write("newer")
	saved := late.attachments(ids(d.attach("hill.jpg")), nil)
	d.unlockAgain()
	kept := must(d.PastVersion(saved.Kept.PastVersion))(t).Reveal()
	d.expectAttachments("the past version from an out-of-date tab", kept.Attachments, "lake.jpg", "shopping.txt", "hill.jpg")
	d.expectAttachments("the entry that is newer", d.entry(id).Attachments, "lake.jpg", "shopping.txt")
}

func TestSharedAttachmentStaysUntilItsLastUseIsGone(t *testing.T) {
	d := sitDown(t)
	photo := d.attach("lake.jpg")
	unused := d.attach("unused.jpg")
	one, two := d.newEntry(), d.newEntry()
	one.attachments(ids(photo), nil)
	two.attachments(ids(photo), nil)
	const known, unknown = "commonmark-0.31.2", "commonmark-0.99"
	for _, step := range []struct {
		name   string
		change func() error
		gone   bool
	}{
		{"used by two entries", func() error { return nil }, false},
		{"used by an entry and a past version", func() error { d.edit(two.save.Entry).attachments(nil, ids(photo)); return nil }, false},
		{"used by an entry", func() error { return d.DeleteForGood(t.Context(), two.save.Entry, d.time()) }, false},
		{"used by an entry that cannot be understood", func() error { d.changeRecord(one.save.Entry, known, unknown); return nil }, false},
		{"used by a deleted entry", func() error {
			d.changeRecord(one.save.Entry, unknown, known)
			return d.Delete(t.Context(), one.save.Entry, d.time())
		}, false},
		{"not used anymore", func() error { return d.DeleteForGood(t.Context(), one.save.Entry, d.time()) }, true},
	} {
		d.must(step.change())
		for _, id := range ids(photo, unused) {
			if _, err := d.contentOf(id); err != nil {
				t.Errorf("%s, before the next unlock: %v", step.name, err)
			}
		}
		closeJournal(t, d.Journal)
		useStore(t, d.paths, func(store *securestore.Store) error { // as if the app had stopped before it could save the record
			_, err := store.WriteFile(t.Context(), securestore.NewID(), "", "", 0, strings.NewReader(""))
			return err
		})
		d.open()
		d.must(d.RemoveUnusedAttachments(t.Context()))
		_, err := d.contentOf(photo)
		if gone := errors.Is(err, securestore.ErrNotFound); gone != step.gone || !gone && err != nil {
			t.Errorf("%s: %v", step.name, err)
		}
		if files, want := len(d.filesOnDisk()), map[bool]int{false: 1, true: 0}[step.gone]; files != want {
			t.Errorf("%s: %d files, want %d", step.name, files, want)
		}
		unused = d.attach("unused.jpg")
	}
}

func TestDamagedAttachmentsStayInTheirEntry(t *testing.T) {
	d := sitDown(t)
	missing := d.attach("missing.jpg")
	missingFile := d.filesOnDisk()[0]
	damaged, intact, ofDamagedEntry := d.attach("damaged.jpg"), d.attach("intact.jpg"), d.attach("of a damaged entry.jpg")
	other := d.newEntry()
	other.attachments(ids(ofDamagedEntry), nil)
	tab := d.newEntry()
	tab.attachments(ids(missing, damaged, intact), nil)
	damagedImage := "![](attachments/" + damaged.String() + ".jpg)"
	tab.write(damagedImage)
	closeJournal(t, d.Journal)
	d.must(os.Remove(missingFile))
	change(t, d.paths, fmt.Sprintf(`UPDATE records SET data = x'00' WHERE id IN (x'%s', x'%s')`, damaged, other.save.Entry))

	d.open()
	expect := func(want ...journal.Attachment) {
		t.Helper()
		got := d.entry(tab.save.Entry).Attachments
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("the entry has %+v, want %+v", got, want)
		}
	}
	fine := journal.Attachment{ID: intact, Name: "intact.jpg", Type: "text/plain", Size: 10}
	d.must(d.RemoveUnusedAttachments(t.Context()))
	expect(journal.Attachment{ID: missing, Name: "missing.jpg", Type: "text/plain", Size: 11, Damaged: true}, journal.Attachment{ID: damaged, Damaged: true}, fine)
	if _, err := d.contentOf(missing); !errors.Is(err, securestore.ErrDamaged) {
		t.Errorf("reading the missing file: %v", err)
	}
	if _, err := d.contentOf(ofDamagedEntry); err != nil {
		t.Errorf("reading the attachment of the damaged entry: %v", err)
	}

	d.keepIndex(t.Context())
	d.expectFound("missing.jpg", tab.save.Entry)
	d.must(d.DropDamaged(t.Context()))
	d.expectFound("missing.jpg")
	d.unlockAgain()
	expect(journal.Attachment{ID: missing, Damaged: true}, journal.Attachment{ID: damaged, Damaged: true}, fine)
	if files := len(d.filesOnDisk()); files != 1 {
		t.Errorf("%d files are left", files)
	}
	d.edit(tab.save.Entry).write(damagedImage+" is damaged").write("").attachments(nil, ids(missing, damaged))
	expect(fine)
}

func TestImageInTheTextIsAlwaysAnAttachmentOfItsEntry(t *testing.T) {
	d := sitDown(t)
	photo, other := d.attach("lake.jpg"), d.attach("hill.jpg")
	image := func(id securestore.ID) string {
		return "The lake\n\n> ![a \\] lake](<attachments/" + id.String() + ".jpg> 'title')"
	}
	expect := func(what string, id securestore.ID, text string, want ...string) {
		t.Helper()
		found := d.entry(id)
		d.expectAttachments(what, found.Attachments, want...)
		if found.Text != text {
			t.Errorf("%s has the text %q", what, found.Text)
		}
	}
	tab := d.newEntry().write(image(photo))
	id := tab.save.Entry
	expect("the entry", id, image(photo), "lake.jpg")
	tab.attachments(nil, ids(photo))
	tab.write("![lake]\n\n[lake]: attachments/" + photo.String() + ".jpg")
	tab.write(image(photo))
	d.edit(id).attachments(nil, ids(photo))
	tab.attachments(ids(other), nil)
	expect("the entry with a file below the text", id, image(photo), "lake.jpg", "hill.jpg")

	d.edit(id).write(image(other)).attachments(nil, ids(photo))
	copied := d.newEntry().write(image(photo)).save.Entry
	d.unlockAgain()
	expect("the entry without the first image", id, image(other), "hill.jpg")
	expect("the entry with a copied image", copied, image(photo), "lake.jpg")
	past := must(d.PastVersions(id))(t).Reveal()
	d.must(d.RestorePastVersion(t.Context(), past[0].ID, d.time()))
	expect("the restored entry", id, image(photo), "lake.jpg", "hill.jpg")

	late := d.edit(copied)
	d.edit(copied).write("without an image").attachments(nil, ids(photo))
	kept := must(d.PastVersion(late.writeTooLate(image(other)).PastVersion))(t).Reveal()
	d.expectAttachments("the text from an out-of-date tab", kept.Attachments, "hill.jpg")

	gone := d.attach("gone.jpg")
	d.unlockAgain()
	if _, err := d.contentOf(gone); !errors.Is(err, securestore.ErrNotFound) {
		t.Fatalf("reading the image that is gone: %v", err)
	}
	expectGone := func(what, text string, attachments []journal.Attachment) {
		t.Helper()
		if want := []journal.Attachment{{ID: gone, Damaged: true}}; text != image(gone) || !slices.Equal(attachments, want) {
			t.Errorf("%s has the text %q and the attachments %+v, want %+v", what, text, attachments, want)
		}
	}
	tab = d.newEntry().write("one")
	id = tab.save.Entry
	late = d.edit(id)
	tab.write(image(gone))
	expectGone("the entry with an image that is gone", d.entry(id).Text, d.entry(id).Attachments)
	kept = must(d.PastVersion(late.writeTooLate(image(gone)).PastVersion))(t).Reveal()
	expectGone("the text from an out-of-date tab with an image that is gone", kept.Text, kept.Attachments)
	tab.write("without the image").attachments(nil, ids(gone))
	d.expectAttachments("the entry without the image that is gone", d.entry(id).Attachments)
	d.must(d.RestorePastVersion(t.Context(), kept.ID, d.time()))
	d.edit(id).write(image(gone) + " and more").write(image(gone))
	expectGone("the restored entry with an image that is gone", d.entry(id).Text, d.entry(id).Attachments)
}

func TestRemovalOfUnusedAttachmentsWithAnUnknownResult(t *testing.T) {
	for saved, want := range map[bool][]string{true: nil, false: {"lake.jpg"}} {
		t.Run(fmt.Sprintf("saved: %v", saved), func(t *testing.T) {
			d := sitDown(t)
			photo := d.attach("lake.jpg")
			d.lock()
			letRead := failAtTheEnd(t, d.paths, saved)
			if err := d.RemoveUnusedAttachments(t.Context()); !errors.Is(err, securestore.ErrUnsure) {
				t.Errorf("got %v", err)
			}
			letRead()
			tab := d.newEntry().write("text")
			tab.attachments(ids(photo), nil)
			d.unlockAgain()
			d.expectAttachments("the entry", d.entry(tab.save.Entry).Attachments, want...)
		})
	}
}
