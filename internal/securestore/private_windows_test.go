package securestore

import (
	"os"
	"slices"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	everyone    = "WD"
	errDiskFull = windows.ERROR_DISK_FULL
)

func shareWithEveryone(t *testing.T, folder string) {
	t.Helper()
	if err := setAccess(folder, "FA", everyone); err != nil {
		t.Fatal(err)
	}
}

func setRights(t *testing.T, path string, allowed rights) {
	t.Helper()
	obeyAccessLists(t)
	if err := setAccess(path, map[rights]string{allRights: "FA", readingOnly: "FRFX", noRights: "RC"}[allowed], everyone); err != nil {
		t.Fatal(err)
	}
}

// Git Bash, which runs the tests in CI, gives administrators' programs a privilege that lets them delete
// files whatever the access list says. The app does not have it when it is started normally.
func obeyAccessLists(t *testing.T) {
	t.Helper()
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES, &token); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = token.Close() }()
	disabled := windows.Tokenprivileges{PrivilegeCount: 1}
	if err := windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr("SeRestorePrivilege"), &disabled.Privileges[0].Luid); err != nil {
		t.Fatal(err)
	}
	if err := windows.AdjustTokenPrivileges(token, false, &disabled, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func checkOnlyForUser(t *testing.T, path string) {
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

// Locking a part of the file makes reading it fail, as a broken disk would.
func TestUnreadableFileIsDamage(t *testing.T) {
	paths := journalWithFiles(t)
	file, err := os.Open(pathOf(t, paths, photo))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	store := openJournal(t, paths, sampleKey)
	region := windows.Overlapped{Offset: pieceSize + pieceOverhead}
	if err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &region); err != nil {
		t.Fatal(err)
	}
	if got := fullCheck(t, store); !slices.Equal(got, []string{`file unreadable 0701 "a photo"`}) {
		t.Errorf("got %q", got)
	}
}
