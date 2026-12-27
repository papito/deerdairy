package web

import (
	"context"
	"net/http"
	"time"

	"github.com/papito/deerdairy/internal/app"
)

func (s *Server) lastCheck(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	found, err := handle.Checked(r.Context())
	return sendChecked(w, found, err)
}

// checkJournal finishes even if the page is closed or loses its connection meanwhile. Only locking stops it.
func (s *Server) checkJournal(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	found, err := handle.CheckNow(context.WithoutCancel(r.Context()))
	return sendChecked(w, found, sayChangedElsewhere(err))
}

func sendChecked(w http.ResponseWriter, found app.Checked, err error) error {
	if err != nil {
		return err
	}
	return send(w, http.StatusOK, struct {
		Finished    time.Time `json:"finished,omitzero"`
		Database    bool      `json:"database,omitzero"`
		Attachments int       `json:"attachments,omitzero"`
	}(found))
}
