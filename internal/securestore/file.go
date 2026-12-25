package securestore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"hash"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/papito/deerdairy/internal/disk"
)

const (
	pieceSize       = 1 << 20
	pieceOverhead   = 12 + 16 // the nonce and the authentication tag
	temporarySuffix = ".tmp"
)

var (
	ErrWrongSize = errors.New("the file is larger or smaller than announced")

	errNotWaiting = errors.New("the file was already used or discarded, or belongs to another journal")
)

// File describes a file in the journal. It prints as "[hidden]".
type File struct{ hidden[fileFields] }

type fileFields struct {
	id          ID
	kind        recordType
	description string
	stored      storedFile
}

func (f File) ID() ID { return f.value().id }

func (f File) Name() string { return f.value().stored.Name }

func (f File) Type() string { return f.value().stored.Type }

func (f File) Size() int64 { return f.value().stored.Size }

func (f File) Description() string { return f.value().description }

// Replaceable tells whether the file was saved with PutReplaceableFile.
func (f File) Replaceable() bool { return f.value().kind == typeReplaceableFile }

// storedFile is the content of a file's record.
type storedFile struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Size     int64    `json:"size"`
	Checksum hexBytes `json:"sha256"`
	File     ID       `json:"file"` // its name on disk
	Key      hexBytes `json:"key"`
}

func (r recordFields) file() (File, error) {
	var stored storedFile
	if err := json.Unmarshal(r.Content, &stored); err != nil || stored.Size < 0 || len(stored.Key) != 32 {
		return File{}, ErrDamaged
	}
	return File{hide(fileFields{r.id, r.Type, r.Description, stored})}, nil
}

func (f storedFile) path(folder string) string { return filepath.Join(folder, f.File.String()) }

// pieces is 1 for an empty file.
func (f storedFile) pieces() int64 { return (f.Size-1)/pieceSize + 1 }

func (f storedFile) pieceSize(position int64) int64 { return min(f.Size-position*pieceSize, pieceSize) }

func (f storedFile) key() key { return key{hide([32]byte(f.Key))} }

// problemIn does not look at the content of the file.
func (f storedFile) problemIn(folder string) (Problem, error) {
	info, err := os.Stat(f.path(folder))
	if errors.Is(err, fs.ErrNotExist) {
		return Missing, nil
	} else if err != nil {
		return "", err
	}
	if info.Size() != f.Size+f.pieces()*pieceOverhead {
		return Changed, nil
	}
	return "", nil
}

// NewFile is a file that was written, but is not used by a save yet. It prints as "[hidden]".
type NewFile struct {
	hidden[fileFields]
	store *Store
}

// WriteFile encrypts a file while reading it, and writes it to the disk. The journal can be used meanwhile. The
// file becomes part of the journal when PutFile puts it under the identifier, which can be a new one or that of
// a file to replace. If you do not use the file, call Discard.
//
// The content must have exactly the given size. If it does not, WriteFile returns ErrWrongSize.
func (s *Store) WriteFile(ctx context.Context, id ID, name, mediaType string, size int64, content io.Reader) (_ *NewFile, err error) {
	fileKey := newKey().value()
	stored := storedFile{Name: name, Type: mediaType, Size: size, File: NewID(), Key: fileKey[:]}
	if _, err := json.Marshal(stored); err != nil {
		return nil, errNotJSON // noticed now, and not later in the save that uses the file
	}
	if size < 0 {
		return nil, ErrWrongSize
	}
	if err := s.expect(stored.File); err != nil {
		return nil, err
	}
	path := stored.path(s.folder)
	defer func() {
		if err != nil {
			removeFile(path + temporarySuffix)
			removeFile(path)
			s.mu.Lock()
			defer s.mu.Unlock()
			delete(s.waiting, stored.File)
		}
	}()

	if stored.Checksum, err = s.writeTemporaryFile(ctx, path+temporarySuffix, id, stored, content); err != nil {
		return nil, err
	}
	if err := disk.Move(path+temporarySuffix, path); err != nil {
		return nil, ExplainFileError(err)
	}
	atStep()
	if err := disk.FlushFolder(s.folder); err != nil {
		return nil, ExplainFileError(err)
	}
	atStep()
	if err := s.stopped(ctx); err != nil {
		return nil, err
	}
	return &NewFile{hide(fileFields{id: id, stored: stored}), s}, nil
}

// expect keeps RemoveUnusedFiles from removing a file before a save uses it.
func (s *Store) expect(name ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkWritable(); err != nil {
		return err
	}
	s.waiting[name] = true
	return nil
}

func (s *Store) stopped(ctx context.Context) error {
	if s.closed.Load() {
		return ErrClosed
	}
	return ctx.Err()
}

func (s *Store) writeTemporaryFile(ctx context.Context, path string, id ID, stored storedFile, content io.Reader) (checksum []byte, err error) {
	file, err := createFile(path)
	if err != nil {
		return nil, ExplainFileError(err)
	}
	defer func() { err = errors.Join(err, ExplainFileError(file.Close())) }()
	atStep()
	if checksum, err = s.writePieces(ctx, file, id, stored, content); err != nil {
		return nil, err
	}
	err = ExplainFileError(file.Sync())
	atStep()
	return checksum, err
}

// createFile also makes the folder again if it is missing, so that a repair can put files back.
func createFile(path string) (*os.File, error) {
	const flags = os.O_CREATE | os.O_EXCL | os.O_WRONLY
	file, err := os.OpenFile(path, flags, 0o600)
	if !errors.Is(err, fs.ErrNotExist) {
		return file, err
	}
	folder := filepath.Dir(path)
	if err := errors.Join(disk.PrivateFolder(folder), disk.FlushFolder(filepath.Dir(folder))); err != nil {
		return nil, err
	}
	return os.OpenFile(path, flags, 0o600)
}

func (s *Store) writePieces(ctx context.Context, file *os.File, id ID, stored storedFile, content io.Reader) (checksum []byte, err error) {
	sum, buffer := sha256.New(), make([]byte, stored.pieceSize(0))
	for position := range stored.pieces() {
		piece := buffer[:stored.pieceSize(position)]
		if _, err := io.ReadFull(content, piece); errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, ErrWrongSize
		} else if err != nil {
			return nil, err
		}
		if err := s.stopped(ctx); err != nil {
			return nil, err
		}
		sum.Write(piece)
		sealed, err := stored.key().sealChecked(piecePlace(id, position, stored.pieces()), piece)
		if err != nil {
			return nil, err
		}
		if err := writePiece(file, sealed); err != nil {
			return nil, ExplainFileError(err)
		}
		atStep()
	}
	if _, err := io.ReadFull(content, make([]byte, 1)); err == nil {
		return nil, ErrWrongSize
	} else if !errors.Is(err, io.EOF) {
		return nil, err
	}
	return sum.Sum(nil), nil
}

// writePiece is a variable because tests cannot fill the disk on every system.
var writePiece = func(file *os.File, sealed []byte) error {
	_, err := file.Write(sealed)
	return err
}

// Discard removes the file, unless a save has used it. So it is safe to defer it, except inside a function given to
// Update or Repair, where it would wait forever.
func (f *NewFile) Discard() {
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	stored := f.value().stored
	if f.store.settle(f.store.db) == nil && f.store.waiting[stored.File] {
		delete(f.store.waiting, stored.File)
		removeFile(stored.path(f.store.folder))
	}
}

// removeLeftFiles removes the files marked false. Before that, the last save must be safe from a power cut, which
// could otherwise bring back records whose files are gone. SQLite flushes the folder of the database, but on
// macOS it does not empty the drive's own cache.
func (s *Store) removeLeftFiles(files map[ID]bool) {
	maps.DeleteFunc(files, func(_ ID, used bool) bool { return used })
	if len(files) == 0 {
		return
	}
	if err := disk.FlushFolder(filepath.Dir(s.path)); err != nil {
		slog.Debug("kept unused files", "error", ExplainFileError(err))
		return
	}
	for name := range files {
		removeFile(storedFile{File: name}.path(s.folder))
	}
}

// removeFile leaves a file that cannot be removed, for example because Windows does not allow it while
// someone reads the file. RemoveUnusedFiles tries again.
func removeFile(path string) {
	if err := os.Remove(path); errors.Is(err, fs.ErrNotExist) {
		return
	} else if err != nil {
		slog.Debug("could not remove a file", "error", ExplainFileError(err))
	}
	atStep()
}

// RemoveUnusedFiles removes the files that no record refers to, but not those that are being written or wait for the
// save that uses them. It returns ErrDamaged while Damage lists anything, because a damaged or missing record could
// refer to a file.
func (s *Store) RemoveUnusedFiles(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkIntact(); err != nil {
		return err
	}
	names, err := ownFiles(s.folder, "")
	if err != nil {
		return ExplainFileError(err)
	}
	used := make(map[ID]bool)
	for _, name := range names {
		used[name] = s.waiting[name]
	}
	read := groupReader(func(number byte, class recordType) ([]recordFields, error) {
		return s.reader().group(ctx, number, class)
	})
	for file, err := range read.files() {
		if err != nil {
			return s.explain(err)
		}
		used[file.value().stored.File] = true
	}
	s.removeLeftFiles(used)
	return nil
}

// removeTemporaryFiles must not be called while a file is written.
func removeTemporaryFiles(folder string) {
	names, err := ownFiles(folder, temporarySuffix)
	if err != nil {
		slog.Debug("could not look for temporary files", "error", ExplainFileError(err))
	}
	for _, name := range names {
		removeFile(storedFile{File: name}.path(folder) + temporarySuffix)
	}
}

// ownFiles returns the names, without the suffix, of the files in a folder that this package could have written.
func ownFiles(folder, suffix string) (names []ID, err error) {
	entries, err := os.ReadDir(folder)
	for _, entry := range entries {
		text, found := strings.CutSuffix(entry.Name(), suffix)
		if name, err := ParseID(text); found && err == nil && entry.Type().IsRegular() {
			names = append(names, name)
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return names, err
}

// FileReader reads the content of a file. Everything it returns was checked. If any part of the file was changed
// or is missing, reading ends with ErrDamaged instead of io.EOF.
type FileReader struct {
	File
	store    *Store
	opened   *os.File
	position int64  // of the next piece
	rest     []byte // decrypted, but not read yet
	sum      hash.Hash
}

// OpenFile returns ErrNotFound if there is no such file, and ErrDamaged if it is missing from the disk or has the
// wrong size, or if its record is damaged. The file can be read to its end even if it is replaced or deleted meanwhile, but
// not after the journal is closed.
func (s *Store) OpenFile(id ID) (*FileReader, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.settle(s.db); err != nil {
		return nil, err
	}
	reader, problem, err := s.openFile(id)
	if problem != "" {
		return nil, ErrDamaged
	}
	return reader, err
}

func (s *Store) openFile(id ID) (*FileReader, Problem, error) {
	file, err := s.reader().file(context.Background(), id)
	if errors.Is(err, ErrDamaged) {
		return nil, Changed, nil
	} else if err != nil {
		return nil, "", s.explain(err)
	}
	stored := file.value().stored
	problem, err := stored.problemIn(s.folder)
	if problem != "" || err != nil {
		return nil, problem, ExplainFileError(err)
	}
	opened, err := os.Open(stored.path(s.folder))
	if err != nil {
		return nil, "", ExplainFileError(err)
	}
	return &FileReader{File: file, store: s, opened: opened, sum: sha256.New()}, "", nil
}

func (r *FileReader) Read(p []byte) (int, error) {
	if r.store.closed.Load() {
		return 0, ErrClosed
	}
	for len(r.rest) == 0 {
		if err := r.nextPiece(); err != nil {
			return 0, err
		}
	}
	n := copy(p, r.rest)
	r.rest = r.rest[n:]
	return n, nil
}

func (r *FileReader) nextPiece() error {
	fields := r.value()
	stored, count := fields.stored, fields.stored.pieces()
	if r.position == count {
		if !bytes.Equal(r.sum.Sum(nil), stored.Checksum) {
			return ErrDamaged
		}
		return io.EOF
	}
	sealed := make([]byte, stored.pieceSize(r.position)+pieceOverhead)
	if _, err := r.opened.ReadAt(sealed, r.position*(pieceSize+pieceOverhead)); errors.Is(err, io.EOF) {
		return ErrDamaged
	} else if err != nil {
		return ExplainFileError(err)
	}
	piece, err := stored.key().open(piecePlace(fields.id, r.position, count), sealed)
	if err != nil {
		return ErrDamaged
	}
	r.sum.Write(piece)
	r.rest = piece
	r.position++
	return nil
}

func (r *FileReader) Close() error { return ExplainFileError(r.opened.Close()) }

// CheckFiles reads all files completely, in the order of their identifiers. It starts after the given one, or with
// the first file if that is ID{}. The journal can be used meanwhile. After each file, it calls checked with the
// identifier and with what is wrong with the file, or nil. To continue a check that the context has stopped, start
// after the last identifier that checked was given.
//
// Damage found here is only reported. It is not added to Damage, and the journal can still be changed, because the
// writer may be in the middle of a sentence. The caller decides what happens next.
//
// Files whose record is damaged are left out, because Damage or ReplaceableDamage already lists them.
func (s *Store) CheckFiles(ctx context.Context, after ID, checked func(ID, *Damage)) (err error) {
	start, files, damaged := time.Now(), 0, 0
	defer func() {
		slog.Info("checked files", "files", files, "damaged", damaged, "finished", err == nil, "took", time.Since(start))
	}()
	for {
		file, problem, err := s.checkNextFile(ctx, after)
		if errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		files++
		var damage *Damage
		if problem != "" {
			damaged++
			damage = new(file.damage(problem))
		}
		checked(file.ID, damage)
		after = file.ID
	}
}

// checkNextFile returns io.EOF if there are no more files.
func (s *Store) checkNextFile(ctx context.Context, after ID) (item, Problem, error) {
	file, reader, problem, err := s.openNextFile(after)
	if err != nil || problem != "" {
		return file, problem, err
	}
	defer func() { _ = reader.Close() }()
	for {
		if err := s.stopped(ctx); err != nil {
			return file, "", err
		}
		if err := reader.nextPiece(); errors.Is(err, io.EOF) {
			return file, "", nil
		} else if errors.Is(err, ErrDamaged) {
			return file, Changed, nil
		} else if err != nil {
			return file, Unreadable, nil
		}
	}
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
