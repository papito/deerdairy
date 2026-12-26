//go:build !windows

package disktest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

const ErrFull = syscall.ENOSPC

func ShareWithEveryone(t *testing.T, folder string) {
	t.Helper()
	if err := os.Chmod(folder, 0o777); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" {
		run(t, "/bin/chmod", "+a", "everyone allow list,search,add_file,read,write,file_inherit,directory_inherit", folder)
	}
}

func CheckOnlyForUser(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Error(err)
		return
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Errorf("%s has mode %v", info.Name(), info.Mode())
	}
	if runtime.GOOS == "darwin" {
		if list := run(t, "/bin/ls", "-lde", path); strings.Contains(list, "everyone") {
			t.Errorf("%s has an access list:\n%s", info.Name(), list)
		}
	}
}

func SetRights(t *testing.T, path string, allowed Rights) {
	t.Helper()
	if err := os.Chmod(path, map[Rights]os.FileMode{AllRights: 0o700, ReadingOnly: 0o500, NoRights: 0}[allowed]); err != nil {
		t.Fatal(err)
	}
}

// CheckNothingOpen makes sure that this process has no open file in the folder.
func CheckNothingOpen(t *testing.T, folder string) {
	t.Helper()
	folder, err := filepath.EvalSymlinks(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range openFiles(t) {
		if strings.HasPrefix(path, folder+"/") {
			t.Errorf("still open: %s", path)
		}
	}
}

func openFiles(t *testing.T) (paths []string) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		for line := range strings.Lines(run(t, "/usr/sbin/lsof", "-Fn", "-p", strconv.Itoa(os.Getpid()))) {
			paths = append(paths, strings.TrimSpace(strings.TrimPrefix(line, "n")))
		}
		return paths
	}
	const folder = "/proc/self/fd"
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if path, err := os.Readlink(filepath.Join(folder, entry.Name())); err == nil { // it can be closed by now
			paths = append(paths, path)
		}
	}
	return paths
}

func run(t *testing.T, name string, args ...string) string {
	t.Helper()
	output, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, output)
	}
	return string(output)
}
