package main

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	entries "github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

func TestMain(m *testing.M) {
	if err := os.Chdir("../.."); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func openSample(t *testing.T, name string, secret securestore.CopySecret) *securestore.Store {
	t.Helper()
	store, err := securestore.OpenCopy(t.Context(), pathsOf(name), secret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func contentsOf(t *testing.T, store *securestore.Store) contents {
	t.Helper()
	found := contents{ContentVersion: store.ContentVersion().Number, LastChange: store.LastChange()}
	for r, err := range store.Records() {
		if err != nil {
			t.Fatal(err)
		}
		found.Records = append(found.Records, record{r.ID(), r.Description(), r.Content()})
	}
	for f, err := range store.Files() {
		if err != nil {
			t.Fatal(err)
		}
		reader, err := store.OpenFile(f.ID())
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		if err := errors.Join(err, reader.Close()); err != nil {
			t.Fatal(err)
		}
		found.Files = append(found.Files, newFile(f.ID(), f.Description(), f.Name(), f.Type(), f.Replaceable(), content))
	}
	return found
}

func checkSame(t *testing.T, got, want any) {
	t.Helper()
	if got, want := parsed(t, got), parsed(t, want); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

// parsed takes JSON text as []byte, or any value that can be written as JSON.
func parsed(t *testing.T, value any) (found any) {
	t.Helper()
	text, isText := value.([]byte)
	if !isText {
		var err error
		if text, err = json.Marshal(value); err != nil {
			t.Fatal(err)
		}
	}
	if err := json.Unmarshal(text, &found); err != nil {
		t.Fatalf("%v in %s", err, text)
	}
	return found
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSampleJournalHasTheExpectedContent(t *testing.T) {
	current := openSample(t, "journal", passphrase)
	for name, test := range map[string]struct {
		folder string
		secret securestore.CopySecret
		want   contents
	}{
		"with the passphrase":                     {"journal", passphrase, journal},
		"with the recovery key":                   {"journal", recoveryKey, journal},
		"older copy with its passphrase":          {"older-copy", olderPassphrase, olderCopy},
		"older copy with a key the journal keeps": {"older-copy", current, olderCopy},
	} {
		t.Run(name, func(t *testing.T) {
			store := openSample(t, test.folder, test.secret)
			checkSame(t, contentsOf(t, store), test.want)
			if store.Damage() != nil || store.ReplaceableDamage() != nil {
				t.Error("the sample is damaged")
			}
			checkSame(t, readFile(t, filepath.Join(folder, test.folder+".json")), test.want)
		})
	}
	checkSame(t, readFile(t, filepath.Join(folder, "secrets.json")), secrets)
	if _, err := securestore.OpenCopy(t.Context(), pathsOf("older-copy"), passphrase); !errors.Is(err, securestore.ErrWrongSecret) {
		t.Errorf("opening the older copy with the current passphrase: %v", err)
	}
	if keys, err := current.OlderKeyIDs(); err != nil || len(keys) != 2 {
		t.Errorf("got %d keys of older copies, want 2 (%v)", len(keys), err)
	}
}

func TestTheAppUnderstandsTheSample(t *testing.T) {
	copied := t.TempDir()
	if err := os.CopyFS(copied, os.DirFS(filepath.Join(folder, "journal"))); err != nil {
		t.Fatal(err)
	}
	paths := securestore.Paths{Database: filepath.Join(copied, "journal.db"), Attachments: filepath.Join(copied, "attachments")}
	opened, err := entries.Open(t.Context(), paths, recoveryKey, journal.LastChange)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = opened.Close() }()
	var found []string
	for _, day := range []entries.Date{"2026-12-23", "2026-12-24", "2026-12-25", "2026-12-26"} {
		listed, err := opened.Day(day, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range listed.Reveal().Entries {
			versions, err := opened.PastVersions(entry.ID)
			if err != nil {
				t.Fatal(err)
			}
			found = append(found, fmt.Sprintf("%s, %d tags, %d past versions", string(day), len(entry.Tags), len(versions.Reveal())))
		}
	}
	deleted, err := opened.RecentlyDeleted(nil)
	if err != nil {
		t.Fatal(err)
	}
	notTold, err := opened.NotYetTold()
	if err != nil {
		t.Fatal(err)
	}
	tags, err := opened.Tags()
	if err != nil {
		t.Fatal(err)
	}
	settings := entries.Settings{
		LockAfterMinutes: 30, InterfaceFont: "automatic", WritingFont: "serif", InterfaceTextSize: "normal", WritingTextSize: "large",
		FirstDayOfWeek: "sunday", Shortcuts: true,
	}
	want := []string{"2026-12-23, 0 tags, 0 past versions", "2026-12-24, 1 tags, 2 past versions", "2026-12-26, 0 tags, 0 past versions"}
	if !slices.Equal(found, want) || deleted.Reveal().Total != 2 || len(notTold) != 1 || opened.Settings() != settings {
		t.Errorf("found %q, %d deleted, %d not told yet, %+v", found, deleted.Reveal().Total, len(notTold), opened.Settings())
	}
	if live, gone := tags.Reveal().Tags, tags.Reveal().Deleted; len(live) != 1 || live[0].Entries != 1 || len(gone) != 1 || gone[0].Returning != 1 {
		t.Errorf("found %+v and %+v", live, gone)
	}
}
