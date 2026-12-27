package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// placeOlder puts files into two roots: some that MakeOnly has to delete, and some that it must keep.
func placeOlder(t *testing.T, folder string, journal securestore.ID) (root, second string, kept []string) {
	t.Helper()
	own, other := journal.String(), securestore.ID{1}.String()
	for _, name := range []string{"drive", "data"} {
		place(t, filepath.Join(folder, name),
			other+"/2020-01-01T00-00-01Z.db",
			other+"/2020-01-01T00-00-02Z.db.tmp",
			own+"/copy of 2020-01-01T00-00-01Z.db",
			own+"/notes.txt",
			own+"/attachments/notes.txt",
			"2020-01-01T00-00-01Z.db",
		)
	}
	kept = everythingIn(t, folder)
	for _, name := range []string{"drive", "data"} {
		place(t, filepath.Join(folder, name),
			own+"/2020-01-01T00-00-01Z.db",
			own+"/2026-12-25T08-00-00Z.db",
			own+"/2030-01-01T00-00-01Z.db", // the clock was wrong then
			own+"/2026-12-24T08-00-00Z.db.tmp",
			own+"/2026-12-25T08-00-00Z.files", // damaged
			own+"/2026-12-23T08-00-00Z.files", // its backup is gone
			own+"/attachments/"+securestore.ID{2}.String(),
			own+"/attachments/"+securestore.ID{3}.String()+".tmp",
		)
	}
	return filepath.Join(folder, "drive"), filepath.Join(folder, "data"), kept
}

func TestMakeOnlyLeavesOneBackupOfTheJournal(t *testing.T) {
	j, folder := open(t, newJournal(t, t.TempDir())), t.TempDir()
	root, second, want := placeOlder(t, folder, j.ID())
	others := []string{second, filepath.Join(folder, "missing")}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err == nil { // Windows does not allow everyone to do this
		others = append(others, alias)
	}
	if err := MakeOnly(t.Context(), j, root, now, others...); err != nil {
		t.Fatal(err)
	}
	made := "drive/" + j.ID().String() + "/" + names[0]
	want = append(want, made, listName(made))
	slices.Sort(want)
	got := everythingIn(t, folder)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("left\n%q, want\n%q", got, want)
	}
	copied, err := securestore.OpenCopy(t.Context(), Backup{j.ID(), now.UTC().Truncate(1e9), root}.Paths(), recoveryKey, journal.ContentVersion)
	if err != nil {
		t.Fatal(err)
	}
	if err := copied.Close(); err != nil {
		t.Error(err)
	}
}

func TestMakeOnlyDeletesNothingUnlessTheNewBackupIsGood(t *testing.T) {
	for name, test := range map[string]struct {
		change string // of the journal's database beforehand
		spoil  string // changes the copy before it is read back
		noRoot bool
		want   error
	}{
		"damaged journal":     {change: `DELETE FROM top`, want: securestore.ErrDamaged},
		"damaged copy":        {spoil: `DELETE FROM top`, want: ErrDamaged},
		"drive not connected": {noRoot: true, want: securestore.ErrNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t, t.TempDir())
			changeDatabase(t, paths.Database, test.change)
			j, folder := open(t, paths), t.TempDir()
			root, second, _ := placeOlder(t, folder, j.ID())
			unfinished := filepath.Join(root, j.ID().String(), "2026-12-24T08-00-00Z.db.tmp")
			if err := os.Remove(unfinished); err != nil { // every new backup removes it
				t.Fatal(err)
			}
			before := everythingIn(t, folder)
			if test.noRoot {
				root = filepath.Join(folder, "unplugged", "backups")
			}
			doAtSteps(t, func(step int) {
				if step == 7 && test.spoil != "" { // the copy is written
					changeDatabase(t, filepath.Join(root, j.ID().String(), names[0]+".tmp"), test.spoil)
				}
			})
			if err := MakeOnly(t.Context(), j, root, now, second); !errors.Is(err, test.want) || errors.Is(err, ErrNotAllDeleted) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if got := everythingIn(t, folder); !slices.Equal(got, before) {
				t.Errorf("left\n%q, want\n%q", got, before)
			}
		})
	}
}

func TestMakeOnlyWhoseContextEndsKeepsTheOlderBackupsOrTheNewOne(t *testing.T) {
	j := open(t, newJournal(t, t.TempDir()))
	kept, unfinished := 0, 0
	for step, finished := 1, false; !finished; step++ {
		folder := t.TempDir()
		root, second, _ := placeOlder(t, folder, j.ID())
		older, err := Of(j.ID(), root, second)
		if err != nil || len(older) != 6 {
			t.Fatalf("placed %d backups, %v", len(older), err)
		}
		ctx, end := context.WithCancel(t.Context())
		doAtSteps(t, func(reached int) {
			if reached == step {
				end()
			}
		})
		err = MakeOnly(ctx, j, root, now, second)
		finished = ctx.Err() == nil
		end()
		left, listErr := Of(j.ID(), root, second)
		if listErr != nil {
			t.Fatal(listErr)
		}
		isMade := slices.Contains(left, Backup{j.ID(), now.UTC().Truncate(1e9), root})
		switch {
		case err == nil:
			if !isMade || len(left) != 1 {
				t.Errorf("step %d: left %q", step, describe(left))
			}
		case errors.Is(err, ErrNotAllDeleted):
			unfinished++
			if !isMade || !errors.Is(err, context.Canceled) {
				t.Errorf("step %d: %v, left %q", step, err, describe(left))
			}
		default:
			kept++
			if !slices.Equal(left, older) || !errors.Is(err, context.Canceled) {
				t.Errorf("step %d: %v, left %q", step, err, describe(left))
			}
		}
	}
	if kept == 0 || unfinished == 0 {
		t.Errorf("stopped %d times before the new backup and %d times after it", kept, unfinished)
	}
}

func TestMakeOnlySaysThatSomeBackupsAreLeft(t *testing.T) {
	j, folder := open(t, newJournal(t, t.TempDir())), t.TempDir()
	root, second, _ := placeOlder(t, folder, j.ID())
	locked := filepath.Join(root, j.ID().String())
	doAtSteps(t, func(step int) {
		if step == 10 { // the new backup has its name
			disktest.SetRights(t, locked, disktest.ReadingOnly)
		}
	})
	err := MakeOnly(t.Context(), j, root, now, second)
	disktest.SetRights(t, locked, disktest.AllRights)
	if !errors.Is(err, ErrNotAllDeleted) {
		t.Errorf("got %v", err)
	}
	if left, err := Of(j.ID(), second); err != nil || left != nil {
		t.Errorf("left %q in the other root, %v", describe(left), err)
	}
	if left, err := Of(j.ID(), root); err != nil || len(left) != 4 {
		t.Errorf("left %q in the first root, %v", describe(left), err)
	}
}

func TestMakeOnlyDeletesNothingElsewhereIfTheNewBackupIsOutOfReach(t *testing.T) {
	j := open(t, newJournal(t, t.TempDir()))
	outOfReach := 0
	for step, finished := 1, false; !finished; step++ {
		folder := t.TempDir()
		root, second, _ := placeOlder(t, folder, j.ID())
		unplugged := filepath.Join(folder, "unplugged")
		finished = true
		doAtSteps(t, func(reached int) {
			if reached == step {
				finished = false
				_ = os.Rename(root, unplugged) // Windows refuses this while a file in it is open
			}
		})
		err := MakeOnly(t.Context(), j, root, now, second)
		onDrive, driveErr := Of(j.ID(), root, unplugged)
		elsewhere, elsewhereErr := Of(j.ID(), second)
		if err := errors.Join(driveErr, elsewhereErr); err != nil {
			t.Fatal(err)
		}
		if err == nil && len(onDrive)+len(elsewhere) != 1 {
			t.Errorf("step %d: no error, but left %q and %q", step, describe(onDrive), describe(elsewhere))
		} else if err != nil && !errors.Is(err, ErrNotAllDeleted) {
			if len(elsewhere) != 3 {
				t.Errorf("step %d: %v, left %q", step, err, describe(elsewhere))
			}
			if len(onDrive) == 4 {
				outOfReach++
			}
		}
	}
	if outOfReach == 0 && runtime.GOOS != "windows" {
		t.Error("the drive was never unplugged between the new backup and the deletion")
	}
}
