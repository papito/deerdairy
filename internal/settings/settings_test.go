package settings_test

import (
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/settings"
)

var chosen = settings.Settings{Port: 51234, Language: "de", Theme: settings.DarkTheme}

func TestSettingsAreKept(t *testing.T) {
	folder := t.TempDir()
	if err := disk.PrivateFolder(folder); err != nil {
		t.Fatal(err)
	}
	file := settings.Open(folder)
	check(t, file, settings.Settings{}, "")
	for _, want := range []settings.Settings{chosen, {Port: 1}, {BackupFolder: `D:\Backups of "mine"`}, {}} {
		change(t, file, want)
		check(t, file, want, "")
		check(t, settings.Open(folder), want, "")
	}
	disktest.CheckOnlyForUser(t, filepath.Join(folder, "settings.json"))
	checkMissing(t, folder, "settings.damaged.json")
}

func TestDamagedFileKeepsItsValidFields(t *testing.T) {
	for name, test := range map[string]struct {
		content string
		want    settings.Settings
		rest    string // what stays in the file, besides the settings
	}{
		"empty":                         {``, settings.Settings{}, `{}`},
		"not JSON":                      {`port = 51234`, settings.Settings{}, `{}`},
		"a list":                        {`[51234]`, settings.Settings{}, `{}`},
		"null":                          {`null`, settings.Settings{}, `{}`},
		"cut off":                       {`{"port":51234,"language":"de","theme":"da`, settings.Settings{Port: 51234, Language: "de"}, `{}`},
		"with an extra comma":           {`{"port":51234,"language":"de","theme":"dark",}`, chosen, `{}`},
		"with text after it":            {`{"port":51234,"language":"de","theme":"dark"} // comment`, chosen, `{}`},
		"with a port that is too big":   {`{"port":65536,"language":"de","theme":"dark"}`, settings.Settings{Language: "de", Theme: settings.DarkTheme}, `{}`},
		"with a negative port":          {`{"port":-1,"language":"de","theme":"dark"}`, settings.Settings{Language: "de", Theme: settings.DarkTheme}, `{}`},
		"with a port in quotes":         {`{"port":"51234","language":"de","theme":"dark"}`, settings.Settings{Language: "de", Theme: settings.DarkTheme}, `{}`},
		"with an unknown theme":         {`{"port":51234,"language":"de","theme":"pink"}`, settings.Settings{Port: 51234, Language: "de"}, `{}`},
		"with fields of the wrong type": {`{"port":{},"language":5,"theme":["dark"],"extra":{"a":[1]}}`, settings.Settings{}, `{"extra":{"a":[1]}}`},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			write(t, folder, "settings.json", test.content)
			write(t, folder, "settings.damaged.json", "older")

			check(t, settings.Open(folder), test.want, settings.Damaged)
			checkContent(t, folder, "settings.damaged.json", test.content)
			checkRest(t, folder, test.rest)

			file := settings.Open(folder)
			check(t, file, test.want, "")
			change(t, file, chosen)
			check(t, settings.Open(folder), chosen, "")
			checkContent(t, folder, "settings.damaged.json", test.content)
		})
	}
}

func TestFieldsOfANewerVersionAreKept(t *testing.T) {
	folder := t.TempDir()
	write(t, folder, "settings.json", `{"new":{"b":1,"a":[2,3]},"port":51234}`)
	file := settings.Open(folder)
	check(t, file, settings.Settings{Port: 51234}, "")
	change(t, file, chosen)
	check(t, settings.Open(folder), chosen, "")
	checkRest(t, folder, `{"new":{"b":1,"a":[2,3]}}`)
}

func TestUnreadableFileIsNotReplaced(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "settings.json")
	const content = `{"port":51234}`
	write(t, folder, "settings.json", content)
	disktest.SetRights(t, path, disktest.NoRights)
	file := settings.Open(folder)
	err := file.Change(func(changed *settings.Settings) { *changed = chosen })
	disktest.SetRights(t, path, disktest.AllRights)

	check(t, file, settings.Settings{}, settings.Unreadable)
	if !errors.Is(err, settings.ErrUnreadable) {
		t.Errorf("saving: %v", err)
	}
	checkContent(t, folder, "settings.json", content)
	checkMissing(t, folder, "settings.damaged.json")
	check(t, settings.Open(folder), settings.Settings{Port: 51234}, "")
}

func TestDamagedFileIsNotReplacedBeforeACopyIsKept(t *testing.T) {
	folder := t.TempDir()
	const content = `{"port":51234,}`
	write(t, folder, "settings.json", content)
	obstacle := filepath.Join(folder, "settings.damaged.json")
	if err := os.Mkdir(obstacle, 0o700); err != nil {
		t.Fatal(err)
	}
	file := settings.Open(folder)
	err := file.Change(func(changed *settings.Settings) { *changed = chosen })
	if err == nil {
		t.Error("saved the settings")
	}
	check(t, file, settings.Settings{Port: 51234}, settings.Damaged)
	checkContent(t, folder, "settings.json", content)

	if err := os.Remove(obstacle); err != nil {
		t.Fatal(err)
	}
	change(t, file, chosen)
	checkContent(t, folder, "settings.damaged.json", content)
	check(t, settings.Open(folder), chosen, "")
}

func TestSettingsThatCannotBeSavedStayAsTheyWere(t *testing.T) {
	folder := t.TempDir()
	file := settings.Open(folder)
	change(t, file, chosen)
	disktest.SetRights(t, folder, disktest.ReadingOnly)
	err := file.Change(func(changed *settings.Settings) { changed.Port = 1 })
	disktest.SetRights(t, folder, disktest.AllRights)
	if err == nil {
		t.Error("got no error")
	}
	check(t, file, chosen, "")
	check(t, settings.Open(folder), chosen, "")
}

func TestChangesAtTheSameTimeAreAllKept(t *testing.T) {
	folder := t.TempDir()
	file := settings.Open(folder)
	var changes sync.WaitGroup
	for range 20 {
		changes.Go(func() {
			if err := file.Change(func(changed *settings.Settings) { changed.Port++ }); err != nil {
				t.Error(err)
			}
			_ = file.Settings()
		})
	}
	changes.Wait()
	check(t, settings.Open(folder), settings.Settings{Port: 20}, "")
}

func check(t *testing.T, file *settings.File, want settings.Settings, problem settings.Problem) {
	t.Helper()
	if got := file.Settings(); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got := file.Problem(); got != problem {
		t.Errorf("got the problem %q, want %q", got, problem)
	}
}

func change(t *testing.T, file *settings.File, to settings.Settings) {
	t.Helper()
	if err := file.Change(func(changed *settings.Settings) { *changed = to }); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, folder, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkContent(t *testing.T, folder, name, want string) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(folder, name))
	if err != nil || string(content) != want {
		t.Errorf("%s contains %q, want %q, error: %v", name, content, want, err)
	}
}

// checkRest checks what settings.json contains besides the settings.
func checkRest(t *testing.T, folder, want string) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(folder, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got, wanted map[string]any
	if err := errors.Join(json.Unmarshal(content, &got), json.Unmarshal([]byte(want), &wanted)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"port", "language", "theme"} {
		delete(got, name)
	}
	if !reflect.DeepEqual(got, wanted) {
		t.Errorf("settings.json contains %s, want %s besides the settings", content, want)
	}
}

func checkMissing(t *testing.T, folder, name string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(folder, name)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s exists, or cannot be examined: %v", name, err)
	}
}
