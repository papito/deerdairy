// Package settings keeps the settings that are needed before the journal is open. They are readable in settings.json.
package settings

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/papito/deerdairy/internal/disk"
)

// The zero value of Settings holds the defaults.
type Settings struct {
	Port     uint16 `json:"port,omitzero"`     // 0 if none was picked yet
	Language string `json:"language,omitzero"` // of the UI, such as "en". Empty if the writer has not chosen one
	Theme    Theme  `json:"theme,omitzero"`
	// BackupFolder is empty if backups stay in the data folder.
	BackupFolder string `json:"backupFolder,omitzero"`
}

type Theme string

const (
	SystemTheme Theme = "" // light or dark, as the operating system says
	LightTheme  Theme = "light"
	DarkTheme   Theme = "dark"
)

var errUnknownTheme = errors.New("there is no such theme")

func (t *Theme) UnmarshalText(text []byte) error {
	switch theme := Theme(text); theme {
	case SystemTheme, LightTheme, DarkTheme:
		*t = theme
		return nil
	}
	return errUnknownTheme
}

// Problem is what went wrong with settings.json when it was opened.
type Problem string

const (
	// Damaged means that at least one setting was replaced with its default. The old file is kept as settings.damaged.json,
	// and replaces an earlier one.
	Damaged Problem = "damaged"
	// Unreadable means that the file exists, but the disk or the operating system does not let the app read it. The defaults are
	// used, and no settings can be saved.
	Unreadable Problem = "unreadable"
)

// ErrUnreadable means that settings were not saved, because that would replace a file that could not be read.
var ErrUnreadable = errors.New("settings.json could not be read")

// File is settings.json. Its methods can be called from several goroutines.
type File struct {
	mu      sync.Mutex
	folder  string
	stored  stored
	problem Problem
	damaged []byte // the content of a damaged file, until it is kept elsewhere
}

type stored struct {
	Settings
	// Unknown fields come from a newer version of the app.
	Unknown map[string]jsontext.Value `json:",embed"`
}

// Open reads the settings. It always returns some, and Problem tells if they are not the ones that were saved.
func Open(folder string) *File {
	f := &File{folder: folder}
	content, err := os.ReadFile(f.path())
	if errors.Is(err, fs.ErrNotExist) {
		return f
	} else if err != nil {
		f.problem = Unreadable
		slog.Info("could not read the settings", "error", err)
		return f
	}
	var intact bool
	if f.stored, intact = parse(content); intact {
		return f
	}
	f.problem, f.damaged = Damaged, content
	slog.Info("found damaged settings")
	if err := f.save(f.stored); err != nil {
		slog.Info("could not repair the settings", "error", err)
	}
	return f
}

// parse reads each field on its own, so that a damaged one does not affect the others.
func parse(content []byte) (parsed stored, intact bool) {
	var fields map[string]jsontext.Value
	// After an error, this has the fields before it.
	err := json.Unmarshal(content, &fields)
	intact = err == nil && fields != nil
	for name, value := range fields {
		next := parsed
		field, err := json.Marshal(map[string]jsontext.Value{name: value})
		if err == nil {
			err = json.Unmarshal(field, &next)
		}
		if err != nil {
			intact = false
			continue
		}
		parsed = next
	}
	return parsed, intact
}

func (f *File) path() string { return filepath.Join(f.folder, "settings.json") }

func (f *File) Settings() Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stored.Settings
}

// Problem is empty if there was none. It stays the same until the file is opened again.
func (f *File) Problem() Problem { return f.problem }

// Change saves what the function does to the settings. If that fails, they stay as they were.
func (f *File) Change(change func(*Settings)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.problem == Unreadable {
		return ErrUnreadable
	}
	next := f.stored
	change(&next.Settings)
	return f.save(next)
}

func (f *File) save(next stored) error {
	if f.damaged != nil {
		if err := disk.Replace(filepath.Join(f.folder, "settings.damaged.json"), f.damaged); err != nil {
			return err
		}
		f.damaged = nil
	}
	content, err := json.Marshal(next, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	if err := disk.Replace(f.path(), content); err != nil {
		return err
	}
	f.stored = next
	return nil
}
