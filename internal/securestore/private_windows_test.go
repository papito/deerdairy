package securestore

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

const everyone = "WD"

func shareWithEveryone(t *testing.T, folder string) {
	t.Helper()
	if err := setAccess(folder, "FA", everyone); err != nil {
		t.Fatal(err)
	}
}

func setRights(t *testing.T, path string, allowed rights) {
	t.Helper()
	if err := setAccess(path, map[rights]string{allRights: "FA", readingOnly: "FRFX", noRights: "RC"}[allowed], everyone); err != nil {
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
