package web

import (
	"fmt"
	"net/http"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/securestore"
)

func receivePassphrase(w http.ResponseWriter, r *http.Request) (securestore.Passphrase, error) {
	var body struct {
		Passphrase secret `json:"passphrase"`
	}
	if err := receive(w, r, &body); err != nil {
		return securestore.Passphrase{}, err
	}
	passphrase, err := securestore.NewPassphrase(body.Passphrase.Reveal())
	if err != nil {
		return passphrase, errBadRequest
	}
	return passphrase, nil
}

func (s *Server) createJournal(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	passphrase, err := receivePassphrase(w, r)
	if err != nil {
		return err
	}
	handle, err := s.app.CreateJournal(r.Context(), passphrase, nil)
	if err != nil {
		return err
	}
	return sendSecret(w, s.sessions.unlock(handle))
}

func (s *Server) unlock(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	passphrase, err := receivePassphrase(w, r)
	if err != nil {
		return err
	}
	var handle *app.Handle
	if err := s.tries.try(r.Context(), func() (err error) {
		handle, err = s.app.Unlock(r.Context(), passphrase)
		return err
	}); err != nil {
		return err
	}
	return sendSecret(w, s.sessions.unlock(handle))
}

// lock answers only after the journal is closed.
func (s *Server) lock(w http.ResponseWriter, _ *http.Request, _ *app.Handle) error {
	s.app.Lock(app.ReasonLock)
	return done(w, nil)
}

func (s *Server) quit(w http.ResponseWriter, _ *http.Request, _ *app.Handle) error {
	s.app.Quit(app.ReasonQuit)
	return done(w, nil)
}

func receivePage(w http.ResponseWriter, r *http.Request) (securestore.ID, error) {
	var body struct {
		Page securestore.ID `json:"page"`
	}
	err := receive(w, r, &body)
	if err == nil && body.Page == (securestore.ID{}) {
		err = errBadRequest
	}
	return body.Page, err
}

// sendEvents answers with one line of JSON for each event. The answer stays open until the page or the server ends it.
func (s *Server) sendEvents(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	page, err := receivePage(w, r)
	if err != nil {
		return err
	}
	tell := func(event app.Event) {
		_, _ = fmt.Fprintf(w, "{\"event\":%q}\n", event)
		_ = http.NewResponseController(w).Flush() // both fail only if the page is gone
	}
	return s.app.Follow(r.Context(), page, handle, func() {
		w.Header().Set("Content-Type", "application/x-ndjson")
		tell("accepted") // Firefox passes an answer on to the page only when it has some content
	}, tell)
}

func (s *Server) noteContact(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	page, err := receivePage(w, r)
	if err != nil {
		return err
	}
	return done(w, s.app.Contact(page, handle))
}

func (s *Server) noteGoodbye(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	page, err := receivePage(w, r)
	if err != nil {
		return err
	}
	return done(w, s.app.Goodbye(page, handle))
}

func (s *Server) noteActivity(w http.ResponseWriter, _ *http.Request, handle *app.Handle) error {
	return done(w, handle.Active())
}
