package web

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/export"
	"github.com/papito/deerdairy/internal/journal"
)

var (
	errFolderMissing     = &problem{status: http.StatusBadRequest, Code: "export_folder_missing"}
	errFolderNotWritable = &problem{status: http.StatusConflict, Code: "export_folder_not_writable"}
	errNoEntries         = &problem{status: http.StatusConflict, Code: "export_no_entries"}
)

// exportJournal stops when the page is closed or loses its connection, which is also how the writer stops it.
func (s *Server) exportJournal(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	var body struct {
		Folder string `json:"folder"`
		journal.Range
		place
	}
	if err := receive(w, r, &body); err != nil {
		return err
	}
	now, err := journal.LocalTime(s.app.Now(), body.Offset)
	if err != nil {
		return err
	}
	folder, absolute := pastedFolder(body.Folder)
	if !absolute {
		return errFolderMissing
	}
	var exported export.Exported
	err = handle.StoppableJob(r.Context(), func(ctx context.Context, j *journal.Journal) (err error) {
		exported, err = export.Write(ctx, j, body.Range, folder, now)
		return err
	})
	switch {
	case errors.Is(err, export.ErrNoFolder):
		return errFolderMissing
	case errors.Is(err, export.ErrNotWritable) && !disk.IsFull(err):
		return errFolderNotWritable
	case errors.Is(err, export.ErrNoEntries):
		return errNoEntries
	case err != nil:
		return err
	}
	return send(w, http.StatusOK, struct {
		Folder             string `json:"folder"`
		AttachmentsMissing bool   `json:"attachmentsMissing,omitzero"`
	}{filepath.Join(folder, exported.Folder), exported.AttachmentsMissing})
}
