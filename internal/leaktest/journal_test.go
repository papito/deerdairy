package leaktest

import (
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

func useJournal(t *testing.T, folder string) {
	must := func(errs ...error) {
		t.Helper()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
	}
	paths := securestore.Paths{Database: filepath.Join(folder, "entries", "journal.db"), Attachments: filepath.Join(folder, "entries", "attachments")}
	chosen, err := journal.ChoosePassphrase("the quiet " + recognizable)
	must(err)
	key, err := securestore.ParseRecoveryKey(firstRecoveryKey)
	must(err)
	ctx, now := t.Context(), time.Now()
	j, err := journal.Create(ctx, paths, chosen, &key, now)
	must(err)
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
		found, entryErr := j.Entry(entry)
		day, dayErr := j.Day("2026-12-25", nil)
		within := journal.Range{From: "2026-12-25", Text: securestore.Hide("the " + recognizable)}
		list, listErr := j.List(ctx, within, nil)
		days, daysErr := j.Days("2026-12-25", "2026-12-25")
		deleted, deletedErr := j.RecentlyDeleted(nil)
		versions, versionsErr := j.PastVersions(entry)
		tags, tagsErr := j.Tags()
		must(entryErr, dayErr, listErr, daysErr, deletedErr, versionsErr, tagsErr)
		slog.Info("read", "journal", j, "entry", found, "day", day, "range", within, "list", list, "days", days, "deleted", deleted, "past versions", versions, "tags", tags)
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
	must(j.RemoveUnusedAttachments(ctx))
	awaitSearch(t, folder)
	must(j.Close())
}
