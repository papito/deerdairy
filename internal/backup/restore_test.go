package backup

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

var update = flag.Bool("update", false, "make the backup in testdata again")

// committed is a backup that was made on one system. Its secrets are made up, so they can be public.
type committed struct {
	Passphrase  string           `json:"passphrase"`
	RecoveryKey string           `json:"recoveryKey"`
	Settings    journal.Settings `json:"settings"`
	Entries     []committedEntry `json:"entries"` // the oldest entry date first
}

type committedEntry struct {
	Date journal.Date   `json:"date"`
	Text string         `json:"text"`
	Tags []journal.Look `json:"tags,omitzero"`
}

const (
	committedRoot     = "testdata/Deer Dairy backups"
	committedContents = "testdata/contents.json"
)

func makeCommitted(t *testing.T) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	contents := committed{
		Passphrase:  "crème brûlée at ½ past 7",
		RecoveryKey: recoveryKey.Reveal(),
		Entries: []committedEntry{
			{Date: "2026-12-24", Text: "# Grüße aus Łódź 🦌\n\nThe first *snow* of the year."},
			{Date: "2026-12-25", Text: "今日は鹿を見た。", Tags: []journal.Look{{Name: "Forêt", Color: "green", Emoji: "🌲"}}},
			{Date: "2026-12-26", Text: "The deer came down to the fence."},
		},
	}
	chosen, err := journal.ChoosePassphrase(contents.Passphrase)
	must(err)
	j, err := journal.Create(t.Context(), pathsIn(t.TempDir()), chosen, &recoveryKey, now)
	must(err)
	must(j.ChangeSettings(t.Context(), func(settings *journal.Settings) {
		settings.LockAfterMinutes, settings.WritingFont, settings.FirstDayOfWeek = 30, "serif", "sunday"
	}))
	contents.Settings = j.Settings()
	for _, entry := range contents.Entries {
		var names []string
		for _, tag := range entry.Tags {
			names = append(names, tag.Name)
		}
		saved, err := j.Save(t.Context(), journal.Save{Entry: securestore.NewID(), Session: securestore.NewID(), Number: 1, Text: securestore.Hide(&entry.Text), Date: entry.Date, NewTags: securestore.Hide(names)}, now)
		must(err)
		for i, id := range saved.Tags {
			must(j.ChangeTag(t.Context(), journal.TagChange{ID: id, Color: securestore.Hide(&entry.Tags[i].Color), Emoji: securestore.Hide(&entry.Tags[i].Emoji)}, now))
		}
	}
	must(os.RemoveAll(committedRoot))
	must(os.MkdirAll(filepath.Dir(committedRoot), 0o700))
	_, err = Make(t.Context(), j, committedRoot, now)
	must(errors.Join(err, j.Close()))
	content, err := json.Marshal(contents, jsontext.WithIndent("  "))
	must(err)
	must(os.WriteFile(committedContents, append(content, '\n'), 0o600))
}

// newPlace returns where a backup can be restored to.
func newPlace(t *testing.T) securestore.Paths {
	t.Helper()
	to := pathsIn(t.TempDir())
	if err := os.Mkdir(filepath.Dir(to.Database), 0o700); err != nil {
		t.Fatal(err)
	}
	return to
}

// The backup was made on a Mac. "go test ./internal/backup -run AnotherSystem -update" makes a new one.
func TestBackupFromAnotherSystemCanBeRestored(t *testing.T) {
	if *update {
		makeCommitted(t)
	}
	content, err := os.ReadFile(committedContents)
	if err != nil {
		t.Fatal(err)
	}
	var want committed
	if err := json.Unmarshal(content, &want); err != nil {
		t.Fatal(err)
	}
	listed, err := List(committedRoot)
	if err != nil || len(listed) != 1 {
		t.Fatalf("listed %q, %v", describe(listed), err)
	}
	passphrase, err := securestore.NewPassphrase(want.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	for name, secret := range map[string]securestore.Secret{"with the passphrase": passphrase, "with the recovery key": recoveryKey} {
		t.Run(name, func(t *testing.T) {
			to := newPlace(t)
			if err := Restore(t.Context(), listed[0], secret, to, false); err != nil {
				t.Fatal(err)
			}
			if err := Restore(t.Context(), listed[0], secret, to, false); !errors.Is(err, fs.ErrExist) {
				t.Errorf("restoring to a place that is taken: %v", err)
			}
			if got := everythingIn(t, filepath.Dir(to.Database)); !slices.Equal(got, []string{"attachments", "journal.db"}) {
				t.Errorf("restored %q", got)
			}
			j, err := journal.Open(t.Context(), to, secret, now)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = j.Close() }()
			got := committed{Passphrase: want.Passphrase, RecoveryKey: want.RecoveryKey, Settings: j.Settings()}
			for hidden, err := range j.Entries(t.Context(), journal.Range{}) {
				if err != nil {
					t.Fatal(err)
				}
				entry := hidden.Reveal()
				got.Entries = append(got.Entries, committedEntry{entry.Date, entry.Text, entry.Looks})
			}
			if !reflect.DeepEqual(got, want) || j.ID() != listed[0].Journal || j.Damage() != (journal.Damage{}) {
				t.Errorf("restored %+v, damage %+v, want %+v", got, j.Damage(), want)
			}
		})
	}
}

func TestBackupThatCannotBeRestoredLeavesNothing(t *testing.T) {
	file := func(change func(content []byte) []byte) func(*testing.T, string) {
		return func(t *testing.T, path string) {
			content, err := os.ReadFile(path)
			if err := errors.Join(err, os.WriteFile(path, change(content), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, test := range map[string]struct {
		spoil  func(t *testing.T, path string) // changes the backup beforehand
		secret securestore.Secret
		want   error
	}{
		"with a wrong recovery key": {secret: securestore.NewRecoveryKey(), want: securestore.ErrWrongSecret},
		"missing": {spoil: func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}, want: ErrMissing},
		"empty":          {spoil: file(func([]byte) []byte { return nil }), want: ErrUnusable},
		"not a database": {spoil: file(func([]byte) []byte { return []byte("The deer came down to the fence.") }), want: ErrUnusable},
		"cut in half":    {spoil: file(func(content []byte) []byte { return content[:len(content)/2] }), want: ErrUnusable},
		"with both key slots damaged": {spoil: func(t *testing.T, path string) {
			changeDatabase(t, path, `UPDATE keys_a SET body = x''; UPDATE keys_b SET body = x''`)
		}, want: ErrUnusable},
		"in a newer format": {spoil: func(t *testing.T, path string) {
			header := `{"formatVersion":2,"oldestAppVersion":"4.1.0"}`
			checksum := sha256.Sum256(append(binary.BigEndian.AppendUint64(nil, uint64(len(header))), header...))
			changeDatabase(t, path, fmt.Sprintf(`DROP TABLE keys_a; DROP TABLE keys_b;
				CREATE TABLE keys_a AS SELECT '%s' AS header, x'%x' AS checksum;
				CREATE TABLE keys_b AS SELECT * FROM keys_a`, header, checksum))
		}, want: ErrUnusable},
		"with a newer content version": {spoil: func(t *testing.T, path string) {
			chosen, err := securestore.NewPassphrase(passphrase)
			if err := errors.Join(err, os.Remove(path)); err != nil {
				t.Fatal(err)
			}
			newer := securestore.ContentVersion{Number: journal.ContentVersion.Number + 1, OldestApp: "4.1.0"}
			store, err := securestore.Create(t.Context(), securestore.Paths{Database: path, Attachments: t.TempDir()}, chosen, &recoveryKey, newer, now)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
		}, want: ErrUnusable},
	} {
		t.Run(name, func(t *testing.T) {
			b, err := Make(t.Context(), open(t, newJournal(t, t.TempDir())), filepath.Join(t.TempDir(), "backups"), now)
			if err != nil {
				t.Fatal(err)
			}
			if test.spoil != nil {
				test.spoil(t, b.Paths().Database)
			}
			if test.secret == nil {
				test.secret = recoveryKey
			}
			to := newPlace(t)
			if err := Restore(t.Context(), b, test.secret, to, false); !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if left := everythingIn(t, filepath.Dir(to.Database)); left != nil {
				t.Errorf("left %q", left)
			}
		})
	}
}

func TestRestoreWhoseContextEndsLeavesNothing(t *testing.T) {
	j := open(t, newJournal(t, t.TempDir()))
	addPhoto(t, j)
	b, err := Make(t.Context(), j, filepath.Join(t.TempDir(), "backups"), now)
	if err != nil {
		t.Fatal(err)
	}
	for step, finished := 1, false; !finished; step++ {
		to := newPlace(t)
		ctx, end := context.WithCancel(t.Context())
		doAtSteps(t, func(reached int) {
			if reached == step {
				end()
			}
		})
		err := Restore(ctx, b, recoveryKey, to, false)
		finished = ctx.Err() == nil
		end()
		if finished {
			if err != nil || step < 5 {
				t.Errorf("finished at step %d: %v", step, err)
			}
			continue
		}
		if !errors.Is(err, context.Canceled) || errors.Is(err, ErrUnusable) {
			t.Errorf("step %d: %v", step, err)
		}
		if left := everythingIn(t, filepath.Dir(to.Database)); left != nil {
			t.Errorf("step %d: left %q", step, left)
		}
	}
}

func TestRestoreFailsIfAttachmentsOfTheBackupCannotBeRead(t *testing.T) {
	unplugAt := func(chosen int) func(*testing.T, Backup, string) {
		return func(t *testing.T, b Backup, _ string) {
			folder := b.Paths().Attachments
			doAtSteps(t, func(step int) {
				if step == chosen {
					if err := disk.MoveFolder(folder, folder+"-unplugged"); err != nil {
						t.Error(err)
					}
				}
			})
		}
	}
	allowNothing := func(t *testing.T, path string) {
		disktest.SetRights(t, path, disktest.NoRights)
		t.Cleanup(func() { disktest.SetRights(t, path, disktest.AllRights) })
	}
	for name, test := range map[string]struct {
		prepare func(t *testing.T, b Backup, file string)
		want    error
		without error // the result if the writer goes on without what cannot be read
	}{
		"because the folder disappears before the first":    {unplugAt(4), ErrAttachmentsGone, ErrAttachmentsGone},
		"because the folder disappears after the first":     {unplugAt(7), ErrAttachmentsGone, ErrAttachmentsGone},
		"because the folder is there, but cannot be opened": {func(t *testing.T, b Backup, _ string) { allowNothing(t, b.Paths().Attachments) }, ErrAttachmentsGone, ErrAttachmentsGone},
		"because one cannot be opened":                      {func(t *testing.T, _ Backup, file string) { allowNothing(t, file) }, ErrAttachmentsUnreadable, nil},
		"because one is a link to itself": {func(t *testing.T, _ Backup, file string) {
			if err := errors.Join(os.Remove(file), os.Symlink(file, file)); err != nil {
				t.Skip("Windows does not allow everyone to make links:", err)
			}
		}, ErrAttachmentsUnreadable, nil},
		"because a sync service has renamed one": {func(t *testing.T, _ Backup, file string) {
			if err := os.Rename(file, filepath.Join(filepath.Dir(file), "."+filepath.Base(file)+".icloud")); err != nil {
				t.Fatal(err)
			}
		}, ErrAttachmentsUnreadable, nil},
	} {
		for _, withoutUnreadable := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, going on without it: %v", name, withoutUnreadable), func(t *testing.T) {
				j, root := open(t, newJournal(t, t.TempDir())), filepath.Join(t.TempDir(), "backups")
				for range 3 {
					if _, err := j.AddAttachment(t.Context(), "lake.jpg", "", int64(len(image)), strings.NewReader(image)); err != nil {
						t.Fatal(err)
					}
				}
				b, err := Make(t.Context(), j, root, now)
				if err != nil {
					t.Fatal(err)
				}
				test.prepare(t, b, filepath.Join(b.Paths().Attachments, attachmentsIn(t, root, j.ID())[0]))
				to, want := newPlace(t), test.want
				if withoutUnreadable {
					want = test.without
				}
				if err := Restore(t.Context(), b, recoveryKey, to, withoutUnreadable); !errors.Is(err, want) {
					t.Fatalf("got %v, want %v", err, want)
				}
				if want == nil {
					if damage := open(t, to).Damage(); damage != (journal.Damage{Attachments: 1}) {
						t.Errorf("the damage of the restored journal is %+v", damage)
					}
				} else if left := everythingIn(t, filepath.Dir(to.Database)); left != nil {
					t.Errorf("left %q", left)
				}
			})
		}
	}
}
