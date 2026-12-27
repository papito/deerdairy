package backup

import (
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

// Restore copies a backup to a new place, and makes sure that the secret opens the copy. The folder of the new database must
// exist, but the database must not. A backup with damaged items is restored too. After an error, no copy is left.
func Restore(ctx context.Context, b Backup, secret securestore.Secret, to securestore.Paths) error {
	source, err := os.Open(b.Paths().Database)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrMissing
	} else if err != nil {
		return fmt.Errorf("%w: %w", ErrUnusable, securestore.ExplainFileError(err))
	}
	defer func() { _ = source.Close() }()
	target, err := os.OpenFile(to.Database, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return securestore.ExplainFileError(err)
	}
	atStep()
	err = fill(target, reader{ctx, source})
	if err == nil {
		err = checkRestored(ctx, secret, to)
	}
	if err != nil {
		_ = os.Remove(to.Attachments)
		_ = os.Remove(to.Database)
	}
	return err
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

func checkRestored(ctx context.Context, secret securestore.Secret, to securestore.Paths) error {
	atStep()
	if err := errors.Join(disk.PrivateFolder(to.Attachments), disk.FlushFolder(filepath.Dir(to.Database))); err != nil {
		return securestore.ExplainFileError(err)
	}
	atStep()
	copied, err := securestore.OpenCopy(ctx, to, secret, journal.ContentVersion)
	if err == nil {
		err = copied.Close()
	}
	atStep()
	if ctx.Err() != nil {
		return ctx.Err()
	} else if err != nil && !errors.Is(err, securestore.ErrWrongSecret) {
		return fmt.Errorf("%w: %w", ErrUnusable, err)
	}
	return err
}
