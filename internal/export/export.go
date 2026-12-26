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
	"path/filepath"
	"strings"
	"time"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/journal"
)

var (
	ErrNoFolder    = errors.New("the folder for the export does not exist")
	ErrNotWritable = errors.New("nothing can be written to the folder for the export")
)

// afterEntry is called after each entry is written. Tests replace it to act at that moment.
var afterEntry = func() {}

// Write exports every entry and tag that is outside Recently deleted, without past versions, to a new folder in parent. It
// returns the name of that folder, which nothing had before. readme becomes its README.txt. The folder has a temporary name
// until it is complete. If the context ends or something fails, the folder is removed. If parent cannot be used, the error is
// ErrNoFolder or ErrNotWritable.
func Write(ctx context.Context, j *journal.Journal, parent string, now time.Time, readme string) (name string, err error) {
	start := time.Now()
	defer func() {
		if err != nil {
			slog.Info("did not export the journal", "error", err)
		}
	}()
	title := "Deer Dairy export " + now.Format(time.DateOnly)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return "", errors.Join(ErrNoFolder, err)
	}
	temporary, err := os.MkdirTemp(parent, title+".*.tmp")
	if err != nil {
		return "", errors.Join(ErrNotWritable, err)
	}
	defer func() {
		if name != "" { // it is empty after a panic too
			return
		}
		if err := os.RemoveAll(temporary); err != nil {
			slog.Error("could not remove an unfinished export", "error", err)
		}
	}()
	entries, err := fill(ctx, j, temporary, readme)
	if err != nil {
		return "", err
	}
	if name, err = keep(temporary, parent, title); err != nil {
		return "", err
	}
	slog.Info("exported the journal", "entries", entries, "took", time.Since(start))
	return name, nil
}

// entry is an entry in journal.json.
type entry struct {
	File    string    `json:"file"` // with a slash after the folder, on every system
	Date    string    `json:"date"`
	Written time.Time `json:"written"`
	Edited  time.Time `json:"edited"`
	Tags    []string  `json:"tags"`
	Text    string    `json:"text"`
}

func fill(ctx context.Context, j *journal.Journal, folder, readme string) (entries int, err error) {
	if err := writeFile(filepath.Join(folder, "README.txt"), []byte(readme)); err != nil {
		return 0, err
	}
	file, err := create(filepath.Join(folder, "journal.json"))
	if err != nil {
		return 0, err
	}
	buffer := bufio.NewWriter(file)
	defer func() { err = errors.Join(err, buffer.Flush(), file.Close()) }()
	all := jsontext.NewEncoder(buffer, jsontext.WithIndent("\t"))
	if err := errors.Join(all.WriteToken(jsontext.BeginObject), all.WriteToken(jsontext.String("entries")), all.WriteToken(jsontext.BeginArray)); err != nil {
		return 0, err
	}
	years := make(map[string]names)
	for found, err := range j.Entries() {
		if err := cmp.Or(err, context.Cause(ctx)); err != nil {
			return 0, err
		}
		e := found.Reveal()
		year := string(e.Date[:4])
		if years[year] == nil {
			if err := os.Mkdir(filepath.Join(folder, year), 0o700); err != nil {
				return 0, err
			}
			years[year] = make(names)
		}
		written := entry{year + "/" + years[year].take(string(e.Date)+".md"), string(e.Date), e.Created, e.Edited, []string{}, e.Text}
		for _, look := range e.Looks {
			written.Tags = append(written.Tags, look.Name)
		}
		content, err := markdown(written)
		if err := cmp.Or(err, writeFile(filepath.Join(folder, filepath.FromSlash(written.File)), content), json.MarshalEncode(all, written)); err != nil {
			return 0, err
		}
		entries++
		afterEntry()
	}
	tags, err := j.Tags()
	if err := cmp.Or(err, context.Cause(ctx)); err != nil {
		return 0, err
	}
	looks := []journal.Look{}
	for _, tag := range tags.Reveal().Tags {
		looks = append(looks, tag.Look)
	}
	return entries, errors.Join(all.WriteToken(jsontext.EndArray), all.WriteToken(jsontext.String("tags")), json.MarshalEncode(all, looks), all.WriteToken(jsontext.EndObject))
}

// markdown puts a header before the text of an entry. The header is YAML, which many programs for Markdown understand.
func markdown(e entry) ([]byte, error) {
	tags := make([]string, len(e.Tags))
	for i, tag := range e.Tags {
		quoted, err := jsontext.AppendQuote(nil, tag)
		if err != nil {
			return nil, err
		}
		tags[i] = string(quoted)
	}
	text := e.Text
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return fmt.Appendf(nil, "---\ndate: %s\nwritten: %s\nedited: %s\ntags: [%s]\n---\n\n%s",
		e.Date, e.Written.Format(time.RFC3339), e.Edited.Format(time.RFC3339), strings.Join(tags, ", "), text), nil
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
