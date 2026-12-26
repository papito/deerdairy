package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// givenSecret is the passphrase or the recovery key.
type givenSecret struct {
	Passphrase  secret `json:"passphrase"`
	RecoveryKey secret `json:"recoveryKey"`
}

func (g givenSecret) parse() (securestore.Secret, error) {
	passphrase, recoveryKey := g.Passphrase.Reveal(), g.RecoveryKey.Reveal()
	switch {
	case (passphrase == "") == (recoveryKey == ""):
		return nil, errBadRequest
	case passphrase != "":
		return securestore.NewPassphrase(passphrase)
	default:
		return securestore.ParseRecoveryKey(recoveryKey)
	}
}

func (s *Server) createJournal(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	var body givenSecret
	if err := receive(w, r, &body); err != nil {
		return err
	}
	passphrase, err := journal.ChoosePassphrase(body.Passphrase.Reveal())
	if err != nil {
		return err
	}
	var recoveryKey *securestore.RecoveryKey
	if text := body.RecoveryKey.Reveal(); text != "" {
		parsed, err := securestore.ParseRecoveryKey(text)
		if err != nil {
			return err
		}
		recoveryKey = &parsed
	}
	handle, err := s.app.CreateJournal(r.Context(), passphrase, recoveryKey)
	if err != nil {
		return err
	}
	return sendSecret(w, s.sessions.unlock(handle, nil))
}

func (s *Server) unlock(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	var body givenSecret
	if err := receive(w, r, &body); err != nil {
		return err
	}
	given, err := body.parse()
	if err != nil {
		return err
	}
	var handle *app.Handle
	if err := s.trySecret(r.Context(), given, func() (err error) {
		handle, err = s.app.Unlock(r.Context(), given)
		return err
	}); err != nil {
		return err
	}
	return s.sendUnlocked(w, handle, given)
}

func (s *Server) sendUnlocked(w http.ResponseWriter, handle *app.Handle, given securestore.Secret) error {
	var usedKey *securestore.RecoveryKey
	if key, isKey := given.(securestore.RecoveryKey); isKey {
		usedKey = &key
	}
	return sendSecret(w, s.sessions.unlock(handle, usedKey))
}

// trySecret must be used for everything that shows whether a secret of the current journal is right.
func (s *Server) trySecret(ctx context.Context, given securestore.Secret, use func() error) error {
	return explainTry(given, s.tries.try(ctx, use))
}

func explainTry(given securestore.Secret, err error) error {
	if !errors.Is(err, securestore.ErrWrongSecret) {
		return err
	}
	answer := &problem{status: http.StatusForbidden, Code: "wrong_passphrase"}
	if _, isKey := given.(securestore.RecoveryKey); isKey {
		answer.Code = "wrong_recovery_key"
	}
	var wrong *wrongTry
	if errors.As(err, &wrong) {
		answer.Seconds = wholeSeconds(wrong.wait)
	}
	return answer
}

func (s *Server) setAside(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	return done(w, s.tries.between(r.Context(), func() error { return s.app.SetAside(r.Context()) }))
}

func (s *Server) switchJournal(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	var body struct {
		Name string `json:"name"`
	}
	if err := receive(w, r, &body); err != nil {
		return err
	}
	return done(w, s.tries.between(r.Context(), func() error { return s.app.SwitchTo(r.Context(), body.Name) }))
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
	say := func(line string) {
		_, _ = fmt.Fprintln(w, line)
		_ = http.NewResponseController(w).Flush() // both fail only if the page is gone
	}
	return s.app.Follow(r.Context(), page, handle, func() {
		w.Header().Set("Content-Type", "application/x-ndjson")
		// Firefox passes an answer on to the page only when it has some content.
		say(fmt.Sprintf(`{"event":"accepted","proof":%q}`, s.proof.Reveal()))
	}, func(event app.Event) { say(fmt.Sprintf(`{"event":%q}`, event)) })
}

func (s *Server) noteContact(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	page, err := receivePage(w, r)
	if err != nil {
		return err
	}
	if err := s.app.Contact(page, handle); err != nil {
		return err
	}
	return send(w, http.StatusOK, map[string]string{"proof": s.proof.Reveal()})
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
