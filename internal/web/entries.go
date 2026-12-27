package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// maxEntry limits a request that saves an entry. No text that a person writes gets this long.
const maxEntry = 10 << 20 // bytes

// place is where the writer is: how many minutes the time there is ahead of UTC. It is part of the body of every change.
type place struct {
	Offset int `json:"offset"`
}

func (p place) minutes() int { return p.Offset }

// change finishes even if the page is closed or loses its connection meanwhile. Only locking stops it.
func change[Body interface{ minutes() int }](s *Server, do func(context.Context, *journal.Journal, Body, time.Time) error) guard {
	return withOpenJournal(func(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
		var body Body
		if err := receive(w, r, &body); err != nil {
			return err
		}
		now, err := journal.LocalTime(s.app.Now(), body.minutes())
		if err != nil {
			return err
		}
		return done(w, notThere(handle.Job(context.WithoutCancel(r.Context()), func(ctx context.Context, j *journal.Journal) error {
			return do(ctx, j, body, now)
		})))
	})
}

// notThere tells a missing part of the journal from a missing journal.
func notThere(err error) error {
	if errors.Is(err, securestore.ErrNotFound) {
		return errGone
	}
	return err
}

type oneThing struct {
	ID securestore.ID `json:"id"`
}

// changeOne is for a change that needs only the identifier of an entry, a past version or a tag.
func changeOne(s *Server, do func(*journal.Journal, context.Context, securestore.ID, time.Time) error) guard {
	type body struct {
		oneThing
		place
	}
	return change(s, func(ctx context.Context, j *journal.Journal, body body, now time.Time) error {
		return do(j, ctx, body.ID, now)
	})
}

func (s *Server) saveEntry(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	var body struct {
		journal.Save
		place
	}
	if err := receiveUpTo(w, r, maxEntry, &body); err != nil {
		return err
	}
	now, err := journal.LocalTime(s.app.Now(), body.Offset)
	if err != nil {
		return err
	}
	var saved journal.Saved
	// This is not a Job, because a page that keeps trying to save would then keep the journal open.
	if err := handle.Use(context.WithoutCancel(r.Context()), func(ctx context.Context, j *journal.Journal) (err error) {
		saved, err = j.Save(ctx, body.Save, now)
		return err
	}); err != nil {
		return err
	}
	return send(w, http.StatusOK, saved)
}

type changedTag struct {
	journal.TagChange
	place
}

func changeTag(ctx context.Context, j *journal.Journal, body changedTag, now time.Time) error {
	return j.ChangeTag(ctx, body.TagChange, now)
}

type mergedTags struct {
	oneThing
	Into securestore.ID `json:"into"`
	place
}

func mergeTags(ctx context.Context, j *journal.Journal, body mergedTags, now time.Time) error {
	return j.MergeTags(ctx, body.ID, body.Into, now)
}

type toldAbout struct {
	Kept []journal.KeptAt `json:"kept"`
	place
}

func markTold(ctx context.Context, j *journal.Journal, body toldAbout, _ time.Time) error {
	return j.MarkTold(ctx, body.Kept)
}

func question[Body, Answer any](ask func(context.Context, *journal.Journal, Body) (securestore.Hidden[Answer], error)) guard {
	return withOpenJournal(func(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
		var body Body
		if err := receive(w, r, &body); err != nil {
			return err
		}
		return answer(w, r, handle, func(ctx context.Context, j *journal.Journal) (securestore.Hidden[Answer], error) {
			return ask(ctx, j, body)
		})
	})
}

func questionWithoutBody[Answer any](ask func(*journal.Journal) (securestore.Hidden[Answer], error)) guard {
	return withOpenJournal(func(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
		return answer(w, r, handle, func(_ context.Context, j *journal.Journal) (securestore.Hidden[Answer], error) { return ask(j) })
	})
}

func answer[Answer any](w http.ResponseWriter, r *http.Request, handle *app.Handle, ask func(context.Context, *journal.Journal) (securestore.Hidden[Answer], error)) error {
	var found securestore.Hidden[Answer]
	if err := handle.Use(r.Context(), func(ctx context.Context, j *journal.Journal) (err error) {
		found, err = ask(ctx, j)
		return err
	}); err != nil {
		return notThere(err)
	}
	return send(w, http.StatusOK, found.Reveal())
}

// askAboutOne is for a question that needs only the identifier of an entry or a past version.
func askAboutOne[Answer any](ask func(*journal.Journal, securestore.ID) (securestore.Hidden[Answer], error)) guard {
	return question(func(_ context.Context, j *journal.Journal, body oneThing) (securestore.Hidden[Answer], error) {
		return ask(j, body.ID)
	})
}

type nextPage struct {
	After *journal.Position `json:"after"` // what the last answer had in next, or missing for the first page
}

type dayAsked struct {
	Date journal.Date `json:"date"`
	nextPage
}

func readDay(_ context.Context, j *journal.Journal, body dayAsked) (none securestore.Hidden[journal.DayPage], _ error) {
	if body.Date == "" {
		return none, errBadRequest
	}
	return j.Day(body.Date, body.After)
}

type listAsked struct {
	journal.Range
	nextPage
}

func listEntries(ctx context.Context, j *journal.Journal, body listAsked) (securestore.Hidden[journal.ListPage], error) {
	return j.List(ctx, body.Range, body.After)
}

func listDeleted(_ context.Context, j *journal.Journal, body nextPage) (securestore.Hidden[journal.ListPage], error) {
	return j.RecentlyDeleted(body.After)
}

type calendarAsked struct {
	From journal.Date `json:"from"`
	To   journal.Date `json:"to"`
}

func showCalendar(_ context.Context, j *journal.Journal, body calendarAsked) (securestore.Hidden[[]journal.DaySummary], error) {
	return j.Days(body.From, body.To)
}

func listKept(j *journal.Journal) (securestore.Hidden[[]journal.KeptAt], error) {
	kept, err := j.NotYetTold()
	return securestore.Hide(kept), err
}
