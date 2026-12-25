package app_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/disk/disktest"
)

func TestDefaultFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for name, test := range map[string]struct {
		system, variable, value, want string
	}{
		"on macOS":                             {"darwin", "", "", filepath.Join(home, "Library", "Application Support", "io.github.papito.deerdairy")},
		"on Windows":                           {"windows", "LOCALAPPDATA", home, filepath.Join(home, "Deer Dairy")},
		"on Linux":                             {"linux", "XDG_DATA_HOME", filepath.Join(home, "data"), filepath.Join(home, "data", "deerdairy")},
		"on Linux with an empty variable":      {"linux", "XDG_DATA_HOME", "", filepath.Join(home, ".local", "share", "deerdairy")},
		"on Linux with a relative path":        {"linux", "XDG_DATA_HOME", "data", filepath.Join(home, ".local", "share", "deerdairy")},
		"on Linux with a path in the home (~)": {"linux", "XDG_DATA_HOME", "~/data", filepath.Join(home, ".local", "share", "deerdairy")},
	} {
		if test.system != runtime.GOOS {
			continue
		}
		t.Run(name, func(t *testing.T) {
			if test.variable != "" {
				t.Setenv(test.variable, test.value)
			}
			if got, err := app.DefaultFolder(); got != test.want || err != nil {
				t.Errorf("got %q, want %q, error: %v", got, test.want, err)
			}
		})
	}
}

func TestDefaultFolderWithoutAHome(t *testing.T) {
	for _, variable := range []string{"HOME", "LOCALAPPDATA", "XDG_DATA_HOME"} {
		t.Setenv(variable, "")
	}
	if got, err := app.DefaultFolder(); err == nil {
		t.Errorf("got %q", got)
	}
}

func TestClaimedFolderIsOnlyForTheUser(t *testing.T) {
	shared := t.TempDir()
	disktest.ShareWithEveryone(t, shared)
	open := filepath.Join(shared, "open")
	if err := os.Mkdir(open, 0o777); err != nil {
		t.Fatal(err)
	}
	disktest.ShareWithEveryone(t, open)

	for name, folder := range map[string]string{
		"new":                          filepath.Join(shared, "new"),
		"in a folder that is also new": filepath.Join(shared, "parent", "new"),
		"open to others before":        open,
	} {
		t.Run(name, func(t *testing.T) {
			claim(t, folder)
			disktest.CheckOnlyForUser(t, folder)
			entries, err := os.ReadDir(folder)
			if err != nil || len(entries) == 0 {
				t.Fatalf("%d files, error: %v", len(entries), err)
			}
			for _, entry := range entries {
				path := filepath.Join(folder, entry.Name())
				disktest.CheckOnlyForUser(t, path)
				// Programs that copy the folder must be able to read everything while the app is running.
				if _, err := os.ReadFile(path); err != nil {
					t.Error(err)
				}
			}
		})
	}
}

func TestFolderThatCannotBeUsed(t *testing.T) {
	readOnly := t.TempDir()
	disktest.SetRights(t, readOnly, disktest.ReadingOnly)
	t.Cleanup(func() { disktest.SetRights(t, readOnly, disktest.AllRights) })
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("a file"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}

	for name, folder := range map[string]string{
		"because its parent is read-only": filepath.Join(readOnly, "new"),
		"because it is a file":            file,
		"because its parent is a file":    filepath.Join(file, "new"),
	} {
		if _, err := app.ClaimFolder(folder); err == nil || errors.Is(err, app.ErrRunning) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if after, err := os.Stat(file); err != nil || after.Mode() != before.Mode() {
		t.Errorf("the mode of the file is now %v, error: %v", after.Mode(), err)
	}
}

func TestFolderCanBeClaimedOnlyOnce(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "new")
	for range 20 {
		var claims sync.WaitGroup
		var claimed atomic.Int32
		start, release := make(chan struct{}), make(chan struct{})
		var tried sync.WaitGroup
		for range 5 {
			tried.Add(1)
			claims.Go(func() {
				<-start
				claim, err := app.ClaimFolder(folder)
				tried.Done()
				if err == nil {
					claimed.Add(1)
					<-release
					if err := claim.Close(); err != nil {
						t.Error(err)
					}
				} else if !errors.Is(err, app.ErrRunning) {
					t.Error(err)
				}
			})
		}
		close(start)
		tried.Wait()
		close(release)
		claims.Wait()
		if claimed.Load() != 1 {
			t.Fatalf("%d claims succeeded at the same time", claimed.Load())
		}
	}
}

func claim(t *testing.T, folder string) {
	t.Helper()
	claim, err := app.ClaimFolder(folder)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := claim.Close(); err != nil {
			t.Error(err)
		}
	})
}
