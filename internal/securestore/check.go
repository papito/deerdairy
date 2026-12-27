package securestore

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"time"

	"github.com/papito/deerdairy/internal/disk"
)

// Pace says how a check shares the disk and the processor.
type Pace int

const (
	FullSpeed Pace = iota
	// Gently rests most of the time.
	Gently
)

const (
	restsPerWork = 4
	shortestRest = time.Millisecond
	longestRest  = time.Second
)

func (p Pace) rest(ctx context.Context, worked time.Duration) {
	if p == FullSpeed {
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(min(max(restsPerWork*worked, shortestRest), longestRest)):
	}
}

// CheckDatabase reads the whole database from the disk again, and returns ErrDamaged if any of it is damaged. Like CheckFiles, it does
// not add this to Damage. The journal cannot be used meanwhile.
func (s *Store) CheckDatabase(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settle(s.db); err != nil {
		return err
	}
	damage, err := s.checkDatabase(ctx)
	if err = s.explain(err); errors.Is(err, ErrUnreadable) || errors.Is(err, ErrKeySlotsDamaged) {
		slog.Info("found damage", "error", err)
		return ErrDamaged
	} else if err == nil && len(damage) > 0 {
		logDamage(damage)
		return ErrDamaged
	}
	return err
}

func (s *Store) checkDatabase(ctx context.Context) ([]Damage, error) {
	// Otherwise SQLite takes what it has already read from its cache.
	if _, err := s.db.ExecContext(ctx, `PRAGMA shrink_memory`); err != nil {
		return nil, err
	}
	slots, err := readKeySlots(ctx, s.db, s.path)
	if err != nil {
		return nil, err
	}
	if broken, err := isBroken(ctx, s.db); err != nil {
		return nil, err
	} else if broken {
		return nil, ErrUnreadable
	}
	found, err := check(ctx, s.db, s.folder, s.readOnly, s.recordKey, s.summaryKey)
	if err != nil {
		return nil, err
	}
	for _, slot := range slots {
		if slot.problem != "" || !bytes.Equal(slot.checksum(), found.KeySlots) {
			found.report(PartKeySlot, Changed)
		}
	}
	return slices.DeleteFunc(found.listDamage(false), func(d Damage) bool { return d.Part == PartFile }), nil
}

// CheckFiles reads all files completely, in the order of their identifiers. It starts after the given one, or with
// the first file if that is ID{}. The journal can be used meanwhile. After each file, it calls checked with the
// identifier and with what is wrong with the file, or nil. To continue a check that the context has stopped, start
// after the last identifier that checked was given.
//
// Damage found here is only reported. It is not added to Damage, and the journal can still be changed, because the
// writer may be in the middle of a sentence. The caller decides what happens next.
//
// Files whose record is damaged are left out, because Damage or ReplaceableDamage already lists them.
func (s *Store) CheckFiles(ctx context.Context, after ID, pace Pace, checked func(ID, *Damage)) (err error) {
	start, files, damaged := time.Now(), 0, 0
	defer func() {
		slog.Info("checked files", "files", files, "damaged", damaged, "finished", err == nil, "took", time.Since(start))
	}()
	for {
		file, problem, err := s.checkNextFile(ctx, after, pace)
		if errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		files++
		var damage *Damage
		if problem != "" {
			if file.Type == typeFile { // others can be made again
				damaged++
			}
			damage = new(file.damage(problem))
		}
		checked(file.ID, damage)
		after = file.ID
	}
}

// checkNextFile returns io.EOF if there are no more files.
func (s *Store) checkNextFile(ctx context.Context, after ID, pace Pace) (item, Problem, error) {
	start := time.Now()
	file, reader, problem, err := s.openNextFile(after)
	pace.rest(ctx, time.Since(start))
	if errors.Is(err, ErrFileUnreadable) {
		return file, Unreadable, nil
	} else if err != nil || problem != "" {
		return file, problem, err
	}
	defer func() { _ = reader.Close() }()
	problem, err = reader.readAll(ctx, pace)
	return file, problem, err
}

func (r *FileReader) readAll(ctx context.Context, pace Pace) (Problem, error) {
	for {
		start := time.Now()
		if err := r.store.stopped(ctx); err != nil {
			return "", err
		}
		if err := r.nextPiece(); err != nil {
			return problemWith(err), nil
		}
		pace.rest(ctx, time.Since(start))
	}
}

func problemWith(readErr error) Problem {
	switch {
	case errors.Is(readErr, io.EOF):
		return ""
	case errors.Is(readErr, ErrDamaged):
		return Changed
	}
	return Unreadable
}

func (s *Store) openNextFile(after ID) (item, *FileReader, Problem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settle(s.db); err != nil {
		return item{}, nil, "", err
	}
	file, found := s.summary.nextFile(after)
	if !found {
		return item{}, nil, "", io.EOF
	}
	reader, problem, err := s.openFile(file.ID)
	return file, reader, problem, err
}

// CheckCopies reads the copies of the files in another folder completely, gently and in the same order as CheckFiles. It leaves out
// files that can be made again. The journal can be used meanwhile. After each copy, it calls checked with the identifier of the file
// and with what is wrong with the copy, or "". It stops if that returns an error.
func (s *Store) CheckCopies(ctx context.Context, folder string, after ID, checked func(ID, Problem) error) (err error) {
	start, copies, damaged := time.Now(), 0, 0
	defer func() {
		slog.Info("checked copies of files", "files", copies, "damaged or missing", damaged, "finished", err == nil, "took", time.Since(start))
	}()
	for {
		file, err := s.nextFileToCopy(after)
		if errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		problem, err := s.readBack(ctx, file, file.value().stored.path(folder), Gently)
		if stopped := s.stopped(ctx); stopped != nil {
			return stopped
		} else if err != nil {
			problem = Unreadable
		}
		copies++
		if problem != "" {
			damaged++
		}
		if err := checked(file.ID(), problem); err != nil {
			return err
		}
		after = file.ID()
	}
}

// nextFileToCopy returns io.EOF after the last one. It skips files that can be made again, and those whose record is damaged.
func (s *Store) nextFileToCopy(after ID) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settle(s.db); err != nil {
		return File{}, err
	}
	for {
		next, found := s.summary.nextFile(after)
		if !found {
			return File{}, io.EOF
		}
		after = next.ID
		if next.Type != typeFile {
			continue
		}
		file, err := s.reader().file(context.Background(), next.ID)
		if !errors.Is(err, ErrDamaged) {
			return file, s.explain(err)
		}
	}
}

// CopyAgain replaces the damaged or missing copy of a file in another folder. The damaged copy stays until the new one was read back.
// If the journal's own file is damaged too or cannot be read, it returns ErrDamaged. If the file was deleted from the journal, or
// its copy is now intact, it does nothing.
func (s *Store) CopyAgain(ctx context.Context, id ID, folder string) error {
	s.holdFiles()
	defer s.releaseFiles()
	file, err := s.fileWithRecord(id)
	if errors.Is(err, ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	if problem, err := s.readBack(ctx, file, file.value().stored.path(folder), FullSpeed); err == nil && problem == "" {
		return nil
	}
	if err := s.copyIntact(ctx, file, s.folder, folder); errors.Is(err, ErrFileUnreadable) {
		return ErrDamaged
	} else if err != nil {
		return err
	}
	slog.Info("replaced a damaged or missing copy of a file")
	return ExplainFileError(disk.FlushFolder(folder))
}

// ConfirmDamage reads some files completely, and adds those that are damaged or cannot be read to Damage or ReplaceableDamage. It
// ignores identifiers that do not belong to a file.
func (s *Store) ConfirmDamage(ctx context.Context, files []ID) error {
	for _, id := range files {
		file, err := s.fileWithRecord(id)
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrDamaged) {
			continue
		} else if err != nil {
			return err
		}
		problem, err := s.readBack(ctx, file, file.value().stored.path(s.folder), FullSpeed)
		if stopped := s.stopped(ctx); stopped != nil {
			return stopped
		} else if err != nil {
			problem = Unreadable
		}
		if problem != "" {
			s.addFileDamage(id, problem)
		}
	}
	return nil
}

func (s *Store) addFileDamage(id ID, problem Problem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if file, found := s.summary.find(id); found {
		s.summary.damagedFiles[id] = file.damage(problem)
	}
}
