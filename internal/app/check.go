package app

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

const (
	checkEvery      = 30 * 24 * time.Hour
	saveChecksEvery = time.Minute
)

// checkState is readable without the passphrase, so it must not have any content.
type checkState struct {
	Attachments progress         `json:"attachments,omitzero"`
	Copies      progress         `json:"copies,omitzero"`  // in the backup folder
	Damaged     []securestore.ID `json:"damaged,omitzero"` // attachments of the journal
}

type progress struct {
	Finished time.Time      `json:"finished,omitzero"` // the last complete check
	After    securestore.ID `json:"after,omitzero"`    // where a check that was stopped goes on
}

func (p progress) isDue(now time.Time) bool {
	return p.After != (securestore.ID{}) || now.Sub(p.Finished) >= checkEvery || p.Finished.After(now) // the clock was wrong then
}

func (a *App) checkStatePath() string { return filepath.Join(a.journalFolder(), "checks.json") }

func (a *App) readCheckState() (state checkState) {
	content, err := os.ReadFile(a.checkStatePath())
	if err == nil {
		err = json.Unmarshal(content, &state)
	}
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Info("could not read when the journal was last checked", "error", err)
		}
		return checkState{}
	}
	return state
}

// setDamaged returns whether this is news.
func (s *checkState) setDamaged(id securestore.ID, damaged bool) bool {
	i := slices.Index(s.Damaged, id)
	if (i >= 0) == damaged {
		return false
	}
	if damaged {
		s.Damaged = append(s.Damaged, id)
	} else {
		s.Damaged = slices.Delete(s.Damaged, i, i+1)
	}
	return true
}

type checks struct {
	path string

	mu      sync.Mutex
	state   checkState
	changed bool // since the state was saved
	saved   time.Time
	closed  bool

	damagedDatabase bool
	// unusableCopies has the chosen backup folders with a damaged or missing copy that could not be replaced.
	unusableCopies map[string]bool
}

func newChecks(a *App, j *journal.Journal) *checks {
	c := &checks{path: a.checkStatePath(), state: a.readCheckState(), saved: time.Now(), unusableCopies: make(map[string]bool)}
	c.setDamaged(without(c.state.Damaged, j.DamagedAttachments()), false) // unlocking has read these again, or they are gone
	return c
}

func without(ids, others []securestore.ID) []securestore.ID {
	return slices.DeleteFunc(slices.Clone(ids), func(id securestore.ID) bool { return slices.Contains(others, id) })
}

func (c *checks) setDamaged(ids []securestore.ID, damaged bool) {
	if len(ids) == 0 {
		return
	}
	c.change(func(state *checkState) (isNews bool) {
		for _, id := range ids {
			isNews = state.setDamaged(id, damaged) || isNews
		}
		return isNews
	})
}

func (c *checks) progress() (attachments, copies progress) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Attachments, c.state.Copies
}

// change saves an urgent change at once, and others only from time to time.
func (c *checks) change(change func(*checkState) (isUrgent bool)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.changed = true
	if change(&c.state) || time.Since(c.saved) >= saveChecksEvery {
		c.save()
	}
}

func (c *checks) save() {
	if c.closed || !c.changed {
		return
	}
	content, err := json.Marshal(c.state)
	if err == nil {
		err = disk.Replace(c.path, content)
	}
	if err != nil {
		slog.Info("could not save how far the journal was checked", "error", err)
	}
	c.changed, c.saved = false, time.Now()
}

// close saves the state for the last time, because another journal can be in this folder later.
func (c *checks) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.save()
	c.closed = true
}

func (h *Handle) startChecks() {
	ctx, stop := h.untilLocking(context.Background())
	h.stopChecks = stop
	for _, check := range []func(context.Context, *journal.Journal) error{h.checkAttachments, h.checkCopies} {
		go func() {
			defer Recover()
			if err := h.Use(ctx, check); err != nil && ctx.Err() == nil {
				slog.Info("could not finish a check", "error", err)
			}
		}()
	}
}

func (h *Handle) checkAttachments(ctx context.Context, j *journal.Journal) error {
	earlier, _ := h.checks.progress()
	if !earlier.isDue(h.app.now()) {
		return nil
	}
	err := j.CheckAttachments(ctx, earlier.After, securestore.Gently, func(id securestore.ID, damaged bool) {
		h.checks.change(func(state *checkState) bool {
			state.Attachments.After = id
			return state.setDamaged(id, damaged)
		})
	})
	if err == nil {
		h.finishAttachments()
	}
	return err
}

func (h *Handle) finishAttachments() {
	h.checks.change(func(state *checkState) bool { state.Attachments = h.finishedNow(); return true })
}

func (h *Handle) finishedNow() progress { return progress{Finished: h.app.now().UTC().Round(0)} }

func (h *Handle) checkCopies(ctx context.Context, j *journal.Journal) error {
	select {
	case <-h.triedBackup: // it may have to copy everything first
	case <-ctx.Done():
		return ctx.Err()
	}
	_, earlier := h.checks.progress()
	if !earlier.isDue(h.app.now()) {
		return nil
	}
	chosen := h.app.chosenBackupFolder()
	err := backup.CheckCopies(ctx, j, h.app.backupRoot(chosen), earlier.After, func(id securestore.ID, damaged bool) {
		h.checks.change(func(state *checkState) bool {
			state.Copies.After = id
			return damaged && state.setDamaged(id, true)
		})
	})
	if err == nil {
		h.checks.change(func(state *checkState) bool { state.Copies = h.finishedNow(); return true })
	} else if errors.Is(err, backup.ErrCopyUnusable) && h.app.checkBackupFolder(chosen) == nil {
		h.checks.noteUnusableCopy(chosen)
	}
	return err
}

func (c *checks) noteUnusableCopy(chosen string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.unusableCopies[chosen] = true
}

func (c *checks) hasUnusableCopy(chosen string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.unusableCopies[chosen]
}

type Checked struct {
	Finished time.Time // when all attachments of the journal were last read completely. Zero if that never happened
	// These were found to be damaged since the journal was unlocked. journal.Damage does not count them until it is unlocked again.
	Database    bool
	Attachments int
}

func (h *Handle) Checked(ctx context.Context) (found Checked, err error) {
	err = h.Use(ctx, func(_ context.Context, j *journal.Journal) error {
		known := j.DamagedAttachments()
		h.checks.mu.Lock()
		defer h.checks.mu.Unlock()
		state := h.checks.state
		found = Checked{state.Attachments.Finished, h.checks.damagedDatabase, len(without(state.Damaged, known))}
		return nil
	})
	return found, err
}

// CheckNow reads the whole journal, with all its attachments. It counts as activity. Locking stops it.
func (h *Handle) CheckNow(ctx context.Context) (Checked, error) {
	h.stopChecks()
	err := h.StoppableJob(ctx, func(ctx context.Context, j *journal.Journal) error {
		err := j.CheckDatabase(ctx)
		if errors.Is(err, securestore.ErrDamaged) {
			h.checks.noteDamagedDatabase()
			err = nil
		}
		if err == nil {
			err = j.CheckAttachments(ctx, securestore.ID{}, securestore.FullSpeed, func(id securestore.ID, damaged bool) {
				h.checks.change(func(state *checkState) bool { return state.setDamaged(id, damaged) })
			})
		}
		if err != nil && ctx.Err() != nil {
			return context.Cause(ctx)
		} else if err == nil {
			h.finishAttachments()
		}
		return err
	})
	if err != nil {
		slog.Info("could not finish a check", "error", err)
		return Checked{}, err
	}
	return h.Checked(ctx)
}

func (c *checks) noteDamagedDatabase() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.damagedDatabase = true
}
