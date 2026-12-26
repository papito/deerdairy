package securestore

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk/disktest"
)

// duplicateOf makes sure that the duplicate opens with the same secret and has the same records as the journal.
func duplicateOf(t *testing.T, store *Store) Paths {
	t.Helper()
	paths := pathsIn(t.TempDir())
	if err := os.Mkdir(filepath.Dir(paths.Database), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.Duplicate(t.Context(), paths); err != nil {
		t.Fatal(err)
	}
	if got, want := everything(t, openCopyOf(t, paths, sampleKey)), everything(t, store); !maps.Equal(got, want) {
		t.Errorf("the duplicate has %v, want %v", got, want)
	}
	return paths
}

func TestDuplicateKeepsFilesThatTheJournalLoses(t *testing.T) {
	for name, link := range map[string]func(from, to string) error{
		"with links":    os.Link,
		"without links": func(string, string) error { return errors.ErrUnsupported },
	} {
		t.Run(name, func(t *testing.T) {
			defer func(before func(from, to string) error) { linkFile = before }(linkFile)
			linkFile = link
			paths := journalWithFiles(t)
			if err := os.Truncate(pathOf(t, paths, otherPhoto), 5); err != nil {
				t.Fatal(err)
			}
			store := openJournal(t, paths, sampleKey)
			duplicate := duplicateOf(t, store)
			disktest.CheckOnlyForUser(t, duplicate.Attachments)
			if err := store.Repair(t.Context(), func(tx *Tx) error { return errors.Join(tx.Delete(photo), tx.Delete(otherPhoto)) }); err != nil {
				t.Fatal(err)
			}
			copied := openCopyOf(t, duplicate, sampleKey)
			checkContent(t, copied, photo, contentOfFile(photo))
			if got, want := damageOf(copied), []string{`file changed 0702 "another photo"`}; !slices.Equal(got, want) {
				t.Errorf("damage of the duplicate %q, want %q", got, want)
			}
		})
	}
}

func TestDuplicateThatFails(t *testing.T) {
	paths := journalWithFiles(t)
	store := openJournal(t, paths, sampleKey)
	before := contentOfFolder(t, filepath.Dir(paths.Database))
	stopped, stop := context.WithCancel(t.Context())
	stop()
	for name, test := range map[string]struct {
		ctx  context.Context
		to   Paths
		want error
	}{
		"stopped":                     {stopped, Paths{filepath.Join(t.TempDir(), "journal.db"), filepath.Join(t.TempDir(), "attachments")}, context.Canceled},
		"over another journal":        {t.Context(), newJournal(t), fs.ErrExist},
		"to a folder that is missing": {t.Context(), pathsIn(t.TempDir()), ErrNotFound},
	} {
		if err := store.Duplicate(test.ctx, test.to); !errors.Is(err, test.want) {
			t.Errorf("%s: got %v, want %v", name, err, test.want)
		}
	}
	if !maps.Equal(contentOfFolder(t, filepath.Dir(paths.Database)), before) {
		t.Error("the journal was changed")
	}
}

func TestJournalCanBeReadAndClosedWhileItIsDuplicated(t *testing.T) {
	store := openJournal(t, damagedJournal(t, true), sampleKey)
	closed := make(chan struct{})
	doAtSteps(t, func(step int) {
		if step != 1 {
			return
		}
		go func() {
			defer close(closed)
			_, err := store.Record(intactRecord)
			if err := errors.Join(err, store.Close()); err != nil {
				t.Error(err)
			}
		}()
		select {
		case <-closed:
		case <-time.After(10 * time.Second):
			t.Error("reading and closing the journal had to wait for the duplicate")
		}
	})
	if err := store.Duplicate(t.Context(), Paths{filepath.Join(t.TempDir(), "journal.db"), filepath.Join(t.TempDir(), "attachments")}); err == nil {
		t.Error("got no error, although the journal was closed")
	}
	<-closed
}
