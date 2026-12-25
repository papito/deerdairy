package securestore

import (
	"errors"
	"io/fs"
	"os"

	"golang.org/x/sys/windows"
)

// privateFolder makes a folder that only the current user can use, or makes an existing one private.
func privateFolder(path string) error {
	if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	return setAccess(path, "FA", user.User.Sid.String())
}

// setAccess lets only one user or group use a folder. Everything in the folder inherits this, including
// the files SQLite makes.
func setAccess(folder, rights, user string) error {
	descriptor, err := windows.SecurityDescriptorFromString("D:(A;OICI;" + rights + ";;;" + user + ")")
	if err != nil {
		return err
	}
	list, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(folder, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, list, nil)
}

// moveFile renames a file. It replaces a file that already has the new name.
func moveFile(from, to string) error {
	old, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	new, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(old, new, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

// flushFolder does nothing, because Windows has no way to flush a folder. The order of changes is safe
// without it: NTFS logs them one after the other, so a power cut can only undo the latest ones.
func flushFolder(string) error { return nil }

func isDiskFull(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL) ||
		errors.Is(err, windows.ERROR_DISK_QUOTA_EXCEEDED)
}
