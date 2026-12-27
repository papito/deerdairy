package app_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

func TestRepairDeletesNoAttachmentThatABackupMayStillHave(t *testing.T) {
	const first = 1001
	duringTheCopy := func(a *testApp, unplug func()) {
		a.t.Cleanup(app.ReplaceMoveFolder(func(from, to string) error {
			unplug()
			return disk.MoveFolder(from, to)
		}))
	}
	afterTheFirst := func(a *testApp, unplug func()) {
		atStep(a.t, func() {
			if files := must(filepath.Glob(filepath.Join(a.folder, "attachments", "*"))); len(files) == 1 && filepath.Ext(files[0]) != ".tmp" {
				unplug()
			}
		})
	}
	for name, test := range map[string]struct {
		unplugAt       func(a *testApp, unplug func())
		inDataFolder   bool // the backups there have all attachments too
		want           error
		left, setAside int // damaged attachments, and copies of the journal
	}{
		"drive disappears while a copy is set aside":         {duringTheCopy, false, backup.ErrAttachmentsGone, 3, 0},
		"drive disappears after the first attachment":        {afterTheFirst, false, backup.ErrAttachmentsGone, 2, 0},
		"drive disappears, but the data folder has all":      {duringTheCopy, true, nil, 0, 1},
		"drive was not connected when the writer chose this": {func(_ *testApp, unplug func()) { unplug() }, false, nil, 0, 1},
	} {
		t.Run(name, func(t *testing.T) {
			a, drive := appWithJournal(t), t.TempDir()
			h := a.unlock()
			ids := make([]securestore.ID, 3)
			for i := range ids {
				ids[i] = a.attach(h, first+i)
			}
			a.saveWith(h, ids...)
			if test.inDataFolder {
				if err := h.BackUp(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if err := errors.Join(a.SetBackupFolder(drive), h.BackUp(t.Context())); err != nil {
				t.Fatal(err)
			}
			a.Lock(app.ReasonLock)
			for i := range ids {
				if err := os.Remove(attachmentWithSize(t, a.folder, first+i)); err != nil {
					t.Fatal(err)
				}
			}
			h = a.unlock()
			copies, unplugged := filepath.Join(drive, "Deer Dairy backups"), false
			test.unplugAt(a, func() {
				if !unplugged {
					unplugged = true
					if err := disk.MoveFolder(copies, copies+" elsewhere"); err != nil {
						t.Error(err)
					}
				}
			})
			if err := h.Repair(t.Context(), false); !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if damage, _ := a.damageOf(h); !unplugged || damage != (journal.Damage{Attachments: test.left}) {
				t.Errorf("the damage is %+v, want %d attachments", damage, test.left)
			}
			if names := must(a.JournalsAside()); len(names) != test.setAside {
				t.Errorf("set aside: %q", names)
			}
			if test.want != nil {
				if err := errors.Join(disk.MoveFolder(copies+" elsewhere", copies), h.Repair(t.Context(), false)); err != nil {
					t.Fatal(err)
				}
			}
			for _, id := range ids {
				if err := a.readAttachment(h, id); (err == nil) != (test.inDataFolder || test.want != nil) {
					t.Errorf("in the end, an attachment: %v", err)
				}
			}
			a.Lock(app.ReasonLock)
		})
	}
}

func TestRepairGoesOnWithoutAnUnreadableCopyOnlyIfTheWriterWantsThat(t *testing.T) {
	const unreadable, count = 1001, 4
	a, drive := appWithJournal(t), t.TempDir()
	h, ids := a.unlock(), make([]securestore.ID, count)
	for i := range ids {
		ids[i] = a.attach(h, unreadable+i)
	}
	a.saveWith(h, ids...)
	if err := errors.Join(a.SetBackupFolder(drive), h.BackUp(t.Context())); err != nil {
		t.Fatal(err)
	}
	a.Lock(app.ReasonLock)
	for i := range ids {
		if err := os.Remove(attachmentWithSize(t, a.folder, unreadable+i)); err != nil {
			t.Fatal(err)
		}
	}
	copied := attachmentWithSize(t, drive, unreadable)
	if err := os.Rename(copied, copied+".online"); err != nil { // as a sync service does
		t.Fatal(err)
	}
	h = a.unlock()
	expect := func(what string, withoutUnreadable bool, want error, left, setAside int) {
		t.Helper()
		if err := h.Repair(t.Context(), withoutUnreadable); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", what, err, want)
		}
		if damage, _ := a.damageOf(h); damage != (journal.Damage{Attachments: left}) {
			t.Errorf("%s: the damage is %+v, want %d attachments", what, damage, left)
		}
		if names := must(a.JournalsAside()); len(names) != setAside {
			t.Errorf("%s: set aside %q", what, names)
		}
	}
	copies := filepath.Join(drive, "Deer Dairy backups")
	unplug := func() error { return disk.MoveFolder(copies, copies+" elsewhere") }
	if err := unplug(); err != nil {
		t.Fatal(err)
	}
	expect("after the drive was unplugged", true, backup.ErrAttachmentsGone, count, 0)
	if err := disk.MoveFolder(copies+" elsewhere", copies); err != nil {
		t.Fatal(err)
	}
	expect("without the choice", false, backup.ErrAttachmentsUnreadable, 1, 0)
	expect("with the choice", true, nil, 0, 1)
	for i, id := range ids {
		if err := a.readAttachment(h, id); (err == nil) != (i > 0) {
			t.Errorf("attachment %d: %v", i, err)
		}
	}
	if _, err := os.Stat(copied + ".online"); err != nil {
		t.Errorf("the unreadable copy: %v", err)
	}
	a.Lock(app.ReasonLock)
}
