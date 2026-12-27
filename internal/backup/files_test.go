package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

const image = "\xff\xd8\xffa photo of the lake"

// addPhoto saves a new entry with a photo and its thumbnail.
func addPhoto(t *testing.T, j *journal.Journal) (entry, photo securestore.ID) {
	t.Helper()
	added, err := j.AddAttachment(t.Context(), "lake.jpg", "", int64(len(image)), strings.NewReader(image))
	if err != nil {
		t.Fatal(err)
	}
	entry, photo = securestore.NewID(), added.Reveal().ID
	_, err = j.Save(t.Context(), journal.Save{Entry: entry, Session: securestore.NewID(), Number: 1, Date: "2026-12-26", AddAttachments: []securestore.ID{photo}}, now)
	if err := errors.Join(err, j.AddThumbnail(t.Context(), photo, []byte(image))); err != nil {
		t.Fatal(err)
	}
	return entry, photo
}

// deletePhoto deletes an entry and its attachments for good.
func deletePhoto(t *testing.T, j *journal.Journal, entry securestore.ID) {
	t.Helper()
	if err := errors.Join(j.Delete(t.Context(), entry, now), j.DeleteForGood(t.Context(), entry, now), j.RemoveUnusedAttachments(t.Context())); err != nil {
		t.Fatal(err)
	}
}

func attachmentsIn(t *testing.T, root string, id securestore.ID) (names []string) {
	t.Helper()
	return everythingIn(t, Backup{Journal: id, root: root}.Paths().Attachments)
}

var longAgo = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

// makeOld makes the files look as if they had been copied to the root long ago.
func makeOld(t *testing.T, root string, id securestore.ID) {
	t.Helper()
	setTimes(t, root, id, longAgo)
}

func setTimes(t *testing.T, root string, id securestore.ID, copied time.Time) {
	t.Helper()
	for _, name := range attachmentsIn(t, root, id) {
		if err := os.Chtimes(filepath.Join(Backup{Journal: id, root: root}.Paths().Attachments, name), copied, copied); err != nil {
			t.Fatal(err)
		}
	}
}

// checkNotCopiedAgain is for files that makeOld has changed.
func checkNotCopiedAgain(t *testing.T, root string, id securestore.ID, files []string) {
	t.Helper()
	for _, name := range files {
		info, err := os.Stat(filepath.Join(Backup{Journal: id, root: root}.Paths().Attachments, name))
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(longAgo) {
			t.Errorf("the file %s was copied again", name)
		}
	}
}

func contentOf(t *testing.T, j *journal.Journal, photo securestore.ID) string {
	t.Helper()
	file, err := j.OpenAttachment(photo)
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(file)
	if err := errors.Join(err, file.Close()); err != nil {
		t.Error(err)
	}
	return string(content)
}

func TestPhotoThatWasDeletedForGoodComesBackFromAnOlderBackup(t *testing.T) {
	j, root := open(t, newJournal(t, t.TempDir())), filepath.Join(t.TempDir(), "backups")
	kept, _ := addPhoto(t, j)
	entry, photo := addPhoto(t, j)
	older, err := Make(t.Context(), j, root, now)
	if err != nil {
		t.Fatal(err)
	}
	makeOld(t, root, j.ID())
	before := attachmentsIn(t, root, j.ID())
	deletePhoto(t, j, entry)
	if _, err := Make(t.Context(), j, root, now.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if after := attachmentsIn(t, root, j.ID()); !slices.Equal(after, before) || len(after) != 4 {
		t.Errorf("after the second backup, there are %d files, and before %d", len(after), len(before))
	}
	checkNotCopiedAgain(t, root, j.ID(), before)

	copied, err := journal.Open(t.Context(), restored(t, older), recoveryKey, now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = copied.Close() }()
	if got := contentOf(t, copied, photo); got != image || copied.Damage() != (journal.Damage{}) {
		t.Errorf("restored %q, damage %+v", got, copied.Damage())
	}
	if _, err := copied.Entry(kept); err != nil {
		t.Error(err)
	}
	thumbnail, err := copied.OpenThumbnail(photo)
	if err != nil {
		t.Fatal(err)
	}
	_ = thumbnail.Close()
}

func restored(t *testing.T, b Backup) securestore.Paths {
	t.Helper()
	to := newPlace(t)
	if err := Restore(t.Context(), b, recoveryKey, to, false); err != nil {
		t.Fatal(err)
	}
	return to
}

func TestBackupWithMissingFilesIsRestoredWithoutThem(t *testing.T) {
	j, root := open(t, newJournal(t, t.TempDir())), filepath.Join(t.TempDir(), "backups")
	_, photo := addPhoto(t, j)
	made, err := Make(t.Context(), j, root, now)
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string]string) // by what they are
	thumbnail, err := j.OpenThumbnail(photo)
	if err != nil {
		t.Fatal(err)
	}
	_ = thumbnail.Close()
	for _, name := range attachmentsIn(t, root, j.ID()) {
		path := filepath.Join(made.Paths().Attachments, name)
		content, err := os.ReadFile(path)
		if err := errors.Join(err, os.Remove(path)); err != nil {
			t.Fatal(err)
		}
		opened, err := journal.Open(t.Context(), restored(t, made), recoveryKey, now)
		if err != nil {
			t.Fatal(err)
		}
		if damage := opened.Damage(); damage.Attachments == 0 {
			files["thumbnail"] = name
			if got := contentOf(t, opened, photo); got != image {
				t.Errorf("without the thumbnail, the photo is %q", got)
			}
		} else if damage == (journal.Damage{Attachments: 1}) {
			files["photo"] = name
		}
		if err := errors.Join(opened.Close(), os.WriteFile(path, content, 0o600)); err != nil {
			t.Error(err)
		}
	}
	if len(files) != 2 {
		t.Errorf("found the files %q", files)
	}
	if err := os.RemoveAll(made.Paths().Attachments); err != nil {
		t.Fatal(err)
	}
	if damage := open(t, restored(t, made)).Damage(); damage != (journal.Damage{Attachments: 1}) {
		t.Errorf("without the folder, the damage is %+v", damage)
	}
}

func TestOnlyFilesThatNoBackupCanNeedAreDeleted(t *testing.T) {
	first, second := securestore.ID{1}, securestore.ID{2}
	const recent, old = "2026-12-24T08-00-00Z", "2026-12-01T08-00-00Z"
	list := func(files ...securestore.ID) string { return string(encodeList(files)) }
	for name, test := range map[string]struct {
		files map[string]string // beside the new backup
		isNew bool              // the attachments were copied just now
		kept  []string
	}{
		"unused":                                    {nil, false, []string{"notes.txt"}},
		"unused, but copied lately":                 {nil, true, []string{first.String(), second.String(), second.String() + ".tmp", "notes.txt"}},
		"used by an older backup":                   {map[string]string{recent + ".db": "", recent + ".files": list(first)}, false, []string{first.String(), "notes.txt"}},
		"used by a backup that is not complete yet": {map[string]string{recent + ".files": list(second)}, false, []string{second.String(), "notes.txt"}},
		"used by a backup that was deleted":         {map[string]string{old + ".files": list(first)}, false, []string{"notes.txt"}},
		"beside a backup without a list":            {map[string]string{recent + ".db": ""}, false, []string{first.String(), second.String(), second.String() + ".tmp", "notes.txt"}},
		"beside a backup with a shortened list": {
			map[string]string{recent + ".db": "", recent + ".files": list(first, second)[:33]}, false,
			[]string{first.String(), second.String(), second.String() + ".tmp", "notes.txt"},
		},
		"beside a backup with a changed list": {
			map[string]string{recent + ".db": "", recent + ".files": strings.Replace(list(first), "01", "02", 1)}, false,
			[]string{first.String(), second.String(), second.String() + ".tmp", "notes.txt"},
		},
		"beside a backup that a sync service has renamed": {
			map[string]string{"." + old + ".db.icloud": "", old + ".files": list(first)}, false,
			[]string{first.String(), second.String(), second.String() + ".tmp", "notes.txt"},
		},
		"beside a backup that a sync service has renamed with its list": {
			map[string]string{old + ".db.online": "", old + ".files.online": ""}, false,
			[]string{first.String(), second.String(), second.String() + ".tmp", "notes.txt"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			j, root := open(t, newJournal(t, t.TempDir())), filepath.Join(t.TempDir(), "backups")
			folder := filepath.Join(root, j.ID().String())
			place(t, folder, "attachments/"+first.String(), "attachments/"+second.String(), "attachments/"+second.String()+".tmp", "attachments/notes.txt")
			if test.isNew {
				setTimes(t, root, j.ID(), now)
			} else {
				makeOld(t, root, j.ID())
			}
			for file, content := range test.files {
				if err := os.WriteFile(filepath.Join(folder, file), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Make(t.Context(), j, root, now); err != nil {
				t.Fatal(err)
			}
			if got := attachmentsIn(t, root, j.ID()); !slices.Equal(got, test.kept) {
				t.Errorf("kept %q, want %q", got, test.kept)
			}
			_, isRenamed := test.files["."+old+".db.icloud"]
			if _, err := os.Stat(filepath.Join(folder, old+".files")); errors.Is(err, os.ErrNotExist) == isRenamed {
				t.Errorf("the list of the older backup: %v", err)
			}
		})
	}
}

// waiting is a context that calls a function each time something starts to wait for its end.
type waiting struct {
	context.Context
	begins func()
}

func (w waiting) Done() <-chan struct{} {
	w.begins()
	return w.Context.Done()
}

func TestDamagedCopiesAreReplacedUnlessTheOriginalIsDamagedToo(t *testing.T) {
	damage := func(t *testing.T, path string) {
		t.Helper()
		if err := os.WriteFile(path, make([]byte, len(image)+28), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const copiedMeanwhile = "missing, until a backup that is being made has copied it"
	for name, test := range map[string]struct {
		prepare         func(t *testing.T, original, copied string)
		want            error
		intact, damaged bool // the copy after the check, and the original
	}{
		"intact":                      {func(*testing.T, string, string) {}, nil, true, false},
		"damaged":                     {func(t *testing.T, _, copied string) { damage(t, copied) }, nil, true, false},
		"missing":                     {func(_ *testing.T, _, copied string) { _ = os.Remove(copied) }, nil, true, false},
		copiedMeanwhile:               {func(_ *testing.T, _, copied string) { _ = os.Remove(copied) }, nil, true, false},
		"damaged, like the original":  {func(t *testing.T, original, copied string) { damage(t, original); damage(t, copied) }, nil, false, true},
		"in a folder that is missing": {func(_ *testing.T, _, copied string) { _ = os.RemoveAll(filepath.Dir(copied)) }, ErrMissing, false, false},
		"damaged, and cannot be replaced": {func(t *testing.T, _, copied string) {
			damage(t, copied)
			disktest.SetRights(t, filepath.Dir(copied), disktest.ReadingOnly)
			t.Cleanup(func() { disktest.SetRights(t, filepath.Dir(copied), disktest.AllRights) })
		}, ErrCopyUnusable, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			paths, root := newJournal(t, t.TempDir()), filepath.Join(t.TempDir(), "backups")
			j := open(t, paths)
			added, err := j.AddAttachment(t.Context(), "lake.jpg", "", int64(len(image)), strings.NewReader(image))
			if err != nil {
				t.Fatal(err)
			}
			made, err := Make(t.Context(), j, root, now)
			if err != nil {
				t.Fatal(err)
			}
			file := attachmentsIn(t, root, j.ID())[0]
			original, copied := filepath.Join(paths.Attachments, file), filepath.Join(made.Paths().Attachments, file)
			before, err := os.ReadFile(copied)
			if err != nil {
				t.Fatal(err)
			}
			test.prepare(t, original, copied)

			ctx := waiting{t.Context(), sync.OnceFunc(func() {
				if name != copiedMeanwhile {
					return
				}
				if err := os.WriteFile(copied, before, 0o600); err != nil {
					t.Error(err)
				}
				makeOld(t, root, j.ID())
			})}
			checked := 0
			err = CheckCopies(ctx, j, root, securestore.ID{}, func(id securestore.ID, damaged bool) {
				checked++
				if id != added.Reveal().ID || damaged != test.damaged {
					t.Errorf("checked %v, damaged: %v", id, damaged)
				}
				if _, err := Make(t.Context(), j, root, now); !damaged && err != nil {
					t.Errorf("a backup during the check: %v", err)
				}
			})
			if !errors.Is(err, test.want) || (checked == 1) != (test.want == nil) {
				t.Errorf("checked %d copies, %v, want %v", checked, err, test.want)
			}
			if after, _ := os.ReadFile(copied); slices.Equal(after, before) != test.intact {
				t.Errorf("the copy is intact: %v", !test.intact)
			}
			if name == copiedMeanwhile {
				checkNotCopiedAgain(t, root, j.ID(), []string{file})
			}
		})
	}
}
