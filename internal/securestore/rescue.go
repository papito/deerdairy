package securestore

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/papito/deerdairy/internal/disk"
)

// brokenFile is a database file with a broken structure, as it was when the journal was opened.
type brokenFile struct {
	info       fs.FileInfo
	unreadable []int64 // positions of the blocks that the disk failed to read
}

// rescue replaces the broken database with one in memory that has every row it finds. It searches all pages without
// SQLite, which cannot find the pages that a broken page leads to. The rows can be damaged or old, as in any other
// journal.
func (s *Store) rescue(ctx context.Context, keys []opened) error {
	start := time.Now()
	if err := s.db.Close(); err != nil {
		return err
	}
	file, err := os.Open(s.path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	readInBlocks(file)
	pages, err := newPageReader(file, info.Size())
	if err != nil {
		return err
	}
	db, err := openInMemory()
	if err != nil {
		return err
	}
	s.db = db
	tx, err := begin(ctx, db, false)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, strings.Join(schema, ";\n")); err != nil {
		return err
	}
	if err := copyRows(ctx, tx, pages, keys); err != nil {
		return err
	}
	// If even the start can no longer be read, the whole disk is gone, not just some blocks.
	readInBlocks(file)
	if _, err := file.ReadAt(make([]byte, 1), 0); err != nil {
		return err
	}
	s.broken = &brokenFile{info, pages.unreadable}
	slog.Info("read a broken database", "unreadable blocks", len(pages.unreadable), "took", time.Since(start))
	return tx.Commit()
}

// copyRows can find several rows for the same piece. It keeps the one with the highest version that a key can decrypt.
func copyRows(ctx context.Context, tx *sql.Tx, pages *pageReader, keys []opened) error {
	versions := make(map[string]int64)
	keep := func(p place, sealed []byte, keyOf func(opened) key, statement string, args ...any) error {
		var version int64
		for _, k := range keys {
			var piece struct {
				Version int64 `json:"version"`
			}
			if keyOf(k).openJSON(p, sealed, &piece) == nil {
				version = max(version, piece.Version)
			}
		}
		name := string(p.context())
		if best, found := versions[name]; found && best >= version {
			return nil
		}
		versions[name] = version
		_, err := tx.ExecContext(ctx, statement, append(args, sealed)...)
		return err
	}
	recordKey, summaryKey := func(o opened) key { return o.recordKey }, func(o opened) key { return o.summaryKey }
	for page := range pages.all() {
		if err := ctx.Err(); err != nil {
			return err
		}
		for number, columns := range pages.rows(page) {
			var err error
			switch {
			case len(columns) == 1:
				err = keep(topPlace(), columns[0], summaryKey, `DELETE FROM top; INSERT INTO top VALUES (?)`)
			case len(columns) == 2 && len(columns[0]) == 0 && number >= 0 && number <= 255:
				err = keep(groupPlace(byte(number)), columns[1], summaryKey, `REPLACE INTO groups VALUES (?, ?)`, number)
			case len(columns) == 2 && len(columns[0]) == len(ID{}):
				err = keep(recordPlace(ID(columns[0])), columns[1], recordKey, `REPLACE INTO records VALUES (?, ?)`, columns[0])
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// blockSize is how much a disk usually loses at once.
const blockSize = 4096

// A pageReader finds rows in the pages of an SQLite file: https://www.sqlite.org/fileformat2.html
type pageReader struct {
	file     *os.File
	fileSize int64
	pageSize int64
	usable   int64 // without the bytes at the end of each page that SQLite keeps free

	unreadable []int64 // positions of the blocks that the disk failed to read
}

func newPageReader(file *os.File, size int64) (*pageReader, error) {
	header := make([]byte, 100)
	if _, err := file.ReadAt(header, 0); err != nil {
		return nil, err
	}
	pageSize := int64(header[16])<<8 | int64(header[17])<<16
	usable := pageSize - int64(header[20])
	if usable < 480 {
		return nil, ErrUnreadable
	}
	return &pageReader{file: file, fileSize: size, pageSize: pageSize, usable: usable}, nil
}

// all leaves out the first page, which has only the schema.
func (r *pageReader) all() iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		for number := int64(2); (number-1)*r.pageSize < r.fileSize; number++ {
			if !yield(r.page(number)) {
				return
			}
		}
	}
}

// page returns zeros for what is not in the file or what the disk cannot read.
func (r *pageReader) page(number int64) []byte {
	page, start := make([]byte, r.pageSize), (number-1)*r.pageSize
	if number > 0 {
		for block := range slices.Chunk(page, blockSize) {
			if _, err := r.file.ReadAt(block, start); err != nil && !errors.Is(err, io.EOF) {
				r.unreadable = append(r.unreadable, start)
			}
			start += int64(len(block))
		}
	}
	return page[:r.usable]
}

// rows returns the rows that start in a page, each with its number, or 0 if it has none.
func (r *pageReader) rows(page []byte) iter.Seq2[int64, [][]byte] {
	return func(yield func(int64, [][]byte) bool) {
		for start := range rowStarts(page) {
			for _, numbered := range []bool{true, false} {
				number, columns := r.row(page[min(start, len(page)):], numbered)
				if columns != nil && !yield(number, columns) {
					return
				}
			}
		}
	}
}

// rowStarts uses the list at the start of the page. If that is lost, it tries every position. This can also find old
// copies of rows, so it is not done for other pages.
func rowStarts(page []byte) iter.Seq[int] {
	return func(yield func(int) bool) {
		list, linkSize := 8, 0
		switch page[0] {
		case 0x05, 0x0a, 0x0d:
		case 0x02: // each row comes after a link to another page
			list, linkSize = 12, 4
		default:
			for start := range page {
				if !yield(start) {
					return
				}
			}
			return
		}
		for i := range int(binary.BigEndian.Uint16(page[3:])) {
			entry := list + 2*i
			if entry+2 > len(page) || !yield(int(binary.BigEndian.Uint16(page[entry:]))+linkSize) {
				return
			}
		}
	}
}

// row returns no columns if there is no row of a journal at the start of the data.
func (r *pageReader) row(data []byte, numbered bool) (number int64, columns [][]byte) {
	length, data := varint(data)
	mostInPage := (r.usable-12)*64/255 - 23
	if numbered {
		number, data = varint(data)
		mostInPage = r.usable - 35
	}
	if len(data) == 0 || data[0] < 2 || int(data[0]) > len(data) {
		return 0, nil
	}
	headerSize := int64(data[0])
	var sizes []int64
	total := headerSize
	for types := data[1:headerSize]; len(types) > 0; {
		var kind int64
		kind, types = varint(types)
		if kind != 0 && (kind < 12 || kind%2 != 0) { // neither NULL nor a blob
			return 0, nil
		}
		size := max(kind-12, 0) / 2
		sizes = append(sizes, size)
		total += size
	}
	if total != length || length > r.fileSize {
		return 0, nil
	}
	content := r.content(data, length, mostInPage)
	if content == nil {
		return 0, nil
	}
	content = content[headerSize:]
	for _, size := range sizes {
		columns = append(columns, content[:size])
		content = content[size:]
	}
	return number, columns
}

// content collects a row that can continue in other pages, each of which starts with the number of the next.
func (r *pageReader) content(data []byte, length, mostInPage int64) []byte {
	if length <= mostInPage {
		if length > int64(len(data)) {
			return nil
		}
		return data[:length]
	}
	leastInPage := (r.usable-12)*32/255 - 23
	inPage := leastInPage + (length-leastInPage)%(r.usable-4)
	if inPage > mostInPage {
		inPage = leastInPage
	}
	if inPage+4 > int64(len(data)) {
		return nil
	}
	content, next := slices.Clone(data[:inPage]), data[inPage:]
	for int64(len(content)) < length {
		next = r.page(int64(binary.BigEndian.Uint32(next)))
		content = append(content, next[4:]...)
	}
	return content[:length]
}

// varint returns -1 if there is no number of up to 8 bytes at the start of the data.
func varint(data []byte) (number int64, rest []byte) {
	for i, digit := range data[:min(8, len(data))] {
		number = number<<7 | int64(digit&0x7f)
		if digit < 0x80 {
			return number, data[i+1:]
		}
	}
	return -1, nil
}

// copyToNewFile writes the rescued rows to a new file, because writing to the broken one could destroy more of it. The
// new file becomes the database only when replaceDatabase moves it there.
func (s *Store) copyToNewFile(ctx context.Context) (*sql.DB, error) {
	removeNewFile(s.path)
	path := s.path + temporarySuffix
	if err := s.vacuumInto(ctx, path); err != nil {
		return nil, err
	}
	return openDatabase(path)
}

func removeNewFile(database string) {
	removeFile(database + temporarySuffix + "-journal")
	removeFile(database + temporarySuffix)
}

func (b *brokenFile) problem() Problem {
	if len(b.unreadable) > 0 {
		return Unreadable
	}
	return Changed
}

// checkUnchanged also returns ErrChangedElsewhere if the disk only failed for a while, for example because of a loose
// cable. A repair would then lose records that can be read again.
func (b *brokenFile) checkUnchanged(ctx context.Context, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	now, err := file.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(now, b.info) || now.Size() != b.info.Size() || !now.ModTime().Equal(b.info.ModTime()) {
		return ErrChangedElsewhere
	}
	readInBlocks(file)
	for _, start := range b.unreadable {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := file.ReadAt(make([]byte, blockSize), start); err == nil {
			return ErrChangedElsewhere
		}
	}
	return nil
}

// replaceDatabase puts the new file in the place of the broken database, in one step. The commit that finished the
// repair has flushed it to the disk.
func (s *Store) replaceDatabase(ctx context.Context, repaired *sql.DB) error {
	if err := repaired.Close(); err != nil {
		return err
	}
	folder := filepath.Dir(s.path)
	if err := s.broken.checkUnchanged(ctx, s.path); err != nil {
		return err
	}
	// This file undoes an interrupted save. SQLite would use it on the new database and destroy that. The broken one no
	// longer needs it, because it has not changed since SQLite opened it.
	if err := os.Remove(s.path + "-journal"); err == nil {
		if err := disk.FlushFolder(folder); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	atStep()
	if err := disk.Move(s.path+temporarySuffix, s.path); err != nil {
		return err
	}
	atStep()
	db, err := openDatabase(s.path)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnsure, err)
	}
	_ = s.db.Close()
	s.db, s.broken = db, nil
	return disk.FlushFolder(folder)
}
