package disk_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/disk/disktest"
)

func TestReplacedFileIsOnlyForTheUser(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "private")
	if err := disk.PrivateFolder(folder); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "file.txt")
	for _, content := range []string{"a long first text", "second", ""} {
		if err := disk.Replace(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
		if got := read(t, path); got != content {
			t.Errorf("got %q, want %q", got, content)
		}
		disktest.CheckOnlyForUser(t, path)
		checkNames(t, folder, "file.txt")
	}
}

func TestReplaceFailsWithoutATrace(t *testing.T) {
	for name, test := range map[string]struct {
		names          []string
		prepare, clean func(t *testing.T, folder string)
	}{
		"in a read-only folder": {
			[]string{"file.txt"},
			func(t *testing.T, folder string) { disktest.SetRights(t, folder, disktest.ReadingOnly) },
			func(t *testing.T, folder string) { disktest.SetRights(t, folder, disktest.AllRights) },
		},
		"if the new name belongs to a folder": {
			[]string{"file.txt", "other"},
			func(t *testing.T, folder string) {
				if err := os.Mkdir(filepath.Join(folder, "other"), 0o700); err != nil {
					t.Fatal(err)
				}
			},
			func(*testing.T, string) {},
		},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			path := filepath.Join(folder, "file.txt")
			if err := disk.Replace(path, []byte("before")); err != nil {
				t.Fatal(err)
			}
			test.prepare(t, folder)
			err := disk.Replace(filepath.Join(folder, test.names[len(test.names)-1]), []byte("after"))
			test.clean(t, folder)
			if err == nil {
				t.Error("got no error")
			}
			if got := read(t, path); got != "before" {
				t.Errorf("got %q", got)
			}
			checkNames(t, folder, test.names...)
		})
	}
}

func TestTryWriting(t *testing.T) {
	folder := t.TempDir()
	if err := disk.TryWriting(folder); err != nil {
		t.Error(err)
	}
	disktest.SetRights(t, folder, disktest.ReadingOnly)
	err := disk.TryWriting(folder)
	disktest.SetRights(t, folder, disktest.AllRights)
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("in a read-only folder: %v", err)
	}
	checkNames(t, folder)
}

func TestMovedFolderReplacesNothing(t *testing.T) {
	folder := t.TempDir()
	path := func(name string) string { return filepath.Join(folder, name) }
	for _, name := range []string{"from", "empty", "parent"} {
		if err := os.Mkdir(path(name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path("from/file.txt"), []byte("text"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, taken := range []string{"empty", "from/file.txt", "from"} {
		if err := disk.MoveFolder(path("from"), path(taken)); !errors.Is(err, fs.ErrExist) {
			t.Errorf("to %s: %v", taken, err)
		}
	}
	if err := disk.MoveFolder(path("from"), path("parent/to")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path("parent/to/file.txt")); got != "text" {
		t.Errorf("got %q", got)
	}
	checkNames(t, folder, "empty", "parent")
	if err := disk.MoveFolder(path("from"), path("other")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing folder: %v", err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func checkNames(t *testing.T, folder string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, want) {
		t.Errorf("files %q, want %q", names, want)
	}
}
