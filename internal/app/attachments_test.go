package app_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// attach adds a file of the given size, which is not used by an entry yet.
func (a *testApp) attach(h *app.Handle, size int) (id securestore.ID) {
	a.t.Helper()
	if err := h.Use(a.t.Context(), func(ctx context.Context, j *journal.Journal) error {
		added, err := j.AddAttachment(ctx, "lake.jpg", "image/jpeg", int64(size), strings.NewReader(strings.Repeat("x", size)))
		id = added.Reveal().ID
		return err
	}); err != nil {
		a.t.Fatal(err)
	}
	return id
}

func (a *testApp) saveWith(h *app.Handle, attachments ...securestore.ID) {
	a.t.Helper()
	if err := h.Use(a.t.Context(), func(ctx context.Context, j *journal.Journal) error {
		saved, err := j.Save(ctx, journal.Save{Entry: securestore.NewID(), Session: securestore.NewID(), Number: 1, Date: "2026-12-26", AddAttachments: attachments}, a.now())
		if len(saved.Attachments) != len(attachments) {
			a.t.Errorf("saved %d attachments, want %d", len(saved.Attachments), len(attachments))
		}
		return err
	}); err != nil {
		a.t.Fatal(err)
	}
}

func (a *testApp) readAttachment(h *app.Handle, id securestore.ID) error {
	return h.Use(a.t.Context(), func(_ context.Context, j *journal.Journal) error {
		file, err := j.OpenAttachment(id)
		if err != nil {
			return err
		}
		_, err = io.Copy(io.Discard, file)
		return errors.Join(err, file.Close())
	})
}

// attachmentWithSize returns the path of the encrypted file of an attachment with this size in a folder, or nothing if there is none.
func attachmentWithSize(t *testing.T, folder string, size int) string {
	t.Helper()
	for name, content := range filesIn(t, folder) {
		if len(content) == size+28 && filepath.Base(filepath.Dir(name)) == "attachments" {
			return filepath.Join(folder, name)
		}
	}
	return ""
}

func TestRepairBringsBackAttachmentsThatABackupStillHas(t *testing.T) {
	const onDrive, inDataFolder, nowhere = 1001, 1002, 1003
	a, drive := appWithJournal(t), t.TempDir()
	h, ids := a.unlock(), make(map[int]securestore.ID)
	for _, size := range []int{onDrive, inDataFolder, nowhere} {
		ids[size] = a.attach(h, size)
	}
	a.saveWith(h, ids[onDrive], ids[inDataFolder], ids[nowhere])
	if err := errors.Join(h.BackUp(t.Context()), a.SetBackupFolder(drive), h.BackUp(t.Context())); err != nil {
		t.Fatal(err)
	}
	a.Lock(app.ReasonLock)
	for _, lost := range []string{
		attachmentWithSize(t, a.folder, onDrive), attachmentWithSize(t, a.folder, inDataFolder), attachmentWithSize(t, a.folder, nowhere),
		attachmentWithSize(t, drive, inDataFolder), attachmentWithSize(t, drive, nowhere),
		attachmentWithSize(t, a.backupRoot(), onDrive), attachmentWithSize(t, a.backupRoot(), nowhere),
	} {
		if err := os.Truncate(lost, 5); err != nil {
			t.Fatal(err)
		}
	}

	h = a.unlock()
	if damage, _ := a.damageOf(h); damage != (journal.Damage{Attachments: 3}) {
		t.Fatalf("the damage is %+v", damage)
	}
	if err := h.Repair(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	a.writeEntry(h)
	a.Lock(app.ReasonLock)
	h = a.unlock()
	if damage, entries := a.damageOf(h); damage != (journal.Damage{}) || entries != 2 {
		t.Errorf("after the repair, the damage is %+v, with %d entries", damage, entries)
	}
	for size, want := range map[int]error{onDrive: nil, inDataFolder: nil, nowhere: securestore.ErrNotFound} {
		if err := a.readAttachment(h, ids[size]); !errors.Is(err, want) {
			t.Errorf("the attachment with %d bytes: %v, want %v", size, err, want)
		}
	}
	a.Lock(app.ReasonLock)
}

func TestPhotoThatIsDeletedAfterARepairIsInNoBackup(t *testing.T) {
	const lost, deleted = 1001, 1002
	a := appWithJournal(t)
	h := a.unlock()
	a.saveWith(h, a.attach(h, lost), a.attach(h, deleted))
	a.Lock(app.ReasonLock)
	if err := os.Remove(attachmentWithSize(t, a.folder, lost)); err != nil {
		t.Fatal(err)
	}
	h = a.unlock()
	if err := errors.Join(h.Repair(t.Context(), false), h.BackUp(t.Context())); err != nil {
		t.Fatal(err)
	}
	a.deleteEntries(h)
	if err := h.DeleteOlderCopies(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := attachmentWithSize(t, a.data(), deleted); left != "" {
		t.Errorf("left %s", left)
	}
	a.Lock(app.ReasonLock)
}

func TestDeletedPhotoIsInNoBackupOrCopyOfTheJournal(t *testing.T) {
	const deleted, notSavedYet = 1001, 1002
	a, drive := appWithJournal(t), t.TempDir()
	h := a.unlock()
	a.saveWith(h, a.attach(h, deleted))
	if err := errors.Join(h.BackUp(t.Context()), a.SetBackupFolder(drive), h.BackUp(t.Context())); err != nil {
		t.Fatal(err)
	}
	a.Lock(app.ReasonLock)
	a.change(time.Hour)
	h, err := a.Restore(t.Context(), must(a.BackupsIn(drive))[0], recoveryKey, false) // sets the journal aside
	if err != nil {
		t.Fatal(err)
	}
	a.deleteEntries(h)
	unsaved := a.attach(h, notSavedYet)
	for _, folder := range []string{a.data(), drive} {
		if attachmentWithSize(t, folder, deleted) == "" {
			t.Fatal("the photo was not copied")
		}
	}

	if err := h.DeleteOlderCopies(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{a.data(), drive} {
		if left := attachmentWithSize(t, folder, deleted); left != "" {
			t.Errorf("left %s", left)
		}
	}
	a.saveWith(h, unsaved)
	if err := a.readAttachment(h, unsaved); err != nil {
		t.Error(err)
	}
	a.Lock(app.ReasonLock)
}

func TestUnusedAttachmentIsDeletedAtTheNextUnlockButNotSoonAfterARepair(t *testing.T) {
	afterRepair := func(a *testApp) *app.Handle {
		a.damage("one entry")
		h := a.unlock()
		if err := h.Repair(a.t.Context(), false); err != nil {
			a.t.Fatal(err)
		}
		return h
	}
	for name, test := range map[string]struct {
		prepare func(a *testApp) *app.Handle
		wait    time.Duration
		gone    bool
	}{
		"without a repair":                 {(*testApp).unlock, 0, true},
		"right after a repair":             {afterRepair, 0, false},
		"almost 30 days after a repair":    {afterRepair, journal.KeepFor - time.Hour, false},
		"more than 30 days after a repair": {afterRepair, journal.KeepFor + 25*time.Hour, true},
		"with another journal set aside": {func(a *testApp) *app.Handle {
			a.setAside()
			return must(a.CreateJournal(a.t.Context(), chosen, &recoveryKey))
		}, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			a := appWithJournal(t)
			id := a.attach(test.prepare(a), 5)
			a.Lock(app.ReasonLock)
			a.change(test.wait)
			err := a.readAttachment(a.unlock(), id)
			if gone := errors.Is(err, securestore.ErrNotFound); gone != test.gone || !gone && err != nil {
				t.Errorf("gone: %v, %v", gone, err)
			}
			a.Lock(app.ReasonLock)
		})
	}
}
