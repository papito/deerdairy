package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/securestore"
)

var errChangedElsewhere = &problem{status: http.StatusConflict, Code: "changed_elsewhere"}

// repair finishes even if the page is closed or loses its connection meanwhile. Only locking stops it.
func (s *Server) repair(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	var body struct {
		// WithoutUnreadable also deletes damaged attachments whose copies in the backups cannot be read, instead of failing.
		WithoutUnreadable bool `json:"withoutUnreadable"`
	}
	if err := receive(w, r, &body); err != nil {
		return err
	}
	return done(w, sayChangedElsewhere(handle.Repair(context.WithoutCancel(r.Context()), body.WithoutUnreadable)))
}

func sayChangedElsewhere(err error) error {
	if errors.Is(err, securestore.ErrChangedElsewhere) && !errors.Is(err, securestore.ErrUnsure) {
		return errChangedElsewhere
	}
	return err
}
