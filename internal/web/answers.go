package web

import (
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
	"github.com/papito/deerdairy/internal/settings"
)

// problem is an answer that says why a request failed.
type problem struct {
	status  int
	Code    string `json:"error"`
	Seconds int    `json:"seconds,omitzero"` // to wait before the next try
	// NeedsApp is the oldest app version that can open the journal, if this one is too old.
	NeedsApp string `json:"needsApp,omitzero"`

	// These describe a typo: see [securestore.RecoveryKeyTypoError].
	Unusable   string `json:"unusable,omitzero"`
	Group      int    `json:"group,omitzero"`
	Characters int    `json:"characters,omitzero"`

	Tag     securestore.ID `json:"tag,omitzero"`     // that already has the name
	Address string         `json:"address,omitzero"` // of a link or image that cannot be saved
}

func (p *problem) Error() string { return p.Code }

var (
	errRefused      = &problem{status: http.StatusForbidden, Code: "refused"}
	errUnauthorized = &problem{status: http.StatusUnauthorized, Code: "unauthorized"}
	// errNoPassphrase is for a session that has used the recovery key, and has to set a new passphrase first.
	errNoPassphrase = &problem{status: http.StatusForbidden, Code: "new_passphrase_needed"}
	errLocked       = &problem{status: http.StatusUnauthorized, Code: "locked"}
	errNotFound     = &problem{status: http.StatusNotFound, Code: "not_found"}
	// errGone means that an entry, a past version or a tag is not there anymore, or not where the page thinks.
	errGone        = &problem{status: http.StatusNotFound, Code: "gone"}
	errWrongMethod = &problem{status: http.StatusMethodNotAllowed, Code: "wrong_method"}
	errNotJSON     = &problem{status: http.StatusUnsupportedMediaType, Code: "not_json"}
	errTooLarge    = &problem{status: http.StatusRequestEntityTooLarge, Code: "too_large"}
	errBadRequest  = &problem{status: http.StatusBadRequest, Code: "bad_request"}
	// errRepeated says nothing about how the first request ended.
	errRepeated = &problem{status: http.StatusConflict, Code: "repeated"}
	errDiskFull = &problem{status: http.StatusInsufficientStorage, Code: "disk_full"}
	errInternal = &problem{status: http.StatusInternalServerError, Code: "internal"}
)

// known are the errors of other packages that a page can do something about.
var known = []struct {
	err    error
	answer *problem
}{
	{app.ErrLocked, errLocked},
	{app.ErrQuitting, &problem{status: http.StatusServiceUnavailable, Code: "quitting"}},
	{app.ErrJournalOpen, &problem{status: http.StatusConflict, Code: "journal_open"}},
	// This comes before the errors that say why, because they would mean that there is no new backup.
	{backup.ErrNotAllDeleted, &problem{status: http.StatusConflict, Code: "older_copies_left"}},
	{app.ErrBackupFolderMissing, &problem{status: http.StatusConflict, Code: "backup_folder_missing"}},
	{app.ErrBackupFolderNotReadable, &problem{status: http.StatusConflict, Code: "backup_folder_not_readable"}},
	{app.ErrBackupFolderNotWritable, &problem{status: http.StatusConflict, Code: "backup_folder_not_writable"}},
	{backup.ErrAttachmentsGone, &problem{status: http.StatusConflict, Code: "backup_attachments_gone"}},
	{backup.ErrAttachmentsUnreadable, &problem{status: http.StatusConflict, Code: "backup_attachments_unreadable"}},
	{backup.ErrCopyUnusable, &problem{status: http.StatusConflict, Code: "backup_copy_unusable"}},
	{backup.ErrDamaged, &problem{status: http.StatusConflict, Code: "backup_not_readable"}},
	{backup.ErrMissing, &problem{status: http.StatusNotFound, Code: "backup_missing"}},
	{backup.ErrUnusable, &problem{status: http.StatusConflict, Code: "backup_unusable"}},
	{disk.ErrInUse, &problem{status: http.StatusConflict, Code: "in_use"}},
	{journal.ErrPassphraseTooShort, &problem{status: http.StatusBadRequest, Code: "passphrase_too_short"}},
	{journal.ErrPassphraseCommon, &problem{status: http.StatusBadRequest, Code: "passphrase_common"}},
	{journal.ErrPassphraseRepeats, &problem{status: http.StatusBadRequest, Code: "passphrase_repeats"}},
	{journal.ErrPassphraseSequence, &problem{status: http.StatusBadRequest, Code: "passphrase_sequence"}},
	{journal.ErrAttachmentTooLarge, &problem{status: http.StatusRequestEntityTooLarge, Code: "attachment_too_large"}},
	{journal.ErrFileNameUnusable, errBadRequest},
	{journal.ErrNotAThumbnail, errBadRequest},
	{journal.ErrInvalidSettings, errBadRequest},
	{journal.ErrInvalidSave, errBadRequest},
	{journal.ErrNoSuchColor, errBadRequest},
	{journal.ErrNotSearchable, &problem{status: http.StatusServiceUnavailable, Code: "not_searchable"}},
	{journal.ErrNotAnEmoji, &problem{status: http.StatusBadRequest, Code: "not_an_emoji"}},
	{journal.ErrTagNameTooLong, &problem{status: http.StatusBadRequest, Code: "tag_name_too_long"}},
	{journal.ErrTagNameUnusable, &problem{status: http.StatusBadRequest, Code: "tag_name_unusable"}},
	{securestore.ErrDamaged, &problem{status: http.StatusConflict, Code: "damaged"}},
	{securestore.ErrNotFound, errNotFound},
	{securestore.ErrJournalExists, &problem{status: http.StatusConflict, Code: "journal_exists"}},
	{securestore.ErrKeySlotsDamaged, &problem{status: http.StatusConflict, Code: "key_slots_damaged"}},
	{securestore.ErrUnreadable, &problem{status: http.StatusConflict, Code: "unreadable"}},
	{securestore.ErrNoPermission, &problem{status: http.StatusConflict, Code: "no_permission"}},
	{securestore.ErrDiskFull, errDiskFull},
	{securestore.ErrWrongSize, errBadRequest},
	{settings.ErrUnreadable, &problem{status: http.StatusConflict, Code: "settings_unreadable"}},
}

func answerTo(err error) *problem {
	var answer *problem
	if errors.As(err, &answer) {
		return answer
	}
	if errors.Is(err, securestore.ErrUnsure) {
		return errInternal // the other codes would mean that nothing was changed
	}
	var newer *securestore.NewerVersionError
	if errors.As(err, &newer) && !errors.Is(err, backup.ErrUnusable) {
		return &problem{status: http.StatusConflict, Code: "newer", NeedsApp: newer.OldestApp}
	}
	var typo *securestore.RecoveryKeyTypoError
	if errors.As(err, &typo) {
		return &problem{status: http.StatusBadRequest, Code: "recovery_key_typo", Unusable: typo.Unusable, Group: typo.Group, Characters: typo.Characters}
	}
	var taken *journal.TagNameTakenError
	if errors.As(err, &taken) {
		return &problem{status: http.StatusConflict, Code: "tag_name_taken", Tag: taken.Tag}
	}
	var refused *journal.AddressError
	if errors.As(err, &refused) {
		code := "link_not_allowed"
		if refused.IsImage {
			code = "image_not_allowed"
		}
		return &problem{status: http.StatusBadRequest, Code: code, Address: refused.Address.Reveal()}
	}
	for _, k := range known {
		if errors.Is(err, k.err) {
			return k.answer
		}
	}
	if disk.IsFull(err) { // while saving settings.json
		return errDiskFull
	}
	return errInternal
}

func tooEarly(wait time.Duration) error {
	return &problem{status: http.StatusTooManyRequests, Code: "too_early", Seconds: wholeSeconds(wait)}
}

func wholeSeconds(wait time.Duration) int { return int((wait + time.Second - 1) / time.Second) }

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
	return receiveUpTo(w, r, maxJSON, into)
}

func receiveUpTo(w http.ResponseWriter, r *http.Request, limit int64, into any) error {
	if types := r.Header["Content-Type"]; len(types) != 1 || types[0] != "application/json" {
		return errNotJSON
	}
	if err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, limit), into, json.RejectUnknownMembers(true)); err != nil {
		slog.Debug("received JSON that cannot be used", "error", err)
		return notReceived(r, limit, err)
	}
	return nil
}

func notReceived(r *http.Request, limit int64, err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		// A browser that cannot send the rest may never read the answer.
		_, _ = io.CopyN(io.Discard, r.Body, 10*limit)
		return errTooLarge
	}
	return errBadRequest
}
