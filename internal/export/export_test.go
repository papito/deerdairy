package export

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
	"github.com/papito/deerdairy/ui"
)

var (
	recoveryKey = securestore.NewRecoveryKey()
	now         = time.Date(2026, 12, 25, 12, 0, 0, 250e6, time.FixedZone("", -5*60*60))
)

func pathsIn(folder string) securestore.Paths {
	return securestore.Paths{Database: filepath.Join(folder, "journal.db"), Attachments: filepath.Join(folder, "attachments")}
}

// empty is the database of a new journal. Making the key from its passphrase takes time, so all tests start with copies of it.
var empty = sync.OnceValues(func() ([]byte, error) {
	folder, err := os.MkdirTemp("", "")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	passphrase, err := journal.ChoosePassphrase("a quiet passphrase")
	if err != nil {
		return nil, err
	}
	j, err := journal.Create(context.Background(), pathsIn(folder), passphrase, &recoveryKey, now)
	if err == nil {
		err = j.Close()
	}
	if err != nil {
		return nil, err
	}
	return os.ReadFile(pathsIn(folder).Database)
})

// desk is a writer with an open journal, and a folder for exports.
type desk struct {
	*testing.T
	*journal.Journal
	paths  securestore.Paths
	now    time.Time
	folder string
}

func sitDown(t *testing.T) *desk {
	t.Helper()
	database, err := empty()
	paths := pathsIn(t.TempDir())
	if err := errors.Join(err, os.Mkdir(paths.Attachments, 0o700), os.WriteFile(paths.Database, database, 0o600)); err != nil {
		t.Fatal(err)
	}
	j, err := journal.Open(t.Context(), paths, recoveryKey, now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	return &desk{t, j, paths, now, t.TempDir()}
}

func (d *desk) must(errs ...error) {
	d.Helper()
	if err := errors.Join(errs...); err != nil {
		d.Fatal(err)
	}
}

// write saves a new entry a minute after the last one, and returns its identifier.
func (d *desk) write(day journal.Date, text string, tags ...string) securestore.ID {
	d.Helper()
	d.now = d.now.Add(time.Minute)
	id := securestore.NewID()
	_, err := d.Save(d.Context(), journal.Save{Entry: id, Session: id, Number: 1, Date: day, Text: securestore.Hide(&text), NewTags: securestore.Hide(tags)}, d.now)
	d.must(err)
	return id
}

func (d *desk) tag(name string) (id securestore.ID) {
	d.Helper()
	tags, err := d.Tags()
	d.must(err)
	for _, tag := range tags.Reveal().Tags {
		if tag.Name == name {
			return tag.ID
		}
	}
	d.Fatalf("there is no tag %q", name)
	return id
}

func (d *desk) export() Exported {
	d.Helper()
	exported, err := Write(d.Context(), d.Journal, d.folder, d.now)
	d.must(err)
	return exported
}

// files lists what is in a folder, with a slash after the name of each folder in it.
func (d *desk) files(folder string) (found []string) {
	d.Helper()
	d.must(filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if name, _ := filepath.Rel(folder, path); name != "." {
			if name = filepath.ToSlash(name); entry.IsDir() {
				name += "/"
			}
			found = append(found, name)
		}
		return err
	}))
	return found
}

func (d *desk) read(path ...string) string {
	d.Helper()
	content, err := os.ReadFile(filepath.Join(path...))
	d.must(err)
	return string(content)
}

// exported is an entry as the files of an export have it.
type exported struct {
	File        string    `json:"file"`
	Date        string    `json:"date"`
	Written     time.Time `json:"written"`
	Edited      time.Time `json:"edited"`
	Tags        []string  `json:"tags"`
	Attachments []struct {
		ID   string `json:"id"`
		File string `json:"file"`
		Name string `json:"name"`
		Type string `json:"type"`
		Size int64  `json:"size"`
	} `json:"attachments"`
	Text string `json:"text"`
}

// readMarkdown reads an entry back from its file, as a program that knows nothing about Deer Dairy would.
func (d *desk) readMarkdown(folder, file string) exported {
	d.Helper()
	header, text, found := strings.Cut(d.read(folder, file), "\n---\n\n")
	lines := strings.Split(header, "\n")
	if !found || len(lines) != 6 || lines[0] != "---" {
		d.Fatalf("%s has the header %q", file, header)
	}
	field := func(line int, name string) string {
		value, found := strings.CutPrefix(lines[line], name+": ")
		if !found {
			d.Fatalf("%s has %q where %s should be", file, lines[line], name)
		}
		return value
	}
	read := exported{File: file, Date: field(1, "date"), Text: text}
	written, writtenErr := time.Parse(time.RFC3339, field(2, "written"))
	edited, editedErr := time.Parse(time.RFC3339, field(3, "edited"))
	d.must(writtenErr, editedErr, json.Unmarshal([]byte(field(4, "tags")), &read.Tags), json.Unmarshal([]byte(field(5, "attachments")), &read.Attachments))
	read.Written, read.Edited = written, edited
	return read
}

func TestEntriesAndTagsReadBackFromTheFilesMatchTheJournal(t *testing.T) {
	d := sitDown(t)
	d.write("2026-12-24", "# Eve\n\nSnow on the lake.\n", "Work", `Lake: "house", #1`)
	d.write("2025-01-01", "---\nnot a header\n---", "Home", "Deleted")
	d.write("2026-12-24", "", "Work", "Home")
	edited := d.write("2026-12-24", "before")
	d.write("0999-02-03", "  long ago  \n\n")
	d.must(d.Delete(t.Context(), d.write("2026-12-24", "deleted"), d.now))
	after, color, emoji := "after", "teal", "🏠"
	found, err := d.Entry(edited)
	d.must(err)
	d.now = d.now.Add(time.Hour)
	saved, err := d.Save(t.Context(), journal.Save{Entry: edited, Session: securestore.NewID(), Number: 1, Base: found.Reveal().Revision, Date: "2026-12-24", Text: securestore.Hide(&after)}, d.now)
	if err != nil || saved.OutOfDate {
		t.Fatalf("the entry was not edited: %v", err)
	}
	d.must(
		d.ChangeTag(t.Context(), journal.TagChange{ID: d.tag("Home"), Color: securestore.Hide(&color), Emoji: securestore.Hide(&emoji)}, d.now),
		d.DeleteTag(t.Context(), d.tag("Deleted"), d.now),
	)

	made := d.export()
	if made != (Exported{Folder: "Deer Dairy export 2026-12-25"}) {
		t.Errorf("exported %+v", made)
	}
	folder := filepath.Join(d.folder, made.Folder)
	files := d.files(folder)
	if want := []string{
		"0999/", "0999/0999-02-03.md", "2025/", "2025/2025-01-01.md",
		"2026/", "2026/2026-12-24 (2).md", "2026/2026-12-24 (3).md", "2026/2026-12-24.md", "README.txt", "journal.json",
	}; !slices.Equal(files, want) {
		t.Errorf("the export has %q, want %q", files, want)
	}
	if readme := d.read(folder, "README.txt"); readme != ui.Text("export_readme", "date", "2026-12-25") {
		t.Errorf("the README is %q", readme)
	}
	const first = `---
date: 2026-12-24
written: 2026-12-25T12:01:00-05:00
edited: 2026-12-25T12:01:00-05:00
tags: ["Work", "Lake: \"house\", #1"]
attachments: []
---

# Eve

Snow on the lake.
`
	if got := d.read(folder, "2026", "2026-12-24.md"); got != first {
		t.Errorf("an entry was exported as\n%s\nwant\n%s", got, first)
	}

	var want []exported
	for found, err := range d.Entries() {
		d.must(err)
		e := found.Reveal()
		entry := exported{Date: string(e.Date), Written: e.Created, Edited: e.Edited, Tags: []string{}, Text: e.Text}
		for _, look := range e.Looks {
			entry.Tags = append(entry.Tags, look.Name)
		}
		want = append(want, entry)
	}
	var inJSON struct {
		Entries []exported     `json:"entries"`
		Tags    []journal.Look `json:"tags"`
	}
	d.must(json.Unmarshal([]byte(d.read(folder, "journal.json")), &inJSON, json.RejectUnknownMembers(true)))
	var inMarkdown []exported
	for i, e := range inJSON.Entries {
		inMarkdown = append(inMarkdown, d.readMarkdown(folder, e.File))
		inJSON.Entries[i].File = ""
	}
	// A Markdown file has whole seconds, and its text ends with a line break.
	rounded := func(entries []exported) (found []string) {
		for _, e := range entries {
			e.File, e.Written, e.Edited, e.Text = "", e.Written.Truncate(time.Second), e.Edited.Truncate(time.Second), strings.TrimSuffix(e.Text, "\n")
			found = append(found, fmt.Sprintf("%+v", e))
		}
		return found
	}
	if got, want := fmt.Sprintf("%+v", inJSON.Entries), fmt.Sprintf("%+v", want); got != want || len(inJSON.Entries) != 5 {
		t.Errorf("journal.json has the entries\n%s\nwant\n%s", got, want)
	}
	if got, want := rounded(inMarkdown), rounded(want); !slices.Equal(got, want) {
		t.Errorf("the files have the entries\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if want := []journal.Look{{Name: "Home", Color: "teal", Emoji: "🏠"}, {Name: `Lake: "house", #1`}, {Name: "Work"}}; !slices.Equal(inJSON.Tags, want) {
		t.Errorf("journal.json has the tags %+v, want %+v", inJSON.Tags, want)
	}
}

func TestExistingFolderIsNeverReplaced(t *testing.T) {
	d := sitDown(t)
	d.write("2026-12-24", "first")
	first := d.export().Folder
	before := d.files(filepath.Join(d.folder, first))
	d.write("2026-12-25", "second")
	d.must(os.WriteFile(filepath.Join(d.folder, first+" (3)"), nil, 0o600))
	names := []string{first, d.export().Folder, d.export().Folder}
	if want := []string{"Deer Dairy export 2026-12-25", "Deer Dairy export 2026-12-25 (2)", "Deer Dairy export 2026-12-25 (4)"}; !slices.Equal(names, want) {
		t.Errorf("the folders are %q, want %q", names, want)
	}
	if after := d.files(filepath.Join(d.folder, first)); !slices.Equal(after, before) {
		t.Errorf("the first export has %q now, and had %q", after, before)
	}
	if entries, err := os.ReadDir(d.folder); err != nil || len(entries) != 4 {
		t.Errorf("the folder has %d things in it, want 4: %v", len(entries), err)
	}
}

func TestExportThatStopsOrFailsLeavesNothing(t *testing.T) {
	stopped := errors.New("stopped by the test")
	for name, test := range map[string]struct {
		atEntry func(d *desk, stop context.CancelCauseFunc)
		want    error
	}{
		"stopped halfway": {func(_ *desk, stop context.CancelCauseFunc) { stop(stopped) }, stopped},
		"a file that cannot be written": {func(d *desk, _ context.CancelCauseFunc) {
			d.must(os.WriteFile(filepath.Join(d.folder, d.files(d.folder)[0], "2026", "2026-12-25.md"), nil, 0o600))
		}, fs.ErrExist},
		"a journal that is closed first": {func(d *desk, _ context.CancelCauseFunc) { d.must(d.Close()) }, securestore.ErrClosed},
	} {
		t.Run(name, func(t *testing.T) {
			d := sitDown(t)
			for _, day := range []journal.Date{"2025-01-01", "2026-12-24", "2026-12-25"} {
				d.write(day, "text")
			}
			ctx, stop := context.WithCancelCause(t.Context())
			defer stop(nil)
			entries := 0
			afterEntry = func() {
				if entries++; entries == 2 {
					written, _ := filepath.Glob(filepath.Join(d.folder, "Deer Dairy export 2026-12-25.*.tmp", "*", "*.md"))
					if all, _ := os.ReadDir(d.folder); len(all) != 1 || len(written) != 2 {
						t.Errorf("after two entries, the folder has %q", d.files(d.folder))
					}
					test.atEntry(d, stop)
				}
			}
			defer func() { afterEntry = func() {} }()
			made, err := Write(ctx, d.Journal, d.folder, d.now)
			if made.Folder != "" || !errors.Is(err, test.want) {
				t.Errorf("got %+v and the error %v", made, err)
			}
			if left, _ := os.ReadDir(d.folder); len(left) > 0 {
				t.Errorf("%q is left", d.files(d.folder))
			}
		})
	}
}
