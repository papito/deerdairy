package web

import (
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/securestore"
)

// problem is an answer that says why a request failed.
type problem struct {
	status  int
	Code    string `json:"error"`
	Seconds int    `json:"seconds,omitzero"` // to wait before the next try
}

func (p *problem) Error() string { return p.Code }

var (
	errRefused      = &problem{status: http.StatusForbidden, Code: "refused"}
	errUnauthorized = &problem{status: http.StatusUnauthorized, Code: "unauthorized"}
	errLocked       = &problem{status: http.StatusUnauthorized, Code: "locked"}
	errNotFound     = &problem{status: http.StatusNotFound, Code: "not_found"}
	errWrongMethod  = &problem{status: http.StatusMethodNotAllowed, Code: "wrong_method"}
	errNotJSON      = &problem{status: http.StatusUnsupportedMediaType, Code: "not_json"}
	errTooLarge     = &problem{status: http.StatusRequestEntityTooLarge, Code: "too_large"}
	errBadRequest   = &problem{status: http.StatusBadRequest, Code: "bad_request"}
	errInternal     = &problem{status: http.StatusInternalServerError, Code: "internal"}
)

// known are the errors of other packages that a page can do something about.
var known = []struct {
	err    error
	answer *problem
}{
	{app.ErrLocked, errLocked},
	{app.ErrQuitting, &problem{status: http.StatusServiceUnavailable, Code: "quitting"}},
	{securestore.ErrWrongSecret, &problem{status: http.StatusForbidden, Code: "wrong_secret"}},
	{securestore.ErrNotFound, errNotFound},
	{securestore.ErrJournalExists, &problem{status: http.StatusConflict, Code: "journal_exists"}},
	{securestore.ErrKeySlotsDamaged, &problem{status: http.StatusConflict, Code: "key_slots_damaged"}},
	{securestore.ErrUnreadable, &problem{status: http.StatusConflict, Code: "unreadable"}},
	{securestore.ErrNoPermission, &problem{status: http.StatusConflict, Code: "no_permission"}},
	{securestore.ErrDiskFull, &problem{status: http.StatusInsufficientStorage, Code: "disk_full"}},
}

func answerTo(err error) *problem {
	var answer *problem
	if errors.As(err, &answer) {
		return answer
	}
	var newer *securestore.NewerVersionError
	if errors.As(err, &newer) {
		return &problem{status: http.StatusConflict, Code: "newer"}
	}
	for _, k := range known {
		if errors.Is(err, k.err) {
			return k.answer
		}
	}
	return errInternal
}

func tooEarly(wait time.Duration) error {
	return &problem{status: http.StatusTooManyRequests, Code: "too_early", Seconds: int((wait + time.Second - 1) / time.Second)}
}

// response remembers the status for the log.
type response struct {
	http.ResponseWriter
	status int // 0 before anything is written
}

func (r *response) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *response) Write(content []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(content)
}

// Unwrap is for http.ResponseController.
func (r *response) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func fail(w *response, route string, err error) {
	if w.status != 0 {
		panic(http.ErrAbortHandler) // cuts the connection, so that nobody takes half an answer for a whole one
	}
	answer := answerTo(err)
	if answer == errInternal {
		slog.Error("a request failed", "route", route, "error", err)
	}
	_ = send(w, answer.status, answer)
}

func send(w http.ResponseWriter, status int, value any) error {
	content, err := json.Marshal(value)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(content) // fails only if the page is gone
	return nil
}

const maxJSON = 64 << 10 // bytes

func receive(w http.ResponseWriter, r *http.Request, into any) error {
	if types := r.Header["Content-Type"]; len(types) != 1 || types[0] != "application/json" {
		return errNotJSON
	}
	err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, maxJSON), into, json.RejectUnknownMembers(true))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return errTooLarge
	} else if err != nil {
		slog.Debug("received JSON that cannot be used", "error", err)
		return errBadRequest
	}
	return nil
}
