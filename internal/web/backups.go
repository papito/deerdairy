package web

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/papito/deerdairy/internal/app"
)

var errFolderNotAbsolute = &problem{status: http.StatusBadRequest, Code: "folder_not_absolute"}

func (s *Server) backups(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	found, err := handle.Backups(r.Context())
	if err != nil {
		return err
	}
	answer := struct {
		Folder  string    `json:"folder,omitzero"`
		Last    time.Time `json:"last,omitzero"`
		Overdue bool      `json:"overdue,omitzero"`
		Problem string    `json:"problem,omitzero"`
		Running bool      `json:"running,omitzero"`
	}{Folder: found.Folder, Last: found.Last, Overdue: found.Overdue, Running: found.Running}
	if found.Problem != nil {
		answer.Problem = answerTo(found.Problem).Code
	}
	return send(w, http.StatusOK, answer)
}

func (s *Server) setBackupFolder(w http.ResponseWriter, r *http.Request, _ *app.Handle) error {
	var body struct {
		Folder string `json:"folder"`
	}
	if err := receive(w, r, &body); err != nil {
		return err
	}
	folder, absolute := pastedFolder(body.Folder)
	if folder != "" && !absolute {
		return errFolderNotAbsolute
	}
	return done(w, s.app.SetBackupFolder(folder))
}

// pastedFolder removes white space around a path, and the double quotes that Windows adds when it copies one.
func pastedFolder(text string) (folder string, absolute bool) {
	folder = strings.TrimSpace(text)
	if inner, found := strings.CutPrefix(folder, `"`); found {
		folder = strings.TrimSuffix(inner, `"`)
	}
	return folder, filepath.IsAbs(folder)
}

func (s *Server) makeBackup(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	return done(w, handle.BackUp(context.WithoutCancel(r.Context())))
}

func (s *Server) olderCopies(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	found, err := handle.OlderCopies(r.Context())
	if err != nil {
		return err
	}
	answer := struct {
		Backups      int    `json:"backups"`
		SetAside     int    `json:"setAside"`
		Unidentified int    `json:"unidentified,omitzero"`
		AsideFolder  string `json:"asideFolder,omitzero"` // where the unidentified journals are
	}{Backups: found.Backups, SetAside: found.SetAside, Unidentified: found.Unidentified}
	if found.Unidentified > 0 {
		answer.AsideFolder = s.app.AsideFolder()
	}
	return send(w, http.StatusOK, answer)
}

func (s *Server) deleteOlderCopies(w http.ResponseWriter, r *http.Request, handle *app.Handle) error {
	return done(w, handle.DeleteOlderCopies(context.WithoutCancel(r.Context())))
}
