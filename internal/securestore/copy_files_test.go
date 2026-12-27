package securestore

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func copyTo(t *testing.T, store *Store, to Paths) (names []ID) {
	t.Helper()
	_, names, err := store.CopyTo(t.Context(), to)
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func newCopy(t *testing.T) Paths {
	t.Helper()
	return Paths{Database: filepath.Join(t.TempDir(), "copy.db"), Attachments: t.TempDir()}
}

func TestEachFileIsCopiedOnceUnlessItsCopyIsIncomplete(t *testing.T) {
	paths, first := journalWithFiles(t), newCopy(t)
	store := openJournal(t, paths, sampleKey)
	names := copyTo(t, store, first)
	whole, cut := filepath.Join(first.Attachments, filepath.Base(pathOf(t, first, photo))), pathOf(t, first, otherPhoto)
	before := must(os.Stat(whole))
	if err := os.Truncate(cut, pieceSize); err != nil {
		t.Fatal(err)
	}

	second := Paths{Database: filepath.Join(t.TempDir(), "copy.db"), Attachments: first.Attachments}
	if again := copyTo(t, store, second); !slices.Equal(again, names) || len(names) != 3 {
		t.Errorf("the copies have the files %v and %v", names, again)
	}
	if after := must(os.Stat(whole)); !os.SameFile(before, after) || !after.ModTime().Equal(before.ModTime()) {
		t.Error("a complete file was copied again")
	}
	for _, copied := range []Paths{first, second} {
		opened := openCopyOf(t, copied, sampleKey)
		for _, id := range []ID{photo, otherPhoto, thumbnail} {
			checkContent(t, opened, id, contentOfFile(id))
		}
	}
	if left := filesOnDisk(t, first); len(left) != 3 {
		t.Errorf("the folder has %q", left)
	}
}

func TestDamagedFileIsNeverCopied(t *testing.T) {
	for name, test := range map[string]struct {
		id   ID
		want error
	}{
		"attachment": {photo, ErrDamaged},
		"thumbnail":  {thumbnail, nil},
	} {
		for problem, change := range map[string]func(path string) error{
			"changed": func(path string) error { return os.WriteFile(path, make([]byte, photoSize+3*pieceOverhead), 0o600) },
			"missing": os.Remove,
		} {
			t.Run(name+" "+problem, func(t *testing.T) {
				paths, to := journalWithFiles(t), newCopy(t)
				damaged := pathOf(t, paths, test.id)
				store := openJournal(t, paths, sampleKey)
				if err := change(damaged); err != nil { // after the journal has checked its files
					t.Fatal(err)
				}
				if _, _, err := store.CopyTo(t.Context(), to); !errors.Is(err, test.want) {
					t.Fatalf("got %v, want %v", err, test.want)
				}
				if left := filesOnDisk(t, to); len(left) != 2 || slices.Contains(left, filepath.Base(damaged)) {
					t.Errorf("copied %q", left)
				}
				if _, err := os.Stat(to.Database); (err == nil) != (test.want == nil) {
					t.Errorf("the database: %v", err)
				}
			})
		}
	}
}

func TestFileThatIsDeletedDuringACopyIsStillCopied(t *testing.T) {
	paths, to := journalWithFiles(t), newCopy(t)
	store := openJournal(t, paths, sampleKey)
	doAtSteps(t, func(step int) {
		if step == 3 { // the new database is made, but no file is copied yet
			deleteFile(t, store, photo)
			if err := store.RemoveUnusedFiles(t.Context()); err != nil {
				t.Error(err)
			}
		}
	})
	copyTo(t, store, to)
	opened := openCopyOf(t, to, sampleKey)
	checkContent(t, opened, photo, contentOfFile(photo))
	if left := filesOnDisk(t, paths); len(left) != 2 {
		t.Errorf("the journal still has %q", left)
	}
}

func TestDamagedFilesAreRecoveredFromIntactCopies(t *testing.T) {
	paths, copied := journalWithFiles(t), newCopy(t)
	store := openJournal(t, paths, sampleKey)
	copyTo(t, store, copied)
	closeStore(t, store)
	if err := errors.Join(os.Truncate(pathOf(t, paths, photo), 5), os.Remove(pathOf(t, paths, otherPhoto))); err != nil {
		t.Fatal(err)
	}
	spoilt := pathOf(t, copied, otherPhoto)
	intact := readFile(t, spoilt)
	changeFile(t, spoilt, func(content []byte) []byte { return make([]byte, len(content)) })

	store = openJournal(t, paths, sampleKey)
	duplicate := duplicateOf(t, store)
	for _, want := range []struct {
		recovered int
		damage    []string
	}{{1, []string{`file missing 0702 "another photo"`}}, {1, nil}, {0, nil}} {
		if recovered, err := store.RecoverFiles(t.Context(), copied.Attachments); err != nil || recovered != want.recovered || !slices.Equal(damageOf(store), want.damage) {
			t.Errorf("recovered %d, %v, damage %q, want %d, %q", recovered, err, damageOf(store), want.recovered, want.damage)
		}
		changeFile(t, spoilt, func([]byte) []byte { return intact })
	}
	save(t, store, intactRecord, "after the repair")
	closeStore(t, store)
	store = openJournal(t, paths, sampleKey)
	for _, id := range []ID{photo, otherPhoto} {
		checkContent(t, store, id, contentOfFile(id))
	}
	if got, want := damageOf(openCopyOf(t, duplicate, sampleKey)), []string{`file changed 0701 "a photo"`, `file missing 0702 "another photo"`}; !slices.Equal(got, want) {
		t.Errorf("damage of the duplicate %q, want %q", got, want)
	}
}

func TestDamageCanBeListedDuringARepair(t *testing.T) {
	const count = 50
	paths, copied := newJournal(t), newCopy(t)
	store := openJournal(t, paths, sampleKey)
	for i := range count {
		id := ID{7, byte(i)}
		file := writeNewFile(t, store, id, []byte("a photo"))
		if err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.PutFile(file, "") }); err != nil {
			t.Fatal(err)
		}
	}
	copyTo(t, store, copied)
	closeStore(t, store)
	if err := os.RemoveAll(paths.Attachments); err != nil {
		t.Fatal(err)
	}
	store = openJournal(t, paths, sampleKey)
	recovered := make(chan error)
	go func() {
		_, err := store.RecoverFiles(t.Context(), copied.Attachments)
		recovered <- err
	}()
	for last := count; ; {
		left := len(store.Damage())
		if left > last {
			t.Errorf("%d files are damaged, and before %d", left, last)
		}
		last = left
		select {
		case err := <-recovered:
			if left := len(store.Damage()); err != nil || left != 0 {
				t.Errorf("%d files are still damaged, %v", left, err)
			}
			return
		default:
		}
	}
}
