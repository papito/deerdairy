package web

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
	"github.com/papito/deerdairy/internal/settings"
)

func (s *Server) suggestPassphrase(w http.ResponseWriter, _ *http.Request, _ *app.Handle) error {
	return send(w, http.StatusOK, map[string]string{"passphrase": journal.GeneratePassphrase().Reveal()})
}

func (s *Server) checkNewPassphrase(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	var body struct {
		Passphrase secret `json:"passphrase"`
	}
	if err := receive(w, r, &body); err != nil {
		return err
	}
	_, err := journal.ChoosePassphrase(body.Passphrase.Reveal())
	return done(w, err)
}

func (s *Server) suggestRecoveryKey(w http.ResponseWriter, _ *http.Request, _ *app.Handle) error {
	return sendRecoveryKey(w, securestore.NewRecoveryKey())
}

func sendRecoveryKey(w http.ResponseWriter, recoveryKey securestore.RecoveryKey) error {
	return send(w, http.StatusOK, map[string]string{"recoveryKey": recoveryKey.Reveal()})
}

// receiveRecoveryKey must come before any check of the key, because a typo does not count as a wrong try.
func receiveRecoveryKey(w http.ResponseWriter, r *http.Request) (securestore.RecoveryKey, error) {
	var body struct {
		RecoveryKey secret `json:"recoveryKey"`
	}
	if err := receive(w, r, &body); err != nil {
		return securestore.RecoveryKey{}, err
	}
	return securestore.ParseRecoveryKey(body.RecoveryKey.Reveal())
}

// readRecoveryKey answers with the usual way of writing the key, or with what is wrong with it. It does not say whether the key
// opens the journal.
func (s *Server) readRecoveryKey(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	recoveryKey, err := receiveRecoveryKey(w, r)
	if err != nil {
		return err
	}
	return sendRecoveryKey(w, recoveryKey)
}

func (s *Server) checkRecoveryKey(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	recoveryKey, err := receiveRecoveryKey(w, r)
	if err != nil {
		return err
	}
	return done(w, s.trySecret(r.Context(), recoveryKey, func() error {
		return handle.Use(r.Context(), func(ctx context.Context, j *journal.Journal) error { return j.CheckSecret(ctx, recoveryKey) })
	}))
}

// changePassphrase needs the current passphrase or the recovery key, except from a session that has just used the recovery key.
func (s *Server) changePassphrase(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	var body struct {
		givenSecret
		New secret `json:"newPassphrase"`
	}
	if err := receive(w, r, &body); err != nil {
		return err
	}
	chosen, err := journal.ChoosePassphrase(body.New.Reveal())
	if err != nil {
		return err
	}
	var current securestore.Secret
	if usedKey := s.sessions.usedKey(r); usedKey != nil {
		current = *usedKey
	} else if current, err = body.parse(); err != nil {
		return err
	}
	if err := s.changeSecret(r, handle, current, func(ctx context.Context, j *journal.Journal) error {
		return j.ChangePassphrase(ctx, current, chosen)
	}); err != nil {
		return err
	}
	s.sessions.forgetUsedKeys(handle)
	return done(w, nil)
}

func (s *Server) setRecoveryKey(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	var body givenSecret
	if err := receive(w, r, &body); err != nil {
		return err
	}
	recoveryKey, err := securestore.ParseRecoveryKey(body.RecoveryKey.Reveal())
	if err != nil {
		return err
	}
	passphrase, err := securestore.NewPassphrase(body.Passphrase.Reveal())
	if err != nil {
		return errBadRequest
	}
	return done(w, s.changeSecret(r, handle, passphrase, func(ctx context.Context, j *journal.Journal) error {
		return j.SetRecoveryKey(ctx, passphrase, recoveryKey)
	}))
}

func (s *Server) removeRecoveryKey(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	var body struct {
		Passphrase secret `json:"passphrase"`
	}
	if err := receive(w, r, &body); err != nil {
		return err
	}
	passphrase, err := securestore.NewPassphrase(body.Passphrase.Reveal())
	if err != nil {
		return errBadRequest
	}
	return done(w, s.changeSecret(r, handle, passphrase, func(ctx context.Context, j *journal.Journal) error {
		return j.RemoveRecoveryKey(ctx, passphrase)
	}))
}

// changeSecret finishes the change even if the page is closed or loses its connection meanwhile. Only locking stops it.
func (s *Server) changeSecret(r *http.Request, handle *app.Handle, current securestore.Secret, change func(context.Context, *journal.Journal) error) error {
	return s.trySecret(r.Context(), current, func() error { return handle.Job(context.WithoutCancel(r.Context()), change) })
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	var answer struct {
		journal.Settings
		LockChoices    []int          `json:"lockChoices"`
		HasRecoveryKey bool           `json:"hasRecoveryKey"`
		Theme          settings.Theme `json:"theme,omitzero"`
	}
	answer.LockChoices, answer.Theme = journal.LockChoices(), s.app.Settings().Settings().Theme
	if err := handle.Use(r.Context(), func(_ context.Context, j *journal.Journal) error {
		answer.Settings, answer.HasRecoveryKey = j.Settings(), j.HasRecoveryKey()
		return nil
	}); err != nil {
		return err
	}
	return send(w, http.StatusOK, answer)
}

// changeSettings changes only the settings that are in the request, because another tab may have changed the others.
func (s *Server) changeSettings(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	var body jsontext.Value
	if err := receive(w, r, &body); err != nil {
		return err
	}
	set := func(settings *journal.Settings) error {
		return json.Unmarshal(body, settings, json.RejectUnknownMembers(true))
	}
	if set(&journal.Settings{}) != nil {
		return errBadRequest
	}
	return done(w, handle.Use(r.Context(), func(ctx context.Context, j *journal.Journal) error {
		return j.ChangeSettings(ctx, func(settings *journal.Settings) { _ = set(settings) })
	}))
}

// changeTheme also works while the journal is damaged, because the theme is not in the journal.
func (s *Server) changeTheme(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	var body struct {
		Theme *settings.Theme `json:"theme"`
	}
	if err := receive(w, r, &body); err != nil {
		return err
	} else if body.Theme == nil {
		return errBadRequest
	}
	return done(w, s.app.Settings().Change(func(settings *settings.Settings) { settings.Theme = *body.Theme }))
}
