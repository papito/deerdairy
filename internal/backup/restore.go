package backup

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

var (
	ErrMissing = errors.New("the backup is missing")
	// ErrUnusable means that a backup cannot be opened, whatever the passphrase or recovery key.
	ErrUnusable = errors.New("the backup cannot be opened")
)

// Restore copies a backup with its files to a new place, and makes sure that the secret opens the copy. The folder of the new
// database must exist, but the database and the folder of the files must not. A backup with damaged items is restored too, without
// the files that are damaged or missing. If their folder is missing from the beginning, all of them are. If a file cannot be read,
// Restore returns ErrAttachmentsUnreadable, unless the writer goes on without such files. If their folder cannot be read anymore, it
// always returns ErrAttachmentsGone. After an error, no copy is left.
func Restore(ctx context.Context, b Backup, secret securestore.Secret, to securestore.Paths, withoutUnreadable bool) (err error) {
	source, err := os.Open(b.Paths().Database)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrMissing
	} else if err != nil {
		return fmt.Errorf("%w: %w", ErrUnusable, securestore.ExplainFileError(err))
	}
	defer func() { _ = source.Close() }()
	_, err = os.Stat(b.Paths().Attachments)
	hasFolder := !errors.Is(err, fs.ErrNotExist)
	target, err := os.OpenFile(to.Database, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return securestore.ExplainFileError(err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(to.Database)
		}
	}()
	atStep()
	if err := fill(target, reader{ctx, source}); err != nil {
		return err
	}
	atStep()
	if err := os.Mkdir(to.Attachments, 0o700); err != nil {
		return securestore.ExplainFileError(err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(to.Attachments)
		}
	}()
	if err := errors.Join(disk.PrivateFolder(to.Attachments), disk.FlushFolder(filepath.Dir(to.Database))); err != nil {
		return securestore.ExplainFileError(err)
	}
	atStep()
	return restoreFiles(ctx, b, secret, to, hasFolder || withoutUnreadable, withoutUnreadable)
}

type reader struct {
	ctx    context.Context
	backup *os.File
}

func (r reader) Read(into []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.backup.Read(into)
	if err != nil && !errors.Is(err, io.EOF) {
		err = fmt.Errorf("%w: %w", ErrUnusable, securestore.ExplainFileError(err))
	}
	return n, err
}

func fill(target *os.File, from io.Reader) error {
	_, err := io.Copy(target, from)
	if err == nil {
		err = target.Sync()
	}
	return securestore.ExplainFileError(errors.Join(err, target.Close()))
}

func restoreFiles(ctx context.Context, b Backup, secret securestore.Secret, to securestore.Paths, copiesFiles, withoutUnreadable bool) error {
	copied, err := securestore.OpenCopy(ctx, securestore.Paths{Database: to.Database, Attachments: b.Paths().Attachments}, secret, journal.ContentVersion)
	if err == nil {
		defer func() { _ = copied.Close() }()
	}
	atStep()
	if ctx.Err() != nil {
		return ctx.Err()
	} else if errors.Is(err, securestore.ErrWrongSecret) {
		return err
	} else if err != nil {
		return fmt.Errorf("%w: %w", ErrUnusable, err)
	} else if !copiesFiles {
		return nil
	}
	return explainUnreadable(cmp.Or(copied.CopyFiles(ctx, to.Attachments, withoutUnreadable), ctx.Err()))
}

func explainUnreadable(err error) error {
	if errors.Is(err, securestore.ErrFolderUnreadable) {
		return fmt.Errorf("%w: %w", ErrAttachmentsGone, err)
	} else if errors.Is(err, securestore.ErrFileUnreadable) {
		return fmt.Errorf("%w: %w", ErrAttachmentsUnreadable, err)
	}
	return err
}
