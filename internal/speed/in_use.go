package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

const (
	images                   = 2000
	imageSize, thumbnailSize = 20_000, 5000
)

type inUse struct {
	open, buildIndex       timing
	steps, saves, searches measurements
}

func measureInUse(ctx context.Context, folder string) (found inUse, err error) {
	paths := pathsIn(folder)
	store, _, recoveryKey, err := create(ctx, paths)
	if err != nil {
		return found, err
	}
	attachments, err := addImages(ctx, store)
	if err == nil {
		_, err = fill(ctx, store, shapes[0], attachments)
	}
	if err := errors.Join(err, store.Close()); err != nil {
		return found, err
	}
	if err := repeat(3, task{&found.open, openAndClose(ctx, paths, recoveryKey)}); err != nil {
		return found, err
	}
	found.steps = append(found.steps, named{"open the journal", found.open})

	j, err := journal.Open(ctx, paths, recoveryKey, time.Now())
	if err != nil {
		return found, err
	}
	defer func() { err = errors.Join(err, j.Close()) }()
	saveNew := func() error {
		text := shapes[0].text()
		_, err := j.Save(ctx, journal.Save{Entry: securestore.NewID(), Session: securestore.NewID(), Number: 1, Text: securestore.Hide(&text), Date: "2026-12-24"}, time.Now())
		return err
	}
	awaitIndex := func() error {
		select {
		case <-j.Indexed():
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	if err := found.steps.add("look for unused attachments", 5, func() error { return j.RemoveUnusedAttachments(ctx) }); err != nil {
		return found, err
	}
	backups := filepath.Join(folder, "backups")
	copies := filepath.Join(backups, j.ID().String(), "attachments")
	if err := errors.Join(
		os.CopyFS(copies, os.DirFS(paths.Attachments)),
		found.steps.add("back up a journal whose attachments are already copied", 1, func() error { _, err := backup.Make(ctx, j, backups, time.Now()); return err }),
		found.steps.add("check all attachments", 1, func() error {
			return j.CheckAttachments(ctx, securestore.ID{}, securestore.FullSpeed, func(securestore.ID, bool) {})
		}),
		found.saves.add("save an entry", 50, saveNew),
	); err != nil {
		return found, err
	}
	checking, stopChecking := context.WithCancel(ctx)
	checked := make(chan error, 1)
	go func() {
		checked <- j.CheckAttachments(checking, securestore.ID{}, securestore.Gently, func(securestore.ID, bool) {})
	}()
	err = found.saves.add("save an entry while attachments are checked", 50, saveNew)
	stopChecking()
	if checkErr := <-checked; !errors.Is(checkErr, context.Canceled) {
		err = errors.Join(err, fmt.Errorf("the check ended too early: %w", checkErr))
	}
	if err != nil {
		return found, err
	}

	indexing, stopIndexing := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() { defer close(stopped); _ = j.KeepIndex(indexing) }()
	defer func() { stopIndexing(); <-stopped }()
	err = repeat(1, task{&found.buildIndex, func() error {
		return errors.Join(found.saves.add("save an entry while the search index is built", 50, saveNew), awaitIndex())
	}})
	found.steps = append(found.steps, named{"build the search index and save meanwhile", found.buildIndex})
	err = errors.Join(err, found.steps.add("save an entry and wait until it can be found", 50, func() error { return errors.Join(saveNew(), awaitIndex()) }))
	if err != nil {
		return found, err
	}
	found.searches, err = measureSearches(ctx, j)
	return found, err
}

func measureSearches(ctx context.Context, j *journal.Journal) (found measurements, err error) {
	tags, err := j.Tags()
	if err != nil {
		return nil, err
	}
	mostCommon := vocabulary[0]
	newest, err := j.List(ctx, journal.Range{Text: securestore.Hide(mostCommon)}, nil)
	if err != nil {
		return nil, err
	}
	entry, err := j.Entry(newest.Reveal().Entries[0].ID)
	if err != nil {
		return nil, err
	}
	written := entry.Reveal().Text
	halfway := journal.Date(lastDay.AddDate(0, 0, -shapes[0].days/2).Format(time.DateOnly))
	const nowhere = "zzz"
	for _, search := range []struct {
		name, text string
		within     journal.Range
		after      *journal.Position
	}{
		{name: "the most common word", text: mostCommon},
		{name: "the most common word, a page in the middle", text: mostCommon, after: &journal.Position{Date: halfway}},
		{name: "a rare word", text: vocabulary[40_000] + " "},
		{name: "a form of a common word", text: "days "},
		{name: "one letter", text: "t"},
		{name: "two letters", text: "th"},
		{name: "four common words", text: "the and with a"},
		{name: "three words, the last one unfinished", text: "quiet lake her"},
		{name: "a phrase of common words", text: `"and the"`},
		{name: "500 characters of an entry", text: written},
		{name: "500 characters of an entry as a phrase", text: `"` + written},
		{name: "one character in Japanese", text: "丁"},
		{name: "two characters in Japanese", text: "一丁"},
		{name: "the most common word, with a tag in ten years", text: mostCommon, within: journal.Range{From: halfway, Tags: []securestore.ID{tags.Reveal().Tags[1].ID}}},
		{name: "part of a file name", text: fmt.Sprintf("%d.jp", images-1)},
		{name: "a word that is nowhere", text: nowhere},
		{name: "the same phrase 60 times", text: strings.Repeat(`"the a" `, 60)},
	} {
		total := 0
		search.within.Text = securestore.Hide(search.text)
		if err := found.add(search.name, 10, func() error {
			page, err := j.List(ctx, search.within, search.after)
			total = page.Reveal().Total
			return err
		}); err != nil {
			return nil, err
		}
		if (total == 0) != (search.text == nowhere) {
			return nil, fmt.Errorf("%s: found %d entries", search.name, total)
		}
		found[len(found)-1].name += fmt.Sprintf(" (%d found)", total)
	}
	return found, nil
}

func addImages(ctx context.Context, store *securestore.Store) ([]securestore.ID, error) {
	ids := make([]securestore.ID, images)
	originals, thumbnails, failed := make([]*securestore.NewFile, images), make([]*securestore.NewFile, images), make([]error, images)
	names := make([]string, images)
	var writing sync.WaitGroup
	limit := make(chan struct{}, 8)
	for i := range images {
		ids[i], names[i] = securestore.NewID(), fmt.Sprintf("%s %s %d.jpg", nextWord(), nextWord(), i)
		writing.Go(func() {
			limit <- struct{}{}
			defer func() { <-limit }()
			var originalErr, thumbnailErr error
			originals[i], originalErr = store.WriteFile(ctx, ids[i], names[i], "image/jpeg", imageSize, bytes.NewReader(make([]byte, imageSize)))
			thumbnails[i], thumbnailErr = store.WriteFile(ctx, securestore.NewID(), "", "image/jpeg", thumbnailSize, bytes.NewReader(make([]byte, thumbnailSize)))
			failed[i] = errors.Join(originalErr, thumbnailErr)
		})
	}
	writing.Wait()
	if err := errors.Join(failed...); err != nil {
		return nil, err
	}
	return ids, store.Update(ctx, time.Now(), func(tx *securestore.Tx) error {
		for i, id := range ids {
			if err := errors.Join(tx.PutFile(originals[i], names[i]), tx.PutReplaceableFile(thumbnails[i], id.String())); err != nil {
				return err
			}
		}
		return nil
	})
}
