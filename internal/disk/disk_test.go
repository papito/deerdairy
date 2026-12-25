package disk_test

import (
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
