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
	questions, changes measurements
}

// measureJournal asks every question that the pages ask, and then changes the tag that all entries have.
func measureJournal(ctx context.Context, folder string, shape shape) (found inDays, err error) {
	found.shape = shape
	store, _, recoveryKey, err := create(ctx, pathsIn(folder))
	if err != nil {
		return found, err
	}
	_, err = fill(ctx, store, shape, nil)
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

	ask := func(name string, question func() error) error { return found.questions.add(name, 20, question) }
	change := func(name string, do func() error) error { return found.changes.add(name, 1, do) }
	type pages func(after *journal.Position) (securestore.Hidden[journal.ListPage], error)
	lastPage := func(list pages) (after *journal.Position, err error) {
		for {
			page, err := list(after)
			if err != nil || page.Reveal().Next == nil {
				return after, err
			}
			after = page.Reveal().Next
		}
	}
	askPages := func(name string, list pages, last *journal.Position) error {
		return errors.Join(
			ask(name+", first page", func() error { _, err := list(nil); return err }),
			ask(name+", last page", func() error { _, err := list(last); return err }),
		)
	}
	readDay := func(after *journal.Position) (securestore.Hidden[journal.ListPage], error) {
		page, err := j.Day(date(aDay), after)
		return securestore.Hide(journal.ListPage{Next: page.Reveal().Next}), err
	}
	list := func(within journal.Range) pages {
		return func(after *journal.Position) (securestore.Hidden[journal.ListPage], error) {
			return j.List(ctx, within, after)
		}
	}
	lastOfDay, dayErr := lastPage(readDay)
	last, allErr := lastPage(list(journal.Range{}))
	if err := errors.Join(dayErr, allErr); err != nil {
		return found, err
	}
	err = errors.Join(
		askPages("a day", readDay, lastOfDay),
		askPages("all days", list(journal.Range{}), last),
		askPages("all days with the tag", list(withTag), last),
		ask("six weeks in the calendar", func() error {
			_, err := j.Days(date(aDay.AddDate(0, 0, -21)), date(aDay.AddDate(0, 0, 20)))
			return err
		}),
		ask("all tags", func() error { _, err := j.Tags(); return err }),
		change("delete it", func() error { return j.DeleteTag(ctx, everywhere, time.Now()) }),
		askPages("Recently deleted", j.RecentlyDeleted, nil),
		ask("all tags, one of them deleted", func() error { _, err := j.Tags(); return err }),
		change("restore it", func() error { return j.RestoreTag(ctx, everywhere, time.Now()) }),
		change("merge it into another tag", func() error { return j.MergeTags(ctx, everywhere, other, time.Now()) }),
		change("delete it for good", func() error { return j.DeleteTagForGood(ctx, everywhere, time.Now()) }),
	)
	return found, err
}
