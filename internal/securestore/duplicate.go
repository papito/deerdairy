package securestore

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/papito/deerdairy/internal/disk"
)

// Duplicate copies the journal with all its files, as it is on the disk, damage included. It makes sure that the duplicate can be
// opened. The folder of the new database must exist, but the database must not. What the disk fails to read is replaced with
// zeros. After an error, a part of the duplicate can be left. The journal can be read and closed meanwhile, however slow the disk
// is, but must not be changed.
func (s *Store) Duplicate(ctx context.Context, to Paths) error {
	if err := duplicateFile(ctx, s.path, to.Database); err != nil {
		return ExplainFileError(err)
	}
	if err := errors.Join(s.duplicateFiles(ctx, to.Attachments), disk.FlushFolder(filepath.Dir(to.Database))); err != nil {
		return ExplainFileError(err)
	}
	current := s.current()
	if err := s.stopped(ctx); err != nil {
		return err
	}
	duplicate, err := OpenCopy(ctx, to, current.master, current.body.ContentVersion)
	if err != nil {
		return err
	}
	return duplicate.Close()
}

// linkFile is a variable because tests cannot find a disk without links on every system.
var linkFile = os.Link

func (s *Store) duplicateFiles(ctx context.Context, folder string) error {
	if err := disk.PrivateFolder(folder); err != nil {
		return err
	}
	atStep()
	entries, err := os.ReadDir(s.folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			continue
		}
		from, to := filepath.Join(s.folder, entry.Name()), filepath.Join(folder, entry.Name())
		// These files never change, so both journals can share them.
		if linkFile(from, to) == nil {
			continue
		}
		if err := duplicateFile(ctx, from, to); err != nil {
			return err
		}
	}
	return disk.FlushFolder(folder)
}

func duplicateFile(ctx context.Context, from, to string) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	readInBlocks(source)
	return writeNew(ctx, to, &damagedFile{file: source, left: info.Size()})
}

// damagedFile reads zeros where the disk fails.
type damagedFile struct {
	file     *os.File
	position int64
	left     int64
}

func (d *damagedFile) Read(into []byte) (int, error) {
	if d.left == 0 {
		return 0, io.EOF
	}
	block := into[:min(int64(len(into)), blockSize, d.left)]
	if n, err := d.file.ReadAt(block, d.position); err != nil {
		clear(block[n:])
	}
	d.position += int64(len(block))
	d.left -= int64(len(block))
	return len(block), nil
}
