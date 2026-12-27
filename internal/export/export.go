// Package export writes a journal as plain files that can be read without the app.
package export

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
	"github.com/papito/deerdairy/ui"
)

var (
	ErrNoFolder    = errors.New("the folder for the export does not exist")
	ErrNotWritable = errors.New("nothing can be written to the folder for the export")
	ErrNoEntries   = errors.New("there are no entries to export")
)

// afterEntry is called after each entry is written. Tests replace it to act at that moment.
var afterEntry = func() {}

type Exported struct {
	Folder             string // only its name
	AttachmentsMissing bool
}

// Write exports the entries of a range, without past versions, to a new folder in parent, whose name nothing had before. Without limits,
// it also exports the tags that no entry has. The folder has a temporary name until it is complete. If the context ends or something
// fails, the folder is removed. If parent cannot be used, the error is ErrNoFolder or ErrNotWritable. If the range has no entries, it is
// ErrNoEntries.
func Write(ctx context.Context, j *journal.Journal, within journal.Range, parent string, now time.Time) (exported Exported, err error) {
	start := time.Now()
	defer func() {
		if err != nil {
			slog.Info("did not export the journal", "error", err)
		}
	}()
	title := "Deer Dairy export " + now.Format(time.DateOnly)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return Exported{}, errors.Join(ErrNoFolder, err)
	}
	temporary, err := os.MkdirTemp(parent, title+".*.tmp")
	if err != nil {
		return Exported{}, errors.Join(ErrNotWritable, err)
	}
	defer func() {
		if exported.Folder != "" { // it is empty after a panic too
			return
		}
		if err := os.RemoveAll(temporary); err != nil {
			slog.Error("could not remove an unfinished export", "error", err)
		}
	}()
	w := &writer{journal: j, within: within, leftOut: leftOut(within), folder: temporary, years: make(map[string]*year), tags: make(map[securestore.ID]bool)}
	if err := w.fill(ctx, now); err != nil {
		return Exported{}, err
	}
	name, err := keep(temporary, parent, title)
	if err != nil {
		return Exported{}, err
	}
	slog.Info("exported the journal", "entries", w.entries, "missing attachments", len(w.missing), "took", time.Since(start))
	return Exported{name, len(w.missing) > 0}, nil
}

// entry is an entry in journal.json.
type entry struct {
	File        string       `json:"file"` // with a slash after the folder, on every system
	Date        string       `json:"date"`
	Written     time.Time    `json:"written"`
	Edited      time.Time    `json:"edited"`
	Tags        []string     `json:"tags"`
	Attachments []attachment `json:"attachments"`
	Text        string       `json:"text"` // as in the journal, where images have the identifiers of attachments in their addresses
}

type writer struct {
	journal *journal.Journal
	within  journal.Range
	leftOut string // what the range leaves out, as lines for the README
	folder  string
	years   map[string]*year
	all     *jsontext.Encoder // for journal.json
	entries int
	tags    map[securestore.ID]bool // that the entries have
	missing []string                // attachments that could not be read, as lines for the README
}

type year struct {
	names, attachmentNames names
	attachments            map[securestore.ID]attachment
}

func (w *writer) fill(ctx context.Context, now time.Time) (err error) {
	file, err := create(filepath.Join(w.folder, "journal.json"))
	if err != nil {
		return err
	}
	buffer := bufio.NewWriter(file)
	defer func() { err = errors.Join(err, buffer.Flush(), file.Close()) }()
	w.all = jsontext.NewEncoder(buffer, jsontext.WithIndent("\t"))
	if err := errors.Join(w.all.WriteToken(jsontext.BeginObject), w.all.WriteToken(jsontext.String("entries")), w.all.WriteToken(jsontext.BeginArray)); err != nil {
		return err
	}
	for found, err := range w.journal.Entries(ctx, w.within) {
		if err := cmp.Or(err, context.Cause(ctx)); err != nil {
			return err
		}
		if err := w.write(ctx, found.Reveal()); err != nil {
			return err
		}
		w.entries++
		afterEntry()
	}
	if w.entries == 0 && w.leftOut != "" {
		return ErrNoEntries
	}
	tags, err := w.journal.Tags()
	if err := cmp.Or(err, context.Cause(ctx)); err != nil {
		return err
	}
	looks := []journal.Look{}
	for _, tag := range tags.Reveal().Tags {
		if w.tags[tag.ID] || w.leftOut == "" {
			looks = append(looks, tag.Look)
		}
	}
	return errors.Join(w.all.WriteToken(jsontext.EndArray), w.all.WriteToken(jsontext.String("tags")), json.MarshalEncode(w.all, looks), w.all.WriteToken(jsontext.EndObject),
		writeFile(filepath.Join(w.folder, "README.txt"), []byte(w.readme(now))))
}

func (w *writer) write(ctx context.Context, e journal.TaggedEntry) error {
	yearName := string(e.Date[:4])
	y := w.years[yearName]
	if y == nil {
		if err := os.Mkdir(filepath.Join(w.folder, yearName), 0o700); err != nil {
			return err
		}
		y = &year{make(names), make(names), make(map[securestore.ID]attachment)}
		w.years[yearName] = y
	}
	written := entry{yearName + "/" + y.names.take(string(e.Date)+".md"), string(e.Date), e.Created, e.Edited, []string{}, []attachment{}, e.Text}
	for i, look := range e.Looks {
		written.Tags = append(written.Tags, look.Name)
		w.tags[e.Tags[i]] = true
	}
	for _, a := range e.Attachments {
		copied, err := w.copyAttachment(ctx, yearName, a)
		if err != nil {
			return err
		}
		written.Attachments = append(written.Attachments, copied)
		if copied.File == "" {
			w.missing = append(w.missing, "- "+written.File+": "+copied.shownName()+"\n")
		}
	}
	content, err := markdown(written)
	return cmp.Or(err, writeFile(filepath.Join(w.folder, filepath.FromSlash(written.File)), content), json.MarshalEncode(w.all, written))
}

// markdown puts a header before the text of an entry. The header is YAML, which many programs for Markdown understand.
func markdown(e entry) ([]byte, error) {
	var files []string
	for _, a := range e.Attachments {
		if a.File != "" {
			files = append(files, path.Base(a.File))
		}
	}
	tags, tagsErr := list(e.Tags)
	attachments, attachmentsErr := list(files)
	return fmt.Appendf(nil, "---\ndate: %s\nwritten: %s\nedited: %s\ntags: %s\nattachments: %s\n---\n\n%s",
		e.Date, e.Written.Format(time.RFC3339), e.Edited.Format(time.RFC3339), tags, attachments, withAttachments(e)), errors.Join(tagsErr, attachmentsErr)
}

func list(names []string) (string, error) {
	quoted := make([]string, len(names))
	for i, name := range names {
		value, err := jsontext.AppendQuote(nil, name)
		if err != nil {
			return "", err
		}
		quoted[i] = string(value)
	}
	return "[" + strings.Join(quoted, ", ") + "]", nil
}

func create(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}

func writeFile(path string, content []byte) error {
	file, err := create(path)
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	return errors.Join(err, file.Close())
}

// keep gives a finished export the first name that nothing in the folder has.
func keep(temporary, parent, title string) (string, error) {
	for number := 1; ; number++ {
		name := title
		if number > 1 {
			name = fmt.Sprintf("%s (%d)", title, number)
		}
		if _, err := os.Lstat(filepath.Join(parent, name)); err == nil {
			continue
		}
		return name, disk.MoveFolder(temporary, filepath.Join(parent, name))
	}
}

func leftOut(within journal.Range) (lines string) {
	if within.From != "" {
		lines += ui.Text("export_readme_before", "date", string(within.From))
	}
	if within.To != "" {
		lines += ui.Text("export_readme_after", "date", string(within.To))
	}
	if len(within.Tags) > 0 || within.HasWords() {
		lines += ui.Text("export_readme_unmatched")
	}
	if lines != "" {
		lines += ui.Text("export_readme_unused_tags")
	}
	return lines
}

func (w *writer) readme(now time.Time) string {
	text := ui.Text("export_readme", "date", now.Format(time.DateOnly)) + w.leftOut
	damage := w.journal.Damage()
	if damage != (journal.Damage{}) {
		text += ui.Text("export_readme_damage")
	}
	if damage.Items > 0 {
		text += ui.Text("export_readme_damaged_items", "number", strconv.Itoa(damage.Items))
	}
	if len(w.missing) > 0 {
		text += ui.Text("export_readme_missing") + strings.Join(w.missing, "")
	}
	return text
}
