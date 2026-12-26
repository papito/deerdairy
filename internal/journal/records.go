package journal

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

const (
	entryKind       = "entry"
	pastVersionKind = "past version"
	tagKind         = "tag"

	dialect = "commonmark-0.31.2+strikethrough+tasklist"
)

// Date is a calendar day such as 2026-12-24, without a time or time zone. It prints as "[hidden]".
type Date string

var errNotADate = errors.New("this is not a date")

func (d Date) check() error {
	if _, err := time.Parse(time.DateOnly, string(d)); err != nil {
		return errNotADate // err quotes the text
	}
	return nil
}

func (d *Date) UnmarshalText(text []byte) error {
	*d = Date(text)
	return d.check()
}

func (Date) Format(state fmt.State, _ rune) { _, _ = fmt.Fprint(state, "[hidden]") }

func (Date) LogValue() slog.Value { return slog.StringValue("[hidden]") }

// written is what an entry and a past version have in common.
type written struct {
	Text        string           `json:"text"`
	Dialect     string           `json:"dialect"`
	Tags        []securestore.ID `json:"tags"`
	Attachments []securestore.ID `json:"attachments"`
	Edited      time.Time        `json:"edited"`
	// WriterNotTold means that the writer has not been told yet that this text from an out-of-date tab was kept.
	WriterNotTold bool `json:"writerNotTold,omitzero"`
}

// isBare means that there is nothing but tags.
func (w written) isBare() bool { return strings.TrimSpace(w.Text) == "" && len(w.Attachments) == 0 }

func (w written) sameAs(other written) bool {
	return w.Text == other.Text && slices.Equal(w.Tags, other.Tags) && slices.Equal(w.Attachments, other.Attachments)
}

type entryRecord struct {
	Kind    string    `json:"kind"`
	Date    Date      `json:"date"`
	Created time.Time `json:"created"`
	written
	Deleted time.Time `json:"deleted,omitzero"`
	// DeletedWithTag means that the writer deleted the last tag of an entry that had nothing else.
	DeletedWithTag bool `json:"deletedWithTag,omitzero"`
}

type pastVersionRecord struct {
	Kind  string         `json:"kind"`
	Entry securestore.ID `json:"entry"`
	Kept  time.Time      `json:"kept"` // when it became a past version
	written
}

type tagRecord struct {
	Kind string `json:"kind"`
	Look
	Deleted time.Time `json:"deleted,omitzero"`
}

var errNotUnderstood = errors.New("the content of a record cannot be understood")

func (w written) check() error {
	if w.Dialect != dialect || w.Edited.IsZero() {
		return errNotUnderstood
	}
	return nil
}

func readEntry(record securestore.Record, err error) (found entryRecord, _ error) {
	if err == nil {
		err = json.Unmarshal(record.Content(), &found)
	}
	if err == nil && found.Created.IsZero() {
		err = errNotUnderstood
	}
	return found, cmp.Or(err, found.Date.check(), found.check())
}

func readPastVersion(record securestore.Record, err error) (found pastVersionRecord, _ error) {
	if err == nil {
		err = json.Unmarshal(record.Content(), &found)
	}
	if err == nil && (found.Kept.IsZero() || found.Entry == securestore.ID{}) {
		err = errNotUnderstood
	}
	return found, cmp.Or(err, found.check())
}

func readTag(record securestore.Record) (found tagRecord, err error) {
	err = json.Unmarshal(record.Content(), &found)
	if err == nil && (strings.TrimSpace(found.Name) == "" || found.Color != "" && !slices.Contains(colors, found.Color)) {
		err = errNotUnderstood
	}
	return found, err
}
