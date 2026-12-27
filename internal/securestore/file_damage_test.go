package securestore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"testing"
	"time"
)

var photo, otherPhoto, thumbnail = ID{7, 1}, ID{7, 2}, ID{8, 1}

const photoSize = 2*pieceSize + 100

// journalWithFiles has two attachments and a replaceable file, all of the same size.
func journalWithFiles(t *testing.T) Paths {
	t.Helper()
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	saveFiles(t, store, time.Time{}, "a photo", "another photo", "a thumbnail")
	save(t, store, referringRecord, "before")
	closeStore(t, store)
	return paths
}

func contentOfFile(id ID) []byte { return append(id[:2:2], sampleContent(photoSize-2)...) }

func saveFiles(t *testing.T, store *Store, changedAt time.Time, photoText, otherText, thumbnailText string) {
	t.Helper()
	files := make(map[ID]*NewFile)
	for _, id := range []ID{photo, otherPhoto, thumbnail} {
		files[id] = writeNewFile(t, store, id, contentOfFile(id))
	}
	if err := store.Update(t.Context(), changedAt, func(tx *Tx) error {
		return errors.Join(tx.PutFile(files[photo], photoText), tx.PutFile(files[otherPhoto], otherText), tx.PutReplaceableFile(files[thumbnail], thumbnailText))
	}); err != nil {
		t.Fatal(err)
	}
}

func copyOf(t *testing.T, paths Paths) Paths {
	t.Helper()
	copied := journalFrom(t, readFile(t, paths.Database))
	if err := os.CopyFS(copied.Attachments, os.DirFS(paths.Attachments)); err != nil {
		t.Fatal(err)
	}
	return copied
}

func pathOf(t *testing.T, paths Paths, id ID) string {
	t.Helper()
	store := openJournal(t, paths, sampleKey)
	defer closeStore(t, store)
	file, err := store.reader().file(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return file.value().stored.path(paths.Attachments)
}

func changeFile(t *testing.T, path string, change func(content []byte) []byte) {
	t.Helper()
	if err := os.WriteFile(path, change(readFile(t, path)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fullCheck returns what a full check finds, as text.
func fullCheck(t *testing.T, store *Store) []string {
	t.Helper()
	var found []Damage
	if err := store.CheckFiles(t.Context(), ID{}, FullSpeed, func(id ID, damage *Damage) {
		if damage == nil {
			return
		}
		if damage.ID != id {
			t.Errorf("damage of %v reported for %v", damage.ID, id)
		}
		found = append(found, *damage)
	}); err != nil {
		t.Fatal(err)
	}
	return describe(found)
}

func TestDamagedFilesAreNamed(t *testing.T) {
	const piece = pieceSize + pieceOverhead
	changeByte := func(position int) func([]byte) []byte {
		return func(content []byte) []byte { content[position] ^= 1; return content }
	}
	paths := journalWithFiles(t)
	other := readFile(t, pathOf(t, paths, otherPhoto))
	for name, test := range map[string]struct {
		change func(content []byte) []byte // nil removes the file
		want   Problem
		hidden bool // found only by reading the file
	}{
		"removed":                      {nil, Missing, false},
		"emptied":                      {func([]byte) []byte { return nil }, Changed, false},
		"one byte shorter":             {func(content []byte) []byte { return content[:len(content)-1] }, Changed, false},
		"one piece shorter":            {func(content []byte) []byte { return content[:2*piece] }, Changed, false},
		"one byte longer":              {func(content []byte) []byte { return append(content, 0) }, Changed, false},
		"a changed nonce":              {changeByte(0), Changed, true},
		"a changed byte in the middle": {changeByte(piece + piece/2), Changed, true},
		"a changed last byte":          {changeByte(2*piece + 100 + pieceOverhead - 1), Changed, true},
		"the content of another file":  {func([]byte) []byte { return other }, Changed, true},
		"one piece of another file":    {func(content []byte) []byte { return slices.Concat(content[:piece], other[piece:]) }, Changed, true},
		"two pieces swapped": {func(content []byte) []byte {
			return slices.Concat(content[piece:2*piece], content[:piece], content[2*piece:])
		}, Changed, true},
		"the first piece repeated":          {func(content []byte) []byte { return slices.Concat(content[:piece], content[:piece], content[2*piece:]) }, Changed, true},
		"everything overwritten with zeros": {func(content []byte) []byte { clear(content); return content }, Changed, true},
	} {
		for _, id := range []ID{photo, thumbnail} {
			t.Run(fmt.Sprintf("%s %x", name, id[:1]), func(t *testing.T) {
				t.Parallel()
				paths := copyOf(t, paths)
				if path := pathOf(t, paths, id); test.change != nil {
					changeFile(t, path, test.change)
				} else if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}

				want := []string{fmt.Sprintf(`file %s 0701 "a photo"`, test.want)}
				atOpening, replaceable := want, []string(nil)
				if id == thumbnail {
					want = []string{fmt.Sprintf(`replaceable file %s 0801 "a thumbnail"`, test.want)}
					atOpening, replaceable = nil, want
				}
				if test.hidden {
					atOpening, replaceable = nil, nil
				}
				store := openJournal(t, paths, sampleKey)
				if got := damageOf(store); !slices.Equal(got, atOpening) {
					t.Errorf("damage %q, want %q", got, atOpening)
				}
				if got := describe(store.ReplaceableDamage()); !slices.Equal(got, replaceable) {
					t.Errorf("replaceable damage %q, want %q", got, replaceable)
				}
				if got := fullCheck(t, store); !slices.Equal(got, want) {
					t.Errorf("a full check found %q, want %q", got, want)
				}
				if got, err := contentOf(store, id); !errors.Is(err, ErrDamaged) || !bytes.HasPrefix(contentOfFile(id), got) {
					t.Errorf("read %d bytes, genuine: %v, %v", len(got), bytes.HasPrefix(contentOfFile(id), got), err)
				}
				checkContent(t, store, otherPhoto, contentOfFile(otherPhoto))

				files := filesOnDisk(t, paths)
				err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.Put(NewID(), "", quoted("")) })
				cleanUpErr := store.RemoveUnusedFiles(t.Context())
				if refused := atOpening != nil; errors.Is(err, ErrDamaged) != refused || errors.Is(cleanUpErr, ErrDamaged) != refused {
					t.Errorf("saving: %v, cleaning up: %v", err, cleanUpErr)
				}
				if got := filesOnDisk(t, paths); !slices.Equal(got, files) {
					t.Errorf("files on disk: %q, want %q", got, files)
				}

				file := writeNewFile(t, store, id, contentOfFile(id))
				save := store.Repair
				if atOpening == nil {
					save = func(ctx context.Context, change func(*Tx) error) error { return store.Update(ctx, time.Time{}, change) }
				}
				if err := save(t.Context(), func(tx *Tx) error { return tx.PutFile(file, "put back") }); err != nil {
					t.Fatal(err)
				}
				for range 2 {
					if damage := slices.Concat(damageOf(store), describe(store.ReplaceableDamage()), fullCheck(t, store)); damage != nil {
						t.Errorf("damage after the repair: %q", damage)
					}
					checkContent(t, store, id, contentOfFile(id))
					if names := filesOnDisk(t, paths); len(names) != 3 {
						t.Errorf("files on disk after the repair: %q", names)
					}
					closeStore(t, store)
					store = openJournal(t, paths, sampleKey)
				}
			})
		}
	}
}

func TestFolderInPlaceOfAFileIsDamage(t *testing.T) {
	paths := journalWithFiles(t)
	path := pathOf(t, paths, photo)
	if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
		t.Fatal(err)
	}
	if got := damageOf(openJournal(t, paths, sampleKey)); !slices.Equal(got, []string{`file changed 0701 "a photo"`}) {
		t.Errorf("got %q", got)
	}
}

func TestDamagedRecordsOfFilesAreNamed(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	saveFiles(t, store, time.Time{}, "an old photo", "another photo", "an old thumbnail")
	closeStore(t, store)
	old := journalFrom(t, readFile(t, paths.Database))
	store = openJournal(t, paths, sampleKey)
	saveFiles(t, store, testTime, "a photo", "another photo", "a thumbnail")
	closeStore(t, store)
	deleted := copyOf(t, paths)
	store = openJournal(t, deleted, sampleKey)
	deleteFile(t, store, photo)
	deleteFile(t, store, thumbnail)
	closeStore(t, store)

	const isDamaged = ` WHERE substr(id, 1, 2) IN (x'0701', x'0801')`
	for name, test := range map[string]struct {
		from              Paths
		change            string
		want, replaceable []string
	}{
		"changed":  {paths, `UPDATE records SET data = x''` + isDamaged, []string{`file changed 0701 "a photo"`}, []string{`replaceable file changed 0801 "a thumbnail"`}},
		"removed":  {paths, `DELETE FROM records` + isDamaged, []string{`file missing 0701 "a photo"`}, []string{`replaceable file missing 0801 "a thumbnail"`}},
		"older":    {paths, `REPLACE INTO records SELECT * FROM old.records` + isDamaged, []string{`file older 0701 "a photo"`}, []string{`replaceable file older 0801 "a thumbnail"`}},
		"put back": {deleted, `INSERT INTO records SELECT * FROM old.records` + isDamaged, []string{`file unexpected 0701 "an old photo"`}, []string{`replaceable file unexpected 0801 "an old thumbnail"`}},
		"changed, and their type is unknown": {paths, `UPDATE records SET data = x''` + isDamaged + `; UPDATE groups SET data = x'' WHERE number IN (7, 8)`,
			[]string{`protected summary changed`, `record changed 0701 ""`, `record changed 0801 ""`}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			paths := copyOf(t, test.from)
			changeDatabase(t, paths, `ATTACH ? AS old; `+test.change, old.Database)
			store := openJournal(t, paths, sampleKey)
			check := func(want, replaceable []string) {
				t.Helper()
				for range 2 {
					if got, gotReplaceable := damageOf(store), describe(store.ReplaceableDamage()); !slices.Equal(got, want) || !slices.Equal(gotReplaceable, replaceable) {
						t.Errorf("got %q and %q, want %q and %q", got, gotReplaceable, want, replaceable)
					}
					closeStore(t, store)
					store = openJournal(t, paths, sampleKey)
				}
			}
			check(test.want, test.replaceable)
			for _, id := range []ID{photo, thumbnail} {
				if _, err := store.OpenFile(id); !errors.Is(err, ErrDamaged) {
					t.Errorf("opening a file with a damaged record: %v", err)
				}
			}
			checkContent(t, store, otherPhoto, contentOfFile(otherPhoto))
			if got := fullCheck(t, store); got != nil {
				t.Errorf("a full check found %q", got)
			}
			if test.replaceable == nil {
				return
			}

			if err := store.Repair(t.Context(), func(tx *Tx) error { return tx.Delete(photo) }); err != nil {
				t.Fatal(err)
			}
			check(nil, test.replaceable)
			if err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.Put(ID{8, 2}, "", quoted("in the same group")) }); err != nil {
				t.Fatal(err)
			}
			check(nil, test.replaceable)
			deleteFile(t, store, thumbnail)
			check(nil, nil)
			if err := store.RemoveUnusedFiles(t.Context()); err != nil {
				t.Fatal(err)
			}
			if names := filesOnDisk(t, paths); len(names) != 1 {
				t.Errorf("files on disk: %q", names)
			}
			checkContent(t, store, otherPhoto, contentOfFile(otherPhoto))
		})
	}
}

// These can only come from a mistake in the program that wrote the journal.
func TestWrongDetailsOfAFileAreDamage(t *testing.T) {
	for name, test := range map[string]struct {
		details          func(stored *storedFile) []byte
		atOpening, later []string
	}{
		"no fields":                   {func(*storedFile) []byte { return []byte(`{}`) }, []string{`file changed 0701 "a photo"`}, nil},
		"a list instead of an object": {func(*storedFile) []byte { return []byte(`[]`) }, []string{`file changed 0701 "a photo"`}, nil},
		"a short key":                 {func(f *storedFile) []byte { f.Key = f.Key[1:]; return nil }, []string{`file changed 0701 "a photo"`}, nil},
		"another checksum":            {func(f *storedFile) []byte { f.Checksum[0]++; return nil }, nil, []string{`file changed 0701 "a photo"`}},
	} {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			store := openJournal(t, paths, sampleKey)
			file := writeNewFile(t, store, photo, contentOfFile(photo))
			if err := store.Update(t.Context(), testTime, func(tx *Tx) error {
				stored := file.value().stored
				if details := test.details(&stored); details != nil {
					return tx.put(photo, typeFile, "a photo", details)
				}
				changed := &NewFile{hide(fileFields{id: photo, stored: stored}), store}
				return tx.PutFile(changed, "a photo")
			}); err != nil {
				t.Fatal(err)
			}
			closeStore(t, store)
			store = openJournal(t, paths, sampleKey)
			if got := damageOf(store); !slices.Equal(got, test.atOpening) {
				t.Errorf("damage %q, want %q", got, test.atOpening)
			}
			if got := fullCheck(t, store); !slices.Equal(got, test.later) {
				t.Errorf("a full check found %q, want %q", got, test.later)
			}
			if _, err := contentOf(store, photo); !errors.Is(err, ErrDamaged) {
				t.Errorf("reading: %v", err)
			}
		})
	}
}

func TestRepairPutsBackAndDropsFiles(t *testing.T) {
	for name, damage := range map[string]func(t *testing.T, paths Paths, path func(ID) string) error{
		"missing": func(_ *testing.T, _ Paths, path func(ID) string) error {
			return errors.Join(os.Remove(path(photo)), os.Remove(path(otherPhoto)))
		},
		"changed": func(_ *testing.T, _ Paths, path func(ID) string) error {
			return errors.Join(os.Truncate(path(photo), 5), os.Truncate(path(otherPhoto), 5))
		},
		"the whole folder is missing": func(_ *testing.T, paths Paths, _ func(ID) string) error { return os.RemoveAll(paths.Attachments) },
		"their records are changed": func(t *testing.T, paths Paths, _ func(ID) string) error {
			changeDatabase(t, paths, `UPDATE records SET data = x'' WHERE substr(id, 1, 1) = x'07'`)
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			paths := journalWithFiles(t)
			if err := damage(t, paths, func(id ID) string { return pathOf(t, paths, id) }); err != nil {
				t.Fatal(err)
			}
			store := openJournal(t, paths, sampleKey)
			before, rows := damageOf(store), recordRows(t, paths)

			file, errOwn := writeNewFile(t, store, photo, contentOfFile(photo)), errors.New("the caller's own error")
			if err := store.Repair(t.Context(), func(tx *Tx) error {
				return errors.Join(tx.PutFile(file, "put back"), tx.Delete(otherPhoto), errOwn)
			}); !errors.Is(err, errOwn) {
				t.Errorf("got %v", err)
			}
			if got := damageOf(store); len(got) != 2 || !slices.Equal(got, before) {
				t.Errorf("damage after a failed repair: %q, want %q", got, before)
			}
			if err := store.Repair(t.Context(), func(tx *Tx) error { return tx.PutFile(file, "put back") }); err != nil {
				t.Fatal(err)
			}
			closeStore(t, store)
			store = openJournal(t, paths, sampleKey)
			damage := store.Damage()
			if len(damage) != 1 || damage[0].Part != PartFile || damage[0].ID != otherPhoto || damage[0].Description() != "another photo" {
				t.Errorf("damage after putting back one: %q", describe(damage))
			}
			if err := store.Repair(t.Context(), func(tx *Tx) error {
				return errors.Join(tx.Delete(otherPhoto), tx.Put(referringRecord, "", quoted("refers to one file less")))
			}); err != nil {
				t.Fatal(err)
			}

			for range 2 {
				if got := damageOf(store); got != nil {
					t.Errorf("damage in the end: %q", got)
				}
				checkContent(t, store, photo, contentOfFile(photo))
				if _, err := store.OpenFile(otherPhoto); !errors.Is(err, ErrNotFound) {
					t.Errorf("reading what was dropped: %v", err)
				}
				closeStore(t, store)
				store = openJournal(t, paths, sampleKey)
			}
			if got := recordRows(t, paths); got[thumbnail] != rows[thumbnail] {
				t.Error("the record of another file changed")
			}
			save(t, store, NewID(), "still works")
		})
	}
}

func TestFullCheckCanBeStoppedAndContinued(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	var files []ID
	for _, first := range []byte{0, 3, 3, 3, 200, 255} {
		id := NewID()
		id[0] = first
		files = append(files, id)
		addFile(t, store, id, sampleContent(10))
	}
	slices.SortFunc(files, ID.compare)

	var last ID
	var checked []ID
	for range files {
		ctx, cancel := context.WithCancel(t.Context())
		if err := store.CheckFiles(ctx, last, FullSpeed, func(id ID, _ *Damage) {
			last = id
			checked = append(checked, id)
			cancel()
		}); !errors.Is(err, context.Canceled) && len(checked) < len(files) {
			t.Errorf("got %v", err)
		}
	}
	if !slices.Equal(checked, files) {
		t.Errorf("checked %v, want %v", checked, files)
	}
	if err := store.CheckFiles(t.Context(), last, FullSpeed, func(id ID, _ *Damage) { t.Errorf("checked %v again", id) }); err != nil {
		t.Error(err)
	}

	addFile(t, store, files[0], sampleContent(3*pieceSize))
	if err := store.CheckFiles(&endingContext{t.Context(), 2}, ID{}, FullSpeed, func(id ID, _ *Damage) { t.Errorf("finished %v", id) }); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped inside a file: %v", err)
	}
	if err := store.CheckFiles(t.Context(), ID{}, FullSpeed, func(ID, *Damage) { closeStore(t, store) }); !errors.Is(err, ErrClosed) {
		t.Errorf("after closing: %v", err)
	}
}

// endingContext ends after Err was called a number of times.
type endingContext struct {
	context.Context
	left int
}

func (c *endingContext) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
}

func TestJournalCanBeChangedDuringAFullCheck(t *testing.T) {
	paths := journalWithFiles(t)
	path := pathOf(t, paths, thumbnail)
	changeFile(t, path, func(content []byte) []byte { content[0] ^= 1; return content })
	store := openJournal(t, paths, sampleKey)
	var checked []ID
	if err := store.CheckFiles(t.Context(), ID{}, FullSpeed, func(id ID, damage *Damage) {
		checked = append(checked, id)
		if id == photo {
			deleteFile(t, store, otherPhoto)
			addFile(t, store, ID{7, 3}, sampleContent(10))
		} else if found := damage != nil; found != (id == thumbnail) {
			t.Errorf("found damage in %v: %v", id, found)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if want := []ID{photo, {7, 3}, thumbnail}; !slices.Equal(checked, want) {
		t.Errorf("checked %v, want %v", checked, want)
	}
	if damage := slices.Concat(store.Damage(), store.ReplaceableDamage()); damage != nil {
		t.Errorf("the check added %q", describe(damage))
	}
	save(t, store, NewID(), "still works")
}

func TestReadingAFileThatShrinks(t *testing.T) {
	paths := journalWithFiles(t)
	path := pathOf(t, paths, photo)
	store := openJournal(t, paths, sampleKey)
	file, err := store.OpenFile(photo)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	if err := os.Truncate(path, pieceSize+pieceOverhead); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(file); !errors.Is(err, ErrDamaged) || !bytes.Equal(got, contentOfFile(photo)[:pieceSize]) {
		t.Errorf("read %d bytes, %v", len(got), err)
	}
}
