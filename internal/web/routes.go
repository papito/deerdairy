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

// inSession passes a handle only if the request has the second secret. That handle can end at any moment.
func inSession(handle func(http.ResponseWriter, *http.Request, *app.Handle) error) guard {
	return guard{session, handle}
}

func withOpenJournal(handle func(http.ResponseWriter, *http.Request, *app.Handle) error) guard {
	return guard{openJournal, handle}
}

const tabPath = "/api/tab"

func (s *Server) routes() []route {
	return []route{
		{"POST /api/session", withLaunchToken(s.startSession)},
		{"POST " + tabPath, withTabToken(s.openTab)},
		{"GET /api/state", inSession(s.state)},
		{"POST /api/journal", inSession(s.createJournal)},
		{"POST /api/unlock", inSession(s.unlock)},
		{"POST /api/lock", withOpenJournal(s.lock)},
		{"POST /api/quit", inSession(s.quit)},
		{"POST /api/events", inSession(s.sendEvents)},
		{"POST /api/contact", inSession(s.noteContact)},
		{"POST /api/goodbye", inSession(s.noteGoodbye)},
		{"POST /api/activity", withOpenJournal(s.noteActivity)},
	}
}

func (s *Server) startSession(w http.ResponseWriter, _ *http.Request) error {
	return sendSecret(w, s.sessions.start())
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

func (s *Server) state(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	var state struct {
		Journal journalState `json:"journal"`
		Problem string       `json:"problem,omitzero"`
		// NeedsApp is the oldest app version that can open the journal, if this one is too old.
		NeedsApp string           `json:"needsApp,omitzero"`
		Settings settings.Problem `json:"settings,omitzero"`
	}
	state.Settings = s.app.Settings().Problem()
	if handle != nil && handle.Open() {
		state.Journal = openedJournal
		return send(w, http.StatusOK, state)
	}
	exists, err := s.app.InspectJournal(r.Context())
	switch {
	case err != nil && !exists:
		return err
	case err != nil:
		slog.Info("the journal cannot be unlocked", "error", err)
		state.Journal, state.Problem = journalProblem, answerTo(err).Code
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
