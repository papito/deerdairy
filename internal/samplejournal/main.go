// Command samplejournal makes the sample journal of a new content version: see "Changing the format" in docs/format.md. It never
// replaces a sample. Run it from the top folder of the repository:
//
//	go run ./internal/samplejournal
package main

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"

	entries "github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

var folder = filepath.Join("docs/format/sample-journals", strconv.Itoa(entries.ContentVersion.Number))

func main() {
	if err := makeSample(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func makeSample(ctx context.Context) (err error) {
	if err := os.Mkdir(folder, 0o755); err != nil {
		return err
	}
	store, err := securestore.Create(ctx, pathsOf("journal"), olderPassphrase, nil, entries.ContentVersion, olderCopy.LastChange)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, store.Close()) }()

	return errors.Join(
		save(ctx, store, contents{}, olderCopy),
		os.CopyFS(filepath.Join(folder, "older-copy"), os.DirFS(filepath.Join(folder, "journal"))),
		store.ChangePassphrase(ctx, olderPassphrase, passphrase),
		store.SetRecoveryKey(ctx, passphrase, recoveryKey),
		save(ctx, store, olderCopy, journal),
		writeJSON("journal.json", journal),
		writeJSON("older-copy.json", olderCopy),
		writeJSON("secrets.json", secrets),
	)
}

func pathsOf(name string) securestore.Paths {
	return securestore.Paths{
		Database:    filepath.Join(folder, name, "journal.db"),
		Attachments: filepath.Join(folder, name, "attachments"),
	}
}

func save(ctx context.Context, store *securestore.Store, before, after contents) error {
	written := make(map[securestore.ID]*securestore.NewFile)
	for _, f := range after.Files {
		if contains(before.Files, f) {
			continue
		}
		var err error
		if written[f.ID], err = store.WriteFile(ctx, f.ID, f.Name, f.Type, f.Size, bytes.NewReader(f.content)); err != nil {
			return err
		}
	}
	return store.Update(ctx, after.LastChange, func(tx *securestore.Tx) error {
		var errs []error
		for _, r := range before.Records {
			if !contains(after.Records, r) {
				errs = append(errs, tx.Delete(r.ID))
			}
		}
		for _, f := range before.Files {
			if !contains(after.Files, f) {
				errs = append(errs, tx.Delete(f.ID))
			}
		}
		for _, r := range after.Records {
			if !contains(before.Records, r) {
				errs = append(errs, tx.Put(r.ID, r.Description, r.Content))
			}
		}
		for _, f := range after.Files {
			if file := written[f.ID]; file != nil && f.Replaceable {
				errs = append(errs, tx.PutReplaceableFile(file, f.Description))
			} else if file != nil {
				errs = append(errs, tx.PutFile(file, f.Description))
			}
		}
		return errors.Join(errs...)
	})
}

func contains[T any](list []T, wanted T) bool {
	return slices.ContainsFunc(list, func(found T) bool { return reflect.DeepEqual(found, wanted) })
}

func writeJSON(name string, value any) error {
	data, err := json.Marshal(value, jsontext.WithIndent("  "), jsontext.EscapeForJS(true))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, name), append(data, '\n'), 0o644)
}
