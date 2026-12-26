package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/securestore"
)

// ErrJournalOpen means that the journal must be locked first.
var ErrJournalOpen = errors.New("the journal is open")

// AsideFolder is where journals that were set aside are kept.
func (a *App) AsideFolder() string { return filepath.Join(a.folder, "set-aside") }

// JournalsAside returns the names of the journals that were set aside, the latest day first. A name is the day when that happened,
// and a number if there was already one from that day.
func (a *App) JournalsAside() (names []string, err error) {
	entries, err := os.ReadDir(a.AsideFolder())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, securestore.ExplainFileError(err)
	}
	for _, entry := range slices.Backward(entries) {
		if entry.IsDir() && holdsJournal(filepath.Join(a.AsideFolder(), entry.Name())) {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// holdsJournal is false for the remains of a journal whose creation was interrupted.
func holdsJournal(folder string) bool {
	info, err := os.Stat(filepath.Join(folder, "journal.db"))
	return err == nil && info.Size() > 0 || err != nil && !errors.Is(err, fs.ErrNotExist)
}

// moveFolder is replaced in tests, to fail or stop at that moment.
var moveFolder = disk.MoveFolder

// SetAside moves the locked journal out of the way, so that a new one can be created. It never deletes or replaces anything.
func (a *App) SetAside(ctx context.Context) error {
	return a.moveJournals(ctx, func() error {
		if !holdsJournal(a.journalFolder()) {
			return securestore.ErrNotFound
		}
		if err := a.checkMove(a.journalFolder()); err != nil {
			return err
		}
		if _, err := a.moveAside(); err != nil {
			return err
		}
		slog.Info("set the journal aside")
		return nil
	})
}

// SwitchTo makes a journal that was set aside the current one, and sets the current one aside. If it is stopped in between,
// both are among the journals that were set aside.
func (a *App) SwitchTo(ctx context.Context, name string) error {
	return a.moveJournals(ctx, func() error {
		names, err := a.JournalsAside()
		if err != nil {
			return err
		}
		if !slices.Contains(names, name) {
			return securestore.ErrNotFound
		}
		if err := a.replaceJournal(filepath.Join(a.AsideFolder(), name)); err != nil {
			return err
		}
		slog.Info("switched to a journal that was set aside")
		return nil
	})
}

func (a *App) replaceJournal(chosen string) error {
	if err := a.checkMove(chosen); err != nil {
		return err
	}
	previous := ""
	_, err := os.Lstat(a.journalFolder())
	if err == nil {
		if err := a.checkMove(a.journalFolder()); err != nil {
			return err
		}
		previous, err = a.moveAside()
	} else if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err == nil {
		err = moveFolder(chosen, a.journalFolder())
	}
	if err != nil && previous != "" {
		err = errors.Join(err, moveFolder(previous, a.journalFolder())) // does nothing if there is a journal
	}
	return err
}

func (a *App) moveJournals(ctx context.Context, move func() error) (err error) {
	defer func() {
		if err != nil {
			slog.Info("did not move the journal", "error", err)
		}
	}()
	h, err := a.claim(ctx)
	if err != nil {
		return err
	}
	if h != nil {
		return ErrJournalOpen
	}
	defer a.release()
	if isClosed(a.quitting) {
		return ErrQuitting
	}
	return securestore.ExplainFileError(move())
}

// checkMove finds out whether the folder of a journal can be moved, before anything changes. The folder itself must
// be writable too, because it contains a reference to its parent.
func (a *App) checkMove(folder string) error {
	if err := disk.PrivateFolder(a.AsideFolder()); err != nil {
		return err
	}
	for _, folder := range []string{a.folder, a.AsideFolder(), folder} {
		if err := disk.TryWriting(folder); err != nil {
			return err
		}
	}
	return nil
}

// moveAside returns the new folder even if it fails, because the journal may already be there.
func (a *App) moveAside() (folder string, err error) {
	folder, err = a.newNameAside()
	if err != nil {
		return "", err
	}
	return folder, moveFolder(a.journalFolder(), folder)
}

// newNameAside returns the path of a folder that does not exist yet.
func (a *App) newNameAside() (folder string, err error) {
	day := a.now().Format(time.DateOnly)
	folder = filepath.Join(a.AsideFolder(), day)
	for number := 2; ; number++ {
		if _, err := os.Lstat(folder); errors.Is(err, fs.ErrNotExist) {
			return folder, nil
		} else if err != nil {
			return "", err
		}
		folder = filepath.Join(a.AsideFolder(), fmt.Sprintf("%s (%d)", day, number))
	}
}
