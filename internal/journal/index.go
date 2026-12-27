package journal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"modernc.org/sqlite"

	"github.com/papito/deerdairy/internal/securestore"
)

type index struct {
	db *sql.DB
	// numbers has the row that each entry has or had in the index. Journal.mu guards it.
	numbers map[securestore.ID]int
	// changed has the entries that the index does not have as they are now. Journal.mu guards it.
	changed map[securestore.ID]bool
	news    chan struct{} // has something after an entry was added to changed, or the journal was closed
}

// between separates blocks of text and file names. wordsIn never returns it, so no phrase is found across it.
const between = "¶ "

// forms cannot find phrases, because detail=none leaves out the positions of the words.
const indexSchema = `
CREATE VIRTUAL TABLE words USING fts5(text, content='', contentless_delete=1, prefix=1, tokenize='ascii');
CREATE VIRTUAL TABLE forms USING fts5(text, content='', contentless_delete=1, detail=none, tokenize='porter ascii');
CREATE VIRTUAL TABLE basic_forms USING fts5(text, content='', tokenize='porter ascii');
CREATE VIRTUAL TABLE basic_forms_in_order USING fts5vocab(basic_forms, instance)`

var indexPause = 10 * time.Second

func newIndex() (*index, error) {
	// Without temp_store, SQLite writes large sorts to temporary files, even for a database in memory.
	db, err := sql.Open("sqlite", "file::memory:?_pragma=temp_store(MEMORY)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // each connection has a database of its own
	if _, err := db.Exec(indexSchema); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &index{db: db, numbers: make(map[securestore.ID]int), changed: make(map[securestore.ID]bool), news: make(chan struct{}, 1)}, nil
}

func (x *index) tell() {
	select {
	case x.news <- struct{}{}:
	default:
	}
}

// Indexed returns a channel that is closed as soon as the search index has all entries as they are now. The next change to an entry
// makes a new channel.
func (j *Journal) Indexed() <-chan struct{} {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.indexed
}

// KeepIndex builds the search index in memory and keeps it up to date until the context ends or the journal is closed. Then it discards
// the index and returns the reason. The journal can be used meanwhile. Only one call can run at a time.
func (j *Journal) KeepIndex(ctx context.Context) error {
	for {
		err := j.keepIndex(ctx)
		if ctx.Err() != nil || errors.Is(err, securestore.ErrClosed) {
			return err
		}
		slog.Error("the search index has to be built again", "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(indexPause):
		}
	}
}

func (j *Journal) keepIndex(ctx context.Context) (err error) {
	defer func() { err = withoutContent(err) }()
	start := time.Now()
	x, err := newIndex()
	if err != nil {
		return err
	}
	defer func() { _ = x.db.Close() }()
	j.setIndex(x) // changes are noted from now on
	defer j.setIndex(nil)
	if err := x.update(func(tx *sql.Tx) error { return j.indexAll(ctx, tx) }); err != nil {
		return err
	}
	slog.Debug("built the search index", "took", time.Since(start))
	for {
		start = time.Now()
		changed, err := j.takeChanged()
		if err != nil {
			return err
		}
		if len(changed) > 0 {
			if err := x.update(func(tx *sql.Tx) error { return j.indexChanged(ctx, tx, changed) }); err != nil {
				return err
			}
			slog.Debug("updated the search index", "entries", len(changed), "took", time.Since(start))
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-x.news:
		}
	}
}

func (j *Journal) setIndex(x *index) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.index = x
	j.setIndexed(false)
}

// setIndexed needs j.mu.
func (j *Journal) setIndexed(indexed bool) {
	select {
	case <-j.indexed:
		if !indexed {
			j.indexed = make(chan struct{})
		}
	default:
		if indexed {
			close(j.indexed)
		}
	}
}

// indexAgain needs j.mu.
func (j *Journal) indexAgain(id securestore.ID) {
	if j.index != nil {
		j.setIndexed(false)
		j.index.changed[id] = true
		j.index.tell()
	}
}

func (j *Journal) takeChanged() (map[securestore.ID]bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.view == nil {
		return nil, securestore.ErrClosed
	}
	changed := j.index.changed
	j.index.changed = make(map[securestore.ID]bool)
	if len(changed) == 0 {
		j.setIndexed(true)
	}
	return changed, nil
}

func (j *Journal) indexAll(ctx context.Context, tx *sql.Tx) error {
	for record, err := range j.store.Records() {
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			if number, files, isSearched := j.searched(record.ID()); isSearched {
				err = indexEntry(tx, number, files, record)
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (j *Journal) indexChanged(ctx context.Context, tx *sql.Tx, changed map[securestore.ID]bool) error {
	for id := range changed {
		if err := ctx.Err(); err != nil {
			return err
		}
		number, files, isSearched := j.searched(id)
		for _, remove := range []string{`DELETE FROM words WHERE rowid = ?`, `DELETE FROM forms WHERE rowid = ?`} {
			if _, err := tx.Exec(remove, number); err != nil {
				return err
			}
		}
		if !isSearched {
			continue
		}
		record, err := j.store.Record(id)
		if err == nil {
			err = indexEntry(tx, number, files, record)
		}
		if err != nil && !errors.Is(err, securestore.ErrNotFound) && !errors.Is(err, securestore.ErrDamaged) {
			return err
		}
	}
	return nil
}

func indexEntry(tx *sql.Tx, number int, files []string, record securestore.Record) error {
	found, err := readEntry(record, nil)
	if err != nil {
		return err
	}
	var words strings.Builder
	add := func(text string) {
		for w := range wordsIn(text) {
			words.WriteString(w.text)
			words.WriteByte(' ')
		}
		words.WriteString(between)
	}
	for shown := range shownText(found.Text) {
		add(shown)
	}
	for _, name := range files {
		add(name)
	}
	for _, insert := range []string{`INSERT INTO words (rowid, text) VALUES (?, ?)`, `INSERT INTO forms (rowid, text) VALUES (?, ?)`} {
		if _, err := tx.Exec(insert, number, words.String()); err != nil {
			return err
		}
	}
	return nil
}

// searched returns the row of an entry, the names of its attachments, and whether search covers it. It gives a row to an entry that needs
// one. Without a row, the number is 0.
func (j *Journal) searched(id securestore.ID) (number int, files []string, isSearched bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	numbers := j.index.numbers
	if j.view == nil {
		return 0, nil, false
	}
	e := j.entries[id]
	if e == nil || e.isDeleted() || e.bare {
		return numbers[id], nil, false
	}
	if numbers[id] == 0 {
		numbers[id] = len(numbers) + 1
	}
	for _, id := range e.Attachments {
		if a := j.attachments[id]; a != nil {
			files = append(files, a.Name)
		}
	}
	return numbers[id], files, true
}

func (x *index) update(change func(*sql.Tx) error) error {
	tx, err := x.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := change(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// withoutContent replaces messages of SQLite, because they can quote what was searched for.
func withoutContent(err error) error {
	var failure *sqlite.Error
	if errors.As(err, &failure) {
		return fmt.Errorf("SQLite failed with the code %d", failure.Code())
	}
	return err
}
