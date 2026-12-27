package securestore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/papito/deerdairy/internal/disk"
)

var (
	// ErrCopyDamaged means that the copy of an intact file was damaged when it was read back.
	ErrCopyDamaged = errors.New("the copy of a file is damaged")
	// ErrFileUnreadable means that nobody knows whether a file is intact, because it or its folder cannot be read now.
	ErrFileUnreadable = errors.New("a file cannot be read")
	// ErrFolderUnreadable is an ErrFileUnreadable for all files of a folder, for example because its drive was disconnected.
	ErrFolderUnreadable = fmt.Errorf("%w, and neither can its folder", ErrFileUnreadable)
)

// DamagedFilesError is an ErrDamaged that says which files turned out to be damaged. Damage does not list them.
type DamagedFilesError struct{ Files []ID }

func (*DamagedFilesError) Error() string { return ErrDamaged.Error() }

func (*DamagedFilesError) Unwrap() error { return ErrDamaged }

// CopyFiles copies all files to another folder and reads the copies back. Files that are already there with the right size are
// not copied again. Damaged and missing files are left out. If a file cannot be read, the error is ErrFileUnreadable, unless the file can
// be made again or the caller goes on without it. Nobody can go on after an ErrFolderUnreadable.
func (s *Store) CopyFiles(ctx context.Context, folder string, withoutUnreadable bool) error {
	var files []File
	for file, err := range s.Files() {
		if err != nil {
			return err
		}
		files = append(files, file)
	}
	stopAt := ErrFileUnreadable
	if withoutUnreadable {
		stopAt = ErrFolderUnreadable
	}
	_, _, err := s.copyFiles(ctx, files, folder, stopAt)
	return err
}

// copyFiles returns the names of the files that are in the folder after that, and the identifiers of the damaged files that it has left
// out, except of those that can be made again. Files that cannot be read count as damaged, unless the error is stopAt.
func (s *Store) copyFiles(ctx context.Context, files []File, folder string, stopAt error) (names, damaged []ID, err error) {
	copied := 0
	for _, file := range files {
		stored := file.value().stored
		problem, err := stored.problemIn(folder)
		if err != nil {
			return nil, nil, ExplainFileError(err)
		}
		if problem != "" {
			err := s.copyIntact(ctx, file, s.folder, folder)
			if errors.Is(err, ErrDamaged) || errors.Is(err, ErrFileUnreadable) && (file.Replaceable() || !errors.Is(err, stopAt)) {
				if !file.Replaceable() {
					damaged = append(damaged, file.ID())
				}
				continue
			} else if err != nil {
				return nil, nil, err
			}
			copied++
		}
		names = append(names, stored.File)
	}
	slog.Info("copied files", "new", copied, "already there", len(names)-copied, "left out", len(files)-len(names))
	return names, damaged, ExplainFileError(disk.FlushFolder(folder))
}

// copyIntact copies a file from one folder to another, where it replaces a file with the same name only after it has read the copy
// back. It returns ErrDamaged if the original is damaged or missing, and ErrFileUnreadable if it cannot be read.
func (s *Store) copyIntact(ctx context.Context, file File, from, to string) error {
	stored := file.value().stored
	// Another computer could be copying the same file to this folder.
	temporary := storedFile{File: NewID()}.path(to) + temporarySuffix
	err := copyFile(ctx, stored.path(from), temporary)
	if err == nil {
		var problem Problem
		if problem, err = s.readBack(ctx, file, temporary, FullSpeed); err == nil && problem != "" {
			err = ErrCopyDamaged
		}
	}
	if err == nil {
		err = disk.Move(temporary, stored.path(to))
		atStep()
	}
	if err == nil {
		return nil
	}
	removeFile(temporary)
	problem, readErr := s.readBack(ctx, file, stored.path(from), FullSpeed)
	if stopped := s.stopped(ctx); stopped != nil {
		return stopped
	} else if problem == Changed {
		return ErrDamaged
	} else if problem == "" && readErr == nil {
		return ExplainFileError(err)
	}
	entries, folderErr := os.ReadDir(from)
	if folderErr != nil {
		return errors.Join(ErrFolderUnreadable, ExplainFileError(folderErr))
	}
	// Some sync services rename a file whose content is only online. For example, iCloud Drive did this before macOS 14.
	isRenamed := func(entry os.DirEntry) bool { return strings.Contains(entry.Name(), stored.File.String()) }
	if problem == Missing && !slices.ContainsFunc(entries, isRenamed) {
		return ErrDamaged
	}
	return errors.Join(ErrFileUnreadable, ExplainFileError(readErr))
}

// readBack reads the file itself or a copy of it completely.
func (s *Store) readBack(ctx context.Context, file File, path string, pace Pace) (Problem, error) {
	reader, problem, err := s.openAt(file, path)
	if reader == nil {
		return problem, err
	}
	defer func() { _ = reader.Close() }()
	return reader.readAll(ctx, pace)
}

// RecoverFiles brings back damaged and missing files from a folder with copies of them, such as that of the backups. It cannot do
// this for a file whose record is damaged. The copies in the folder can be damaged or missing too. If one cannot be read, it still
// brings back the others before it returns ErrFileUnreadable, but it stops at ErrFolderUnreadable. After any error, the files that were
// already brought back stay.
func (s *Store) RecoverFiles(ctx context.Context, folder string) (recovered int, err error) {
	if err := s.checkWritable(); err != nil {
		return 0, err
	}
	var unreadable error
	for _, d := range s.Damage() {
		if d.Part != PartFile {
			continue
		}
		file, err := s.fileWithRecord(d.ID)
		if errors.Is(err, ErrDamaged) {
			continue
		} else if err != nil {
			return recovered, err
		}
		if err := errors.Join(disk.PrivateFolder(s.folder), disk.FlushFolder(filepath.Dir(s.folder))); err != nil { // it can be missing too
			return recovered, ExplainFileError(err)
		}
		if err := s.copyIntact(ctx, file, folder, s.folder); errors.Is(err, ErrDamaged) {
			continue
		} else if errors.Is(err, ErrFileUnreadable) && !errors.Is(err, ErrFolderUnreadable) {
			unreadable = err
			continue
		} else if err != nil {
			return recovered, err
		}
		if err := disk.FlushFolder(s.folder); err != nil {
			return recovered, ExplainFileError(err)
		}
		s.forgetFileDamage(d.ID)
		recovered++
	}
	return recovered, unreadable
}

func (s *Store) fileWithRecord(id ID) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settle(s.db); err != nil {
		return File{}, err
	}
	file, err := s.reader().file(context.Background(), id)
	return file, s.explain(err)
}

func (s *Store) forgetFileDamage(id ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.summary.damagedFiles, id)
}

func (s *Store) holdFiles() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.copying++
}

// releaseFiles removes the files that were deleted from the journal meanwhile. After Close, another Store can be using the folder.
func (s *Store) releaseFiles() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.copying--
	if s.copying > 0 || s.closed.Load() {
		return
	}
	left := s.left
	s.left = make(map[ID]bool)
	s.removeLeftFiles(left)
}
