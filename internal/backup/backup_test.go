package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	_ "unsafe" // for go:linkname

	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

const passphrase = "a quiet passphrase"

var (
	recoveryKey, _ = securestore.ParseRecoveryKey("VT9C-960W-YZZG-D1QQ-NQBC-8KF0-DZ0N")
	// now is not in UTC and not a whole second, unlike the names of backups.
	now = time.Date(2026, 12, 26, 9, 25, 3, 999, time.FixedZone("", -5*60*60))
	// names are those of the backups made at that time, and at the same time on the next two days.
	names = []string{"2026-12-26T14-25-03Z.db", "2026-12-27T14-25-03Z.db", "2026-12-28T14-25-03Z.db"}
)

func pathsIn(folder string) securestore.Paths {
	return securestore.Paths{Database: filepath.Join(folder, "journal", "journal.db"), Attachments: filepath.Join(folder, "journal", "attachments")}
}

// empty is the database of a new journal. Making the key from its passphrase takes time, so the tests start with copies of it.
var empty = sync.OnceValues(func() ([]byte, error) {
	folder, err := os.MkdirTemp("", "")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	chosen, err := journal.ChoosePassphrase(passphrase)
	if err != nil {
		return nil, err
	}
	paths := pathsIn(folder)
	j, err := journal.Create(context.Background(), paths, chosen, &recoveryKey, now)
	if err == nil {
		err = j.Close()
	}
	if err != nil {
		return nil, err
	}
	return os.ReadFile(paths.Database)
})

// newJournal puts a journal with some entries into a folder.
func newJournal(t *testing.T, folder string) securestore.Paths {
	t.Helper()
	database, err := empty()
	if err != nil {
		t.Fatal(err)
	}
	paths := pathsIn(folder)
	if err := errors.Join(os.MkdirAll(paths.Attachments, 0o700), os.WriteFile(paths.Database, database, 0o600)); err != nil {
		t.Fatal(err)
	}
	j := open(t, paths)
	for range 3 {
		if err := write(t.Context(), j); err != nil {
			t.Fatal(err)
		}
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	return paths
}

func open(t *testing.T, paths securestore.Paths) *journal.Journal {
	t.Helper()
	j, err := journal.Open(t.Context(), paths, recoveryKey, now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	return j
}

func write(ctx context.Context, j *journal.Journal) error {
	text := "The deer came down to the fence."
	_, err := j.Save(ctx, journal.Save{Entry: securestore.NewID(), Session: securestore.NewID(), Number: 1, Text: securestore.Hide(&text), Date: "2026-12-26"}, now)
	return err
}

// changeDatabase changes a database without the journal.
func changeDatabase(t *testing.T, path, statements string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(statements); err != nil {
		t.Fatal(err)
	}
}

//go:linkname storeStep github.com/papito/deerdairy/internal/securestore.atStep
var storeStep func()

// doAtSteps calls a function with the number of each step, including the steps of securestore, until the test ends.
func doAtSteps(t *testing.T, do func(step int)) {
	t.Helper()
	step := 0
	count := func() {
		step++
		do(step)
	}
	atStep, storeStep = count, count
	t.Cleanup(func() { atStep, storeStep = func() {}, func() {} })
}

// everythingIn lists the files and folders in a folder, however deep.
func everythingIn(t *testing.T, folder string) (names []string) {
	t.Helper()
	if err := filepath.WalkDir(folder, func(path string, _ fs.DirEntry, err error) error {
		if path != folder && err == nil {
			path, err = filepath.Rel(folder, path)
			names = append(names, filepath.ToSlash(path))
		}
		return err
	}); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return names
}

// place makes files in a root. Names can start with folders, which it makes too.
func place(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, nil, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
}

// inRoot returns what a root holds that has backups with these names of one journal without attachments.
func inRoot(id securestore.ID, names ...string) []string {
	found := []string{id.String()}
	for _, name := range names {
		found = append(found, id.String()+"/"+name, id.String()+"/"+listName(name))
	}
	return append(found, id.String()+"/attachments")
}

func listName(backup string) string { return strings.TrimSuffix(backup, ".db") + ".files" }

func describe(backups []Backup) (found []string) {
	for _, b := range backups {
		found = append(found, fmt.Sprint(b.Journal, " ", b.Made.Format(time.RFC3339Nano)))
	}
	return found
}

// checkBackups makes sure that every listed backup opens with a secret of the journal, is not damaged, and has a list of its files. It
// returns the paths of the databases.
func checkBackups(t *testing.T, root string, j *journal.Journal, secret securestore.Secret) (files []string) {
	t.Helper()
	listed, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range listed {
		copied, err := securestore.OpenCopy(t.Context(), b.Paths(), secret, journal.ContentVersion)
		if err != nil {
			t.Fatalf("the backup of %v: %v", b.Made, err)
		}
		if damage := slices.Concat(copied.Damage(), copied.ReplaceableDamage()); damage != nil || copied.JournalID() != j.ID() || b.Journal != j.ID() {
			t.Errorf("the backup of %v: %d damaged parts, journal %v in the file and %v in the list, want %v", b.Made, len(damage), copied.JournalID(), b.Journal, j.ID())
		}
		if err := copied.Close(); err != nil {
			t.Error(err)
		}
		if names, err := readList(b.list()); err != nil || slices.ContainsFunc(names, func(name securestore.ID) bool {
			_, err := os.Stat(filepath.Join(b.Paths().Attachments, name.String()))
			return err != nil
		}) {
			t.Errorf("the backup of %v lists the files %v, %v", b.Made, names, err)
		}
		file, err := filepath.Rel(root, b.Paths().Database)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, filepath.ToSlash(file))
	}
	return files
}

func TestPassphraseCanChangeBeforeTheBackupIsReadBack(t *testing.T) {
	j := open(t, newJournal(t, t.TempDir()))
	next, err := journal.ChoosePassphrase("another quiet passphrase")
	if err != nil {
		t.Fatal(err)
	}
	steps := 0
	atStep = func() {
		if steps++; steps == 2 { // the copy is made
			if err := j.ChangePassphrase(t.Context(), recoveryKey, next); err != nil {
				t.Error(err)
			}
		}
	}
	defer func() { atStep = func() {} }()
	b, err := Make(t.Context(), j, filepath.Join(t.TempDir(), "backups"), now)
	if err != nil {
		t.Fatal(err)
	}
	old, err := securestore.NewPassphrase(passphrase)
	if err != nil {
		t.Fatal(err)
	}
	if err := Restore(t.Context(), b, old, newPlace(t), false); err != nil {
		t.Errorf("the passphrase from that time does not open the backup: %v", err)
	}
}

func TestBackupsMadeDuringWritingOpenWithThePassphrase(t *testing.T) {
	j := open(t, newJournal(t, t.TempDir()))
	root := filepath.Join(t.TempDir(), "backups")
	writing, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan struct{})
	var writeErr error
	go func() {
		defer close(stopped)
		for writeErr == nil && writing.Err() == nil {
			writeErr = write(t.Context(), j)
		}
	}()
	made := make(chan error, len(names))
	for day := range names {
		go func() {
			_, err := Make(t.Context(), j, root, now.AddDate(0, 0, day))
			made <- err
		}()
	}
	for range names {
		if err := <-made; err != nil {
			t.Error(err)
		}
	}
	stop()
	<-stopped
	if writeErr != nil {
		t.Fatal(writeErr)
	}

	secret, err := securestore.NewPassphrase(passphrase)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := everythingIn(t, root), inRoot(j.ID(), names...); !slices.Equal(got, want) {
		t.Errorf("the root holds %q, want %q", got, want)
	}
	id := j.ID().String()
	if got, want := checkBackups(t, root, j, secret), []string{id + "/" + names[2], id + "/" + names[1], id + "/" + names[0]}; !slices.Equal(got, want) {
		t.Errorf("listed %q, want %q", got, want)
	}
}

func TestJournalRemembersWhenItsLastBackupWasMade(t *testing.T) {
	j := open(t, newJournal(t, t.TempDir()))
	root := filepath.Join(t.TempDir(), "backups")
	if _, err := Make(t.Context(), j, filepath.Join(root, "unplugged"), now); err == nil || !j.LastBackup().IsZero() {
		t.Errorf("after a backup that failed: %v, %v", j.LastBackup(), err)
	}
	for range 2 { // the second backup is named a second later, but it does not contain what is written until then
		if _, err := Make(t.Context(), j, root, now); err != nil || !j.LastBackup().Equal(now) {
			t.Errorf("got %v, %v, want %v", j.LastBackup(), err, now)
		}
	}
	doAtSteps(t, func(step int) {
		if step == 10 { // the new backup has its name
			_ = j.Close()
		}
	})
	if _, err := Make(t.Context(), j, root, now); !errors.Is(err, securestore.ErrClosed) {
		t.Errorf("after closing the journal: %v", err)
	}
	if files := checkBackups(t, root, j, recoveryKey); len(files) != 2 {
		t.Errorf("listed %q", files)
	}
}

func TestBackupThatFailsLeavesNoFile(t *testing.T) {
	shorten := func(t *testing.T, path string) {
		info, err := os.Stat(path)
		if err := errors.Join(err, os.Truncate(path, info.Size()/2)); err != nil {
			t.Error(err)
		}
	}
	for name, test := range map[string]struct {
		change string                          // of the journal's database beforehand
		parent string                          // of the root
		spoil  func(t *testing.T, path string) // changes the copy before it is read back
		want   error
	}{
		"of a damaged journal":                 {change: `DELETE FROM top`, want: securestore.ErrDamaged},
		"in a folder that is missing":          {parent: "unplugged", want: securestore.ErrNotFound},
		"whose copy is damaged":                {spoil: func(t *testing.T, path string) { changeDatabase(t, path, `DELETE FROM top`) }, want: ErrDamaged},
		"whose copy is not completely on disk": {spoil: shorten, want: ErrDamaged},
	} {
		t.Run(name, func(t *testing.T) {
			paths := newJournal(t, t.TempDir())
			changeDatabase(t, paths.Database, test.change)
			j := open(t, paths)
			folder := t.TempDir()
			root := filepath.Join(folder, test.parent, "backups")
			unchecked := filepath.Join(root, j.ID().String(), names[0]+".tmp")
			doAtSteps(t, func(step int) {
				if step == 7 && test.spoil != nil { // the copy is written
					test.spoil(t, unchecked)
				}
			})
			if _, err := Make(t.Context(), j, root, now); !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			want := []string{"backups", "backups/" + j.ID().String(), "backups/" + j.ID().String() + "/attachments"}
			if test.parent != "" {
				want = nil
			}
			if got := everythingIn(t, folder); !slices.Equal(got, want) {
				t.Errorf("left %q, want %q", got, want)
			}
		})
	}
}

func TestBackupWhoseContextEndsIsCompleteOrLeavesNoFile(t *testing.T) {
	folder := t.TempDir()
	j := open(t, newJournal(t, folder))
	addPhoto(t, j)
	before, partly := everythingIn(t, folder), false
	for step, finished := 1, false; !finished; step++ {
		root := filepath.Join(t.TempDir(), "backups")
		ctx, end := context.WithCancel(t.Context())
		doAtSteps(t, func(reached int) {
			if reached == step {
				waited := make(chan error, 1)
				go func() {
					_, err := Make(ctx, j, root, now)
					waited <- err
				}()
				end()
				if err := <-waited; !errors.Is(err, context.Canceled) {
					t.Errorf("step %d: a backup that waited for this one: %v", step, err)
				}
			}
		})
		made, err := Make(ctx, j, root, now)
		finished = ctx.Err() == nil
		end()
		want := inRoot(j.ID(), names[0])
		if err != nil {
			want = inRoot(j.ID())
		} else if got := filepath.Base(made.Paths().Database); got != names[0] {
			t.Errorf("step %d: returned the backup %s, want %s", step, got, names[0])
		}
		if err != nil && (finished || !errors.Is(err, context.Canceled) || errors.Is(err, ErrDamaged)) {
			t.Errorf("step %d: %v", step, err)
		}
		got, files := everythingIn(t, root), attachmentsIn(t, root, j.ID())
		if !slices.Equal(got[:len(got)-len(files)], want) || strings.Contains(fmt.Sprint(files), ".tmp") || err == nil && len(files) != 2 {
			t.Errorf("step %d: the root holds %q, want %q and complete files", step, got, want)
		}
		if got := everythingIn(t, folder); !slices.Equal(got, before) {
			t.Errorf("step %d: next to the journal: %q, want %q", step, got, before)
		}
		if got := checkBackups(t, root, j, recoveryKey); len(got) != map[bool]int{true: 1, false: 0}[err == nil] {
			t.Errorf("step %d: listed %q", step, got)
		}
		partly = partly || len(files) == 1
		makeOld(t, root, j.ID())
		if _, err := Make(t.Context(), j, root, now); err != nil {
			t.Errorf("step %d: going on: %v", step, err)
		}
		checkNotCopiedAgain(t, root, j.ID(), files)
	}
	if !partly {
		t.Error("was never stopped between two files")
	}
}

func TestListFindsOnlyBackups(t *testing.T) {
	root := filepath.Join(t.TempDir(), "backups")
	if found, err := List(root); err != nil || found != nil {
		t.Errorf("without a root: %v, %v", describe(found), err)
	}
	first, second := securestore.ID{1}.String(), securestore.ID{2}.String()
	place(t, root,
		first+"/2026-12-26T14-25-03Z.db",
		first+"/2026-12-28T00-00-00Z.db",
		second+"/2026-12-27T23-59-59Z.db",

		first+"/2026-12-29T00-00-00Z.db.tmp",
		first+"/2026-12-29T00-00-00Z.db-journal",
		first+"/2026-12-29T00-00-00.5Z.db",
		first+"/2026-12-29T00-00-00Z.DB",
		first+"/2026-12-29 00-00-00Z.db",
		first+"/2026-12-32T00-00-00Z.db",
		first+"/copy of 2026-12-29T00-00-00Z.db",
		first+"/attachments/2026-12-29T00-00-00Z.db",
		first+"/2026-12-30T00-00-00Z.db/a file in a folder",
		"2026-12-29T00-00-00Z.db",
		"notes/2026-12-29T00-00-00Z.db",
		securestore.ID{3}.String(),
		first[:30]+"/2026-12-29T00-00-00Z.db",
		"AB"+first[2:]+"/2026-12-29T00-00-00Z.db",
	)
	unreadable := securestore.ID{4}.String()
	place(t, root, unreadable+"/2026-12-31T00-00-00Z.db")
	before := everythingIn(t, root)

	disktest.SetRights(t, filepath.Join(root, unreadable), disktest.NoRights)
	found, err := List(root)
	disktest.SetRights(t, filepath.Join(root, unreadable), disktest.AllRights)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{first + " 2026-12-28T00:00:00Z", second + " 2026-12-27T23:59:59Z", first + " 2026-12-26T14:25:03Z"}
	if got := describe(found); !slices.Equal(got, want) {
		t.Errorf("listed %q, want %q", got, want)
	}
	for _, b := range found {
		if _, err := os.Stat(b.Paths().Database); err != nil {
			t.Error(err)
		}
	}
	if got := everythingIn(t, root); !slices.Equal(got, before) {
		t.Errorf("the root holds %q, and before %q", got, before)
	}
}
