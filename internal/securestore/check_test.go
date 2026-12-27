package securestore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// contextAsked calls a function each time a check asks whether to go on, which it does before each piece of a file.
type contextAsked struct {
	context.Context
	asked func()
}

func (c contextAsked) Err() error {
	c.asked()
	return c.Context.Err()
}

func TestSaveDoesNotWaitForACheck(t *testing.T) {
	paths, copied := journalWithFiles(t), newCopy(t)
	store := openJournal(t, paths, sampleKey)
	copyTo(t, store, copied)
	for name, check := range map[string]func(ctx context.Context) error{
		"of the files": func(ctx context.Context) error {
			return store.CheckFiles(ctx, ID{}, Gently, func(ID, *Damage) {})
		},
		"of the copies": func(ctx context.Context) error {
			return store.CheckCopies(ctx, copied.Attachments, ID{}, func(ID, Problem) error { return nil })
		},
	} {
		t.Run(name, func(t *testing.T) {
			asked := 0
			stoppable, stop := context.WithCancel(t.Context())
			defer stop()
			ctx := contextAsked{stoppable, func() {
				asked++
				saved := make(chan struct{})
				go func() {
					defer close(saved)
					save(t, store, NewID(), "written meanwhile")
				}()
				select {
				case <-saved:
				case <-time.After(20 * time.Second):
					t.Error("the save is still waiting")
					stop()
				}
			}}
			if err := check(ctx); err != nil || asked < 6 { // two files with three pieces each
				t.Errorf("read %d pieces, %v", asked, err)
			}
		})
	}
}

func TestGentleCheckRestsMostOfTheTime(t *testing.T) {
	paths := journalWithFiles(t)
	synctest.Test(t, func(t *testing.T) {
		store := openJournal(t, paths, sampleKey)
		defer closeStore(t, store)
		for pace, share := range map[Pace]time.Duration{FullSpeed: 1, Gently: 5} {
			var worked time.Duration
			ctx, start := contextAsked{t.Context(), func() {
				time.Sleep(10 * time.Millisecond) // as if reading took this long
				worked += 10 * time.Millisecond
			}}, time.Now()
			if err := store.CheckFiles(ctx, ID{}, pace, func(ID, *Damage) {}); err != nil {
				t.Fatal(err)
			}
			// The last look at each of the three files finds its end, and needs no rest.
			if took, want := time.Since(start), share*worked; took > want || took < want-3*share*10*time.Millisecond {
				t.Errorf("reading for %v took %v, want about %v", worked, took, want)
			}
		}
	})
}

func TestDamagedCopiesAreFoundAndReplaced(t *testing.T) {
	paths, copied := journalWithFiles(t), newCopy(t)
	store := openJournal(t, paths, sampleKey)
	copyTo(t, store, copied)
	changed, missing, spoilt := pathOf(t, copied, photo), pathOf(t, copied, otherPhoto), pathOf(t, copied, thumbnail)
	spoil := func(path string) {
		changeFile(t, path, func(content []byte) []byte { content[len(content)/2] ^= 1; return content })
	}
	spoil(changed)
	spoil(spoilt)
	if err := os.Remove(missing); err != nil {
		t.Fatal(err)
	}
	check := func(after ID) (found map[ID]Problem) {
		t.Helper()
		found = make(map[ID]Problem)
		if err := store.CheckCopies(t.Context(), copied.Attachments, after, func(id ID, problem Problem) error { found[id] = problem; return nil }); err != nil {
			t.Error(err)
		}
		return found
	}
	if found := check(ID{}); len(found) != 2 || found[photo] != Changed || found[otherPhoto] != Missing {
		t.Errorf("found %v", found)
	}
	if found := check(photo); len(found) != 1 || found[otherPhoto] != Missing {
		t.Errorf("after the first file, found %v", found)
	}

	spoil(filepath.Join(paths.Attachments, filepath.Base(missing)))
	before := readFile(t, changed)
	if err := store.CopyAgain(t.Context(), otherPhoto, copied.Attachments); !errors.Is(err, ErrDamaged) {
		t.Errorf("copying a damaged file: %v", err)
	}
	if err := errors.Join(store.CopyAgain(t.Context(), photo, copied.Attachments), store.CopyAgain(t.Context(), NewID(), copied.Attachments)); err != nil {
		t.Error(err)
	}
	if after := readFile(t, changed); slices.Equal(before, after) || !slices.Equal(after, readFile(t, filepath.Join(paths.Attachments, filepath.Base(changed)))) {
		t.Error("the damaged copy was not replaced")
	}
	if found := check(ID{}); found[photo] != "" || found[otherPhoto] != Missing {
		t.Errorf("in the end, found %v", found)
	}
	if left := filesOnDisk(t, copied); len(left) != 2 {
		t.Errorf("the folder has %q", left)
	}
}

func TestConfirmedDamageAllowsOnlyReading(t *testing.T) {
	paths := journalWithFiles(t)
	for _, id := range []ID{photo, thumbnail} {
		changeFile(t, pathOf(t, paths, id), func(content []byte) []byte { content[0] ^= 1; return content })
	}
	store := openJournal(t, paths, sampleKey)
	if damage := damageOf(store); damage != nil {
		t.Fatalf("found %q before reading the files", damage)
	}
	if err := store.ConfirmDamage(t.Context(), []ID{otherPhoto, NewID()}); err != nil || damageOf(store) != nil {
		t.Errorf("found %q in what is intact, %v", damageOf(store), err)
	}
	if err := store.ConfirmDamage(t.Context(), []ID{photo, thumbnail}); err != nil {
		t.Fatal(err)
	}
	if got := damageOf(store); !slices.Equal(got, []string{`file changed 0701 "a photo"`}) {
		t.Errorf("found %q", got)
	}
	if err := store.Update(t.Context(), testTime, func(*Tx) error { return nil }); !errors.Is(err, ErrDamaged) {
		t.Errorf("saving: %v", err)
	}
	if err := store.Repair(t.Context(), func(tx *Tx) error { return tx.Delete(photo) }); err != nil {
		t.Fatal(err)
	}
	save(t, store, NewID(), "after the repair")
}

func TestDatabaseThatIsDamagedWhileItIsOpenIsNoticed(t *testing.T) {
	for name, damage := range map[string]string{
		"a record":                       `UPDATE records SET data = x'00' WHERE substr(id, 1, 1) != x'07'`,
		"a group":                        `UPDATE groups SET data = (SELECT data FROM groups WHERE number = 1) WHERE number = 2`,
		"a key slot":                     `UPDATE keys_b SET body = x'00'`,
		"a stray row":                    `INSERT INTO groups VALUES (300, x'00')`,
		"nothing, but a file is missing": "",
	} {
		t.Run(name, func(t *testing.T) {
			paths := journalWithFiles(t)
			store := openJournal(t, paths, sampleKey)
			if err := store.CheckDatabase(t.Context()); err != nil {
				t.Fatalf("before the damage: %v", err)
			}
			if err := os.Remove(filepath.Join(paths.Attachments, filesOnDisk(t, paths)[0])); err != nil {
				t.Fatal(err)
			}
			changeDatabase(t, paths, damage)
			if err := store.CheckDatabase(t.Context()); errors.Is(err, ErrDamaged) != (damage != "") {
				t.Errorf("got %v", err)
			}
			if found := damageOf(store); found != nil {
				t.Errorf("the check added %q", found)
			}
		})
	}
}
