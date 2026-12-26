package securestore

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/disk/disktest"
)

func TestOnlyTheUserCanReachTheFiles(t *testing.T) {
	for name, prepare := range map[string]func(t *testing.T, paths Paths){
		"in a shared folder": func(*testing.T, Paths) {},
		"in folders that others can use": func(t *testing.T, paths Paths) {
			if err := os.MkdirAll(paths.Attachments, 0o777); err != nil {
				t.Fatal(err)
			}
			disktest.ShareWithEveryone(t, filepath.Dir(paths.Database))
			disktest.ShareWithEveryone(t, paths.Attachments)
		},
	} {
		t.Run(name, func(t *testing.T) {
			shared := t.TempDir()
			disktest.ShareWithEveryone(t, shared)
			paths := pathsIn(shared)
			prepare(t, paths)

			store, err := Create(t.Context(), paths, newPassphrase(t, "A quiet day at the farm"), nil, testVersion, testTime)
			if err != nil {
				t.Fatal(err)
			}
			defer closeStore(t, store)
			files := []string{filepath.Dir(paths.Database), paths.Attachments, paths.Database}
			if err := store.Update(t.Context(), time.Time{}, func(tx *Tx) error {
				if err := tx.Put(NewID(), "", quoted("a text")); err != nil {
					return err
				}
				for _, file := range append(files, paths.Database+"-journal") {
					disktest.CheckOnlyForUser(t, file)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
