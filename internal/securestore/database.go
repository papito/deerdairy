package securestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/papito/deerdairy/internal/disk"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

var (
	ErrUnreadable   = errors.New("the database cannot be read")
	ErrDiskFull     = errors.New("the disk is full")
	ErrNoPermission = errors.New("no permission to use the journal's files")
)

// schema lists everything a journal database may contain. Anything else, such as a trigger, could change
// what a save does.
var schema = []string{
	`CREATE TABLE keys_a ` + keySlotColumns,
	`CREATE TABLE keys_b ` + keySlotColumns,
	`CREATE TABLE top (data BLOB NOT NULL) STRICT`,
	`CREATE TABLE groups (number INTEGER PRIMARY KEY, data BLOB NOT NULL) STRICT`,
	recordsTable,
}

const recordsTable = `CREATE TABLE records (id BLOB PRIMARY KEY, data BLOB NOT NULL) STRICT, WITHOUT ROWID`

const keySlotColumns = `(header TEXT NOT NULL, by_passphrase BLOB NOT NULL, by_recovery_key BLOB, body BLOB NOT NULL, checksum BLOB NOT NULL) STRICT`

// settings are part of the URL because database/sql can replace the connection at any time. The pages are
// large because records are stored inside the index of their identifiers, which wastes much space with
// small pages.
const settings = "&_txlock=immediate" +
	"&_pragma=page_size(32768)" +
	"&_pragma=journal_mode(DELETE)" +
	"&_pragma=synchronous(EXTRA)" +
	"&_pragma=fullfsync(ON)" +
	"&_pragma=secure_delete(ON)" +
	"&_pragma=temp_store(MEMORY)"

func openDatabase(path string) (*sql.DB, error) { return openFile(path, "rw") }

// openForReading makes sure that SQLite neither changes the database nor makes files next to it.
func openForReading(path string) (*sql.DB, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	header := make([]byte, 20)
	_, err = file.ReadAt(header, 0)
	_ = file.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	// This byte says which features a program needs for reading. 2 means a write-ahead log, for which SQLite makes files
	// even if it only reads.
	if header[19] > 1 {
		return nil, ErrUnreadable
	}
	return openFile(path, "ro")
}

func openInMemory() (*sql.DB, error) { return connect("file::memory:?mode=memory" + settings) }

func openFile(path, mode string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") { // C:/...
		path = "/" + path
	}
	return connect((&url.URL{Scheme: "file", Path: path, RawQuery: "mode=" + mode + settings}).String())
}

func connect(url string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", url)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// begin starts a transaction that does not end with the context. If it did, database/sql would roll it back in the background:
// the next statement could fail with sql.ErrTxDone, and the file could still be open after the caller has given up. Each
// statement stops with the context, but the commit does not, because then nobody would know whether the changes were saved.
func begin(ctx context.Context, db *sql.DB, readOnly bool) (*sql.Tx, error) {
	return db.BeginTx(context.WithoutCancel(ctx), &sql.TxOptions{ReadOnly: readOnly})
}

// isBroken does not look at the encrypted data. If the structure of a database is broken, a save could overwrite
// records.
func isBroken(ctx context.Context, db querier) (bool, error) {
	var result string
	err := db.QueryRowContext(ctx, `PRAGMA integrity_check(1)`).Scan(&result)
	if isUnreadable(err) || err == nil && result != "ok" {
		return true, nil
	} else if err != nil {
		return false, err
	}
	// If this byte of the header is damaged, SQLite can still read everything, but refuses to write.
	var refusesSaves bool
	err = db.QueryRowContext(ctx, `SELECT substr(data, 19, 1) > x'02' FROM sqlite_dbpage WHERE pgno = 1`).Scan(&refusesSaves)
	return refusesSaves, err
}

// isUnreadable tells whether SQLite cannot make sense of a database, or the disk fails to read it.
func isUnreadable(err error) bool {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	switch sqliteErr.Code() {
	case sqlite3.SQLITE_IOERR_READ, sqlite3.SQLITE_IOERR_SHORT_READ, sqlite3.SQLITE_IOERR_CORRUPTFS:
		return true
	}
	switch sqliteErr.Code() & 0xff {
	case sqlite3.SQLITE_ERROR, sqlite3.SQLITE_CORRUPT, sqlite3.SQLITE_NOTADB:
		return true
	}
	return false
}

// createEmpty makes a file for a new database. SQLite itself would make one that others can read.
func createEmpty(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	return file.Close()
}

// isEmpty tells whether creating a journal stopped before anything was saved. SQLite must have read the
// database first, because that is when it undoes an unfinished save.
func isEmpty(path string) (bool, error) {
	info, err := os.Stat(path)
	return err == nil && info.Size() == 0, err
}

type querier interface { // *sql.DB or *sql.Tx
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// readData returns ErrDamaged if there is no such row.
func readData(ctx context.Context, db querier, query string, args ...any) (data []byte, err error) {
	err = db.QueryRowContext(ctx, query, args...).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDamaged
	}
	return data, err
}

func tablesOf(ctx context.Context, db querier) (tables []string, err error) {
	rows, err := db.QueryContext(ctx, `SELECT coalesce(sql, '') FROM sqlite_schema`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			return nil, err
		}
		tables = append(tables, table)
	}
	return tables, rows.Err()
}

// atStep is called after each step of a change on disk. Tests replace it to act at that moment.
var atStep = func() {}

// commit ends a save. Tests replace it to make a save fail.
var commit = (*sql.Tx).Commit

// explain makes errors from SQLite and the operating system recognizable, and removes file names
// because errors are logged.
func explain(database string, readOnly bool, err error) error {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return ExplainFileError(err)
	}
	if sqliteErr.Code() == sqlite3.SQLITE_READONLY_DBMOVED {
		return fmt.Errorf("%w: %w", ErrChangedElsewhere, err)
	}
	if isUnreadable(err) {
		return fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	switch sqliteErr.Code() & 0xff {
	case sqlite3.SQLITE_FULL:
		return fmt.Errorf("%w: %w", ErrDiskFull, err)
	case sqlite3.SQLITE_READONLY:
		if readOnly { // an interrupted save would have to be undone first
			return fmt.Errorf("%w: %w", ErrUnreadable, err)
		}
		return fmt.Errorf("%w: %w", ErrNoPermission, err)
	case sqlite3.SQLITE_CANTOPEN, sqlite3.SQLITE_IOERR:
		// SQLite does not say why it could not open, write or delete a file.
		var cause error
		if !readOnly {
			cause = ExplainFileError(disk.TryWriting(filepath.Dir(database)))
		}
		if cause == nil && sqliteErr.Code()&0xff == sqlite3.SQLITE_CANTOPEN {
			cause = ErrNoPermission
		}
		if cause != nil {
			return fmt.Errorf("%w: %w", cause, err)
		}
	}
	return err
}

// ExplainFileError makes an error from the operating system recognizable as ErrNotFound, ErrNoPermission or ErrDiskFull, and
// removes the file name, because errors are logged.
func ExplainFileError(err error) error {
	var pathErr *fs.PathError
	var linkErr *os.LinkError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	} else if errors.As(err, &linkErr) {
		err = linkErr.Err
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("%w: %w", ErrNoPermission, err)
	case disk.IsFull(err):
		return fmt.Errorf("%w: %w", ErrDiskFull, err)
	}
	return err
}
