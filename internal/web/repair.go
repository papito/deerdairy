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
	err := handle.Repair(context.WithoutCancel(r.Context()))
	if errors.Is(err, securestore.ErrChangedElsewhere) && !errors.Is(err, securestore.ErrUnsure) {
		return errChangedElsewhere
	}
	return done(w, err)
}
