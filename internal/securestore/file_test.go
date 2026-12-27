package securestore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
)

// sampleContent differs in every piece, so that mixed-up pieces are noticed.
func sampleContent(size int) []byte {
	content := make([]byte, size)
	_, _ = rand.NewChaCha8([32]byte{byte(size)}).Read(content)
	return content
}

func writeNewFile(t *testing.T, store *Store, id ID, content []byte) *NewFile {
	t.Helper()
	file, err := store.WriteFile(t.Context(), id, "lake.jpg", "image/jpeg", int64(len(content)), bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func addFile(t *testing.T, store *Store, id ID, content []byte) {
	t.Helper()
	file := writeNewFile(t, store, id, content)
	if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error { return tx.PutFile(file, "a photo") }); err != nil {
		t.Fatal(err)
	}
}

func deleteFile(t *testing.T, store *Store, id ID) {
	t.Helper()
	if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error { return tx.Delete(id) }); err != nil {
		t.Fatal(err)
	}
}

func contentOf(store *Store, id ID) ([]byte, error) {
	file, err := store.OpenFile(id)
	if err != nil {
		return nil, err
	}
	content, err := io.ReadAll(file)
	return content, errors.Join(err, file.Close())
}

func checkContent(t *testing.T, store *Store, id ID, want []byte) {
	t.Helper()
	if got, err := contentOf(store, id); err != nil || !bytes.Equal(got, want) {
		t.Errorf("file %v has %d bytes, want %d, same: %v, %v", id, len(got), len(want), bytes.Equal(got, want), err)
	}
}

// filesOnDisk returns the names of everything in the attachments folder.
func filesOnDisk(t *testing.T, paths Paths) []string {
	t.Helper()
	entries, err := os.ReadDir(paths.Attachments)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestFilesComeBackUnchanged(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	contents := make(map[ID][]byte)
	for _, size := range []int{0, 1, pieceSize - 1, pieceSize, pieceSize + 1, 3*pieceSize + 5} {
		id := NewID()
		contents[id] = sampleContent(size)
		file, err := store.WriteFile(t.Context(), id, fmt.Sprintf("Møte %d.pdf", size), "application/pdf", int64(size), iotest.HalfReader(bytes.NewReader(contents[id])))
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Update(t.Context(), testTime, func(tx *Tx) error {
			put := tx.PutFile
			if size == 1 {
				put = tx.PutReplaceableFile
			}
			return errors.Join(put(file, fmt.Sprint("file ", size)), tx.Put(NewID(), "", quoted(id.String())))
		}); err != nil {
			t.Fatal(err)
		}
	}

	for range 2 {
		found := 0
		for file, err := range store.Files() {
			if err != nil {
				t.Fatal(err)
			}
			found++
			size := len(contents[file.ID()])
			if file.Name() != fmt.Sprintf("Møte %d.pdf", size) || file.Type() != "application/pdf" || file.Size() != int64(size) ||
				file.Description() != fmt.Sprint("file ", size) || file.Replaceable() != (size == 1) {
				t.Errorf("file with %d bytes: %q, %q, %d, %q, %v", size, file.Name(), file.Type(), file.Size(), file.Description(), file.Replaceable())
			}
			checkContent(t, store, file.ID(), contents[file.ID()])
			if _, err := store.Record(file.ID()); !errors.Is(err, ErrNotFound) {
				t.Errorf("read as a record: %v", err)
			}
		}
		if records := len(everything(t, store)) - 1; found != len(contents) || records != len(contents) {
			t.Errorf("%d files and %d records, want %d of each", found, records, len(contents))
		}
		if names := filesOnDisk(t, paths); len(names) != len(contents) {
			t.Errorf("%d files on disk, want %d: %v", len(names), len(contents), names)
		}
		closeStore(t, store)
		store = openJournal(t, paths, sampleKey)
	}
	if _, err := store.OpenFile(NewID()); !errors.Is(err, ErrNotFound) {
		t.Errorf("opening a file that does not exist: %v", err)
	}
}

func TestFileThatCannotBeWrittenLeavesNothing(t *testing.T) {
	errOwn := errors.New("the caller's own error")
	for name, test := range map[string]struct {
		announced int64
		content   io.Reader
		mediaType string
		want      error
	}{
		"shorter than announced":               {101, bytes.NewReader(sampleContent(100)), "", ErrWrongSize},
		"a whole piece shorter":                {2 * pieceSize, bytes.NewReader(sampleContent(pieceSize)), "", ErrWrongSize},
		"empty, but announced as larger":       {1, bytes.NewReader(nil), "", ErrWrongSize},
		"longer than announced":                {99, bytes.NewReader(sampleContent(100)), "", ErrWrongSize},
		"a whole piece longer":                 {pieceSize, bytes.NewReader(sampleContent(2 * pieceSize)), "", ErrWrongSize},
		"announced as empty":                   {0, bytes.NewReader(sampleContent(1)), "", ErrWrongSize},
		"announced with a negative size":       {-1, bytes.NewReader(nil), "", ErrWrongSize},
		"cannot be read after the first piece": {2 * pieceSize, io.MultiReader(bytes.NewReader(sampleContent(pieceSize)), iotest.ErrReader(errOwn)), "", errOwn},
		"fails after the announced size":       {pieceSize, io.MultiReader(bytes.NewReader(sampleContent(pieceSize)), iotest.ErrReader(errOwn)), "", errOwn},
		"type is not text":                     {1, bytes.NewReader(sampleContent(1)), "\xff", errNotJSON},
	} {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			store := openJournal(t, paths, sampleKey)
			if _, err := store.WriteFile(t.Context(), NewID(), "", test.mediaType, test.announced, test.content); !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if names := filesOnDisk(t, paths); names != nil {
				t.Errorf("left %v", names)
			}
		})
	}
}

func TestWritingAFileCanBeStopped(t *testing.T) {
	for name, test := range map[string]struct {
		stop func(t *testing.T, store *Store, cancel context.CancelFunc)
		want error
	}{
		"by the context":         {func(_ *testing.T, _ *Store, cancel context.CancelFunc) { cancel() }, context.Canceled},
		"by closing the journal": {func(t *testing.T, store *Store, _ context.CancelFunc) { closeStore(t, store) }, ErrClosed},
	} {
		for step := range 7 { // before it starts, and after creating, writing three pieces, flushing and renaming the file
			t.Run(fmt.Sprintf("%s at step %d", name, step), func(t *testing.T) {
				paths := newJournal(t)
				store := openJournal(t, paths, sampleKey)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				doAtSteps(t, func(current int) {
					if current == step {
						test.stop(t, store, cancel)
					}
				})
				content := bytes.NewReader(sampleContent(3 * pieceSize))
				file, err := store.WriteFile(ctx, NewID(), "", "", 3*pieceSize, content)
				if err == nil {
					t.Errorf("wrote %v", file)
				} else if !errors.Is(err, test.want) {
					t.Errorf("got %v, want %v", err, test.want)
				}
				if read := int(content.Size()) - content.Len(); read > max(step, 1)*pieceSize {
					t.Errorf("read %d bytes too many", read-max(step, 1)*pieceSize)
				}
				if names := filesOnDisk(t, paths); names != nil {
					t.Errorf("left %v", names)
				}
			})
		}
	}
}

func TestJournalCanBeUsedWhileAFileIsWritten(t *testing.T) {
	paths := newJournal(t)
	store, id, content := openJournal(t, paths, sampleKey), NewID(), sampleContent(2*pieceSize)
	addFile(t, store, id, sampleContent(10))
	parts := 0
	file, err := store.WriteFile(t.Context(), id, "", "", int64(len(content)), readerFunc(func(p []byte) (int, error) {
		save(t, store, ID{byte(parts)}, "written meanwhile")
		checkContent(t, store, id, sampleContent(10))
		if err := store.RemoveUnusedFiles(t.Context()); err != nil {
			t.Error(err)
		}
		n := copy(p[:min(len(p), pieceSize/2)], content[parts*pieceSize/2:])
		parts++
		if n == 0 {
			return 0, io.EOF
		}
		return n, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.PutFile(file, "") }); err != nil {
		t.Fatal(err)
	}
	checkContent(t, store, id, content)
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestNewFileIsUsedOnceOrDiscarded(t *testing.T) {
	paths := newJournal(t)
	store, id, content := openJournal(t, paths, sampleKey), NewID(), sampleContent(100)
	put := func(store *Store, file *NewFile) error {
		return store.Update(t.Context(), testTime, func(tx *Tx) error {
			return errors.Join(tx.Put(ID{1}, "", quoted("refers to the file")), tx.PutFile(file, ""))
		})
	}

	discarded := writeNewFile(t, store, id, content)
	discarded.Discard()
	discarded.Discard()
	if names := filesOnDisk(t, paths); names != nil {
		t.Errorf("left %v", names)
	}
	file := writeNewFile(t, store, id, content)
	for name, err := range map[string]error{
		"a discarded file":          put(store, discarded),
		"a file of another journal": put(openJournal(t, newJournal(t), sampleKey), file),
	} {
		if err == nil {
			t.Errorf("used %s", name)
		}
	}
	if len(everything(t, store)) != 1 {
		t.Error("kept a part of the save")
	}

	errOwn := errors.New("the caller's own error")
	if err := store.Update(t.Context(), testTime, func(tx *Tx) error { return errors.Join(tx.PutFile(file, ""), errOwn) }); !errors.Is(err, errOwn) {
		t.Errorf("got %v", err)
	}
	if err := store.Update(t.Context(), testTime, func(tx *Tx) error {
		return errors.Join(tx.PutFile(file, ""), tx.Delete(id), tx.PutFile(file, ""), tx.PutFile(file, "the last"))
	}); err != nil {
		t.Fatal(err)
	}
	if err := put(store, file); err == nil {
		t.Error("used a file twice")
	}
	file.Discard()
	for _, state := range []string{"after saving", "after opening again"} {
		checkContent(t, store, id, content)
		if names := filesOnDisk(t, paths); len(names) != 1 {
			t.Errorf("%s: files on disk: %v", state, names)
		}
		closeStore(t, store)
		store = openJournal(t, paths, sampleKey)
	}
}

func TestReadingStopsWhenTheJournalCloses(t *testing.T) {
	store, id := openJournal(t, newJournal(t), sampleKey), NewID()
	addFile(t, store, id, sampleContent(2*pieceSize))
	file, err := store.OpenFile(id)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	if _, err := io.ReadFull(file, make([]byte, 100)); err != nil {
		t.Fatal(err)
	}
	closeStore(t, store)
	if n, err := file.Read(make([]byte, 100)); n != 0 || !errors.Is(err, ErrClosed) {
		t.Errorf("read %d bytes, %v", n, err)
	}
}

const largeFile = 500_000_000

// repeated is endless content that can be made and compared without keeping it.
var repeated = sync.OnceValue(func() []byte { return sampleContent(1_000_003) })

func eachPart(offset int64, p []byte, do func(p, content []byte)) {
	for len(p) > 0 {
		content := repeated()[offset%int64(len(repeated())):]
		n := min(len(p), len(content))
		do(p[:n], content[:n])
		p, offset = p[n:], offset+int64(n)
	}
}

func TestLargeFileIsNotHeldInMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("writes 500 MB")
	}
	store, id := openJournal(t, newJournal(t), sampleKey), NewID()
	var memory runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&memory)
	before := memory.HeapAlloc
	checkMemory := func() {
		runtime.ReadMemStats(&memory)
		if used := int64(memory.HeapAlloc) - int64(before); used > 40_000_000 {
			t.Fatalf("uses %d MB of memory", used/1_000_000)
		}
	}

	var written, read int64
	file, err := store.WriteFile(t.Context(), id, "", "", largeFile, io.LimitReader(readerFunc(func(p []byte) (int, error) {
		checkMemory()
		eachPart(written, p, func(p, content []byte) { copy(p, content) })
		written += int64(len(p))
		return len(p), nil
	}), largeFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(t.Context(), testTime, func(tx *Tx) error { return tx.PutFile(file, "") }); err != nil {
		t.Fatal(err)
	}

	stored, err := store.OpenFile(id)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stored.Close() }()
	buffer := make([]byte, 1<<20)
	for {
		n, err := stored.Read(buffer)
		if errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		checkMemory()
		eachPart(read, buffer[:n], func(p, content []byte) {
			if !bytes.Equal(p, content) {
				t.Fatalf("the content differs after byte %d", read)
			}
		})
		read += int64(n)
	}
	if read != largeFile {
		t.Errorf("read %d bytes", read)
	}

	var finished atomic.Bool
	go func() {
		defer finished.Store(true)
		if err := store.CheckFiles(t.Context(), ID{}, FullSpeed, func(_ ID, damage *Damage) {
			if damage != nil {
				t.Errorf("found damage: %s", damage.Problem)
			}
		}); err != nil {
			t.Error(err)
		}
	}()
	saves := 0
	for !finished.Load() {
		save(t, store, NewID(), "written during the check")
		if !finished.Load() {
			saves++
		}
	}
	if saves < 2 {
		t.Errorf("%d saves during the check", saves)
	}
}

// changesOfAFile are all the ways to stop using a file. Each returns the content that the file has afterwards, or nil.
var changesOfAFile = map[string]func(t *testing.T, store *Store, id ID) []byte{
	"deleted": func(t *testing.T, store *Store, id ID) []byte {
		deleteFile(t, store, id)
		return nil
	},
	"replaced": func(t *testing.T, store *Store, id ID) []byte {
		addFile(t, store, id, sampleContent(200))
		return sampleContent(200)
	},
	"replaced by a record": func(t *testing.T, store *Store, id ID) []byte {
		save(t, store, id, "a text")
		return nil
	},
}

func TestFileIsRemovedWhenNothingUsesItAnymore(t *testing.T) {
	for name, change := range changesOfAFile {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			store, id, other := openJournal(t, paths, sampleKey), NewID(), NewID()
			addFile(t, store, id, sampleContent(100))
			addFile(t, store, other, sampleContent(300))
			before := filesOnDisk(t, paths)
			content := change(t, store, id)
			after := filesOnDisk(t, paths)

			want, kept := 1, 0
			if content != nil {
				want = 2
			}
			for _, file := range after {
				if slices.Contains(before, file) {
					kept++
				}
			}
			if len(after) != want || kept != 1 {
				t.Errorf("%d files on disk, %d of them from before", len(after), kept)
			}
			closeStore(t, store)
			store = openJournal(t, paths, sampleKey)
			checkContent(t, store, other, sampleContent(300))
			if content != nil {
				checkContent(t, store, id, content)
			} else if _, err := store.OpenFile(id); !errors.Is(err, ErrNotFound) {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestDeletedOrReplacedFileCanBeReadToItsEnd(t *testing.T) {
	for name, change := range changesOfAFile {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t)
			store, id, content := openJournal(t, paths, sampleKey), NewID(), sampleContent(3*pieceSize)
			addFile(t, store, id, content)
			file, err := store.OpenFile(id)
			if err != nil {
				t.Fatal(err)
			}
			first := make([]byte, 100)
			if _, err := io.ReadFull(file, first); err != nil {
				t.Fatal(err)
			}
			now := change(t, store, id)
			if rest, err := io.ReadAll(file); err != nil || !bytes.Equal(append(first, rest...), content) {
				t.Errorf("read %d bytes, %v", len(first)+len(rest), err)
			}
			if err := file.Close(); err != nil {
				t.Error(err)
			}
			if now != nil {
				checkContent(t, store, id, now)
			}

			// Windows does not remove a file while someone reads it, so it can still be there.
			if err := store.RemoveUnusedFiles(t.Context()); err != nil {
				t.Fatal(err)
			}
			if names := filesOnDisk(t, paths); len(names) != min(len(now), 1) {
				t.Errorf("files on disk: %v", names)
			}
		})
	}
}

func TestOnlyUnusedFilesOfTheStoreAreRemoved(t *testing.T) {
	paths := newJournal(t)
	store, id := openJournal(t, paths, sampleKey), NewID()
	addFile(t, store, id, sampleContent(100))
	closeStore(t, store)
	used := filesOnDisk(t, paths)

	make := func(names ...string) []string {
		for _, name := range names {
			if err := os.WriteFile(filepath.Join(paths.Attachments, name), []byte("content"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return names
	}
	unused, temporary := make(NewID().String(), NewID().String()), make(NewID().String()+temporarySuffix)
	foreign := make(".DS_Store", "notes.txt", "notes.tmp", NewID().String()+" (1)", NewID().String()+".tmp.tmp", "0123456789ABCDEF0123456789ABCDEF")
	for _, name := range []string{NewID().String(), NewID().String() + temporarySuffix} {
		if err := os.Mkdir(filepath.Join(paths.Attachments, name), 0o700); err != nil {
			t.Fatal(err)
		}
		foreign = append(foreign, name)
	}
	check := func(state string, want ...[]string) {
		t.Helper()
		if got, want := filesOnDisk(t, paths), slices.Sorted(slices.Values(slices.Concat(want...))); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", state, got, want)
		}
	}
	check("before", used, unused, temporary, foreign)
	unfinishedCopy := filepath.Join(filepath.Dir(paths.Database), NewID().String()+temporarySuffix)
	if err := errors.Join(os.WriteFile(unfinishedCopy, nil, 0o600), os.WriteFile(unfinishedCopy+"-journal", nil, 0o600)); err != nil {
		t.Fatal(err)
	}

	if _, err := Open(t.Context(), paths, NewRecoveryKey(), newestVersion); !errors.Is(err, ErrWrongSecret) {
		t.Fatal(err)
	}
	check("after a wrong secret", used, unused, temporary, foreign)
	store = openJournal(t, paths, sampleKey)
	check("after opening", used, unused, foreign)
	checkFolder(t, paths)
	waiting := writeNewFile(t, store, NewID(), nil)
	names := []string{waiting.value().stored.File.String()}
	if err := store.RemoveUnusedFiles(t.Context()); err != nil {
		t.Fatal(err)
	}
	check("after cleaning up", used, names, foreign)
	waiting.Discard()
	check("in the end", used, foreign)
	checkContent(t, store, id, sampleContent(100))

	paths = newJournal(t)
	if err := os.Remove(paths.Attachments); err != nil {
		t.Fatal(err)
	}
	if err := openJournal(t, paths, sampleKey).RemoveUnusedFiles(t.Context()); err != nil {
		t.Errorf("without a folder: %v", err)
	}
}

func TestSeveralGoroutinesCanUseFiles(t *testing.T) {
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	var writing, cleaning sync.WaitGroup
	for number := range 4 {
		writing.Go(func() {
			id, content := ID{byte(number)}, sampleContent(number*pieceSize)
			for range 5 {
				addFile(t, store, id, content)
				checkContent(t, store, id, content)
			}
			writeNewFile(t, store, id, content).Discard()
			deleteFile(t, store, id)
		})
	}
	done := make(chan struct{})
	cleaning.Go(func() {
		for {
			select {
			case <-done:
				return
			default:
			}
			if err := store.RemoveUnusedFiles(t.Context()); err != nil {
				t.Error(err)
			}
			if err := store.CheckFiles(t.Context(), ID{}, FullSpeed, func(_ ID, damage *Damage) {
				if damage != nil {
					t.Errorf("found damage: %s", damage.Problem)
				}
			}); err != nil {
				t.Error(err)
			}
		}
	})
	writing.Wait()
	close(done)
	cleaning.Wait()
	if err := store.RemoveUnusedFiles(t.Context()); err != nil {
		t.Error(err)
	}
	if names := filesOnDisk(t, paths); names != nil {
		t.Errorf("left %v", names)
	}
}
