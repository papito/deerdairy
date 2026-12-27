package journal

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/papito/deerdairy/internal/securestore"
)

// ErrNotSearchable means that the search index is not finished yet, or has to be built again.
var ErrNotSearchable = errors.New("the search index is not ready")

const (
	longestSearch = 500 // characters
	indexWait     = time.Second
)

// sought is a part of a search: a single word, which matches all of its forms, or words that must follow each other as written.
type sought struct {
	words       []string
	inAnyForm   bool
	isBeginning bool // the last word also matches the beginning of a longer one
}

// quotes start and end a phrase. Languages differ in which of them does which.
const quotes = `"„“”‟«»「」『』＂`

// HasWords is false if the text of the range sets no limit.
func (r Range) HasWords() bool { return len(soughtIn(r.Text.Reveal())) > 0 }

func soughtIn(text string) (found []sought) {
	text = firstCharacters(text, longestSearch)
	for isQuoted, isClosed := false, true; isClosed; isQuoted = !isQuoted {
		var part string
		part, text, isClosed = cutQuote(text)
		pieces := strings.Fields(part)
		if isQuoted {
			pieces = []string{strings.TrimSpace(part)}
		}
		for _, piece := range pieces {
			words := slices.Collect(wordsIn(piece))
			if len(words) == 0 {
				continue
			}
			found = append(found, newSought(piece, words, isQuoted, isQuoted && isClosed))
		}
	}
	last := max(len(found)-1, 0)
	var different []sought
	for _, s := range found[:last] {
		s.isBeginning = s.endsPaired()
		if !slices.ContainsFunc(different, s.equals) {
			different = append(different, s)
		}
	}
	return append(different, found[last:]...)
}

func (s sought) equals(other sought) bool {
	return s.inAnyForm == other.inAnyForm && slices.Equal(s.words, other.words)
}

func cutQuote(text string) (before, after string, found bool) {
	at := strings.IndexAny(text, quotes)
	if at < 0 {
		return text, "", false
	}
	_, size := utf8.DecodeRuneInString(text[at:])
	return text[:at], text[at+size:], true
}

func newSought(piece string, words []word, isQuoted, isFinished bool) sought {
	last := words[len(words)-1]
	// In a text, the last of these characters can form a word with the next one.
	if len(words) > 1 && isPaired(last.text) && last.start < words[len(words)-2].end {
		words = words[:len(words)-1]
	}
	var s sought
	for _, w := range words {
		s.words = append(s.words, w.text)
	}
	s.inAnyForm = !isQuoted && len(words) == 1 && !s.endsPaired()
	s.isBeginning = s.endsPaired() || !isFinished && last.end == len(piece)
	return s
}

func (s sought) last() string { return s.words[len(s.words)-1] }

func (s sought) endsPaired() bool { return isPaired(s.last()) }

// asWritten returns an FTS5 expression. The words cannot contain quotation marks.
func (s sought) asWritten() string {
	if s.isBeginning {
		return quote(s.words) + "*"
	}
	return quote(s.words)
}

func quote(words []string) string { return `"` + strings.Join(words, " ") + `"` }

func (j *Journal) searchable(ctx context.Context) (*index, error) {
	if err := j.begin(); err != nil {
		return nil, err
	}
	indexed := j.indexed
	j.mu.Unlock()
	select {
	case <-indexed:
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	case <-time.After(indexWait):
		return nil, ErrNotSearchable
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.index == nil {
		return nil, ErrNotSearchable
	}
	return j.index, nil
}

// find returns a function that tells whether an entry has everything that is wanted, and that needs j.mu. The index is nil if nothing is
// wanted.
func (j *Journal) find(ctx context.Context, wanted []sought) (matches func(*entry) bool, x *index, err error) {
	if len(wanted) == 0 {
		return func(*entry) bool { return true }, nil, nil
	}
	x, err = j.searchable(ctx)
	if err != nil {
		return nil, nil, err
	}
	hasRow, err := x.find(ctx, wanted)
	if err != nil {
		return nil, nil, j.explain(ctx, x, err)
	}
	return func(e *entry) bool { return hasRow(x.numbers[e.id]) }, x, nil
}

// explain returns the reason for an error of x, which can be discarded while it is used.
func (j *Journal) explain(ctx context.Context, x *index, err error) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	switch {
	case ctx.Err() != nil:
		return context.Cause(ctx)
	case j.view == nil:
		return securestore.ErrClosed
	case j.index != x:
		return ErrNotSearchable
	}
	return withoutContent(err)
}

func (x *index) find(ctx context.Context, wanted []sought) (matches func(row int) bool, _ error) {
	// These are FTS5 expressions for each table.
	all, oneOf := make(map[string]string), make(map[string]string)
	for i, s := range wanted {
		switch {
		case i == len(wanted)-1:
			if s.inAnyForm {
				oneOf["forms"] = quote(s.words)
			}
			if !s.inAnyForm || s.isBeginning {
				oneOf["words"] = s.asWritten()
			}
		case s.inAnyForm:
			all["forms"] += s.asWritten() + " "
		default:
			all["words"] += s.asWritten() + " "
		}
	}
	steps := []map[string]string{oneOf}
	for table, match := range all {
		steps = append(steps, map[string]string{table: match})
	}
	var passed []int // how many steps each row has passed
	for i, step := range steps {
		for table, match := range step {
			if err := x.each(ctx, table, match, func(row int) {
				if row >= len(passed) {
					passed = append(passed, make([]int, row+1-len(passed))...)
				}
				if passed[row] == i {
					passed[row]++
				}
			}); err != nil {
				return nil, err
			}
		}
	}
	return func(row int) bool { return row < len(passed) && passed[row] == len(steps) }, nil
}

func (x *index) each(ctx context.Context, table, match string, do func(row int)) error {
	rows, err := x.db.QueryContext(ctx, `SELECT rowid FROM `+table+` WHERE `+table+` MATCH ?`, match)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var row int
		if err := rows.Scan(&row); err != nil {
			return err
		}
		do(row)
	}
	return rows.Err()
}

func (x *index) basicForms(ctx context.Context, words []string) (map[string]string, error) {
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO basic_forms (text) VALUES (?)`, strings.Join(words, " ")); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT term, offset FROM basic_forms_in_order`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	forms := make(map[string]string, len(words))
	for rows.Next() {
		var form string
		var place int
		if err := rows.Scan(&form, &place); err != nil {
			return nil, err
		}
		forms[words[place]] = form
	}
	return forms, rows.Err()
}
