package journal

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/papito/deerdairy/internal/securestore"
)

var ErrInvalidSave = errors.New("the request to save an entry is not valid")

// Save is what a page sends to save an entry. It is safe to send again, for example if the answer was lost. If the page has no
// answer to an earlier save, the next save must include those changes too, because it can arrive first.
type Save struct {
	Entry securestore.ID `json:"entry"` // made by the page, also for a new entry
	// Session is one editing session. The page makes it each time an entry is opened.
	Session securestore.ID `json:"session"`
	Number  int64          `json:"number"` // counts the saves of a session, from 1
	// Base is the revision that the page has opened or last got. It is 0 for a new entry.
	Base int64                       `json:"base"`
	Text securestore.Hidden[*string] `json:"text"` // nil if it has not changed
	Date Date                        `json:"date"`
}

// Saved is the answer to a Save.
type Saved struct {
	// Revision is 0 if the entry was not saved, because it is new and empty or the save was out of date.
	Revision int64 `json:"revision"`
	// OutOfDate means that the entry was changed elsewhere, for example in another tab, so this save did not change it.
	OutOfDate bool `json:"outOfDate,omitzero"`
	// Kept is where the text of an out-of-date save is now. It is zero if there was none.
	Kept KeptAt `json:"kept,omitzero"`
}

// KeptAt says where the text of an out-of-date save is: in a past version, or in a new entry if the original was deleted.
type KeptAt struct {
	Entry       securestore.ID `json:"entry"`
	PastVersion securestore.ID `json:"pastVersion,omitzero"`
}

type sessionKey struct{ entry, session securestore.ID }

// session is what the journal remembers of an editing session. It is replaced, not changed.
type session struct {
	number int64 // of the last save
	answer Saved // to that save

	// These describe the entry as this session last saved it. They mean nothing once it was changed elsewhere.
	revision    int64
	isNew       bool           // the session created the entry
	openedOn    Date           // the entry date before the session
	pastVersion securestore.ID // has what was there before the session. ID{} if it was not needed yet
	emptied     *entryRecord   // what is left of the entry after the writer has emptied it

	kept         KeptAt // the text of saves that were out of date
	keptRevision int64
}

// LocalTime is the time where the writer is. Go learns about the computer's time zone only once, so the page has to say how
// many minutes the local time is ahead of UTC.
func LocalTime(now time.Time, minutes int) (time.Time, error) {
	if minutes < -12*60 || minutes > 14*60 {
		return time.Time{}, ErrInvalidSave
	}
	return now.Truncate(time.Millisecond).In(time.FixedZone("", minutes*60)), nil
}

func (s Save) check() error {
	text := s.Text.Reveal()
	if s.Entry == (securestore.ID{}) || s.Session == (securestore.ID{}) || s.Number < 1 || s.Date.check() != nil ||
		text != nil && !utf8.ValidString(*text) {
		return ErrInvalidSave
	}
	return nil
}

func (s Save) change(entry *entryRecord) {
	if text := s.Text.Reveal(); text != nil {
		entry.Text = *text
	}
	entry.Date = s.Date
}

// Save saves an entry, unless it was changed elsewhere since the page opened it. In that case the new text is kept
// elsewhere, and later out-of-date saves of the session replace it there. The time must come from LocalTime.
func (j *Journal) Save(ctx context.Context, save Save, now time.Time) (Saved, error) {
	if err := save.check(); err != nil {
		return Saved{}, err
	}
	if err := j.begin(); err != nil {
		return Saved{}, err
	}
	defer j.mu.Unlock()
	key := sessionKey{save.Entry, save.Session}
	var next session
	if last := j.sessions[key]; last != nil {
		next = *last
	}
	if save.Number <= next.number {
		return next.answer, nil
	}
	err := j.update(ctx, now, func(tx *transaction) (err error) {
		if j.isCurrent(save, next) {
			err = j.edit(tx, save, &next, now)
			next.answer = Saved{Revision: next.revision}
		} else {
			err = j.keep(tx, save, &next, now)
			next.answer = Saved{OutOfDate: true, Kept: next.kept}
		}
		next.number = save.Number
		tx.after = append(tx.after, func() { j.sessions[key] = &next })
		return err
	})
	if err != nil {
		return Saved{}, err
	}
	return next.answer, nil
}

func (j *Journal) isCurrent(save Save, last session) bool {
	e := j.entries[save.Entry]
	switch {
	case e == nil:
		return save.Base == 0 || last.emptied != nil && last.revision == 0
	case e.isDeleted():
		return last.emptied != nil && last.revision == e.revision
	default:
		return save.Base == e.revision || last.revision == e.revision
	}
}

func (j *Journal) edit(tx *transaction, save Save, s *session, now time.Time) (err error) {
	stored := j.entries[save.Entry]
	if stored != nil && stored.revision != s.revision {
		*s = session{number: s.number, revision: stored.revision, openedOn: stored.Date, kept: s.kept, keptRevision: s.keptRevision}
	}
	before := entryRecord{Kind: entryKind, written: written{Dialect: dialect}}
	if stored != nil {
		if before, err = tx.entry(save.Entry); err != nil {
			return err
		}
	} else if s.emptied == nil {
		s.isNew, s.openedOn = true, save.Date
	}
	before.WriterNotTold = false // a writer who changes the entry has seen its text
	after := before
	if s.emptied != nil {
		after = *s.emptied
	}
	save.change(&after)

	if after.isEmpty() {
		if s.emptied == nil && stored != nil {
			err = j.empty(tx, before, s, stored, now)
		}
		s.emptied = &after
		return err
	}
	if s.emptied == nil && after.Date == before.Date && after.sameAs(before.written) {
		return nil
	}
	if stored != nil && !s.isNew && s.pastVersion == (securestore.ID{}) && !after.sameAs(before.written) {
		s.pastVersion = securestore.NewID()
		if err := tx.putPastVersion(pastVersion{s.pastVersion, pastVersionRecord{pastVersionKind, save.Entry, now.UTC(), before.written}}); err != nil {
			return err
		}
	}
	if after.Created.IsZero() {
		after.Created = now
	}
	after.Edited = now
	s.emptied, s.revision = nil, tx.Version()
	return tx.putEntry(entry{save.Entry, s.revision, after})
}

// empty removes an entry that the writer has emptied. An entry that is older than the session, or has past versions, goes to
// Recently deleted as it was before the session.
func (j *Journal) empty(tx *transaction, before entryRecord, s *session, stored *entry, now time.Time) error {
	if s.isNew && len(j.pastVersionsOf(stored.id)) == 0 {
		s.revision = 0
		return tx.deleteEntry(stored.id)
	}
	if j.pastVersions[s.pastVersion] != nil { // otherwise there is none, or the writer has cleared it
		found, err := tx.pastVersion(s.pastVersion)
		if err != nil {
			return err
		}
		if err := tx.deletePastVersion(s.pastVersion); err != nil {
			return err
		}
		before.written = found.written
	}
	before.Date, before.Deleted = s.openedOn, now.UTC()
	s.pastVersion, s.revision = securestore.ID{}, tx.Version()
	return tx.putEntry(entry{stored.id, s.revision, before})
}

// keep stores the text of an out-of-date save as a past version, or as a new entry if the original was deleted.
func (j *Journal) keep(tx *transaction, save Save, s *session, now time.Time) (err error) {
	text := save.Text.Reveal()
	if text == nil || strings.TrimSpace(*text) == "" {
		return nil
	}
	original := j.entries[save.Entry]
	kept := entryRecord{Kind: entryKind, written: written{Dialect: dialect}}
	if original != nil {
		if kept, err = tx.entry(save.Entry); err != nil {
			return err
		}
	}
	save.change(&kept)
	kept.Created, kept.Edited, kept.Deleted, kept.WriterNotTold = now, now, time.Time{}, true

	earlier := j.entries[s.kept.Entry]
	if s.kept.PastVersion != (securestore.ID{}) || earlier != nil && earlier.revision != s.keptRevision {
		earlier = nil
	}
	if earlier == nil && original != nil && !original.isDeleted() {
		if j.pastVersions[s.kept.PastVersion] == nil {
			s.kept = KeptAt{save.Entry, securestore.NewID()}
		}
		return tx.putPastVersion(pastVersion{s.kept.PastVersion, pastVersionRecord{pastVersionKind, save.Entry, now.UTC(), kept.written}})
	}
	if j.pastVersions[s.kept.PastVersion] != nil {
		if err := tx.deletePastVersion(s.kept.PastVersion); err != nil {
			return err
		}
	}
	if earlier != nil {
		kept.Created = earlier.Created
	} else {
		s.kept = KeptAt{Entry: securestore.NewID()}
	}
	s.keptRevision = tx.Version()
	return tx.putEntry(entry{s.kept.Entry, s.keptRevision, kept})
}
