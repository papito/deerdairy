//go:build !windows

package securestore

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

const errDiskFull = syscall.ENOSPC

func shareWithEveryone(t *testing.T, folder string) {
	t.Helper()
	if err := os.Chmod(folder, 0o777); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" {
		run(t, "/bin/chmod", "+a", "everyone allow list,search,add_file,read,write,file_inherit,directory_inherit", folder)
	}
}

func checkOnlyForUser(t *testing.T, path string) {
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

func setRights(t *testing.T, path string, allowed rights) {
	t.Helper()
	if err := os.Chmod(path, map[rights]os.FileMode{allRights: 0o700, readingOnly: 0o500, noRights: 0}[allowed]); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, name string, args ...string) string {
	t.Helper()
	output, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, output)
	}
	return string(output)
}
