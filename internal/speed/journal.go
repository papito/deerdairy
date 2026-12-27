package main

import (
	"context"
	"errors"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

var lastDay = time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)

type inDays struct {
	shape              shape
	questions, changes []named
}

type named struct {
	name string
	timing
}

// measureJournal asks every question that the pages ask, and then changes the tag that all entries have.
func measureJournal(ctx context.Context, folder string, shape shape) (found inDays, err error) {
	found.shape = shape
	passphrase, err := securestore.NewPassphrase("a passphrase for measuring")
	if err != nil {
		return found, err
	}
	recoveryKey := securestore.NewRecoveryKey()
	store, err := securestore.Create(ctx, pathsIn(folder), passphrase, &recoveryKey, journal.ContentVersion, time.Now())
	if err != nil {
		return found, err
	}
	_, err = fill(ctx, store, shape)
	if err := errors.Join(err, store.Close()); err != nil {
		return found, err
	}
	j, err := journal.Open(ctx, pathsIn(folder), recoveryKey, time.Now())
	if err != nil {
		return found, err
	}
	defer func() { err = errors.Join(err, j.Close()) }()
	tags, err := j.Tags()
	if err != nil {
		return found, err
	}
	everywhere, other := tags.Reveal().Tags[0].ID, tags.Reveal().Tags[1].ID
	withTag := journal.Range{Tags: []securestore.ID{everywhere}}
	aDay := lastDay.AddDate(0, 0, -shape.days/2)
	date := func(day time.Time) journal.Date { return journal.Date(day.Format(time.DateOnly)) }

	ask := func(name string, question func() error) error {
		var taken timing
		err := repeat(20, task{&taken, question})
		found.questions = append(found.questions, named{name, taken})
		return err
	}
	change := func(name string, do func() error) error {
		var taken timing
		err := repeat(1, task{&taken, do})
		found.changes = append(found.changes, named{name, taken})
		return err
	}
	// askPages asks for the first and the last page of a list.
	askPages := func(name string, list func(after *journal.Position) (securestore.Hidden[journal.ListPage], error)) error {
		var last *journal.Position
		for {
			page, err := list(last)
			if err != nil {
				return err
			} else if page.Reveal().Next == nil {
				break
			}
			last = page.Reveal().Next
		}
		first := func() error { _, err := list(nil); return err }
		end := func() error { _, err := list(last); return err }
		return errors.Join(ask(name+", first page", first), ask(name+", last page", end))
	}
	readDay := func(after *journal.Position) (securestore.Hidden[journal.ListPage], error) {
		page, err := j.Day(date(aDay), after)
		return securestore.Hide(journal.ListPage{Next: page.Reveal().Next}), err
	}
	err = errors.Join(
		askPages("a day", readDay),
		askPages("all days", func(after *journal.Position) (securestore.Hidden[journal.ListPage], error) {
			return j.List(ctx, journal.Range{}, after)
		}),
		askPages("all days with the tag", func(after *journal.Position) (securestore.Hidden[journal.ListPage], error) {
			return j.List(ctx, withTag, after)
		}),
		ask("six weeks in the calendar", func() error {
			_, err := j.Days(date(aDay.AddDate(0, 0, -21)), date(aDay.AddDate(0, 0, 20)))
			return err
		}),
		ask("all tags", func() error { _, err := j.Tags(); return err }),
		change("delete it", func() error { return j.DeleteTag(ctx, everywhere, time.Now()) }),
		askPages("Recently deleted", j.RecentlyDeleted),
		ask("all tags, one of them deleted", func() error { _, err := j.Tags(); return err }),
		change("restore it", func() error { return j.RestoreTag(ctx, everywhere, time.Now()) }),
		change("merge it into another tag", func() error { return j.MergeTags(ctx, everywhere, other, time.Now()) }),
		change("delete it for good", func() error { return j.DeleteTagForGood(ctx, everywhere, time.Now()) }),
	)
	return found, err
}
