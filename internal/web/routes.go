package web

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/papito/deerdairy/internal/app"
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
func inSession(h handler) guard       { return h.needing(session) }

func withOpenJournal(handle func(http.ResponseWriter, *http.Request, *app.Handle) error) guard {
	return guard{openJournal, handle}
}

const tabPath = "/api/tab"

func (s *Server) routes() []route {
	return []route{
		{"POST /api/session", withLaunchToken(s.startSession)},
		{"POST " + tabPath, withTabToken(s.openTab)},
		{"GET /api/state", inSession(s.state)},
	}
}

func (s *Server) startSession(w http.ResponseWriter, _ *http.Request) error {
	return send(w, http.StatusOK, map[string]string{"secret": s.sessions.start().Reveal()})
}

func (s *Server) openTab(w http.ResponseWriter, _ *http.Request) error {
	if err := s.OpenTab(); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type journalState string

const (
	noJournal      journalState = "none"
	lockedJournal  journalState = "locked"
	journalProblem journalState = "problem"
)

func (s *Server) state(w http.ResponseWriter, _ *http.Request) error {
	var state struct {
		Journal journalState `json:"journal"`
		Problem string       `json:"problem,omitzero"`
		// NeedsApp is the oldest app version that can open the journal, if this one is too old.
		NeedsApp string           `json:"needsApp,omitzero"`
		Settings settings.Problem `json:"settings,omitzero"`
	}
	state.Settings = s.app.Settings().Problem()
	exists, err := s.app.InspectJournal()
	switch {
	case err != nil:
		slog.Info("the journal cannot be unlocked", "error", err)
		state.Journal, state.Problem = journalProblem, problemCode(err)
		var newer *securestore.NewerVersionError
		if errors.As(err, &newer) {
			state.NeedsApp = newer.OldestApp
		}
	case exists:
		state.Journal = lockedJournal
	default:
		state.Journal = noJournal
	}
	return send(w, http.StatusOK, state)
}

func problemCode(err error) string {
	var newer *securestore.NewerVersionError
	switch {
	case errors.As(err, &newer):
		return "newer"
	case errors.Is(err, securestore.ErrKeySlotsDamaged):
		return "key_slots_damaged"
	case errors.Is(err, securestore.ErrUnreadable):
		return "unreadable"
	case errors.Is(err, securestore.ErrNoPermission):
		return "no_permission"
	case errors.Is(err, securestore.ErrDiskFull):
		return "disk_full"
	}
	return "unknown"
}
