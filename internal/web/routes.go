package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
	"github.com/papito/deerdairy/internal/settings"
)

type route struct {
	pattern string // with a method
	guard   guard
}

// guard can only be made with the functions below, so that every route says who can use it.
type guard struct {
	access access
	handle func(http.ResponseWriter, *http.Request, *app.Handle) error
}

type handler func(http.ResponseWriter, *http.Request) error

func (h handler) needing(access access) guard {
	return guard{access, func(w http.ResponseWriter, r *http.Request, _ *app.Handle) error { return h(w, r) }}
}

func withLaunchToken(h handler) guard { return h.needing(launchToken) }
func withTabToken(h handler) guard    { return h.needing(tabToken) }

// inSession passes a handle only if the request has the second secret. That handle can end at any moment.
func inSession(handle func(http.ResponseWriter, *http.Request, *app.Handle) error) guard {
	return guard{session, handle}
}

func withOpenJournal(handle func(http.ResponseWriter, *http.Request, *app.Handle) error) guard {
	return guard{openJournal, handle}
}

// withLimitedJournal is for what a session that has used the recovery key may do before it sets a new passphrase.
func withLimitedJournal(handle func(http.ResponseWriter, *http.Request, *app.Handle) error) guard {
	return guard{limitedJournal, handle}
}

// withFileAddress needs a pattern with {address}.
func withFileAddress(handle func(http.ResponseWriter, *http.Request, *app.Handle) error) guard {
	return guard{fileAddress, handle}
}

const tabPath = "/api/tab"

func (s *Server) routes() []route {
	return []route{
		{"POST /api/session", withLaunchToken(s.startSession)},
		{"POST " + tabPath, withTabToken(s.openTab)},
		{"GET /api/state", inSession(s.state)},
		{"POST /api/journal", inSession(s.createJournal)},
		{"POST /api/unlock", inSession(s.unlock)},
		{"POST /api/set-aside", inSession(s.setAside)},
		{"POST /api/switch", inSession(s.switchJournal)},
		{"POST /api/backups/list", inSession(s.listBackups)},
		{"POST /api/restore", inSession(s.restoreBackup)},
		{"POST /api/lock", withLimitedJournal(s.lock)},
		{"POST /api/quit", inSession(s.quit)},

		{"POST /api/events", inSession(s.sendEvents)},
		{"POST /api/contact", inSession(s.noteContact)},
		{"POST /api/goodbye", inSession(s.noteGoodbye)},
		{"POST /api/activity", withLimitedJournal(s.noteActivity)},

		{"POST /api/passphrase/suggestion", inSession(s.suggestPassphrase)},
		{"POST /api/passphrase/check", inSession(s.checkNewPassphrase)},
		{"POST /api/passphrase", withLimitedJournal(s.changePassphrase)},
		{"POST /api/recovery-key/suggestion", inSession(s.suggestRecoveryKey)},
		{"POST /api/recovery-key/read", inSession(s.readRecoveryKey)},
		{"POST /api/recovery-key", withOpenJournal(s.setRecoveryKey)},
		{"POST /api/recovery-key/check", withOpenJournal(s.checkRecoveryKey)},
		{"POST /api/recovery-key/remove", withOpenJournal(s.removeRecoveryKey)},
		{"GET /api/settings", withOpenJournal(s.settings)},
		{"POST /api/settings", withOpenJournal(s.changeSettings)},
		{"POST /api/theme", withOpenJournal(s.changeTheme)},
		{"GET /api/backups", withOpenJournal(s.backups)},
		{"POST /api/backups/folder", withOpenJournal(s.setBackupFolder)},
		{"POST /api/backups/make", withOpenJournal(s.makeBackup)},
		{"GET /api/backups/older", withOpenJournal(s.olderCopies)},
		{"POST /api/backups/delete-older", withOpenJournal(s.deleteOlderCopies)},
		{"GET /api/check", withOpenJournal(s.lastCheck)},
		{"POST /api/check", withOpenJournal(s.checkJournal)},

		{"POST /api/attachments/add", withOpenJournal(addAttachment)},
		{"POST /api/attachments/addresses", withOpenJournal(s.fileAddresses)},
		{"POST /api/attachments/{id}/thumbnail", withOpenJournal(addThumbnail)},
		{"GET /files/{address}", withFileAddress(s.showFile)},
		{"GET /files/{address}/thumbnail", withFileAddress(s.showThumbnail)},
		{"GET /files/{address}/save", withFileAddress(s.saveFile)},

		{"POST /api/entries/save", withOpenJournal(s.saveEntry)},
		{"POST /api/entries/read", askAboutOne((*journal.Journal).Entry)},
		{"POST /api/entries/list", question(listEntries)},
		{"POST /api/entries/delete", changeOne(s, (*journal.Journal).Delete)},
		{"POST /api/entries/restore", changeOne(s, (*journal.Journal).Restore)},
		{"POST /api/entries/delete-for-good", changeOne(s, (*journal.Journal).DeleteForGood)},
		{"POST /api/day", question(readDay)},
		{"POST /api/calendar", question(showCalendar)},
		{"POST /api/recently-deleted", question(listDeleted)},
		{"POST /api/past-versions/list", askAboutOne((*journal.Journal).PastVersions)}, // of an entry
		{"POST /api/past-versions/read", askAboutOne((*journal.Journal).PastVersion)},
		{"POST /api/past-versions/restore", changeOne(s, (*journal.Journal).RestorePastVersion)},
		{"POST /api/past-versions/clear", changeOne(s, (*journal.Journal).ClearPastVersions)}, // all of an entry
		{"GET /api/kept", questionWithoutBody(listKept)},
		{"POST /api/kept/told", change(s, markTold)},
		{"GET /api/tags", questionWithoutBody((*journal.Journal).Tags)},
		{"POST /api/tags/change", change(s, changeTag)},
		{"POST /api/tags/merge", change(s, mergeTags)},
		{"POST /api/tags/delete", changeOne(s, (*journal.Journal).DeleteTag)},
		{"POST /api/tags/restore", changeOne(s, (*journal.Journal).RestoreTag)},
		{"POST /api/tags/delete-for-good", changeOne(s, (*journal.Journal).DeleteTagForGood)},

		{"POST /api/export", withOpenJournal(s.exportJournal)},
		{"POST /api/repair", withLimitedJournal(s.repair)},
	}
}

func (s *Server) startSession(w http.ResponseWriter, _ *http.Request) error {
	return send(w, http.StatusOK, map[string]string{"secret": s.sessions.start().Reveal(), "proof": s.proof.Reveal()})
}

func sendSecret(w http.ResponseWriter, secret secret) error {
	return send(w, http.StatusOK, map[string]string{"secret": secret.Reveal()})
}

func (s *Server) openTab(w http.ResponseWriter, _ *http.Request) error {
	if err := s.app.ExpectTab(); err != nil {
		return err
	}
	return done(w, s.OpenTab())
}

// done answers a request that has no result.
func done(w http.ResponseWriter, err error) error {
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
	}
	return err
}

type journalState string

const (
	noJournal      journalState = "none"
	lockedJournal  journalState = "locked"
	openedJournal  journalState = "open"
	journalProblem journalState = "problem"
)

type setAside struct {
	Folder string   `json:"folder"`
	Names  []string `json:"names"` // the latest day first
}

type damage struct {
	Items       int  `json:"items,omitzero"`
	Attachments int  `json:"attachments,omitzero"`
	Structure   bool `json:"structure,omitzero"`
	Summary     bool `json:"summary,omitzero"`
}

func (s *Server) state(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	var state struct {
		Journal journalState `json:"journal"`

		// These are for an unlocked session.
		NewPassphraseNeeded bool                 `json:"newPassphraseNeeded,omitzero"`
		LastChange          time.Time            `json:"lastChange,omitzero"` // missing if it is unknown
		Damage              damage               `json:"damage,omitzero"`
		DamagedItems        journal.DamagedItems `json:"damagedItems,omitzero"`
		ChosenBackupFolder  string               `json:"chosenBackupFolder,omitzero"`

		// These are for a locked one.
		Problem      string           `json:"problem,omitzero"`
		NeedsApp     string           `json:"needsApp,omitzero"` // see problem
		Settings     settings.Problem `json:"settings,omitzero"`
		SetAside     setAside         `json:"setAside,omitzero"`
		BackupFolder string           `json:"backupFolder,omitzero"`
	}
	if handle != nil && handle.Open() {
		err := handle.Use(r.Context(), func(_ context.Context, j *journal.Journal) error {
			state.LastChange, state.Damage, state.DamagedItems = j.LastChange(), damage(j.Damage()), j.DamagedItems()
			return nil
		})
		if err == nil {
			state.Journal, state.NewPassphraseNeeded = openedJournal, s.sessions.usedKey(r) != nil
			state.ChosenBackupFolder = s.app.Settings().Settings().BackupFolder
			return send(w, http.StatusOK, state)
		} else if !errors.Is(err, app.ErrLocked) {
			return err
		}
	}
	state.Settings, state.BackupFolder = s.app.Settings().Problem(), s.app.BackupFolder()
	_, err := s.app.InspectJournal(r.Context())
	if !errors.Is(err, securestore.ErrNotFound) {
		// Browsers keep the images of a page in memory, even with no-store, and show them again without asking the server.
		w.Header().Set("Clear-Site-Data", `"cache"`)
	}
	switch {
	case r.Context().Err() != nil:
		return context.Cause(r.Context())
	case err == nil:
		state.Journal = lockedJournal
	case errors.Is(err, securestore.ErrNotFound):
		state.Journal = noJournal
	default:
		slog.Info("the journal cannot be unlocked", "error", err)
		answer := answerTo(err)
		state.Journal, state.Problem, state.NeedsApp = journalProblem, answer.Code, answer.NeedsApp
	}
	if names, err := s.app.JournalsAside(); err != nil {
		slog.Error("cannot look for journals that were set aside", "error", err)
	} else if names != nil {
		state.SetAside = setAside{s.app.AsideFolder(), names}
	}
	return send(w, http.StatusOK, state)
}
