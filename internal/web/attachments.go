package web

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

// addAttachment receives the content of one file as the body. The file's name is percent-encoded in X-File-Name.
//
// This is not a Job, because an upload that hangs would then keep the journal open.
func addAttachment(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	name, err := url.PathUnescape(r.Header.Get("X-File-Name"))
	if err != nil {
		return errBadRequest
	}
	connection := http.NewResponseController(w)
	if err := connection.SetReadDeadline(time.Time{}); err != nil {
		return err
	}
	var added securestore.Hidden[journal.Attachment]
	if err := handle.Use(r.Context(), func(ctx context.Context, j *journal.Journal) (err error) {
		defer context.AfterFunc(ctx, func() { _ = connection.SetReadDeadline(time.Now()) })() // the context alone does not end a read
		added, err = j.AddAttachment(ctx, name, r.Header.Get("Content-Type"), r.ContentLength, uploaded{r.Body})
		return err
	}); err != nil {
		// Some browsers read the answer only after they have sent the whole file, and report a broken connection if they cannot.
		_, _ = io.CopyN(io.Discard, r.Body, 10*journal.MaxAttachment)
		return err
	}
	return send(w, http.StatusOK, added.Reveal())
}

// addThumbnail receives a small version of an image as the body.
func addThumbnail(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	original, err := securestore.ParseID(r.PathValue("id"))
	if err != nil {
		return errBadRequest
	}
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, journal.MaxThumbnail))
	if err != nil {
		return notReceived(r, journal.MaxThumbnail, err)
	}
	return done(w, notThere(handle.Use(r.Context(), func(ctx context.Context, j *journal.Journal) error {
		return j.AddThumbnail(ctx, original, content)
	})))
}

// uploaded makes a broken connection look like the end of the file, which then does not have the announced size.
type uploaded struct{ io.Reader }

func (u uploaded) Read(into []byte) (int, error) {
	n, err := u.Reader.Read(into)
	if err != nil && !errors.Is(err, io.EOF) {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}
