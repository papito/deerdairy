package leaktest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

func search(t *testing.T, j *journal.Journal) {
	t.Helper()
	<-j.Indexed()
	for _, text := range []string{recognizable, "the " + recognizable[:5], `"the ` + recognizable + `"`, `"` + recognizable + ` the`, recognizable + ".jpg", "not the " + recognizable, `"*` + recognizable + "^ OR"} {
		within := journal.Range{From: "2026-12-25", Text: securestore.Hide(text)}
		found, err := j.List(t.Context(), within, nil)
		if err != nil {
			t.Fatal(err)
		}
		slog.Info("searched", "range", within, "found", found)
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	_, err := j.List(stopped, journal.Range{Text: securestore.Hide(recognizable)}, nil)
	if err == nil {
		t.Error("a search that was given up has a result")
	}
	slog.Info("failed", "error", err)
}

func useJournal(t *testing.T, folder string) {
	must := func(errs ...error) {
		t.Helper()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
	}
	paths := pathsIn(folder, "entries")
	chosen, err := journal.ChoosePassphrase("the quiet " + recognizable)
	must(err)
	key, err := securestore.ParseRecoveryKey(firstRecoveryKey)
	must(err)
	ctx, now := t.Context(), time.Now()
	j, err := journal.Create(ctx, paths, chosen, &key, now)
	must(err)
	_, err = j.List(ctx, journal.Range{Text: securestore.Hide(recognizable)}, nil)
	if !errors.Is(err, journal.ErrNotSearchable) {
		t.Errorf("a search without an index ended with: %v", err)
	}
	slog.Info("failed", "error", err)
	indexStopped := make(chan error, 1)
	go func(j *journal.Journal) { indexStopped <- j.KeepIndex(ctx) }(j)

	// The text does not fit in SQLite's cache, so SQLite writes to the database before a save is finished.
	long := strings.Repeat("# The view from the "+recognizable+"\n", 100_000)
	photo, err := j.AddAttachment(ctx, recognizable+".jpg", "image/"+recognizable, int64(len(long)), strings.NewReader(long))
	must(err)
	picture := "\xff\xd8\xff" + strings.Repeat(recognizable, 1000)
	image, err := j.AddAttachment(ctx, recognizable+".jpg", "", int64(len(picture)), strings.NewReader(picture))
	must(err, j.AddThumbnail(ctx, image.Reveal().ID, []byte(picture)))
	slog.Info("added", "attachment", photo, "image", image)
	save := func(entry securestore.ID, base int64, text string) journal.Saved {
		t.Helper()
		request := journal.Save{Entry: entry, Session: securestore.NewID(), Number: 1, Base: base, Text: securestore.Hide(&text), Date: "2026-12-25", NewTags: securestore.Hide([]string{recognizable, "In " + recognizable}),
			AddAttachments: []securestore.ID{photo.Reveal().ID, image.Reveal().ID}}
		saved, err := j.Save(ctx, request, now)
		must(err)
		slog.Info("saved", "request", request, "answer", saved)
		return saved
	}
	read := func(entry securestore.ID) []journal.PastVersion {
		t.Helper()
		search(t, j)
		found, entryErr := j.Entry(entry)
		day, dayErr := j.Day("2026-12-25", nil)
		days, daysErr := j.Days("2026-12-25", "2026-12-25")
		deleted, deletedErr := j.RecentlyDeleted(nil)
		versions, versionsErr := j.PastVersions(entry)
		tags, tagsErr := j.Tags()
		must(entryErr, dayErr, daysErr, deletedErr, versionsErr, tagsErr)
		slog.Info("read", "journal", j, "entry", found, "day", day, "days", days, "deleted", deleted, "past versions", versions, "tags", tags)
		if len(versions.Reveal()) > 0 {
			version, err := j.PastVersion(versions.Reveal()[0].ID)
			must(err)
			slog.Info("read", "past version", version)
		}
		file, err := j.OpenAttachment(photo.Reveal().ID)
		must(err)
		_, err = io.Copy(io.Discard, file)
		must(err, file.Close())
		thumbnail, err := j.OpenThumbnail(image.Reveal().ID)
		must(err, thumbnail.Close())
		slog.Info("read", "attachment", file, "thumbnail", thumbnail)
		return versions.Reveal()
	}
	// tag finds a tag by its name, also in Recently deleted.
	tag := func(name string) (id securestore.ID) {
		t.Helper()
		tags, err := j.Tags()
		must(err)
		for _, found := range tags.Reveal().Tags {
			if found.Name == name {
				return found.ID
			}
		}
		for _, found := range tags.Reveal().Deleted {
			if found.Name == name {
				return found.ID
			}
		}
		t.Fatalf("there is no tag %q", name)
		return id
	}

	entry := securestore.NewID()
	first := save(entry, 0, long)
	second := save(entry, first.Revision, long+"![a photo of "+recognizable+"](attachments/"+image.Reveal().ID.String()+".jpg)")
	kept := save(entry, first.Revision, long+"out of date")
	<-j.Indexed()
	awaitSearch(t, folder)

	name, taken, emoji, color := recognizable+" again", "in "+recognizable, "🏔", "blue"
	other := tag("In " + recognizable)
	change := journal.TagChange{ID: tag(recognizable), Name: securestore.Hide(&name), Emoji: securestore.Hide(&emoji), Color: securestore.Hide(&color)}
	must(j.ChangeTag(ctx, change, now))
	for _, wrong := range []journal.TagChange{
		{ID: change.ID, Name: securestore.Hide(&taken)}, {ID: change.ID, Emoji: securestore.Hide(&name)}, {ID: change.ID, Color: securestore.Hide(&name)},
	} {
		err := j.ChangeTag(ctx, wrong, now)
		if err == nil {
			t.Error("a tag got a name that is taken, a wrong emoji or a wrong color")
		}
		slog.Info("failed", "error", err, "change", wrong)
	}
	must(j.MergeTags(ctx, change.ID, other, now), j.RestoreTag(ctx, change.ID, now), j.DeleteTag(ctx, change.ID, now), j.DeleteTagForGood(ctx, change.ID, now))
	awaitSearch(t, folder)
	must(j.RestorePastVersion(ctx, read(entry)[0].ID, now), j.MarkTold(ctx, []journal.KeptAt{kept.Kept}), j.Delete(ctx, entry, now))
	save(entry, second.Revision, long+"out of date again")
	read(entry)
	must(j.Restore(ctx, entry, now), j.ClearPastVersions(ctx, entry, now), j.Delete(ctx, entry, now), j.DeleteForGood(ctx, entry, now))

	invalid := journal.Save{Entry: entry, Session: entry, Number: 1, Date: recognizable}
	_, err = j.Save(ctx, invalid, now)
	if err == nil {
		t.Error("saved an entry with an invalid date")
	}
	slog.Info("failed", "error", err, "request", invalid)

	for _, text := range []string{"[a](file:" + recognizable + ")", "![a](https://" + recognizable + ")"} {
		_, err = j.Save(ctx, journal.Save{Entry: entry, Session: entry, Number: 1, Date: "2026-12-25", Text: securestore.Hide(&text)}, now)
		if err == nil {
			t.Error("saved an image or a link that is not allowed")
		}
		slog.Info("failed", "error", err)
	}

	entry = securestore.NewID()
	save(entry, save(entry, 0, long).Revision, "")
	must(j.DeleteTag(ctx, other, now), j.Close())
	if err := <-indexStopped; !errors.Is(err, securestore.ErrClosed) {
		t.Errorf("after closing the journal, keeping the index ended with: %v", err)
	}
	j, err = journal.Open(ctx, paths, key, now.Add(journal.KeepFor)) // cleans up
	must(err)
	stopped, stop := context.WithCancel(ctx)
	stop()
	if err := j.RemoveUnusedAttachments(stopped); !errors.Is(err, context.Canceled) {
		t.Errorf("removing unused attachments was stopped, but ended with: %v", err)
	}
	must(j.RemoveUnusedAttachments(ctx))
	awaitSearch(t, folder)
	must(j.Close())
}

func TestFullSizeIndexIsNeverWrittenToAFile(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a large index")
	}
	watch(t, useLargeIndex, func(found, _ map[string]bool) {
		for place := range found {
			t.Errorf("readable: %s", place)
		}
	})
}

func useLargeIndex(t *testing.T, folder string) {
	// SQLite uses temporary files only for something large. This is more text than in 50,000 entries of the usual length.
	const entries, wordsEach = 70, 300_000
	chosen, err := journal.ChoosePassphrase("the quiet " + recognizable)
	if err != nil {
		t.Fatal(err)
	}
	j, err := journal.Create(t.Context(), pathsIn(folder, "entries"), chosen, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	save := func() {
		var text strings.Builder
		for range wordsEach {
			fmt.Fprintf(&text, "%s%x ", []string{recognizable, "", "", ""}[rand.IntN(4)], rand.IntN(300)*rand.IntN(300))
		}
		written := text.String()
		if _, err := j.Save(t.Context(), journal.Save{Entry: securestore.NewID(), Session: securestore.NewID(), Number: 1, Text: securestore.Hide(&written), Date: "2026-12-25"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for range entries {
		save()
	}
	indexing, stop := context.WithCancel(t.Context())
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		for ; indexing.Err() == nil; time.Sleep(time.Millisecond) {
			if found := temporaryFiles(); len(found) > 0 {
				t.Errorf("there are %d temporary files, one with %d bytes", len(found), len(found[0]))
				return
			}
		}
	}()
	go func() { _ = j.KeepIndex(indexing) }()
	search(t, j)
	save()
	search(t, j)
	stop()
	<-watched
	if err := j.Close(); err != nil {
		t.Error(err)
	}
}
