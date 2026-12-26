package web

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/export"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/ui"
)

var (
	errFolderMissing     = &problem{status: http.StatusBadRequest, Code: "export_folder_missing"}
	errFolderNotWritable = &problem{status: http.StatusConflict, Code: "export_folder_not_writable"}
)

// exportJournal stops when the page is closed or loses its connection, which is also how the writer stops it.
func (s *Server) exportJournal(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	var body struct {
		Folder string `json:"folder"`
		place
	}
	if err := receive(w, r, &body); err != nil {
		return err
	}
	now, err := journal.LocalTime(s.app.Now(), body.Offset)
	if err != nil {
		return err
	}
	// Windows Explorer puts quotes around a path that it copies.
	folder := strings.Trim(strings.TrimSpace(body.Folder), `"`)
	if !filepath.IsAbs(folder) {
		return errFolderMissing
	}
	var name string
	err = handle.StoppableJob(r.Context(), func(ctx context.Context, j *journal.Journal) (err error) {
		name, err = export.Write(ctx, j, folder, now, readme(j, now))
		return err
	})
	switch {
	case errors.Is(err, export.ErrNoFolder):
		return errFolderMissing
	case errors.Is(err, export.ErrNotWritable) && !disk.IsFull(err):
		return errFolderNotWritable
	case err != nil:
		return err
	}
	return send(w, http.StatusOK, map[string]string{"folder": filepath.Join(folder, name)})
}

func readme(j *journal.Journal, now time.Time) string {
	text := ui.Text("export_readme", "date", now.Format(time.DateOnly))
	damage := j.Damage()
	if damage != (journal.Damage{}) {
		text += ui.Text("export_readme_damage")
	}
	if damage.Items > 0 {
		text += ui.Text("export_readme_damaged_items", "number", strconv.Itoa(damage.Items))
	}
	return text
}
