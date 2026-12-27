package web

import (
	"net/http"
	"slices"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/backup"
	"github.com/papito/deerdairy/internal/securestore"
)

func (s *Server) backupsIn(pasted string) ([]backup.Backup, error) {
	folder, absolute := pastedFolder(pasted)
	if !absolute {
		return nil, errFolderNotAbsolute
	}
	return s.app.BackupsIn(folder)
}

func (s *Server) listBackups(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	var body struct {
		Folder string `json:"folder"`
	}
	if err := receive(w, r, &body); err != nil {
		return err
	}
	found, err := s.backupsIn(body.Folder)
	if err != nil {
		return err
	}
	type listed struct {
		Journal securestore.ID `json:"journal"`
		Made    time.Time      `json:"made"`
	}
	var answer struct {
		Backups []listed       `json:"backups"`
		Current securestore.ID `json:"current,omitzero"`
	}
	for _, b := range found {
		answer.Backups = append(answer.Backups, listed{b.Journal, b.Made})
	}
	answer.Current, _ = s.app.InspectJournal(r.Context())
	return send(w, http.StatusOK, answer)
}

func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	var body struct {
		givenSecret
		Folder  string         `json:"folder"`
		Journal securestore.ID `json:"journal"`
		Made    time.Time      `json:"made"`
		// WithoutUnreadable leaves out the attachments that cannot be read, instead of failing.
		WithoutUnreadable bool `json:"withoutUnreadable"`
	}
	if err := receive(w, r, &body); err != nil {
		return err
	}
	given, err := body.parse()
	if err != nil {
		return err
	}
	found, err := s.backupsIn(body.Folder)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(found, func(b backup.Backup) bool { return b.Journal == body.Journal && b.Made.Equal(body.Made) })
	if i < 0 {
		return backup.ErrMissing
	}
	var handle *app.Handle
	if err := explainTry(given, s.tries.tryFor(r.Context(), body.Journal, func() (err error) {
		handle, err = s.app.Restore(r.Context(), found[i], given, body.WithoutUnreadable)
		return err
	})); err != nil {
		return err
	}
	return s.sendUnlocked(w, handle, given)
}
