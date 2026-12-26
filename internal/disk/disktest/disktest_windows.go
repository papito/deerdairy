package disktest

import (
	"os"
	"testing"
	"time"
	"unsafe"

	"github.com/papito/deerdairy/internal/disk"
	"golang.org/x/sys/windows"
)

const (
	everyone = "WD"
	ErrFull  = windows.ERROR_DISK_FULL
)

func ShareWithEveryone(t *testing.T, folder string) {
	t.Helper()
	if err := disk.SetAccess(folder, "FA", everyone); err != nil {
		t.Fatal(err)
	}
}

func SetRights(t *testing.T, path string, allowed Rights) {
	t.Helper()
	obeyAccessLists(t)
	if err := disk.SetAccess(path, map[Rights]string{AllRights: "FA", ReadingOnly: "FRFX", NoRights: "RC"}[allowed], everyone); err != nil {
		t.Fatal(err)
	}
}

// Git Bash, which runs the tests in CI, gives administrators' programs privileges that let them read and delete
// files whatever the access list says. The app does not have them when it is started normally.
func obeyAccessLists(t *testing.T) {
	t.Helper()
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES, &token); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = token.Close() }()
	for _, privilege := range []string{"SeBackupPrivilege", "SeRestorePrivilege"} {
		disabled := windows.Tokenprivileges{PrivilegeCount: 1}
		if err := windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr(privilege), &disabled.Privileges[0].Luid); err != nil {
			t.Fatal(err)
		}
		if err := windows.AdjustTokenPrivileges(token, false, &disabled, 0, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func CheckOnlyForUser(t *testing.T, path string) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Error(err)
		return
	}
	list, _, err := descriptor.DACL()
	if err != nil {
		t.Fatal(err)
	}
	var entry *windows.ACCESS_ALLOWED_ACE
	if list != nil && list.AceCount == 1 {
		if err := windows.GetAce(list, 0, &entry); err != nil {
			t.Fatal(err)
		}
	}
	if entry == nil || !user.User.Sid.Equals((*windows.SID)(unsafe.Pointer(&entry.SidStart))) {
		t.Errorf("%s has the access list %s", path, descriptor)
	}
}

// CheckNothingOpen makes sure that no file in the folder is open. It renames the folder, which Windows refuses while a file in
// it is open. It tries for some time, because other programs, such as virus scanners, open new files for a moment.
func CheckNothingOpen(t *testing.T, folder string) {
	t.Helper()
	for _, names := range [][2]string{{folder, folder + "-moved"}, {folder + "-moved", folder}} {
		err := os.Rename(names[0], names[1])
		for deadline := time.Now().Add(3 * time.Second); err != nil && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
			err = os.Rename(names[0], names[1])
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}
