package web

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/export"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

func (s *Server) fileAddresses(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	var body struct {
		IDs []securestore.ID `json:"ids"`
	}
	if err := receive(w, r, &body); err != nil {
		return err
	}
	addresses, err := s.sessions.addressesOf(r, body.IDs)
	if err != nil {
		return err
	}
	return send(w, http.StatusOK, addresses)
}

// showFile is only for images. It sends any other file the way saveFile does.
func (s *Server) showFile(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	return s.sendFile(w, r, handle, (*journal.Journal).OpenAttachment, false)
}

func (s *Server) showThumbnail(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	return s.sendFile(w, r, handle, (*journal.Journal).OpenThumbnail, false)
}

func (s *Server) saveFile(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	return s.sendFile(w, r, handle, (*journal.Journal).OpenAttachment, true)
}

// sendFile breaks the connection if it cannot send the whole file, so that the browser does not treat a partial file as complete.
func (s *Server) sendFile(w http.ResponseWriter, r *http.Request, handle *app.Handle, open func(*journal.Journal, securestore.ID) (*securestore.FileReader, error), save bool) error {
	return handle.Use(r.Context(), func(ctx context.Context, j *journal.Journal) error {
		_, id := s.sessions.file(r)
		file, err := open(j, id)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		content := bufio.NewReader(file)
		if _, err := content.Peek(1); err != nil && !errors.Is(err, io.EOF) {
			return err
		}

		header := w.Header()
		header.Set("Content-Type", file.Type())
		if save || !journal.IsImage(file.Type()) {
			header.Set("Content-Type", "application/octet-stream") // for any other type, Firefox and Safari change the extension
			header.Set("Content-Disposition", "attachment; filename*=UTF-8''"+strings.ReplaceAll(url.QueryEscape(export.SafeName(file.Name())), "+", "%20"))
			header.Add("Content-Security-Policy", "sandbox")
		}
		header.Set("Content-Length", strconv.FormatInt(file.Size(), 10))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return nil
		}
		stop := context.AfterFunc(ctx, func() { _ = http.NewResponseController(w).SetWriteDeadline(time.Now()) }) // the context alone does not end a write
		_, err = io.Copy(w, content)
		if errors.Is(err, securestore.ErrDamaged) {
			slog.Info("an attachment is damaged")
		}
		if !stop() {
			return context.Cause(ctx)
		}
		return err
	})
}
